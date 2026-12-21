package store

import (
	"strings"
	"testing"

	"github.com/moorctl/moorctl/internal/controlplane"
)

// TestSeedSQLMatchesCatalog guards against drift between the Go catalog and
// the SQL seed applied to fresh databases.
func TestSeedSQLMatchesCatalog(t *testing.T) {
	raw, err := migrationFS.ReadFile("migrations/0002_seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	seed := string(raw)
	for _, skill := range controlplane.BuiltinSkills() {
		if !strings.Contains(seed, "('"+skill.Key+"'") {
			t.Fatalf("seed SQL is missing builtin skill %s", skill.Key)
		}
		for _, perm := range skill.RequiredPermissions {
			if !strings.Contains(seed, `"`+perm+`"`) {
				t.Fatalf("seed SQL is missing permission %s for skill %s", perm, skill.Key)
			}
		}
		for _, tool := range skill.ToolNames {
			if !strings.Contains(seed, `"`+tool+`"`) {
				t.Fatalf("seed SQL is missing tool %s for skill %s", tool, skill.Key)
			}
		}
	}
	for _, block := range controlplane.DefaultWorkflowBlocks() {
		id, _ := block["id"].(string)
		if !strings.Contains(seed, `"id":"`+id+`"`) {
			t.Fatalf("seed SQL is missing canonical workflow block %s", id)
		}
	}
	if !strings.Contains(seed, "'core.default'") {
		t.Fatal("seed SQL is missing the canonical workflow key")
	}
	// The seed must not carry secrets or real credentials.
	for _, forbidden := range []string{"sk-", "AKIA", "password", "secret"} {
		if strings.Contains(strings.ToLower(seed), strings.ToLower(forbidden)) {
			t.Fatalf("seed SQL contains suspicious token %q", forbidden)
		}
	}
}

func TestSearchPatternExtraction(t *testing.T) {
	patterns := memorySearchPatterns("What's my Preferred currency, currency? a b")
	if len(patterns) != 3 {
		t.Fatalf("expected 3 unique patterns, got %v", patterns)
	}
	if patterns[0] != "%what%" || patterns[1] != "%preferred%" || patterns[2] != "%currency%" {
		t.Fatalf("unexpected patterns: %v", patterns)
	}
	if got := memorySearchPatterns("foo_bar"); len(got) != 1 || got[0] != `%foo\_bar%` {
		t.Fatalf("LIKE wildcards inside words must be escaped: %v", got)
	}
	if got := memorySearchPatterns("a b ??"); len(got) != 0 {
		t.Fatalf("short words must be ignored: %v", got)
	}
}
