// Package config loads moorCtlr server configuration from the environment.
// Every setting is optional in development; production mode fails closed when
// a stable JWT secret is missing.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the resolved runtime configuration. Secrets are never logged.
type Config struct {
	Addr        string
	AppEnv      string
	DatabaseURL string

	// JWTSecretGenerated is true when no MOORCTL_JWT_SECRET was supplied in
	// development and an ephemeral per-process secret was generated instead.
	JWTSecret          string
	JWTSecretGenerated bool
	TokenTTL           time.Duration

	// SecretKey encrypts provider API keys stored through the console
	// (MOORCTL_SECRET_KEY). When empty the server falls back to the JWT secret
	// or, in ephemeral development mode, to a generated key persisted in
	// agent_meta. Production deployments should set a dedicated value.
	SecretKey string
	// SecretKeySource is resolved at startup: "dedicated" (MOORCTL_SECRET_KEY),
	// "jwt-secret-fallback" or "local-generated". Never holds key material.
	SecretKeySource string

	// AdminEmail and AdminPassword are only used to bootstrap the first
	// super-admin account when the admin_users table is empty.
	AdminEmail    string
	AdminPassword string

	AllowedOrigins []string
	SeedDemo       bool

	// OpenAI-compatible provider configuration for the built-in agent runtime.
	LLMBaseURL         string
	LLMAPIKey          string
	LLMModel           string
	LLMTimeout         time.Duration
	MaxAgentIterations int

	// Embedded background worker (events + jobs).
	WorkerEnabled                bool
	WorkerIntervalSeconds        int
	ProviderProbeIntervalSeconds int

	// OpenRouter OAuth PKCE endpoints (defaults target OpenRouter; override
	// for tests or a compatible gateway).
	OpenRouterAuthURL    string
	OpenRouterAPIBaseURL string

	// PublicAPIURL is the externally reachable API base (for example
	// https://api.example.com/api) used to build webhook URLs. When empty the
	// request host and scheme are used.
	PublicAPIURL string

	// PhotonAPIBaseURL is the Photon outbound messaging API base used by the
	// message.send worker job (overridable for tests or a compatible gateway).
	PhotonAPIBaseURL string
}

// Load reads configuration from environment variables prefixed with MOORCTL_.
func Load() (*Config, error) {
	cfg := &Config{
		Addr:               env("MOORCTL_ADDR", ":8080"),
		AppEnv:             strings.ToLower(env("MOORCTL_APP_ENV", "development")),
		DatabaseURL:        env("MOORCTL_DATABASE_URL", "postgres://moorctl:moorctl@localhost:5432/moorctl?sslmode=disable"),
		JWTSecret:          strings.TrimSpace(os.Getenv("MOORCTL_JWT_SECRET")),
		SecretKey:          strings.TrimSpace(os.Getenv("MOORCTL_SECRET_KEY")),
		TokenTTL:           time.Duration(envInt("MOORCTL_TOKEN_TTL_HOURS", 12)) * time.Hour,
		AdminEmail:         strings.TrimSpace(os.Getenv("MOORCTL_ADMIN_EMAIL")),
		AdminPassword:      os.Getenv("MOORCTL_ADMIN_PASSWORD"),
		AllowedOrigins:     splitList(env("MOORCTL_ALLOWED_ORIGINS", "http://localhost:3000")),
		SeedDemo:           envBool("MOORCTL_SEED_DEMO", false),
		LLMBaseURL:         strings.TrimRight(env("MOORCTL_LLM_BASE_URL", "https://api.openai.com/v1"), "/"),
		LLMAPIKey:          strings.TrimSpace(os.Getenv("MOORCTL_LLM_API_KEY")),
		LLMModel:           env("MOORCTL_LLM_MODEL", "gpt-4o-mini"),
		LLMTimeout:         time.Duration(envInt("MOORCTL_LLM_TIMEOUT_SECONDS", 60)) * time.Second,
		MaxAgentIterations: envInt("MOORCTL_MAX_AGENT_ITERATIONS", 6),

		WorkerEnabled:                envBool("MOORCTL_WORKER_ENABLED", true),
		WorkerIntervalSeconds:        envInt("MOORCTL_WORKER_INTERVAL_SECONDS", 5),
		ProviderProbeIntervalSeconds: envInt("MOORCTL_PROVIDER_PROBE_INTERVAL_SECONDS", 900),

		OpenRouterAuthURL:    env("MOORCTL_OPENROUTER_AUTH_URL", "https://openrouter.ai/api/v1/auth/keys"),
		OpenRouterAPIBaseURL: strings.TrimRight(env("MOORCTL_OPENROUTER_API_BASE_URL", "https://openrouter.ai/api/v1"), "/"),

		PublicAPIURL: strings.TrimRight(env("MOORCTL_PUBLIC_API_URL", ""), "/"),

		PhotonAPIBaseURL: strings.TrimRight(env("MOORCTL_PHOTON_API_BASE_URL", "https://api.photon.codes"), "/"),
	}
	if cfg.TokenTTL <= 0 {
		cfg.TokenTTL = 12 * time.Hour
	}
	if cfg.LLMTimeout <= 0 {
		cfg.LLMTimeout = 60 * time.Second
	}
	if cfg.MaxAgentIterations <= 0 || cfg.MaxAgentIterations > 20 {
		cfg.MaxAgentIterations = 6
	}
	if cfg.WorkerIntervalSeconds <= 0 {
		cfg.WorkerIntervalSeconds = 5
	}
	if cfg.ProviderProbeIntervalSeconds <= 0 {
		cfg.ProviderProbeIntervalSeconds = 900
	}
	if cfg.JWTSecret == "" {
		if cfg.AppEnv == "production" {
			return nil, fmt.Errorf("MOORCTL_JWT_SECRET is required when MOORCTL_APP_ENV=production")
		}
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return nil, fmt.Errorf("generate ephemeral JWT secret: %w", err)
		}
		cfg.JWTSecret = hex.EncodeToString(buf)
		cfg.JWTSecretGenerated = true
	}
	if len(cfg.JWTSecret) < 16 && cfg.AppEnv == "production" {
		return nil, fmt.Errorf("MOORCTL_JWT_SECRET must be at least 16 characters")
	}
	if cfg.SecretKey != "" && len(cfg.SecretKey) < 16 {
		return nil, fmt.Errorf("MOORCTL_SECRET_KEY must be at least 16 characters")
	}
	return cfg, nil
}

// LLMConfigured reports whether the runtime has enough provider configuration
// to attempt a model call. Keyless local OpenAI-compatible servers are allowed.
func (c *Config) LLMConfigured() bool {
	if c.LLMAPIKey != "" {
		return true
	}
	return c.LLMBaseURL != "" && !strings.Contains(c.LLMBaseURL, "api.openai.com")
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return n
}

func envBool(key string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func splitList(raw string) []string {
	out := []string{}
	for _, item := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(item); v != "" {
			out = append(out, v)
		}
	}
	return out
}
