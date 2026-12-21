package controlplane

import (
	"strings"
	"testing"
)

func TestStageCatalogMatchesCanonicalWorkflow(t *testing.T) {
	stages := Stages()
	if len(stages) != 11 {
		t.Fatalf("expected 11 canonical stages, got %d", len(stages))
	}
	want := []string{"listen", "identify", "classify", "research", "match", "value", "draft", "validate", "approve", "execute", "learn"}
	spanStages := map[string]string{}
	for i, key := range want {
		if stages[i].Key != key || stages[i].Index != i+1 {
			t.Fatalf("stage %d = %+v; want key %s index %d", i, stages[i], key, i+1)
		}
		if _, ok := LookupStage(key); !ok {
			t.Fatalf("LookupStage(%q) failed", key)
		}
		if len(stages[i].SpanMatch) == 0 {
			t.Fatalf("stage %s must map at least one recorded span stage", key)
		}
		for _, span := range stages[i].SpanMatch {
			if prev, dup := spanStages[span]; dup {
				t.Fatalf("span stage %q maps to both %s and %s", span, prev, key)
			}
			spanStages[span] = key
		}
	}
	if _, ok := LookupStage("approval"); ok {
		t.Fatal("unknown stage must not resolve")
	}
	if StageOrder("draft") != 7 || StageLabel("draft") != "07 Draft" {
		t.Fatalf("unexpected stage helpers: %d %q", StageOrder("draft"), StageLabel("draft"))
	}
}

func TestBuiltinSkillsUseKnownPermissionsStagesAndTools(t *testing.T) {
	registered := map[string]bool{}
	for _, name := range RegisteredToolNames() {
		registered[name] = true
	}
	seen := map[string]bool{}
	for _, skill := range BuiltinSkills() {
		if seen[skill.Key] {
			t.Fatalf("duplicate builtin skill key %s", skill.Key)
		}
		seen[skill.Key] = true
		if _, ok := LookupStage(skill.Stage); !ok {
			t.Fatalf("skill %s has unknown stage %q", skill.Key, skill.Stage)
		}
		if !ValidRiskLevel(skill.RiskLevel) {
			t.Fatalf("skill %s has invalid risk %q", skill.Key, skill.RiskLevel)
		}
		if len(skill.RequiredPermissions) == 0 {
			t.Fatalf("skill %s must declare required permissions", skill.Key)
		}
		for _, perm := range skill.RequiredPermissions {
			if _, ok := LookupAIPermission(perm); !ok {
				t.Fatalf("skill %s references unknown permission %s", skill.Key, perm)
			}
		}
		for _, name := range skill.ToolNames {
			if !registered[name] {
				t.Fatalf("skill %s references unregistered tool %s", skill.Key, name)
			}
		}
		if skill.ExternalSideEffect && len(skill.RequiredPermissions) == 0 {
			t.Fatalf("external skill %s must require a permission", skill.Key)
		}
	}
	// Every stage must be covered by at least one builtin skill.
	for _, stage := range StageKeys() {
		covered := false
		for _, skill := range BuiltinSkills() {
			if skill.Stage == stage {
				covered = true
				break
			}
		}
		if !covered {
			t.Fatalf("no builtin skill covers stage %s", stage)
		}
	}
}

func TestDefaultWorkflowBlocksMatchStageCatalog(t *testing.T) {
	blocks := DefaultWorkflowBlocks()
	stages := Stages()
	if len(blocks) != len(stages) {
		t.Fatalf("expected %d blocks, got %d", len(stages), len(blocks))
	}
	for i, block := range blocks {
		if block["type"] != "stage" || block["stage"] != stages[i].Key {
			t.Fatalf("block %d = %+v; want stage %s", i, block, stages[i].Key)
		}
		if block["id"] != "stage-"+stages[i].Key || block["label"] != stages[i].Label {
			t.Fatalf("block %d has unexpected id/label: %+v", i, block)
		}
	}
}

