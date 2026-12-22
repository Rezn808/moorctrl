package controlplane

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Workflow signal listening configuration.
//
// A signal is an inbound event source a workflow can listen to. Signals are
// stored per workflow alongside its blocks; enabling a signal records the
// operator's intent for that workflow, while the Signals tab shows live
// telemetry only for signals that are instrumented by the platform.

const (
	DefaultSignalDailyQuota = 90
	MinSignalDailyQuota     = 1
	MaxSignalDailyQuota     = 2000
	MaxTrackedSources       = 20
	MaxTrackedSourceLen     = 80
)

// WorkflowSignal is one signal listening rule on a workflow.
type WorkflowSignal struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Category    string   `json:"category"`
	Description string   `json:"description"`
	Enabled     bool     `json:"enabled"`
	Tracked     []string `json:"tracked"`
}

// WorkflowSignalsConfig is the per-workflow signals configuration.
type WorkflowSignalsConfig struct {
	DailyQuota int              `json:"daily_quota"`
	Signals    []WorkflowSignal `json:"signals"`
}

var signalCatalog = []WorkflowSignal{
	{
		Key: "inbound_message", Label: "Inbound SMS / iMessage", Category: "Messaging",
		Description: "A subscribed contact texts a connected SMS or iMessage channel. STOP and START keywords update consent first and are never routed as workflow signals.",
	},
	{
		Key: "contact_added", Label: "New contact added", Category: "Messaging",
		Description: "A contact is created manually, imported, or arrives from a first inbound message.",
	},
	{
		Key: "playbook_run", Label: "Playbook run", Category: "Playbooks & runs",
		Description: "An active playbook queues or finishes a run from any trigger.",
	},
	{
		Key: "manual_run", Label: "Manual start", Category: "Playbooks & runs",
		Description: "An operator starts a playbook or review step manually from the console or API.",
	},
	{
		Key: "agent_run", Label: "Agent run", Category: "Agents & tools",
		Description: "An AI agent completes a run in this organization, whether it succeeded or failed.",
	},
	{
		Key: "connected_tool", Label: "Connected tool call", Category: "Agents & tools",
		Description: "An agent invokes a custom HTTP tool or remote MCP server tool from the Tool Registry.",
	},
	{
		Key: "web_research", Label: "Web research", Category: "Agents & tools",
		Description: "An agent calls search_web or fetch_url to look up public information.",
	},
	{
		Key: "social_mention", Label: "Social mention", Category: "Planned · not instrumented",
		Description: "A public social post mentions a tracked account or keyword. Needs social listening ingestion.",
	},
	{
		Key: "webhook_event", Label: "External webhook", Category: "Planned · not instrumented",
		Description: "An external system posts a custom webhook event. Needs per-workflow webhook endpoints.",
	},
	{
		Key: "scheduled_check", Label: "Scheduled check", Category: "Planned · not instrumented",
		Description: "Evaluate the workflow on a timer inside the daily check quota. Needs workflow execution scheduling.",
	},
}

// instrumentedSignals lists signals with live telemetry from recorded data.
var instrumentedSignals = map[string]bool{
	"inbound_message": true,
	"contact_added":   true,
	"playbook_run":    true,
	"manual_run":      true,
	"agent_run":       true,
	"connected_tool":  true,
	"web_research":    true,
}

// SignalInstrumented reports whether telemetry is recorded for a signal key.
func SignalInstrumented(key string) bool {
	return instrumentedSignals[strings.TrimSpace(key)]
}

// SignalKeys returns the catalog signal keys in order.
func SignalKeys() []string {
	out := make([]string, 0, len(signalCatalog))
	for _, signal := range signalCatalog {
		out = append(out, signal.Key)
	}
	return out
}

// DefaultSignalsConfig returns the catalog with every signal disabled and the
// default daily quota.
func DefaultSignalsConfig() WorkflowSignalsConfig {
	cfg := WorkflowSignalsConfig{DailyQuota: DefaultSignalDailyQuota, Signals: make([]WorkflowSignal, 0, len(signalCatalog))}
	for _, signal := range signalCatalog {
		s := signal
		s.Enabled = false
		s.Tracked = []string{}
		cfg.Signals = append(cfg.Signals, s)
	}
	return cfg
}

