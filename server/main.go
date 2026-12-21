// Command moorctl runs the moorCtlr agent control plane server.
package main

import (
	"context"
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
	"github.com/moorctl/moorctl/internal/store"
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
		seeded, err := st.SeedDemo(ctx)
		if err != nil {
			log.Printf("demo seed failed: %v", err)
		} else if seeded {
			log.Printf("demo workspace seeded: 2 agents, 1 team, 1 published workflow")
		}
	}
	if cfg.JWTSecretGenerated {
		log.Printf("WARNING: MOORCTL_JWT_SECRET is not set; using an ephemeral development secret. Sessions reset on restart.")
	}

	tokens := auth.NewTokenService(cfg.JWTSecret, cfg.TokenTTL)
	rec := store.NewRecorder(st.DB)
	llm := agent.NewLLMClient(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMTimeout)
	runner := agent.NewRunner(st, rec, llm, tools.DefaultRegistry(), cfg.LLMModel, cfg.MaxAgentIterations)
	server := api.New(cfg, st, tokens, runner)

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
		if cfg.LLMConfigured() {
			log.Printf("model provider configured: model=%s base_url=%s", cfg.LLMModel, cfg.LLMBaseURL)
		} else {
			log.Printf("model provider not configured: set MOORCTL_LLM_API_KEY to enable agent runs")
		}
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
