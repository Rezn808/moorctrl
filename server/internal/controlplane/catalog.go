// Package controlplane holds the static catalogs and pure evaluation rules for
// the moorCtlr agent control plane.
//
// The catalog is the single source of truth shared by the HTTP handlers, the
// admin console, seeded database rows and the permission simulator:
//   - workflow stages are the canonical 11 stages shown on the console;
//   - human operators are authorized by console tabs in internal/access;
//   - AI permissions are explicit, least-privilege capability grants for an
//     agent, bounded by the operator's own console permissions;
//   - skills reference registered runtime tools where a real tool exists.
package controlplane

import (
	"fmt"
	"sort"
	"strings"

	"github.com/moorctl/moorctl/internal/agent/tools"
)

// PolicyVersion identifies the control-plane decision semantics.
const PolicyVersion = "moorctl-policy-v1"

// Limits keeps every control-plane write bounded.
const (
	MaxWorkflowBlocks   = 64
	MaxTeamMembers      = 24
	MaxActionsPerDayCap = 1000
	MaxInstructionsLen  = 16000
	MaxNameLen          = 80
	MaxDescriptionLen   = 500
	MaxKeyLen           = 80
	MaxModelLen         = 80
	MaxRoleLen          = 80
	MaxNoteLen          = 300
	MaxBlockLabelLen    = 120
	MaxHandoffRuleLen   = 300
)

// ── Workflow stages ─────────────────────────────────────────────────────────

// Stage is one step of the canonical 11-stage agentic workflow.
type Stage struct {
	Key         string   `json:"key"`
	Index       int      `json:"index"`
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	SpanMatch   []string `json:"span_match"`
}

var stageList = []Stage{
	{Key: "listen", Index: 1, Name: "Listen", Label: "01 Listen",
		Description: "Ingest signals from connected channels, integrations, webhooks and events.",
		SpanMatch:   []string{"ingest"}},
	{Key: "identify", Index: 2, Name: "Identify", Label: "02 Identify",
		Description: "Resolve who or what the signal is about and link known identities.",
		SpanMatch:   []string{"identity"}},
	{Key: "classify", Index: 3, Name: "Classify", Label: "03 Classify",
		Description: "Classify intent, type and relevance.",
		SpanMatch:   []string{"classification"}},
	{Key: "research", Index: 4, Name: "Research", Label: "04 Research",
		Description: "Retrieve memory, context and evidence needed to act.",
		SpanMatch:   []string{"memory", "retrieval", "tool", "research"}},
	{Key: "match", Index: 5, Name: "Match", Label: "05 Match",
		Description: "Match the request to the right people, records or options.",
		SpanMatch:   []string{"matching"}},
	{Key: "value", Index: 6, Name: "Evaluate value", Label: "06 Evaluate value",
		Description: "Evaluate value, policy and whether acting is warranted.",
		SpanMatch:   []string{"policy", "decision"}},
	{Key: "draft", Index: 7, Name: "Draft", Label: "07 Draft",
		Description: "Draft the next action, message or response for review.",
		SpanMatch:   []string{"draft", "model_call"}},
	{Key: "validate", Index: 8, Name: "Validate", Label: "08 Validate",
		Description: "Validate the draft against policy, safety and quality checks.",
		SpanMatch:   []string{"validate", "review"}},
	{Key: "approve", Index: 9, Name: "Approve", Label: "09 Approve",
		Description: "Route the action to an authorized human approval gate.",
		SpanMatch:   []string{"approve"}},
	{Key: "execute", Index: 10, Name: "Execute", Label: "10 Execute",
		Description: "Execute approved actions against connected providers.",
		SpanMatch:   []string{"execution", "action"}},
	{Key: "learn", Index: 11, Name: "Learn", Label: "11 Learn",
		Description: "Record outcomes and feed learning back into memory and quality.",
		SpanMatch:   []string{"learning"}},
}

var stageIndex = map[string]Stage{}
var stageOrder = map[string]int{}

func init() {
	for _, stage := range stageList {
		stageIndex[stage.Key] = stage
		stageOrder[stage.Key] = stage.Index
	}
}

