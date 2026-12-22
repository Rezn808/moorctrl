package api_test

import (
	"net/http"
	"strings"
	"testing"
)

// TestWorkflowBlockLayoutCoordinates covers the optional canvas coordinates
// stored on workflow blocks for the visual sequence composer.
func TestWorkflowBlockLayoutCoordinates(t *testing.T) {
	e := newTestEnv(t)
	token := e.login("admin@moorctl.test", "super-secret-pass")

	x1, y1 := 120.5, -40.0
	status, created := e.do(http.MethodPost, "/api/admin/agent/control-plane/workflows", token, map[string]any{
		"name": "Layout workflow", "start_canonical": false,
		"blocks": []map[string]any{
			{"id": "stage-listen", "type": "stage", "stage": "listen", "label": "01 Listen", "x": x1, "y": y1},
			{"id": "gate-review", "type": "gate", "label": "Human review", "x": 0, "y": 0},
			{"id": "stage-learn", "type": "stage", "stage": "learn", "label": "11 Learn"},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create workflow with coordinates = %d %v", status, created)
	}
	wf := mustObject(t, created, "workflow")
	wfID := wf["id"].(string)
	blocks := wf["blocks"].([]any)
	if len(blocks) != 3 {
		t.Fatalf("expected 3 blocks, got %v", blocks)
	}
	first := blocks[0].(map[string]any)
	if first["x"] != 120.5 || first["y"] != -40.0 {
		t.Fatalf("first block coordinates not stored: %v", first)
	}
	second := blocks[1].(map[string]any)
	if x, ok := second["x"]; !ok || x != 0.0 {
		t.Fatalf("explicit zero coordinate must be preserved: %v", second)
	}
	if y, ok := second["y"]; !ok || y != 0.0 {
		t.Fatalf("explicit zero coordinate must be preserved: %v", second)
	}
	third := blocks[2].(map[string]any)
	if _, hasX := third["x"]; hasX {
		t.Fatalf("blocks without coordinates should omit x/y: %v", third)
	}
	if _, hasY := third["y"]; hasY {
		t.Fatalf("blocks without coordinates should omit x/y: %v", third)
	}

	// Partial coordinate and out-of-range values are rejected.
	for name, body := range map[string]map[string]any{
		"x without y": {"name": "Bad layout", "start_canonical": false, "blocks": []map[string]any{
			{"type": "stage", "stage": "listen", "x": 10},
		}},
		"out of range": {"name": "Bad layout", "start_canonical": false, "blocks": []map[string]any{
			{"type": "stage", "stage": "listen", "x": 10, "y": 10001},
		}},
	} {
		if status, resp := e.do(http.MethodPost, "/api/admin/agent/control-plane/workflows", token, body); status != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d %v", name, status, resp)
		}
	}

	// Updating a workflow persists moved block positions in the new version.
	status, updated := e.do(http.MethodPatch, "/api/admin/agent/control-plane/workflows/"+wfID, token, map[string]any{
		"blocks": []map[string]any{
			{"id": "stage-listen", "type": "stage", "stage": "listen", "label": "01 Listen", "x": -35.0, "y": 210.0},
			{"id": "gate-review", "type": "gate", "label": "Human review", "x": 0, "y": 0},
			{"id": "stage-learn", "type": "stage", "stage": "learn", "label": "11 Learn", "x": 60.0, "y": 330.0},
		},
		"change_note": "Arrange sequence canvas",
	})
	if status != http.StatusOK {
		t.Fatalf("update workflow coordinates = %d %v", status, updated)
	}
	updatedWF := mustObject(t, updated, "workflow")
	if updatedWF["version"].(float64) != 2 {
		t.Fatalf("expected version 2 after layout update: %v", updatedWF["version"])
	}
	moved := updatedWF["blocks"].([]any)[0].(map[string]any)
	if moved["x"] != -35.0 || moved["y"] != 210.0 {
		t.Fatalf("moved coordinates not persisted: %v", moved)
	}
	last := updatedWF["blocks"].([]any)[2].(map[string]any)
	if last["x"] != 60.0 || last["y"] != 330.0 {
		t.Fatalf("second moved block coordinates not persisted: %v", last)
	}

	// The single-block add endpoint accepts coordinates too.
	status, added := e.do(http.MethodPost, "/api/admin/agent/control-plane/workflows/"+wfID+"/blocks", token, map[string]any{
		"type": "gate", "label": "Second gate", "x": 15.0, "y": 420.0,
	})
	if status != http.StatusOK {
		t.Fatalf("add block with coordinates = %d %v", status, added)
	}
	block := mustObject(t, added, "block")
	if block["x"] != 15.0 || block["y"] != 420.0 {
		t.Fatalf("added block coordinates not stored: %v", block)
	}
	if status, resp := e.do(http.MethodPost, "/api/admin/agent/control-plane/workflows/"+wfID+"/blocks", token, map[string]any{
		"type": "gate", "label": "Bad gate", "x": 5.0,
	}); status != http.StatusBadRequest {
		t.Fatalf("add block with partial coordinates = %d, want 400 (%v)", status, resp)
	}
}

// TestWorkflowSignalsConfigAndTelemetry covers the Signals tab configuration
// (validation, persistence, audit) and live telemetry for instrumented signals.
func TestWorkflowSignalsConfigAndTelemetry(t *testing.T) {
	e := newTestEnv(t)
	token := e.login("admin@moorctl.test", "super-secret-pass")

	status, overview := e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	if status != http.StatusOK {
		t.Fatalf("overview = %d %v", status, overview)
	}
	var wf map[string]any
	for _, raw := range overview["workflows"].([]any) {
		w := raw.(map[string]any)
		if w["key"] == "core.default" {
			wf = w
		}
	}
	if wf == nil {
		t.Fatal("canonical workflow missing from overview")
	}
	wfID := wf["id"].(string)
	defaultCfg := mustObject(t, wf, "signals_config")
	if defaultCfg["daily_quota"].(float64) != 90 {
		t.Fatalf("default daily quota = %v, want 90", defaultCfg["daily_quota"])
	}
	defaultSignals := defaultCfg["signals"].([]any)
	if len(defaultSignals) != 10 {
		t.Fatalf("expected 10 catalog signals, got %d", len(defaultSignals))
	}
	for _, raw := range defaultSignals {
		sig := raw.(map[string]any)
		if sig["enabled"] != false {
			t.Fatalf("default signal should be disabled: %v", sig)
		}
		if _, ok := sig["tracked"].([]any); !ok {
			t.Fatalf("default signal must expose tracked array: %v", sig)
		}
		if sig["label"] == "" || sig["category"] == "" || sig["description"] == "" {
			t.Fatalf("signal catalog metadata missing: %v", sig)
		}
	}

	// ── Validation ──────────────────────────────────────────────────────────
	tooMany := make([]string, 21)
	for i := range tooMany {
		tooMany[i] = "source-" + string(rune('a'+i))
	}
	invalid := []map[string]any{
		{},
		{"signals_config": map[string]any{"daily_quota": 0, "signals": []any{}}},
		{"signals_config": map[string]any{"daily_quota": 2001, "signals": []any{}}},
		{"signals_config": map[string]any{"daily_quota": 90, "signals": []any{map[string]any{"key": "not_a_signal", "enabled": true}}}},
		{"signals_config": map[string]any{"daily_quota": 90, "signals": []any{map[string]any{"key": "agent_run", "enabled": true}, map[string]any{"key": "agent_run", "enabled": false}}}},
		{"signals_config": map[string]any{"daily_quota": 90, "signals": []any{map[string]any{"key": "inbound_message", "enabled": true, "tracked": []string{strings.Repeat("x", 81)}}}}},
		{"signals_config": map[string]any{"daily_quota": 90, "signals": []any{map[string]any{"key": "inbound_message", "enabled": true, "tracked": tooMany}}}},
		{"signals_config": []any{}},
	}
	for i, body := range invalid {
		if status, resp := e.do(http.MethodPatch, "/api/admin/agent/control-plane/workflows/"+wfID+"/signals", token, body); status != http.StatusBadRequest {
			t.Fatalf("invalid signals payload %d: expected 400, got %d %v", i, status, resp)
		}
	}

	// ── Save signals configuration ──────────────────────────────────────────
	valid := map[string]any{
		"signals_config": map[string]any{
			"daily_quota": 120,
			"signals": []any{
				map[string]any{"key": "inbound_message", "enabled": true, "tracked": []string{"vip", "Late Checkout", "vip", " "}, "label": "ignored client label"},
				map[string]any{"key": "connected_tool", "enabled": true},
				map[string]any{"key": "web_research", "enabled": false, "tracked": []string{"rates"}},
			},
		},
	}
	status, saved := e.do(http.MethodPatch, "/api/admin/agent/control-plane/workflows/"+wfID+"/signals", token, valid)
	if status != http.StatusOK {
		t.Fatalf("save signals = %d %v", status, saved)
	}
	savedWF := mustObject(t, saved, "workflow")
	if savedWF["version"].(float64) != 1 || savedWF["status"] != "published" {
		t.Fatalf("saving signals must not bump version or change publish status: %v", savedWF)
	}
	savedCfg := mustObject(t, savedWF, "signals_config")
	if savedCfg["daily_quota"].(float64) != 120 {
		t.Fatalf("daily quota not saved: %v", savedCfg["daily_quota"])
	}
	byKey := map[string]map[string]any{}
	for _, raw := range savedCfg["signals"].([]any) {
		sig := raw.(map[string]any)
		byKey[sig["key"].(string)] = sig
	}
	inbound := byKey["inbound_message"]
	if inbound["enabled"] != true || inbound["label"] != "Inbound SMS / iMessage" || inbound["category"] != "Messaging" {
		t.Fatalf("inbound_message not normalized from catalog: %v", inbound)
	}
	tracked := inbound["tracked"].([]any)
	if len(tracked) != 2 || tracked[0] != "vip" || tracked[1] != "Late Checkout" {
		t.Fatalf("tracked sources should be trimmed and deduplicated: %v", tracked)
	}
	if byKey["connected_tool"]["enabled"] != true || len(byKey["connected_tool"]["tracked"].([]any)) != 0 {
		t.Fatalf("connected_tool config wrong: %v", byKey["connected_tool"])
	}
	if byKey["web_research"]["enabled"] != false || len(byKey["web_research"]["tracked"].([]any)) != 1 {
		t.Fatalf("web_research config wrong: %v", byKey["web_research"])
	}
	if byKey["social_mention"]["enabled"] != false {
		t.Fatalf("missing catalog signals must be disabled: %v", byKey["social_mention"])
	}

	// Overview reload returns the persisted config.
	status, overview = e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	if status != http.StatusOK {
		t.Fatalf("overview after save = %d", status)
	}
	for _, raw := range overview["workflows"].([]any) {
		w := raw.(map[string]any)
		if w["id"] == wfID {
			cfg := mustObject(t, w, "signals_config")
			if cfg["daily_quota"].(float64) != 120 {
				t.Fatalf("overview did not reflect saved signals quota: %v", cfg["daily_quota"])
			}
		}
	}

	// Audit trail has before/after signals config.
	var auditCount int
	if err := e.st.DB.QueryRow(`SELECT COUNT(*) FROM agent_admin_audit
		WHERE action = 'control.workflow.signals.update' AND target_id = $1
		  AND after->'signals_config'->>'daily_quota' = '120'
		  AND before->'signals_config'->>'daily_quota' = '90'`, wfID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("expected 1 audited signals update with before/after quota, got %d", auditCount)
	}

	// ── Telemetry ───────────────────────────────────────────────────────────
	status, telemetryResp := e.do(http.MethodGet, "/api/admin/agent/control-plane/workflows/"+wfID+"/signals/telemetry", token, nil)
	if status != http.StatusOK {
		t.Fatalf("telemetry = %d %v", status, telemetryResp)
	}
	telemetry := mustObject(t, telemetryResp, "telemetry")
	for _, key := range []string{"inbound_message", "contact_added", "playbook_run", "manual_run", "agent_run", "connected_tool", "web_research"} {
		if _, ok := telemetry[key]; !ok {
			t.Fatalf("telemetry missing instrumented signal %s: %v", key, telemetry)
		}
	}
	for _, key := range []string{"social_mention", "webhook_event", "scheduled_check"} {
		if _, present := telemetry[key]; present {
			t.Fatalf("planned signal %s must not report telemetry: %v", key, telemetry)
		}
	}
	if telemetry["contact_added"].(float64) != 0 {
		t.Fatalf("fresh org should have no recent contacts: %v", telemetry["contact_added"])
	}
	status, contactResp := e.do(http.MethodPost, "/api/admin/agent/contacts", token, map[string]any{"name": "Signal Guest", "phone": "+15550004444"})
	if status != http.StatusCreated {
		t.Fatalf("create contact = %d %v", status, contactResp)
	}
	status, telemetryResp = e.do(http.MethodGet, "/api/admin/agent/control-plane/workflows/"+wfID+"/signals/telemetry", token, nil)
	if status != http.StatusOK || mustObject(t, telemetryResp, "telemetry")["contact_added"].(float64) != 1 {
		t.Fatalf("contact_added telemetry should count the new contact: %d %v", status, telemetryResp)
	}

	// Unknown workflow ids return 404.
	if status, _ := e.do(http.MethodGet, "/api/admin/agent/control-plane/workflows/00000000-0000-0000-0000-00000000abcd/signals/telemetry", token, nil); status != http.StatusNotFound {
		t.Fatalf("telemetry for unknown workflow = %d, want 404", status)
	}
	if status, _ := e.do(http.MethodPatch, "/api/admin/agent/control-plane/workflows/00000000-0000-0000-0000-00000000abcd/signals", token, valid); status != http.StatusNotFound {
		t.Fatalf("signals update for unknown workflow = %d, want 404", status)
	}

	// ── Cross-organization isolation ────────────────────────────────────────
	status, signup := e.do(http.MethodPost, "/api/auth/signup", "", map[string]any{
		"email": "signals@other.test", "password": "signals-other-pass-1", "org_name": "Other Signals Co",
	})
	if status != http.StatusCreated {
		t.Fatalf("signup = %d %v", status, signup)
	}
	otherToken := signup["token"].(string)
	if status, _ := e.do(http.MethodPatch, "/api/admin/agent/control-plane/workflows/"+wfID+"/signals", otherToken, valid); status != http.StatusNotFound {
		t.Fatalf("cross-org signals update = %d, want 404", status)
	}
	if status, _ := e.do(http.MethodGet, "/api/admin/agent/control-plane/workflows/"+wfID+"/signals/telemetry", otherToken, nil); status != http.StatusNotFound {
		t.Fatalf("cross-org telemetry = %d, want 404", status)
	}
	_, otherOverview := e.do(http.MethodGet, "/api/admin/agent/control-plane", otherToken, nil)
	for _, raw := range otherOverview["workflows"].([]any) {
		w := raw.(map[string]any)
		cfg := mustObject(t, w, "signals_config")
		if cfg["daily_quota"].(float64) != 90 {
			t.Fatalf("other org should have default signals config: %v", cfg)
		}
	}

	// ── Read-only operator: can read telemetry, cannot save ─────────────────
	status, opResp := e.do(http.MethodPost, "/api/admin/operators", token, map[string]any{
		"email": "signals-reader@moorctl.test", "password": "reader-pass-123",
		"console_permissions": []string{"agent:/policies"},
	})
	if status != http.StatusCreated {
		t.Fatalf("create operator = %d %v", status, opResp)
	}
	readerToken := e.login("signals-reader@moorctl.test", "reader-pass-123")
	if status, _ := e.do(http.MethodGet, "/api/admin/agent/control-plane/workflows/"+wfID+"/signals/telemetry", readerToken, nil); status != http.StatusOK {
		t.Fatalf("policies reader telemetry = %d, want 200", status)
	}
	if status, _ := e.do(http.MethodPatch, "/api/admin/agent/control-plane/workflows/"+wfID+"/signals", readerToken, valid); status != http.StatusForbidden {
		t.Fatalf("policies reader signals update = %d, want 403", status)
	}
}
