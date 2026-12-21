package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/moorctl/moorctl/internal/secret"
	"github.com/moorctl/moorctl/internal/worker"
)

func TestOrganizationsSignupIsolationAndMembers(t *testing.T) {
	e := newTestEnv(t)
	adminToken := e.login("admin@moorctl.test", "super-secret-pass")

	// ── Sign up a brand-new organization ────────────────────────────────────
	status, signup := e.do(http.MethodPost, "/api/auth/signup", "", map[string]any{
		"email": "owner@acme.test", "password": "acme-password-1", "first_name": "Ada", "last_name": "Owner", "org_name": "Acme Rentals",
	})
	if status != http.StatusCreated {
		t.Fatalf("signup = %d %v", status, signup)
	}
	acmeToken := signup["token"].(string)
	acmeOrg := mustObject(t, signup, "org")
	if acmeOrg["name"] != "Acme Rentals" || acmeOrg["slug"] != "acme-rentals" {
		t.Fatalf("unexpected signup org: %v", acmeOrg)
	}
	acmeOrgID := acmeOrg["id"].(string)
	acmeUser := mustObject(t, signup, "user")
	if acmeUser["is_super_admin"] != true || acmeUser["email"] != "owner@acme.test" {
		t.Fatalf("unexpected signup user: %v", acmeUser)
	}
	if orgs, _ := signup["orgs"].([]any); len(orgs) != 1 {
		t.Fatalf("new account should belong to exactly one org, got %v", signup["orgs"])
	}
	if strings.Contains(mustJSON(t, signup), "acme-password-1") {
		t.Fatal("signup response leaked the password")
	}

	// Duplicate email signup is rejected.
	status, dup := e.do(http.MethodPost, "/api/auth/signup", "", map[string]any{
		"email": "owner@acme.test", "password": "acme-password-1", "org_name": "Acme Clone",
	})
	if status != http.StatusConflict {
		t.Fatalf("duplicate signup = %d %v", status, dup)
	}

	// New org starts with the built-in catalog but no demo agents or providers.
	status, acmeCP := e.do(http.MethodGet, "/api/admin/agent/control-plane", acmeToken, nil)
	if status != http.StatusOK {
		t.Fatalf("acme control-plane = %d %v", status, acmeCP)
	}
	if agents, _ := acmeCP["agents"].([]any); len(agents) != 0 {
		t.Fatalf("new org must not inherit demo agents, got %d", len(agents))
	}
	if skills, _ := acmeCP["skills"].([]any); len(skills) != 16 {
		t.Fatalf("new org should be seeded with 16 built-in skills, got %d", len(skills))
	}
	if workflows, _ := acmeCP["workflows"].([]any); len(workflows) != 1 {
		t.Fatalf("new org should be seeded with the canonical workflow, got %d", len(workflows))
	}
	if runtime := mustObject(t, acmeCP, "runtime"); runtime["providers_count"].(float64) != 0 {
		t.Fatalf("new org should have no providers: %v", runtime)
	}
	if operator := mustObject(t, acmeCP, "operator"); operator["org_id"] != acmeOrgID || operator["org_name"] != "Acme Rentals" {
		t.Fatalf("operator payload missing org fields: %v", operator)
	}

	// ── Tenant data created in Acme ─────────────────────────────────────────
	acmeFake := &fakeLLM{apiKey: "acme-key"}
	acmeLLM := httptest.NewServer(http.HandlerFunc(acmeFake.handler))
	t.Cleanup(acmeLLM.Close)
	status, provResp := e.do(http.MethodPost, "/api/admin/agent/providers", acmeToken, map[string]any{
		"name": "Acme vLLM", "kind": "openai-compatible", "base_url": acmeLLM.URL + "/v1", "api_key": "acme-key",
		"models": []string{"acme-model"}, "default_model": "acme-model",
	})
	if status != http.StatusCreated {
		t.Fatalf("acme create provider = %d %v", status, provResp)
	}
	acmeProviderID := mustObject(t, provResp, "provider")["id"].(string)
	// Run the embedded worker once: Acme's provider.created event is processed
	// under Acme's organization and produces a probe job visible only there.
	box, err := secret.NewBox("integration-test-secret-key-material")
	if err != nil {
		t.Fatal(err)
	}
	w := worker.New(e.st, box, 15*time.Minute, time.Second)
	w.Backoff = 0
	w.ProbeTimeout = 2 * time.Second
	w.ProcessOnce(context.Background())
	status, agentResp := e.do(http.MethodPost, "/api/admin/agent/control-plane/agents", acmeToken, map[string]any{
		"name": "Acme Concierge", "skills": []string{"memory.recall"}, "permissions": []string{"ai:memory.read"},
	})
	if status != http.StatusCreated {
		t.Fatalf("acme create agent = %d %v", status, agentResp)
	}
	acmeAgentID := mustObject(t, agentResp, "agent")["id"].(string)

	// ── Isolation from the default organization ─────────────────────────────
	status, defCP := e.do(http.MethodGet, "/api/admin/agent/control-plane", adminToken, nil)
	if status != http.StatusOK {
		t.Fatalf("default control-plane = %d %v", status, defCP)
	}
	for _, raw := range defCP["agents"].([]any) {
		if a, _ := raw.(map[string]any); a["name"] == "Acme Concierge" || a["id"] == acmeAgentID {
			t.Fatalf("default org can see Acme's agent: %v", a)
		}
	}
	status, defProviders := e.do(http.MethodGet, "/api/admin/agent/providers", adminToken, nil)
	if status != http.StatusOK || strings.Contains(mustJSON(t, defProviders), "Acme vLLM") {
		t.Fatalf("default org can see Acme's provider: %d %v", status, defProviders)
	}
	// Default org cannot mutate Acme's resources by ID.
	status, _ = e.do(http.MethodPatch, "/api/admin/agent/providers/"+acmeProviderID, adminToken, map[string]any{"name": "Hijacked"})
	if status != http.StatusNotFound {
		t.Fatalf("cross-org provider update = %d, want 404", status)
	}
	status, _ = e.do(http.MethodPatch, "/api/admin/agent/control-plane/agents/"+acmeAgentID, adminToken, map[string]any{"name": "Hijacked"})
	if status == http.StatusOK {
		t.Fatal("cross-org agent update succeeded")
	}
	// Acme's provider event/jobs are not visible in the default org.
	status, defJobs := e.do(http.MethodGet, "/api/admin/agent/jobs", adminToken, nil)
	if status != http.StatusOK || strings.Contains(mustJSON(t, defJobs), acmeProviderID) {
		t.Fatalf("default org can see Acme's jobs: %d %v", status, defJobs)
	}
	status, acmeJobs := e.do(http.MethodGet, "/api/admin/agent/jobs", acmeToken, nil)
	if status != http.StatusOK || len(acmeJobs["jobs"].([]any)) == 0 {
		t.Fatalf("acme should see its own provider probe job: %d %v", status, acmeJobs)
	}
	if !strings.Contains(mustJSON(t, acmeJobs), "provider.probe") {
		t.Fatalf("acme jobs should include the provider.probe job: %v", acmeJobs)
	}
	// The same provider name can be reused in another organization.
	status, otherProv := e.do(http.MethodPost, "/api/admin/agent/providers", adminToken, map[string]any{
		"name": "Acme vLLM", "kind": "openai-compatible", "base_url": "http://127.0.0.1:1/v1", "models": []string{"m"},
	})
	if status != http.StatusCreated {
		t.Fatalf("same provider name in another org = %d %v", status, otherProv)
	}

	// ── Second account + membership management ──────────────────────────────
	status, bobSignup := e.do(http.MethodPost, "/api/auth/signup", "", map[string]any{
		"email": "bob@bobco.test", "password": "bob-password-1", "first_name": "Bob", "org_name": "Bob Co",
	})
	if status != http.StatusCreated {
		t.Fatalf("bob signup = %d %v", status, bobSignup)
	}
	bobOrgID := mustObject(t, bobSignup, "org")["id"].(string)

	// Adding an existing account requires that account's password.
	status, badAttach := e.do(http.MethodPost, "/api/admin/operators", acmeToken, map[string]any{
		"email": "bob@bobco.test", "password": "wrong-password", "is_super_admin": false, "console_permissions": []string{"agent:/runs"},
	})
	if status != http.StatusConflict {
		t.Fatalf("attach with wrong password = %d %v", status, badAttach)
	}
	status, attached := e.do(http.MethodPost, "/api/admin/operators", acmeToken, map[string]any{
		"email": "bob@bobco.test", "password": "bob-password-1", "is_super_admin": false, "console_permissions": []string{"agent:/runs"},
	})
	if status != http.StatusCreated {
		t.Fatalf("attach bob = %d %v", status, attached)
	}
	if op := mustObject(t, attached, "operator"); op["is_super_admin"] != false || op["console_permissions"].([]any)[0] != "agent:/runs" {
		t.Fatalf("unexpected attached operator: %v", op)
	}
	// Adding again conflicts.
	status, _ = e.do(http.MethodPost, "/api/admin/operators", acmeToken, map[string]any{
		"email": "bob@bobco.test", "password": "bob-password-1", "is_super_admin": false, "console_permissions": []string{"agent:/runs"},
	})
	if status != http.StatusConflict {
		t.Fatalf("duplicate member = %d, want 409", status)
	}

	// Bob logs in and can choose between his two organizations.
	status, bobLogin := e.do(http.MethodPost, "/api/auth/login", "", map[string]any{
		"email": "bob@bobco.test", "password": "bob-password-1",
	})
	if status != http.StatusOK {
		t.Fatalf("bob login = %d %v", status, bobLogin)
	}
	if orgs, _ := bobLogin["orgs"].([]any); len(orgs) != 2 {
		t.Fatalf("bob should belong to 2 orgs, got %v", bobLogin["orgs"])
	}
	status, bobAcmeLogin := e.do(http.MethodPost, "/api/auth/login", "", map[string]any{
		"email": "bob@bobco.test", "password": "bob-password-1", "org_id": acmeOrgID,
	})
	if status != http.StatusOK {
		t.Fatalf("bob login to acme = %d %v", status, bobAcmeLogin)
	}
	bobAcmeToken := bobAcmeLogin["token"].(string)
	if org := mustObject(t, bobAcmeLogin, "org"); org["id"] != acmeOrgID {
		t.Fatalf("bob login should select Acme: %v", org)
	}
	// Bob is read/telemetry only in Acme: control-plane reads work, mutations fail.
	status, _ = e.do(http.MethodGet, "/api/admin/agent/control-plane", bobAcmeToken, nil)
	if status != http.StatusOK {
		t.Fatalf("bob acme control-plane read = %d", status)
	}
	status, _ = e.do(http.MethodPost, "/api/admin/agent/control-plane/agents", bobAcmeToken, map[string]any{
		"name": "Bob Agent", "skills": []string{"memory.recall"}, "permissions": []string{"ai:memory.read"},
	})
	if status != http.StatusForbidden {
		t.Fatalf("bob acme agent create = %d, want 403", status)
	}
	status, _ = e.do(http.MethodGet, "/api/admin/operators", bobAcmeToken, nil)
	if status != http.StatusForbidden {
		t.Fatalf("bob acme operators list = %d, want 403", status)
	}
	// Bob's control-plane in his own org only sees Bob Co resources.
	status, bobOwnCP := e.do(http.MethodGet, "/api/admin/agent/control-plane", bobLogin["token"].(string), nil)
	if status != http.StatusOK {
		t.Fatalf("bob own control-plane = %d", status)
	}
	for _, raw := range bobOwnCP["agents"].([]any) {
		if a, _ := raw.(map[string]any); a["id"] == acmeAgentID {
			t.Fatal("bob's own org sees Acme's agent")
		}
	}
	// Switch org: Bob switches from Bob Co to Acme.
	status, switched := e.do(http.MethodPost, "/api/auth/switch-org", bobLogin["token"].(string), map[string]any{"org_id": acmeOrgID})
	if status != http.StatusOK {
		t.Fatalf("switch-org = %d %v", status, switched)
	}
	if org := mustObject(t, switched, "org"); org["id"] != acmeOrgID {
		t.Fatalf("switch-org selected wrong org: %v", org)
	}
	// Switching to an org the account is not a member of is forbidden.
	status, _ = e.do(http.MethodPost, "/api/auth/switch-org", bobLogin["token"].(string), map[string]any{"org_id": "00000000-0000-0000-0000-000000000001"})
	if status != http.StatusForbidden {
		t.Fatalf("switch-org non-member = %d, want 403", status)
	}

	// ── Organization management ─────────────────────────────────────────────
	status, renamed := e.do(http.MethodPatch, "/api/orgs/"+acmeOrgID, acmeToken, map[string]any{"name": "Acme Stays"})
	if status != http.StatusOK {
		t.Fatalf("rename org = %d %v", status, renamed)
	}
	status, me := e.do(http.MethodGet, "/api/auth/me", acmeToken, nil)
	if status != http.StatusOK || mustObject(t, me, "org")["name"] != "Acme Stays" {
		t.Fatalf("me after rename = %d %v", status, me)
	}
	// Non-super member cannot rename.
	status, _ = e.do(http.MethodPatch, "/api/orgs/"+acmeOrgID, bobAcmeToken, map[string]any{"name": "Bob Was Here"})
	if status != http.StatusForbidden {
		t.Fatalf("non-super rename = %d, want 403", status)
	}
	// Owner can create another org from inside the console; session switches to it.
	status, created := e.do(http.MethodPost, "/api/orgs", acmeToken, map[string]any{"name": "Acme Stays"})
	if status != http.StatusCreated {
		t.Fatalf("create org = %d %v", status, created)
	}
	if org := mustObject(t, created, "org"); org["slug"] != "acme-stays" || org["name"] != "Acme Stays" {
		t.Fatalf("new org should get a fresh slug from its name, got %v", org)
	}
	status, createdDup := e.do(http.MethodPost, "/api/orgs", acmeToken, map[string]any{"name": "Acme Stays"})
	if status != http.StatusCreated {
		t.Fatalf("create duplicate-named org = %d %v", status, createdDup)
	}
	if org := mustObject(t, createdDup, "org"); org["slug"] != "acme-stays-2" {
		t.Fatalf("slug collision should be suffixed, got %v", org)
	}
	if orgs, _ := created["orgs"].([]any); len(orgs) != 2 {
		t.Fatalf("owner should now belong to 2 orgs, got %v", created["orgs"])
	}
	// Cannot delete or deactivate yourself.
	ownerUserID := mustObject(t, signup, "user")["id"].(string)
	status, _ = e.do(http.MethodDelete, "/api/admin/operators/"+ownerUserID, acmeToken, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("delete self = %d, want 400", status)
	}
	status, _ = e.do(http.MethodPatch, "/api/admin/operators/"+ownerUserID, acmeToken, map[string]any{"is_active": false})
	if status != http.StatusBadRequest {
		t.Fatalf("deactivate self = %d, want 404/400", status)
	}
	// Removing Bob from Acme leaves his own account/org intact.
	status, _ = e.do(http.MethodDelete, "/api/admin/operators/"+mustObject(t, bobSignup, "user")["id"].(string), acmeToken, nil)
	if status != http.StatusOK {
		t.Fatalf("remove bob = %d", status)
	}
	status, _ = e.do(http.MethodPost, "/api/auth/switch-org", bobLogin["token"].(string), map[string]any{"org_id": acmeOrgID})
	if status != http.StatusForbidden {
		t.Fatalf("switch-org after removal = %d, want 403", status)
	}
	status, _ = e.do(http.MethodGet, "/api/orgs", bobLogin["token"].(string), nil)
	if status != http.StatusOK {
		t.Fatalf("bob orgs after removal = %d", status)
	}
	// Bob still owns Bob Co.
	status, bobOrgs := e.do(http.MethodGet, "/api/orgs", bobLogin["token"].(string), nil)
	if status != http.StatusOK {
		t.Fatalf("bob orgs = %d", status)
	}
	if list, _ := bobOrgs["orgs"].([]any); len(list) != 1 || list[0].(map[string]any)["id"] != bobOrgID {
		t.Fatalf("bob should only belong to Bob Co now: %v", bobOrgs["orgs"])
	}
}
