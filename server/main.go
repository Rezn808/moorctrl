// Command moorctl runs the moorCtlr agent control plane server.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"github.com/moorctl/moorctl/internal/access"
	"github.com/moorctl/moorctl/internal/agent"
	"github.com/moorctl/moorctl/internal/agent/tools"
	"github.com/moorctl/moorctl/internal/api"
	"github.com/moorctl/moorctl/internal/auth"
	"github.com/moorctl/moorctl/internal/config"
	"github.com/moorctl/moorctl/internal/messaging"
	"github.com/moorctl/moorctl/internal/secret"
	"github.com/moorctl/moorctl/internal/store"
	"github.com/moorctl/moorctl/internal/toolconn"
	"github.com/moorctl/moorctl/internal/worker"
)

func main() {
	// Load a local .env when present (existing environment variables win).
	_ = godotenv.Load()

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("configuration error: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("database unavailable: %v", err)
	}
	defer func() { _ = st.Close() }()

	if err := st.Migrate(ctx); err != nil {
		log.Fatalf("database migration failed: %v", err)
	}
	if err := bootstrapAdmin(ctx, st, cfg); err != nil {
		log.Fatalf("admin bootstrap failed: %v", err)
	}
	if cfg.SeedDemo {
		seeded, err := st.SeedDemo(store.WithOrg(ctx, store.DefaultOrgID))
		if err != nil {
			log.Printf("demo seed failed: %v", err)
		} else if seeded {
			log.Printf("demo workspace seeded: 2 agents, 1 team, 1 published workflow")
		}
	}
	if cfg.JWTSecretGenerated {
		log.Printf("WARNING: MOORCTL_JWT_SECRET is not set; using an ephemeral development secret. Sessions reset on restart.")
	}

	secrets, keySource, err := resolveSecrets(ctx, st, cfg)
	if err != nil {
		log.Fatalf("secret configuration failed: %v", err)
	}
	cfg.SecretKeySource = keySource

	tokens := auth.NewTokenService(cfg.JWTSecret, cfg.TokenTTL)
	rec := store.NewRecorder(st.DB)
	env := agent.ProviderEnv{
		Kind: agent.KindOpenAICompatible, BaseURL: cfg.LLMBaseURL, APIKey: cfg.LLMAPIKey,
		Model: cfg.LLMModel, Timeout: cfg.LLMTimeout,
	}
	runner := agent.NewRunner(st, rec, tools.DefaultRegistry(), env, secrets, cfg.MaxAgentIterations).
		WithMessaging(messaging.New(st)).
		WithDynamicTools(toolconn.New(st, secrets))
	server := api.New(cfg, st, tokens, runner, secrets)
	if cfg.WorkerEnabled {
		w := worker.New(st, secrets,
			time.Duration(cfg.ProviderProbeIntervalSeconds)*time.Second, 20*time.Second)
		w.PhotonAPIBaseURL = cfg.PhotonAPIBaseURL
		w.Runner = runner
		go w.Run(ctx, time.Duration(cfg.WorkerIntervalSeconds)*time.Second)
	}

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           server.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      180 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("moorCtlr %s listening on %s (env=%s)", api.Version, cfg.Addr, cfg.AppEnv)
		log.Printf("environment fallback provider: configured=%v model=%s base_url=%s", cfg.LLMConfigured(), cfg.LLMModel, cfg.LLMBaseURL)
		log.Printf("worker: enabled=%v interval=%ds provider_probe_interval=%ds", cfg.WorkerEnabled, cfg.WorkerIntervalSeconds, cfg.ProviderProbeIntervalSeconds)
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		log.Printf("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}
}

// bootstrapAdmin creates the first super-admin account from the environment
// when the operator table is empty. Existing databases are never modified.
func bootstrapAdmin(ctx context.Context, st *store.Store, cfg *config.Config) error {
	count, err := st.CountUsers(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	email := strings.ToLower(strings.TrimSpace(cfg.AdminEmail))
	password := cfg.AdminPassword
	if email == "" || password == "" {
		return errors.New("no operator accounts exist: set MOORCTL_ADMIN_EMAIL and MOORCTL_ADMIN_PASSWORD to create the first super admin")
	}
	if !strings.Contains(email, "@") || len(email) > 254 {
		return errors.New("MOORCTL_ADMIN_EMAIL must be a valid email address")
	}
	if len(password) < auth.MinPasswordLength {
		return fmt.Errorf("MOORCTL_ADMIN_PASSWORD must be at least %d characters", auth.MinPasswordLength)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	user, err := st.CreateUser(ctx, email, hash, "Admin", "", true, access.AllKeys())
	if err != nil {
		return err
	}
	log.Printf("bootstrap super admin created: %s", user.Email)
	return nil
}

// resolveSecrets builds the AES-256-GCM box used to encrypt provider API keys
// saved through the console. Key material preference:
//  1. MOORCTL_SECRET_KEY (recommended, required to be stable across restarts);
//  2. MOORCTL_JWT_SECRET when it was explicitly configured;
//  3. a random key generated once and stored in agent_meta (development only).
func resolveSecrets(ctx context.Context, st *store.Store, cfg *config.Config) (*secret.Box, string, error) {
	material := strings.TrimSpace(cfg.SecretKey)
	source := "dedicated"
	if material == "" && !cfg.JWTSecretGenerated {
		material = cfg.JWTSecret
		source = "jwt-secret-fallback"
	}
	if material == "" {
		source = "local-generated"
		raw, ok, err := st.GetMeta(ctx, "local_secret_key")
		if err != nil {
			return nil, "", err
		}
		if ok {
			var stored struct {
				Key string `json:"key"`
			}
			if err := json.Unmarshal(raw, &stored); err != nil || stored.Key == "" {
				return nil, "", errors.New("stored local encryption key is invalid")
			}
			material = stored.Key
		} else {
			generated, err := secret.GenerateKey()
			if err != nil {
				return nil, "", err
			}
			if err := st.SetMeta(ctx, "local_secret_key", map[string]string{"key": generated}); err != nil {
				return nil, "", err
			}
			material = generated
		}
	}
	box, err := secret.NewBox(material)
	if err != nil {
		return nil, "", fmt.Errorf("configure secret key: %w", err)
	}
	if source != "dedicated" {
		log.Printf("NOTE: MOORCTL_SECRET_KEY is not set; provider API keys are encrypted with a fallback key (%s). Set MOORCTL_SECRET_KEY for production deployments.", source)
	}
	return box, source, nil
}