// Stages returns a copy of the canonical stage catalog in pipeline order.
func Stages() []Stage {
	out := make([]Stage, len(stageList))
	for i, stage := range stageList {
		copyStage := stage
		copyStage.SpanMatch = append([]string{}, stage.SpanMatch...)
		out[i] = copyStage
	}
	return out
}

// LookupStage returns one stage by key.
func LookupStage(key string) (Stage, bool) {
	stage, ok := stageIndex[strings.TrimSpace(key)]
	return stage, ok
}

// StageOrder returns the 1-based pipeline position, or 0 for an unknown stage.
func StageOrder(key string) int {
	return stageOrder[strings.TrimSpace(key)]
}

// StageLabel returns the canonical label ("04 Research") or the raw key.
func StageLabel(key string) string {
	if stage, ok := LookupStage(key); ok {
		return stage.Label
	}
	return strings.TrimSpace(key)
}

// StageKeys returns stage keys in pipeline order.
func StageKeys() []string {
	out := make([]string, 0, len(stageList))
	for _, stage := range stageList {
		out = append(out, stage.Key)
	}
	return out
}

// ── AI permissions ──────────────────────────────────────────────────────────

// AIPermission is one capability an AI agent can be granted. Requires lists
// console tab keys (any-of) that a non-super-admin operator must hold before
// they may grant this capability. An empty Requires list means any operator
// who can operate the control plane (Agent Operations) may grant it.
type AIPermission struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Group       string   `json:"group"`
	Risk        string   `json:"risk"`
	External    bool     `json:"external"`
	Requires    []string `json:"requires"`
}

var aiPermissionList = []AIPermission{
	{Key: "ai:memory.read", Label: "Recall memory", Group: "Memory", Risk: "low",
		Description: "Recall and search stored facts and conversation memory."},
	{Key: "ai:memory.write", Label: "Write memory", Group: "Memory", Risk: "medium",
		Description: "Store, update and curate durable facts in memory."},
	{Key: "ai:research.web", Label: "Web research", Group: "Intelligence", Risk: "low",
		Description: "Run read-only web searches and fetch public web pages."},
	{Key: "ai:data.read", Label: "Read workspace data", Group: "Data", Risk: "low",
		Description: "Read records and context supplied by the host application."},
	{Key: "ai:data.write", Label: "Write workspace data", Group: "Data", Risk: "medium",
		Description: "Create or update records in the host application."},
	{Key: "ai:analytics.read", Label: "Read analytics", Group: "Analytics", Risk: "low",
		Description: "Read traces, analytics, evaluations and outcome records."},
	{Key: "ai:draft.create", Label: "Draft content", Group: "Content", Risk: "medium",
		Description: "Draft messages, briefs and other content for human review."},
	{Key: "ai:tool.invoke", Label: "Call connected tools", Group: "Tools", Risk: "medium", External: true,
		Description: "Call operator-connected HTTP tools and MCP server tools during agent runs.",
		Requires:    []string{"agent:/operations", "agent:/policies"}},
	{Key: "ai:message.send", Label: "Send messages", Group: "Messaging", Risk: "high", External: true,
		Description: "Send approved messages through an external channel.",
		Requires:    []string{"agent:/operations", "agent:/policies"}},
	{Key: "ai:content.publish", Label: "Publish content", Group: "Content", Risk: "high", External: true,
		Description: "Publish content through a connected provider integration.",
		Requires:    []string{"agent:/operations", "agent:/policies"}},
	{Key: "ai:workflow.execute", Label: "Execute workflows", Group: "Automation", Risk: "high",
		Description: "Trigger and coordinate automated workflow runs.",
		Requires:    []string{"agent:/operations"}},
	{Key: "ai:config.manage", Label: "Manage agent configuration", Group: "Governance", Risk: "critical",
		Description: "Change prompts, runtime configuration and policy settings.",
		Requires:    []string{"agent:/operations", "agent:/policies"}},
}

var aiPermissionIndex = map[string]AIPermission{}
var aiPermissionKeys = make([]string, 0, len(aiPermissionList))

