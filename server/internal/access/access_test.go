package access

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestCatalogAndNormalizePermissions(t *testing.T) {
	if len(Catalog()) != 4 || len(AllKeys()) != 4 {
		t.Fatalf("expected 4 console tabs, got %d", len(Catalog()))
	}
	got, err := NormalizePermissions([]string{TabAudit, " " + TabOperations + " ", TabAudit, ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != TabOperations || got[1] != TabAudit {
		t.Fatalf("unexpected normalized permissions: %v", got)
	}
	if _, err := NormalizePermissions([]string{"agent:/root"}); err == nil || !strings.Contains(err.Error(), "unknown console permission") {
		t.Fatalf("expected unknown permission error, got %v", err)
	}
}

func TestBuildEffectiveFailsClosed(t *testing.T) {
	id := uuid.New()
	// Inactive account gets nothing even with permissions stored.
	eff := BuildEffective(UserRecord{ID: id, Email: "a@example.com", IsActive: false, Permissions: []string{TabOperations}})
	if eff.IsActive || eff.Has(TabOperations) || eff.CanMutateControlPlane() || eff.CanGrantAIPermission(nil) {
		t.Fatalf("inactive account must have no access: %+v", eff)
	}

	// Super admin implicitly holds every tab, even with no stored permissions.
	super := BuildEffective(UserRecord{ID: id, Email: "boss@example.com", IsActive: true, IsSuperAdmin: true})
	if !super.IsSuperAdmin || len(super.Permissions) != len(AllKeys()) || !super.CanMutateControlPlane() {
		t.Fatalf("super admin must hold every tab: %+v", super)
	}
	if !super.CanGrantAIPermission([]string{TabOperations, TabPolicies}) {
		t.Fatal("super admin must be able to grant every AI permission")
	}

	// Delegated account only receives known tabs in canonical order.
	delegated := BuildEffective(UserRecord{
		ID: id, Email: "ops@example.com", IsActive: true,
		Permissions: []string{TabRuns, "bogus", TabPolicies, TabRuns},
	})
	if len(delegated.Permissions) != 2 || delegated.Permissions[0] != TabPolicies || delegated.Permissions[1] != TabRuns {
		t.Fatalf("unexpected delegated permissions: %v", delegated.Permissions)
	}
	if !delegated.HasAny(TabRuns, TabAudit) || delegated.HasAny(TabOperations, TabAudit) {
		t.Fatal("HasAny returned the wrong answer")
	}
	if delegated.CanMutateControlPlane() {
		t.Fatal("policies + runs only must not be able to mutate the control plane")
	}
	// Empty requirements are grantable by any active operator; tab-gated grants
	// require holding at least one of the listed tabs.
	if !delegated.CanGrantAIPermission(nil) {
		t.Fatal("permissions without console requirements are grantable by any active operator")
	}
	if !delegated.CanGrantAIPermission([]string{TabOperations, TabPolicies}) {
		t.Fatal("holding Policies & Permissions must allow granting a high-risk capability")
	}
	if delegated.CanGrantAIPermission([]string{TabOperations}) {
		t.Fatal("a delegated operator must not grant capabilities that require Agent Operations only")
	}

	ops := BuildEffective(UserRecord{ID: id, Email: "op@example.com", IsActive: true, Permissions: []string{TabOperations}})
	if !ops.CanMutateControlPlane() {
		t.Fatal("Agent Operations must allow control-plane mutations")
	}
	if ops.CanGrantAIPermission([]string{TabPolicies}) {
		t.Fatal("Agent Operations alone must not satisfy a Policies-only requirement")
	}
}