type workflowSignalsInput struct {
	DailyQuota *int `json:"daily_quota"`
	Signals    []struct {
		Key     string   `json:"key"`
		Enabled bool     `json:"enabled"`
		Tracked []string `json:"tracked"`
	} `json:"signals"`
}

// NormalizeSignalsConfig validates and normalizes a stored or submitted
// signals configuration. Empty input yields the default configuration.
// Unknown signal keys, invalid quotas and too many/too long tracked sources
// are rejected. Labels, categories and descriptions always come from the
// server catalog.
func NormalizeSignalsConfig(raw json.RawMessage) (WorkflowSignalsConfig, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" || trimmed == "{}" {
		return DefaultSignalsConfig(), nil
	}
	var in workflowSignalsInput
	if err := json.Unmarshal([]byte(trimmed), &in); err != nil {
		return WorkflowSignalsConfig{}, errors.New("signals_config must be a JSON object with daily_quota and signals")
	}
	quota := DefaultSignalDailyQuota
	if in.DailyQuota != nil {
		if *in.DailyQuota < MinSignalDailyQuota || *in.DailyQuota > MaxSignalDailyQuota {
			return WorkflowSignalsConfig{}, fmt.Errorf("daily_quota must be between %d and %d", MinSignalDailyQuota, MaxSignalDailyQuota)
		}
		quota = *in.DailyQuota
	}
	known := map[string]bool{}
	for _, signal := range signalCatalog {
		known[signal.Key] = true
	}
	type override struct {
		enabled bool
		tracked []string
	}
	overrides := map[string]override{}
	for _, entry := range in.Signals {
		key := strings.TrimSpace(entry.Key)
		if key == "" {
			return WorkflowSignalsConfig{}, errors.New("each signal needs a key")
		}
		if !known[key] {
			return WorkflowSignalsConfig{}, fmt.Errorf("unknown signal: %s", key)
		}
		if _, dup := overrides[key]; dup {
			return WorkflowSignalsConfig{}, fmt.Errorf("duplicate signal: %s", key)
		}
		seen := map[string]bool{}
		tracked := []string{}
		for _, source := range entry.Tracked {
			value := strings.TrimSpace(source)
			if value == "" {
				continue
			}
			if len(value) > MaxTrackedSourceLen {
				return WorkflowSignalsConfig{}, fmt.Errorf("tracked source is too long (max %d characters)", MaxTrackedSourceLen)
			}
			lower := strings.ToLower(value)
			if seen[lower] {
				continue
			}
			seen[lower] = true
			tracked = append(tracked, value)
			if len(tracked) > MaxTrackedSources {
				return WorkflowSignalsConfig{}, fmt.Errorf("at most %d tracked sources are allowed per signal", MaxTrackedSources)
			}
		}
		overrides[key] = override{enabled: entry.Enabled, tracked: tracked}
	}
	cfg := WorkflowSignalsConfig{DailyQuota: quota, Signals: make([]WorkflowSignal, 0, len(signalCatalog))}
	for _, signal := range signalCatalog {
		s := signal
		s.Tracked = []string{}
		if ov, ok := overrides[signal.Key]; ok {
			s.Enabled = ov.enabled
			s.Tracked = ov.tracked
		}
		cfg.Signals = append(cfg.Signals, s)
	}
	return cfg, nil
}

// EnsureSignalsConfig returns canonical JSON for a stored signals config,
// falling back to the default configuration when the stored value is empty
// or invalid.
func EnsureSignalsConfig(raw json.RawMessage) json.RawMessage {
	cfg, err := NormalizeSignalsConfig(raw)
	if err != nil {
		cfg = DefaultSignalsConfig()
	}
	out, err := json.Marshal(cfg)
	if err != nil {
		fallback, _ := json.Marshal(DefaultSignalsConfig())
		return fallback
	}
	return out
}