func init() {
	for _, perm := range aiPermissionList {
		aiPermissionIndex[perm.Key] = perm
		aiPermissionKeys = append(aiPermissionKeys, perm.Key)
	}
}

// AIPermissions returns a copy of the AI permission catalog.
func AIPermissions() []AIPermission {
	out := make([]AIPermission, len(aiPermissionList))
	for i, perm := range aiPermissionList {
		copyPerm := perm
		copyPerm.Requires = append([]string{}, perm.Requires...)
		out[i] = copyPerm
	}
	return out
}

// LookupAIPermission finds one AI permission by key.
func LookupAIPermission(key string) (AIPermission, bool) {
	perm, ok := aiPermissionIndex[strings.TrimSpace(key)]
	return perm, ok
}

// AIPermissionKeys returns the catalog keys in canonical order.
func AIPermissionKeys() []string {
	out := make([]string, len(aiPermissionKeys))
	copy(out, aiPermissionKeys)
	return out
}

// NormalizePermissionKeys trims, deduplicates, validates and orders AI
// permission keys in catalog order. Unknown keys are rejected.
func NormalizePermissionKeys(in []string) ([]string, error) {
	want := map[string]bool{}
	for _, raw := range in {
		key := strings.TrimSpace(raw)
		if key == "" {
			continue
		}
		if _, ok := aiPermissionIndex[key]; !ok {
			return nil, fmt.Errorf("unknown AI permission: %s", key)
		}
		want[key] = true
	}
	out := make([]string, 0, len(want))
	for _, key := range aiPermissionKeys {
		if want[key] {
			out = append(out, key)
		}
	}
	return out, nil
}

// externalPermissions are AI permissions that can cause external side effects.
var externalPermissions = map[string]bool{
	"ai:tool.invoke":     true,
	"ai:message.send":    true,
	"ai:content.publish": true,
}

// IsExternalPermission reports whether a permission can affect external systems.
func IsExternalPermission(key string) bool {
	return externalPermissions[strings.TrimSpace(key)]
}

// executionPermissions are AI permissions that authorize execution autonomy.
var executionPermissions = map[string]bool{
	"ai:tool.invoke":      true,
	"ai:message.send":     true,
	"ai:content.publish":  true,
	"ai:workflow.execute": true,
}

// IsExecutionPermission reports whether a single AI permission authorizes
// execution autonomy.
func IsExecutionPermission(key string) bool {
	return executionPermissions[strings.TrimSpace(key)]
}

// HasExecutionPermission reports whether the permission set includes at least
// one capability that can execute work.
func HasExecutionPermission(perms []string) bool {
	for _, key := range perms {
		if executionPermissions[strings.TrimSpace(key)] {
			return true
		}
	}
	return false
}

// Intersect keeps only keys present in both sets, preserving the first set's
// order and removing duplicates.
func Intersect(perms []string, allowed []string) []string {
	set := make(map[string]bool, len(allowed))
	for _, key := range allowed {
		set[strings.TrimSpace(key)] = true
	}
	out := []string{}
	seen := map[string]bool{}
	for _, key := range perms {
		key = strings.TrimSpace(key)
		if set[key] && !seen[key] {
			seen[key] = true
			out = append(out, key)
			set[key] = false
		}
	}
	return out
}

