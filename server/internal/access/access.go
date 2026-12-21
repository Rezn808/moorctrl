// Package access defines the human console tabs an operator can hold and the
// rules that bound what a delegated operator may grant to AI agents.
//
// Human access and AI permissions are deliberately separate:
//   - console tabs authorize what a person can do in the admin console;
//   - AI permissions are capability grants attached to agent definitions.
//
// An operator can only grant an AI permission when they are a super admin or
// hold at least one console tab that the AI permission requires.
package access

import (
	"strings"

	"github.com/google/uuid"
)

// Console tab permission keys.
const (
	TabOperations = "agent:/operations"
	TabPolicies   = "agent:/policies"
	TabRuns       = "agent:/runs"
	TabAudit      = "agent:/audit"
)

// Tab describes one grantable console tab.
type Tab struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

var catalog = []Tab{
	{Key: TabOperations, Label: "Agent Operations",
		Description: "Create, change, activate and run agents, skills, teams and workflows."},
	{Key: TabPolicies, Label: "Policies & Permissions",
		Description: "Read the control plane and evaluate the permission simulator."},
	{Key: TabRuns, Label: "Runs & Telemetry",
		Description: "Inspect agent runs, traces, model usage, memory and turns."},
	{Key: TabAudit, Label: "Audit Log",
		Description: "Read the control-plane audit trail."},
}

var (
	tabIndex   = map[string]Tab{}
	orderedKey []string
)

func init() {
	for _, tab := range catalog {
		tabIndex[tab.Key] = tab
		orderedKey = append(orderedKey, tab.Key)
	}
}

// Catalog returns every grantable console tab in canonical order.
func Catalog() []Tab {
	out := make([]Tab, len(catalog))
	copy(out, catalog)
	return out
}

// AllKeys returns all console tab keys in canonical order.
func AllKeys() []string {
	out := make([]string, len(orderedKey))
	copy(out, orderedKey)
	return out
}

// Lookup returns the tab for a permission key.
func Lookup(key string) (Tab, bool) {
	tab, ok := tabIndex[strings.TrimSpace(key)]
	return tab, ok
}

// NormalizePermissions validates, deduplicates and orders requested console
// tab keys. Unknown keys are rejected.
func NormalizePermissions(requested []string) ([]string, error) {
	want := map[string]bool{}
	for _, raw := range requested {
		key := strings.TrimSpace(raw)
		if key == "" {
			continue
		}
		if _, ok := tabIndex[key]; !ok {
			return nil, &ValidationError{Message: "unknown console permission: " + key}
		}
		want[key] = true
	}
	out := make([]string, 0, len(want))
	for _, key := range orderedKey {
		if want[key] {
			out = append(out, key)
		}
	}
	return out, nil
}

// ValidationError is returned for invalid access configuration.
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// UserRecord is the account data needed to compute effective access.
type UserRecord struct {
	ID           uuid.UUID
	Email        string
	FirstName    string
	LastName     string
	IsActive     bool
	IsSuperAdmin bool
	Permissions  []string
}

// Effective is the computed console access for one account. Super admins
// implicitly hold every tab and cannot be locked out by permission edits.
type Effective struct {
	UserID       string   `json:"user_id"`
	Email        string   `json:"email"`
	FirstName    string   `json:"first_name"`
	LastName     string   `json:"last_name"`
	IsActive     bool     `json:"is_active"`
	IsSuperAdmin bool     `json:"is_super_admin"`
	Permissions  []string `json:"console_permissions"`

	permissionSet map[string]bool
}

// BuildEffective computes effective console access for a user. Inactive users
// and users without a valid tab receive no permissions (fail closed).
func BuildEffective(user UserRecord) Effective {
	eff := Effective{
		UserID:       user.ID.String(),
		Email:        user.Email,
		FirstName:    user.FirstName,
		LastName:     user.LastName,
		IsActive:     user.IsActive,
		IsSuperAdmin: user.IsSuperAdmin,
		Permissions:  []string{},
	}
	if !user.IsActive {
		return eff
	}
	if user.IsSuperAdmin {
		eff.Permissions = AllKeys()
		eff.rebuildSet()
		return eff
	}
	set := map[string]bool{}
	for _, raw := range user.Permissions {
		key := strings.TrimSpace(raw)
		if _, ok := tabIndex[key]; ok {
			set[key] = true
		}
	}
	for _, key := range orderedKey {
		if set[key] {
			eff.Permissions = append(eff.Permissions, key)
		}
	}
	eff.rebuildSet()
	return eff
}

func (e *Effective) rebuildSet() {
	e.permissionSet = make(map[string]bool, len(e.Permissions))
	for _, key := range e.Permissions {
		e.permissionSet[key] = true
	}
}

// Has reports whether the account holds a console tab. Super admins hold all.
func (e Effective) Has(permission string) bool {
	if !e.IsActive {
		return false
	}
	if e.IsSuperAdmin {
		return true
	}
	if e.permissionSet != nil {
		return e.permissionSet[permission]
	}
	for _, p := range e.Permissions {
		if p == permission {
			return true
		}
	}
	return false
}

// HasAny reports whether the account holds at least one of the given tabs.
func (e Effective) HasAny(keys ...string) bool {
	for _, key := range keys {
		if e.Has(key) {
			return true
		}
	}
	return false
}

// CanMutateControlPlane reports whether the account may change the control
// plane or run agents. Every mutation requires Agent Operations.
func (e Effective) CanMutateControlPlane() bool {
	return e.IsActive && (e.IsSuperAdmin || e.Has(TabOperations))
}

// CanGrantAIPermission reports whether the account may grant an AI capability
// that requires the listed console tabs. Empty requirements are grantable by
// any operator with Agent Operations (enforced separately where relevant).
func (e Effective) CanGrantAIPermission(requires []string) bool {
	if !e.IsActive {
		return false
	}
	if e.IsSuperAdmin || len(requires) == 0 {
		return true
	}
	for _, required := range requires {
		if e.Has(required) {
			return true
		}
	}
	return false
}
