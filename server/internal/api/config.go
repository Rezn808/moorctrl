package api

import (
	"net/http"
	"time"

	"github.com/moorctl/moorctl/internal/access"
	"github.com/moorctl/moorctl/internal/agent"
	"github.com/moorctl/moorctl/internal/controlplane"
)

// handleGetConfig returns non-secret runtime configuration for the
// Configuration page. API keys are never included; only presence flags.
func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	ri := s.runtimeIdentity(r.Context())
	writeOK(w, map[string]any{
		"service": map[string]any{
			"name": "moorctl", "version": Version, "app_env": s.cfg.AppEnv,
			"uptime_seconds": int64(time.Since(s.started).Seconds()),
		},
		"policy_version": controlplane.PolicyVersion,
		"runtime":        ri,
		"model_fallback": map[string]any{
			"kind": agent.KindOpenAICompatible, "base_url": s.cfg.LLMBaseURL, "model": s.cfg.LLMModel,
			"has_api_key": s.cfg.LLMAPIKey != "", "configured": s.cfg.LLMConfigured(),
			"timeout_seconds": int(s.cfg.LLMTimeout.Seconds()), "max_agent_iterations": s.cfg.MaxAgentIterations,
		},
		"secret_encryption": map[string]any{
			"algorithm": "AES-256-GCM", "key_source": s.cfg.SecretKeySource,
		},
		"worker": map[string]any{
			"enabled": s.cfg.WorkerEnabled, "interval_seconds": s.cfg.WorkerIntervalSeconds,
			"provider_probe_interval_seconds": s.cfg.ProviderProbeIntervalSeconds,
		},
		"limits": map[string]int{
			"max_workflow_blocks":  controlplane.MaxWorkflowBlocks,
			"max_team_members":     controlplane.MaxTeamMembers,
			"max_actions_per_day":  controlplane.MaxActionsPerDayCap,
			"max_instructions_len": controlplane.MaxInstructionsLen,
			"max_provider_models":  maxProviderModels,
			"max_prompt_chars":     8000,
			"max_agent_iterations": s.cfg.MaxAgentIterations,
		},
		"catalogs": map[string]int{
			"stages": len(controlplane.Stages()), "ai_permissions": len(controlplane.AIPermissions()),
			"builtin_skills": len(controlplane.BuiltinSkills()), "tools": len(controlplane.RegisteredToolNames()),
			"console_tabs": len(access.Catalog()), "provider_connections": ri.ProvidersCount,
		},
	})
}