// Missing returns required keys that are not present in granted, in input order.
func Missing(required []string, granted []string) []string {
	set := make(map[string]bool, len(granted))
	for _, key := range granted {
		set[strings.TrimSpace(key)] = true
	}
	out := []string{}
	seen := map[string]bool{}
	for _, key := range required {
		key = strings.TrimSpace(key)
		if key == "" || set[key] || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out
}

// ── Autonomy, orchestration and block types ─────────────────────────────────

// AutonomyLevel describes how far an agent may act without a human.
type AutonomyLevel struct {
	Key            string `json:"key"`
	Label          string `json:"label"`
	Description    string `json:"description"`
	Requirement    string `json:"requirement"`
	SuperAdminOnly bool   `json:"super_admin_only"`
}

var autonomyLevels = []AutonomyLevel{
	{Key: "suggest", Label: "Suggest only",
		Description: "Proposes options; never drafts or executes external actions.",
		Requirement: "No execution permission required."},
	{Key: "draft_only", Label: "Draft only",
		Description: "May draft content for human review; cannot execute external actions.",
		Requirement: "No execution permission required."},
	{Key: "execute_with_approval", Label: "Execute with approval",
		Description: "May execute allowed actions only after a human approval.",
		Requirement: "Requires an execution permission (ai:message.send, ai:content.publish or ai:workflow.execute)."},
	{Key: "execute_auto", Label: "Execute automatically",
		Description:    "May execute allowed external actions without human approval.",
		Requirement:    "Super admin only; requires an execution permission and require_human_approval=false.",
		SuperAdminOnly: true},
}

// AutonomyLevels returns the allowed autonomy levels.
func AutonomyLevels() []AutonomyLevel {
	out := make([]AutonomyLevel, len(autonomyLevels))
	copy(out, autonomyLevels)
	return out
}

// LookupAutonomy validates an autonomy key.
func LookupAutonomy(key string) (AutonomyLevel, bool) {
	key = strings.TrimSpace(key)
	for _, level := range autonomyLevels {
		if level.Key == key {
			return level, true
		}
	}
	return AutonomyLevel{}, false
}

// IsExecuteAutonomy reports whether the autonomy allows execution at all.
func IsExecuteAutonomy(key string) bool {
	return key == "execute_with_approval" || key == "execute_auto"
}

// OrchestrationMode describes how a team hands work between members.
type OrchestrationMode struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

var orchestrationModes = []OrchestrationMode{
	{Key: "sequential", Label: "Sequential handoff",
		Description: "Members run in order and hand the result to the next stage."},
	{Key: "parallel", Label: "Parallel fan-out",
		Description: "Members work on different stages at the same time."},
	{Key: "router", Label: "Lead router",
		Description: "The first member triages and routes work to the specialist who owns the stage."},
	{Key: "review", Label: "Maker-checker review",
		Description: "A drafting member produces work and a later reviewer member validates it before approval."},
}

// OrchestrationModes returns the allowed team orchestration modes.
func OrchestrationModes() []OrchestrationMode {
	out := make([]OrchestrationMode, len(orchestrationModes))
	copy(out, orchestrationModes)
	return out
}

// LookupOrchestrationMode validates an orchestration mode.
func LookupOrchestrationMode(key string) (OrchestrationMode, bool) {
	key = strings.TrimSpace(key)
	for _, mode := range orchestrationModes {
		if mode.Key == key {
			return mode, true
		}
	}
	return OrchestrationMode{}, false
}

// BlockType describes a workflow block kind.
type BlockType struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

var blockTypes = []BlockType{
	{Key: "stage", Label: "Stage", Description: "A canonical workflow stage (listen → learn)."},
	{Key: "agent", Label: "AI agent", Description: "One registered AI agent that owns the stage."},
	{Key: "team", Label: "AI team", Description: "A registered AI team that owns the stage."},
	{Key: "gate", Label: "Approval gate", Description: "A human approval checkpoint that always requires review."},
}

// BlockTypes returns the allowed workflow block types.
func BlockTypes() []BlockType {
	out := make([]BlockType, len(blockTypes))
	copy(out, blockTypes)
	return out
}

// LookupBlockType validates a block type.
func LookupBlockType(key string) (BlockType, bool) {
	key = strings.TrimSpace(key)
	for _, bt := range blockTypes {
		if bt.Key == key {
			return bt, true
		}
	}
	return BlockType{}, false
}

// OnFailure modes for a workflow block.
var onFailureModes = []string{"stop", "continue", "escalate"}

// OnFailureModes returns allowed on_failure values.
func OnFailureModes() []string {
	out := make([]string, len(onFailureModes))
	copy(out, onFailureModes)
	return out
}

// ValidOnFailure validates an on_failure value.
func ValidOnFailure(v string) bool {
	for _, mode := range onFailureModes {
		if mode == v {
			return true
		}
	}
	return false
}

// Channels are the outbound channels recognized by guardrails.
var channelList = []string{"email", "chat", "slack", "sms", "social", "webhook", "system"}

// Channels returns allowed outbound channels.
func Channels() []string {
	out := make([]string, len(channelList))
	copy(out, channelList)
	return out
}

// ValidChannel validates an outbound channel name.
func ValidChannel(v string) bool {
	for _, ch := range channelList {
		if ch == v {
			return true
		}
	}
	return false
}

// ActionTypes are the execution action types understood by the guardrail model.
var actionTypeList = []string{"send_message", "email_send", "content_publish", "webhook_call"}

// ActionTypes returns the recognized execution action types.
func ActionTypes() []string {
	out := make([]string, len(actionTypeList))
	copy(out, actionTypeList)
	return out
}

// ValidActionType validates an action type.
func ValidActionType(v string) bool {
	for _, at := range actionTypeList {
		if at == v {
			return true
		}
	}
	return false
}

func containsString(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

// ── Guardrails ──────────────────────────────────────────────────────────────

// Guardrails are the execution bounds attached to an agent or team. Team and
// agent guardrails combine by taking the stricter of each bound.
type Guardrails struct {
	RequireHumanApproval bool     `json:"require_human_approval"`
	AllowedChannels      []string `json:"allowed_channels"`
	MaxActionsPerDay     int      `json:"max_actions_per_day"`
}

// DefaultGuardrails is the fail-closed default for every new agent and team.
func DefaultGuardrails() Guardrails {
	return Guardrails{
		RequireHumanApproval: true,
		AllowedChannels:      []string{},
		MaxActionsPerDay:     10,
	}
}

// NormalizeGuardrails trims, dedupes and validates guardrail values.
func NormalizeGuardrails(g Guardrails) (Guardrails, error) {
	out := Guardrails{
		RequireHumanApproval: g.RequireHumanApproval,
		AllowedChannels:      []string{},
		MaxActionsPerDay:     g.MaxActionsPerDay,
	}
	if out.MaxActionsPerDay < 0 || out.MaxActionsPerDay > MaxActionsPerDayCap {
		return Guardrails{}, fmt.Errorf("max_actions_per_day must be between 0 and %d", MaxActionsPerDayCap)
	}
	seen := map[string]bool{}
	for _, raw := range g.AllowedChannels {
		ch := strings.ToLower(strings.TrimSpace(raw))
		if ch == "" {
			continue
		}
		if !ValidChannel(ch) {
			return Guardrails{}, fmt.Errorf("unsupported guardrail channel: %s", raw)
		}
		if !seen[ch] {
			seen[ch] = true
		}
	}
	// Stable catalog order.
	for _, ch := range channelList {
		if seen[ch] {
			out.AllowedChannels = append(out.AllowedChannels, ch)
			delete(seen, ch)
		}
	}
	return out, nil
}

// StricterGuardrails combines two guardrail sets without ever loosening either:
// human approval is required if either requires it, a daily cap uses the lower
// positive bound (0 means no autonomous actions), and allowed channels are the
// intersection where an empty list on the first set allows nothing.
func StricterGuardrails(primary, secondary Guardrails) Guardrails {
	out := Guardrails{
		RequireHumanApproval: primary.RequireHumanApproval || secondary.RequireHumanApproval,
		AllowedChannels:      append([]string{}, primary.AllowedChannels...),
		MaxActionsPerDay:     primary.MaxActionsPerDay,
	}
	if len(secondary.AllowedChannels) > 0 {
		out.AllowedChannels = Intersect(out.AllowedChannels, secondary.AllowedChannels)
	}
	if secondary.MaxActionsPerDay > 0 && (out.MaxActionsPerDay == 0 || secondary.MaxActionsPerDay < out.MaxActionsPerDay) {
		out.MaxActionsPerDay = secondary.MaxActionsPerDay
	}
	if out.AllowedChannels == nil {
		out.AllowedChannels = []string{}
	}
	return out
}

// ── Skills ──────────────────────────────────────────────────────────────────

// Skill is a reusable, stage-scoped capability that can be attached to agents.
type Skill struct {
	ID                  string   `json:"id"`
	Key                 string   `json:"key"`
	Name                string   `json:"name"`
	Description         string   `json:"description"`
	Category            string   `json:"category"`
	Stage               string   `json:"stage"`
	RiskLevel           string   `json:"risk_level"`
	RequiredPermissions []string `json:"required_permissions"`
	ToolNames           []string `json:"tool_names"`
	ExternalSideEffect  bool     `json:"external_side_effect"`
	RequiresApproval    bool     `json:"requires_approval"`
	Builtin             bool     `json:"builtin"`
	Status              string   `json:"status"`
}

// ValidRiskLevel validates a skill risk level.
func ValidRiskLevel(v string) bool {
	switch v {
	case "low", "medium", "high", "critical":
		return true
	}
	return false
}

// RegisteredToolNames returns the real runtime tool names.
func RegisteredToolNames() []string {
	names := tools.RegisteredNames()
	sort.Strings(names)
	return names
}

// validToolName reports whether a tool is registered on the runtime.
func validToolName(name string) bool {
	for _, registered := range tools.RegisteredNames() {
		if registered == name {
			return true
		}
	}
	return false
}

// NormalizeToolNames validates tool names against the registered runtime tools.
func NormalizeToolNames(in []string) ([]string, error) {
	return NormalizeToolNamesWith(in)
}

// NormalizeToolNamesWith validates tool names against the built-in runtime
// tools plus extra names supplied by the caller (for example the organization's
// connected HTTP and MCP tools).
func NormalizeToolNamesWith(in []string, extra ...string) ([]string, error) {
	registered := RegisteredToolNames()
	known := map[string]bool{}
	for _, name := range registered {
		known[name] = true
	}
	for _, name := range extra {
		trimmed := strings.TrimSpace(name)
		if trimmed != "" {
			known[trimmed] = true
			registered = append(registered, trimmed)
		}
	}
	sort.Strings(registered)
	seen := map[string]bool{}
	for _, raw := range in {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if !known[name] {
			return nil, fmt.Errorf("unknown runtime tool: %s", name)
		}
		seen[name] = true
	}
	out := make([]string, 0, len(seen))
	for _, name := range registered {
		if seen[name] {
			out = append(out, name)
		}
	}
	return out, nil
}

// BuiltinSkill is the seed definition for a built-in skill. The same list is
// seeded by migration 0002 so a fresh database and the code catalog agree.
type BuiltinSkill struct {
	Key                 string
	Name                string
	Description         string
	Category            string
	Stage               string
	RiskLevel           string
	RequiredPermissions []string
	ToolNames           []string
	ExternalSideEffect  bool
	RequiresApproval    bool
}

var builtinSkillList = []BuiltinSkill{
	{Key: "signal.collect", Name: "Signal intake", Category: "Discovery", Stage: "listen", RiskLevel: "low",
		Description:         "Collect and normalise signals from connected channels, integrations and events.",
		RequiredPermissions: []string{"ai:data.read"}},
	{Key: "identity.resolve", Name: "Identity resolution", Category: "Discovery", Stage: "identify", RiskLevel: "low",
		Description:         "Resolve who or what an observation is about and link known identities.",
		RequiredPermissions: []string{"ai:data.read"}},
	{Key: "signal.classify", Name: "Signal classification", Category: "Intelligence", Stage: "classify", RiskLevel: "low",
		Description:         "Classify intent, type and relevance from fresh evidence.",
		RequiredPermissions: []string{"ai:data.read", "ai:memory.read"}},
	{Key: "memory.recall", Name: "Memory recall", Category: "Memory", Stage: "research", RiskLevel: "low",
		Description:         "Recall stored facts and conversation memory relevant to the current request.",
		RequiredPermissions: []string{"ai:memory.read"}, ToolNames: []string{"recall_memory", "search_memory"}},
	{Key: "web.research", Name: "Web research", Category: "Intelligence", Stage: "research", RiskLevel: "low",
		Description:         "Run read-only web research to enrich context without inventing facts.",
		RequiredPermissions: []string{"ai:research.web"}, ToolNames: []string{"search_web", "fetch_url"}},
	{Key: "data.analyze", Name: "Data analysis", Category: "Intelligence", Stage: "research", RiskLevel: "low",
		Description:         "Analyse structured data and numbers to support a decision.",
		RequiredPermissions: []string{"ai:data.read", "ai:analytics.read"}, ToolNames: []string{"calculator"}},
	{Key: "evidence.match", Name: "Option matching", Category: "Intelligence", Stage: "match", RiskLevel: "medium",
		Description:         "Match a request with the most relevant records, options or owners.",
		RequiredPermissions: []string{"ai:data.read", "ai:memory.read"}, ToolNames: []string{"search_memory"}},
	{Key: "value.evaluate", Name: "Value & policy evaluation", Category: "Governance", Stage: "value", RiskLevel: "low",
		Description:         "Evaluate whether acting has real value and passes policy checks.",
		RequiredPermissions: []string{"ai:analytics.read", "ai:data.read"}},
	{Key: "response.draft", Name: "Response drafting", Category: "Content", Stage: "draft", RiskLevel: "medium",
		Description:         "Draft a response, message or next action for review.",
		RequiredPermissions: []string{"ai:memory.read", "ai:data.read", "ai:draft.create"}},
	{Key: "draft.review", Name: "Draft validation", Category: "Governance", Stage: "validate", RiskLevel: "medium",
		Description:         "Validate a draft against policy, safety and quality rules.",
		RequiredPermissions: []string{"ai:draft.create", "ai:analytics.read"}},
	{Key: "approval.route", Name: "Approval routing", Category: "Governance", Stage: "approve", RiskLevel: "low",
		Description:         "Prepare an action for the human approval gate. Never approves on its own.",
		RequiredPermissions: []string{"ai:draft.create"}},
	{Key: "message.send", Name: "Approved message send", Category: "Messaging", Stage: "execute", RiskLevel: "high",
		Description:         "Send an approved message to an external channel. Human approval depends on the agent autonomy and guardrails.",
		RequiredPermissions: []string{"ai:message.send"}, ExternalSideEffect: true},
	{Key: "content.publish", Name: "Content publishing", Category: "Content", Stage: "execute", RiskLevel: "high",
		Description:         "Publish content through a connected provider. Always requires explicit human approval.",
		RequiredPermissions: []string{"ai:content.publish"}, ExternalSideEffect: true, RequiresApproval: true},
	{Key: "workflow.execute", Name: "Workflow orchestration", Category: "Automation", Stage: "execute", RiskLevel: "high",
		Description:         "Trigger and coordinate workflow runs. Every outbound action still passes guardrails.",
		RequiredPermissions: []string{"ai:workflow.execute", "ai:data.read"}},
	{Key: "memory.capture", Name: "Memory capture & curation", Category: "Memory", Stage: "learn", RiskLevel: "medium",
		Description:         "Store and curate durable facts from completed work.",
		RequiredPermissions: []string{"ai:memory.write"}, ToolNames: []string{"store_memory"}},
	{Key: "outcome.learn", Name: "Outcome learning & analytics", Category: "Analytics", Stage: "learn", RiskLevel: "low",
		Description:         "Review recorded outcomes, traces and evaluations to improve later stages.",
		RequiredPermissions: []string{"ai:analytics.read"}},
}

// BuiltinSkills returns the seeded built-in skill definitions.
func BuiltinSkills() []BuiltinSkill {
	out := make([]BuiltinSkill, len(builtinSkillList))
	for i, skill := range builtinSkillList {
		copySkill := skill
		copySkill.RequiredPermissions = append([]string{}, skill.RequiredPermissions...)
		copySkill.ToolNames = append([]string{}, skill.ToolNames...)
		out[i] = copySkill
	}
	return out
}

// DefaultWorkflowBlocks returns the canonical 11-stage workflow blocks. The
// migration seeds the same block ids and labels.
func DefaultWorkflowBlocks() []map[string]any {
	out := make([]map[string]any, 0, len(stageList))
	for _, stage := range stageList {
		out = append(out, map[string]any{
			"id":            "stage-" + stage.Key,
			"type":          "stage",
			"label":         stage.Label,
			"stage":         stage.Key,
			"approval_gate": false,
			"on_failure":    "stop",
			"note":          stage.Description,
		})
	}
	return out
}