func TestNormalizePermissionKeys(t *testing.T) {
	got, err := NormalizePermissionKeys([]string{"ai:message.send", " ai:memory.read ", "ai:memory.read", ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "ai:memory.read" || got[1] != "ai:message.send" {
		t.Fatalf("unexpected normalized permissions: %v", got)
	}
	if _, err := NormalizePermissionKeys([]string{"ai:make_coffee"}); err == nil || !strings.Contains(err.Error(), "unknown AI permission") {
		t.Fatalf("expected unknown permission error, got %v", err)
	}
}

func TestGuardrailNormalizationAndStricterCombine(t *testing.T) {
	defaults := DefaultGuardrails()
	if !defaults.RequireHumanApproval || len(defaults.AllowedChannels) != 0 || defaults.MaxActionsPerDay != 10 {
		t.Fatalf("unexpected default guardrails: %+v", defaults)
	}
	if _, err := NormalizeGuardrails(Guardrails{MaxActionsPerDay: -1}); err == nil {
		t.Fatal("negative daily cap must be rejected")
	}
	if _, err := NormalizeGuardrails(Guardrails{MaxActionsPerDay: 1, AllowedChannels: []string{"carrier_pigeon"}}); err == nil {
		t.Fatal("unknown channel must be rejected")
	}
	agent := Guardrails{RequireHumanApproval: false, AllowedChannels: []string{"email", "slack"}, MaxActionsPerDay: 20}
	team := Guardrails{RequireHumanApproval: true, AllowedChannels: []string{"slack"}, MaxActionsPerDay: 5}
	combined := StricterGuardrails(agent, team)
	if !combined.RequireHumanApproval {
		t.Fatal("combined guardrails must require approval when either does")
	}
	if len(combined.AllowedChannels) != 1 || combined.AllowedChannels[0] != "slack" {
		t.Fatalf("combined channels = %v; want [slack]", combined.AllowedChannels)
	}
	if combined.MaxActionsPerDay != 5 {
		t.Fatalf("combined cap = %d; want 5", combined.MaxActionsPerDay)
	}
	none := StricterGuardrails(Guardrails{AllowedChannels: []string{}}, Guardrails{AllowedChannels: []string{"slack"}})
	if len(none.AllowedChannels) != 0 {
		t.Fatalf("empty allowlist must stay empty, got %v", none.AllowedChannels)
	}
	zero := StricterGuardrails(Guardrails{MaxActionsPerDay: 7}, Guardrails{MaxActionsPerDay: 0})
	if zero.MaxActionsPerDay != 7 {
		t.Fatalf("zero team cap should inherit agent cap, got %d", zero.MaxActionsPerDay)
	}
}

func TestNormalizeToolNamesRejectsUnknown(t *testing.T) {
	got, err := NormalizeToolNames([]string{"search_web", "recall_memory", "search_web"})
	if err != nil || len(got) != 2 {
		t.Fatalf("unexpected normalize result: %v %v", got, err)
	}
	if _, err := NormalizeToolNames([]string{"delete_everything"}); err == nil {
		t.Fatal("unknown tool must be rejected")
	}
}

func TestAutonomyAndExecutionPermissions(t *testing.T) {
	if _, ok := LookupAutonomy("execute_auto"); !ok {
		t.Fatal("execute_auto must exist")
	}
	if _, ok := LookupAutonomy("god_mode"); ok {
		t.Fatal("unknown autonomy must not resolve")
	}
	if !HasExecutionPermission([]string{"ai:memory.read", "ai:workflow.execute"}) {
		t.Fatal("workflow execute must count as an execution permission")
	}
	if HasExecutionPermission([]string{"ai:memory.read", "ai:draft.create"}) {
		t.Fatal("drafting must not count as an execution permission")
	}
	if !IsExternalPermission("ai:message.send") || !IsExternalPermission("ai:content.publish") || IsExternalPermission("ai:draft.create") {
		t.Fatal("external permission classification is wrong")
	}
	// Every permission requiring console tabs must reference real console tabs.
	validTabs := map[string]bool{
		"agent:/operations": true, "agent:/policies": true, "agent:/runs": true, "agent:/audit": true,
	}
	for _, perm := range AIPermissions() {
		for _, req := range perm.Requires {
			if !validTabs[req] {
				t.Fatalf("permission %s requires unknown console tab %q", perm.Key, req)
			}
		}
	}
	if len(AIPermissions()) == 0 || len(Channels()) == 0 || len(ActionTypes()) == 0 {
		t.Fatal("catalog lists must not be empty")
	}
}
