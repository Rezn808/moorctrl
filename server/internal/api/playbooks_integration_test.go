package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/agent"
	"github.com/moorctl/moorctl/internal/agent/tools"
	"github.com/moorctl/moorctl/internal/messaging"
	"github.com/moorctl/moorctl/internal/secret"
	"github.com/moorctl/moorctl/internal/store"
	"github.com/moorctl/moorctl/internal/worker"
)

func TestPlaybooksTemplatesTriggersAndRunner(t *testing.T) {
	e := newTestEnv(t)
	token := e.login("admin@moorctl.test", "super-secret-pass")
	box, err := secret.NewBox("integration-test-secret-key-material")
	if err != nil {
		t.Fatal(err)
	}

	// ── Fake Photon outbound API ────────────────────────────────────────────
	var photonMu sync.Mutex
	photonSends := []capturedPhotonSend{}
	photonFake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/messages") {
			http.NotFound(w, r)
			return
		}
		var body struct {
			SpaceID  string `json:"spaceId"`
			SenderID string `json:"senderId"`
			Content  struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		photonMu.Lock()
		photonSends = append(photonSends, capturedPhotonSend{
			SpaceID: body.SpaceID, SenderID: body.SenderID, Text: body.Content.Text,
			Auth: r.Header.Get("Authorization"), IdemKey: r.Header.Get("Idempotency-Key"),
		})
		n := len(photonSends)
		photonMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": fmt.Sprintf("pm_pb_%d", n)})
	}))
	t.Cleanup(photonFake.Close)
	photonCount := func() int {
		photonMu.Lock()
		defer photonMu.Unlock()
		return len(photonSends)
	}
	lastPhoton := func() capturedPhotonSend {
		photonMu.Lock()
		defer photonMu.Unlock()
		return photonSends[len(photonSends)-1]
	}

	// ── Fake tool-calling LLM + worker with runner ──────────────────────────
	toolLLM := &sendToolLLM{}
	toolLLMServer := httptest.NewServer(http.HandlerFunc(toolLLM.handler))
	t.Cleanup(toolLLMServer.Close)
	agentEnv := agent.ProviderEnv{
		Kind: agent.KindOpenAICompatible, BaseURL: toolLLMServer.URL + "/v1",
		APIKey: "tool-key", Model: "tool-model", Timeout: 10 * time.Second,
	}
	runner := agent.NewRunner(e.st, store.NewRecorder(e.st.DB), tools.DefaultRegistry(), agentEnv, box, 6).WithMessaging(messaging.New(e.st))
	w := worker.New(e.st, box, 15*time.Minute, time.Second)
	w.Backoff = 0
	w.ProbeTimeout = 2 * time.Second
	w.PhotonAPIBaseURL = photonFake.URL
	w.Runner = runner
	runWorker := func() { w.ProcessOnce(context.Background()) }
	fastForward := func(runID string) {
		t.Helper()
		if _, err := e.st.DB.Exec(`UPDATE agent_playbook_runs SET next_run_at = NOW() - INTERVAL '1 second' WHERE id = $1 AND status IN ('waiting', 'running')`, runID); err != nil {
			t.Fatal(err)
		}
	}

	// ── Templates list + install ────────────────────────────────────────────
	status, tplResp := e.do(http.MethodGet, "/api/admin/agent/playbook-templates", token, nil)
	if status != http.StatusOK {
		t.Fatalf("templates = %d %v", status, tplResp)
	}
	templates := tplResp["templates"].([]any)
	if len(templates) != 3 {
		t.Fatalf("expected 3 templates, got %d", len(templates))
	}
	for _, raw := range templates {
		tpl := raw.(map[string]any)
		if tpl["installed"] != false {
			t.Fatalf("fresh org templates should not be installed: %v", tpl)
		}
	}
	status, installResp := e.do(http.MethodPost, "/api/admin/agent/playbook-templates/install", token, map[string]any{})
	if status != http.StatusCreated {
		t.Fatalf("install templates = %d %v", status, installResp)
	}
	installed := installResp["installed"].([]any)
	if len(installed) != 3 {
		t.Fatalf("expected 3 installed playbooks, got %d", len(installed))
	}
	playbookByKey := map[string]map[string]any{}
	for _, raw := range installResp["playbooks"].([]any) {
		pb := raw.(map[string]any)
		playbookByKey[pb["key"].(string)] = pb
		if pb["status"] != "active" {
			t.Fatalf("installed playbook should be active: %v", pb)
		}
	}
	for _, key := range []string{"hotel.guest-concierge", "airbnb.stay-assistant", "shopify.fulfilment-updates"} {
		if playbookByKey[key] == nil {
			t.Fatalf("missing installed playbook %s", key)
		}
	}
	// Template agents are active and permissioned.
	status, cpResp := e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	if status != http.StatusOK {
		t.Fatalf("control-plane = %d", status)
	}
	agentsByName := map[string]map[string]any{}
	for _, raw := range cpResp["agents"].([]any) {
		a := raw.(map[string]any)
		agentsByName[a["name"].(string)] = a
	}
	for _, name := range []string{"Hotel Concierge", "Stay Assistant"} {
		a := agentsByName[name]
		if a == nil || a["status"] != "active" {
			t.Fatalf("template agent %s missing or not active: %v", name, a)
		}
		hasSend := false
		for _, sk := range a["effective_skills"].([]any) {
			if sk == "message.send" {
				hasSend = true
			}
		}
		if !hasSend {
			t.Fatalf("template agent %s should have message.send satisfied: %v", name, a["effective_skills"])
		}
	}
	// Re-installing is idempotent.
	status, again := e.do(http.MethodPost, "/api/admin/agent/playbook-templates/install", token, map[string]any{"keys": []string{"hotel.guest-concierge"}})
	if status != http.StatusCreated || len(again["installed"].([]any)) != 0 {
		t.Fatalf("reinstall should be a no-op: %d %v", status, again)
	}

	// ── Channel, contact and inbound webhook trigger ────────────────────────
	hookSecret := "whsec_" + base64.StdEncoding.EncodeToString([]byte("pb-hook-secret"))
	status, chResp := e.do(http.MethodPost, "/api/admin/agent/channels", token, map[string]any{
		"provider": "photon", "name": "Photon", "project_id": "pho_prj_pb", "api_key": "pho_sk_pb_key",
		"webhook_secret": hookSecret, "default_sender_id": "sender-pb-default", "capabilities": []string{"imessage", "sms"},
	})
	if status != http.StatusCreated {
		t.Fatalf("create channel = %d %v", status, chResp)
	}
	webhookURL := mustObject(t, chResp, "channel")["webhook_url"].(string)
	status, cResp := e.do(http.MethodPost, "/api/admin/agent/contacts", token, map[string]any{
		"name": "Guest One", "phone": "+15550001111", "consent_status": "subscribed",
	})
	if status != http.StatusCreated {
		t.Fatalf("create contact = %d %v", status, cResp)
	}
	// No contact_added playbooks are installed yet, so no run should exist.
	status, runsResp := e.do(http.MethodGet, "/api/admin/agent/playbooks/runs", token, nil)
	if status != http.StatusOK || len(runsResp["runs"].([]any)) != 0 {
		t.Fatalf("unexpected initial runs: %d %v", status, runsResp)
	}

	now := fmt.Sprintf("%d", time.Now().Unix())
	inBody := inboundPhotonBody("msg_pb_in_1", "imessage", "+15550001111", "Hi, can we get a late checkout on Sunday?", "space_pb_1", "sender_pb_1", "+15559990000")
	status, whResp := postWebhook(t, webhookURL, map[string]string{
		"webhook-id": "evt_pb_in_1", "webhook-timestamp": now, "webhook-signature": signStandardWebhook(hookSecret, "evt_pb_in_1", now, inBody),
	}, inBody)
	if status != http.StatusOK {
		t.Fatalf("inbound webhook = %d %v", status, whResp)
	}
	// Two inbound_message playbooks (hotel + airbnb) are active -> 2 queued runs.
	status, runsResp = e.do(http.MethodGet, "/api/admin/agent/playbooks/runs", token, nil)
	if status != http.StatusOK || len(runsResp["runs"].([]any)) != 2 {
		t.Fatalf("inbound webhook should start 2 runs: %d %v", status, runsResp)
	}
	runWorker()
	status, runsResp = e.do(http.MethodGet, "/api/admin/agent/playbooks/runs", token, nil)
	if status != http.StatusOK {
		t.Fatalf("list runs = %d", status)
	}
	for _, raw := range runsResp["runs"].([]any) {
		run := raw.(map[string]any)
		if run["status"] != "succeeded" || run["trigger_type"] != "inbound_message" || run["current_step"].(float64) != 1 {
			t.Fatalf("agent-step run should have succeeded: %v", run)
		}
		if !strings.Contains(mustJSON(t, run), "trace_id") {
			t.Fatalf("run context should record the agent trace: %v", run)
		}
	}
	// Both agents called send_message -> 2 pending approvals, nothing sent yet.
	status, approvalsResp := e.do(http.MethodGet, "/api/admin/agent/approvals?status=pending", token, nil)
	if status != http.StatusOK || len(approvalsResp["approvals"].([]any)) != 2 {
		t.Fatalf("expected 2 pending approvals from playbook agents: %d %v", status, approvalsResp)
	}
	if photonCount() != 0 {
		t.Fatal("playbook agent drafts must wait for approval")
	}
	// Approve the first draft and let the worker deliver it.
	firstApprovalID := approvalsResp["approvals"].([]any)[0].(map[string]any)["id"].(string)
	status, _ = e.do(http.MethodPost, "/api/admin/agent/approvals/"+firstApprovalID+"/approve", token, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("approve = %d", status)
	}
	runWorker()
	if photonCount() != 1 {
		t.Fatalf("approved playbook agent message should be sent, sends=%d", photonCount())
	}
	if sent := lastPhoton(); sent.SpaceID != "space_pb_1" || sent.SenderID != "sender_pb_1" || sent.Auth != "Bearer pho_sk_pb_key" || sent.Text != "Hello from the agent!" {
		t.Fatalf("unexpected Photon send: %+v", sent)
	}

	// ── Manual Shopify playbook: send -> approval -> wait -> follow-up ───────
	shopifyID := playbookByKey["shopify.fulfilment-updates"]["id"].(string)
	status, contactsResp := e.do(http.MethodGet, "/api/admin/agent/contacts?q=Guest", token, nil)
	guestID := contactsResp["contacts"].([]any)[0].(map[string]any)["id"].(string)
	status, manualResp := e.do(http.MethodPost, "/api/admin/agent/playbooks/"+shopifyID+"/run", token, map[string]any{"contact_id": guestID})
	if status != http.StatusCreated {
		t.Fatalf("manual playbook run = %d %v", status, manualResp)
	}
	shopifyRunID := mustObject(t, manualResp, "run")["id"].(string)
	runWorker()
	// Step 1 queued a send with human approval -> run waiting on step 0.
	status, runResp := e.do(http.MethodGet, "/api/admin/agent/playbooks/runs?playbook_id="+shopifyID, token, nil)
	if status != http.StatusOK || len(runResp["runs"].([]any)) != 1 {
		t.Fatalf("shopify runs = %d %v", status, runResp)
	}
	shopifyRun := runResp["runs"].([]any)[0].(map[string]any)
	if shopifyRun["status"] != "waiting" || shopifyRun["current_step"].(float64) != 0 || shopifyRun["next_run_at"] == nil {
		t.Fatalf("shopify run should wait on the first approval: %v", shopifyRun)
	}
	status, pendingResp := e.do(http.MethodGet, "/api/admin/agent/approvals?status=pending", token, nil)
	if status != http.StatusOK || len(pendingResp["approvals"].([]any)) != 2 {
		t.Fatalf("expected 2 pending approvals after shopify step 1: %d %v", status, pendingResp)
	}
	var shopifyApproval map[string]any
	for _, raw := range pendingResp["approvals"].([]any) {
		a := raw.(map[string]any)
		if strings.Contains(a["body"].(string), "your order has been packed") {
			shopifyApproval = a
		}
	}
	if shopifyApproval == nil || !strings.Contains(shopifyApproval["body"].(string), "Hi Guest One,") || shopifyApproval["reason"] != "Playbook step requires human approval" {
		t.Fatalf("shopify first approval missing or not rendered: %v", shopifyApproval)
	}
	status, _ = e.do(http.MethodPost, "/api/admin/agent/approvals/"+shopifyApproval["id"].(string)+"/approve", token, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("approve shopify step 1 = %d", status)
	}
	runWorker() // sends step 1; the run's 5s re-check is still in the future
	if photonCount() != 2 {
		t.Fatalf("shopify step 1 should be sent, sends=%d", photonCount())
	}
	if sent := lastPhoton(); sent.SpaceID != "space_pb_1" || sent.SenderID != "sender_pb_1" || !strings.Contains(sent.Text, "your order has been packed") {
		t.Fatalf("unexpected shopify send: %+v", sent)
	}
	fastForward(shopifyRunID)
	runWorker() // sees step 1 delivered and enters the 3-day wait step
	status, runResp = e.do(http.MethodGet, "/api/admin/agent/playbooks/runs?playbook_id="+shopifyID, token, nil)
	shopifyRun = runResp["runs"].([]any)[0].(map[string]any)
	if shopifyRun["status"] != "waiting" || shopifyRun["current_step"].(float64) != 2 {
		t.Fatalf("shopify run should wait in the 3-day delay step: %v", shopifyRun)
	}
	// Fast-forward the delay and finish the follow-up step.
	fastForward(shopifyRunID)
	runWorker() // processes the wait step -> step 3 creates the follow-up approval
	status, pendingResp = e.do(http.MethodGet, "/api/admin/agent/approvals?status=pending", token, nil)
	var followup map[string]any
	for _, raw := range pendingResp["approvals"].([]any) {
		a := raw.(map[string]any)
		if strings.Contains(a["body"].(string), "just checking that your order arrived safely") {
			followup = a
		}
	}
	if followup == nil {
		t.Fatalf("follow-up approval missing: %v", pendingResp)
	}
	status, _ = e.do(http.MethodPost, "/api/admin/agent/approvals/"+followup["id"].(string)+"/approve", token, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("approve follow-up = %d", status)
	}
	runWorker() // sends follow-up
	fastForward(shopifyRunID)
	runWorker() // verifies the follow-up was delivered and finishes the run
	status, runResp = e.do(http.MethodGet, "/api/admin/agent/playbooks/runs?playbook_id="+shopifyID, token, nil)
	shopifyRun = runResp["runs"].([]any)[0].(map[string]any)
	if shopifyRun["status"] != "succeeded" || shopifyRun["current_step"].(float64) != 3 || photonCount() != 3 {
		t.Fatalf("shopify playbook should finish after the follow-up is sent: %v sends=%d", shopifyRun, photonCount())
	}
	if sent := lastPhoton(); !strings.Contains(sent.Text, "just checking that your order arrived safely") || sent.SpaceID != "space_pb_1" {
		t.Fatalf("unexpected follow-up send: %+v", sent)
	}

	// ── Custom playbook with contact_added trigger + wait step ──────────────
	status, badPB := e.do(http.MethodPost, "/api/admin/agent/playbooks", token, map[string]any{
		"name": "Broken flow", "steps": []map[string]any{{"id": "x", "type": "teleport"}},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid step type = %d %v", status, badPB)
	}
	status, badAgentPB := e.do(http.MethodPost, "/api/admin/agent/playbooks", token, map[string]any{
		"name": "Bad agent flow", "steps": []map[string]any{{"id": "x", "type": "agent", "agent_id": uuid.NewString(), "prompt": "hi"}},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("unknown agent in step = %d %v", status, badAgentPB)
	}
	status, customResp := e.do(http.MethodPost, "/api/admin/agent/playbooks", token, map[string]any{
		"name": "Welcome wait", "trigger_type": "contact_added", "status": "active",
		"steps": []map[string]any{
			{"id": "pause", "type": "wait", "seconds": 1},
			{"id": "note", "type": "send_message", "body": "Welcome {{contact.name}}!", "approval_required": false},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create custom playbook = %d %v", status, customResp)
	}
	status, newContact := e.do(http.MethodPost, "/api/admin/agent/contacts", token, map[string]any{"name": "New Guest", "phone": "+15550003333"})
	if status != http.StatusCreated {
		t.Fatalf("create contact for trigger = %d %v", status, newContact)
	}
	status, runsResp = e.do(http.MethodGet, "/api/admin/agent/playbooks/runs", token, nil)
	foundContactRun := false
	for _, raw := range runsResp["runs"].([]any) {
		r := raw.(map[string]any)
		if r["playbook_name"] == "Welcome wait" && r["trigger_type"] == "contact_added" && r["status"] == "queued" {
			foundContactRun = true
		}
	}
	if !foundContactRun {
		t.Fatalf("contact_added trigger should queue a run: %v", runsResp["runs"])
	}
	runWorker() // executes wait step -> waiting
	status, runResp = e.do(http.MethodGet, "/api/admin/agent/playbooks/runs", token, nil)
	var customRun map[string]any
	for _, raw := range runResp["runs"].([]any) {
		r := raw.(map[string]any)
		if r["playbook_name"] == "Welcome wait" {
			customRun = r
		}
	}
	if customRun == nil || customRun["status"] != "waiting" || customRun["current_step"].(float64) != 1 {
		t.Fatalf("custom run should be waiting after the wait step: %v", customRun)
	}
	fastForward(customRun["id"].(string))
	runWorker() // send step queues an automatic message (no approval; will fail delivery: no Photon space)
	status, approvalsResp = e.do(http.MethodGet, "/api/admin/agent/approvals?status=pending", token, nil)
	for _, raw := range approvalsResp["approvals"].([]any) {
		if a := raw.(map[string]any); strings.Contains(a["body"].(string), "Welcome New Guest!") {
			t.Fatalf("approval_required=false step must not create an approval: %v", a)
		}
	}
	// Delivery fails for the fresh contact (no Photon conversation space), so the run fails closed.
	runWorker() // message.send job fails
	fastForward(customRun["id"].(string))
	runWorker() // run sees the failed message and fails
	fastForward(customRun["id"].(string))
	runWorker()
	status, runResp = e.do(http.MethodGet, "/api/admin/agent/playbooks/runs", token, nil)
	for _, raw := range runResp["runs"].([]any) {
		r := raw.(map[string]any)
		if r["playbook_name"] == "Welcome wait" {
			customRun = r
		}
	}
	if customRun["status"] != "failed" || !strings.Contains(customRun["error"].(string), "no Photon conversation space") {
		t.Fatalf("auto-send without a conversation space should fail closed: %v", customRun)
	}

	// Pause the inbound playbooks: new inbound messages must not start runs.
	hotelID := playbookByKey["hotel.guest-concierge"]["id"].(string)
	status, _ = e.do(http.MethodPatch, "/api/admin/agent/playbooks/"+hotelID, token, map[string]any{"status": "paused"})
	if status != http.StatusOK {
		t.Fatalf("pause hotel playbook = %d", status)
	}
	// Automation paused on the conversation also suppresses triggers.
	convsResp := map[string]any{}
	status, convsResp = e.do(http.MethodGet, "/api/admin/agent/conversations", token, nil)
	if status != http.StatusOK || len(convsResp["conversations"].([]any)) == 0 {
		t.Fatalf("conversations = %d", status)
	}
	guestConvID := ""
	for _, raw := range convsResp["conversations"].([]any) {
		c := raw.(map[string]any)
		if c["contact_phone"] == "+15550001111" {
			guestConvID = c["id"].(string)
		}
	}
	if guestConvID == "" {
		t.Fatalf("Guest One conversation not found: %v", convsResp["conversations"])
	}
	status, _ = e.do(http.MethodPatch, "/api/admin/agent/conversations/"+guestConvID, token, map[string]any{"automation_paused": true})
	if status != http.StatusOK {
		t.Fatalf("pause conversation automation = %d", status)
	}
	_, before := e.do(http.MethodGet, "/api/admin/agent/playbooks/runs?limit=200", token, nil)
	beforeRuns := len(before["runs"].([]any))
	now = fmt.Sprintf("%d", time.Now().Unix())
	body2 := inboundPhotonBody("msg_pb_in_2", "imessage", "+15550001111", "One more question", "space_pb_1", "sender_pb_1", "+15559990000")
	status, _ = postWebhook(t, webhookURL, map[string]string{
		"webhook-id": "evt_pb_in_2", "webhook-timestamp": now, "webhook-signature": signStandardWebhook(hookSecret, "evt_pb_in_2", now, body2),
	}, body2)
	if status != http.StatusOK {
		t.Fatalf("second inbound webhook = %d", status)
	}
	_, after := e.do(http.MethodGet, "/api/admin/agent/playbooks/runs?limit=200", token, nil)
	if len(after["runs"].([]any)) != beforeRuns {
		t.Fatalf("paused automation should not start new runs (before=%d after=%d)", beforeRuns, len(after["runs"].([]any)))
	}

	// ── Cross-organization isolation ────────────────────────────────────────
	status, signup := e.do(http.MethodPost, "/api/auth/signup", "", map[string]any{
		"email": "owner@otherpb.test", "password": "otherpb-password-1", "org_name": "Other Playbooks Co",
	})
	if status != http.StatusCreated {
		t.Fatalf("signup = %d %v", status, signup)
	}
	otherToken := signup["token"].(string)
	status, otherList := e.do(http.MethodGet, "/api/admin/agent/playbooks", otherToken, nil)
	if status != http.StatusOK || len(otherList["playbooks"].([]any)) != 0 {
		t.Fatalf("other org should have no playbooks: %d %v", status, otherList)
	}
	status, otherRuns := e.do(http.MethodGet, "/api/admin/agent/playbooks/runs", otherToken, nil)
	if status != http.StatusOK || len(otherRuns["runs"].([]any)) != 0 {
		t.Fatalf("other org should have no runs: %d %v", status, otherRuns)
	}
	status, _ = e.do(http.MethodPost, "/api/admin/agent/playbooks/"+shopifyID+"/run", otherToken, map[string]any{"contact_id": guestID})
	if status != http.StatusNotFound {
		t.Fatalf("cross-org playbook run = %d, want 404", status)
	}
	status, _ = e.do(http.MethodPatch, "/api/admin/agent/playbooks/"+shopifyID, otherToken, map[string]any{"status": "paused"})
	if status != http.StatusNotFound {
		t.Fatalf("cross-org playbook update = %d, want 404", status)
	}
	status, otherTemplates := e.do(http.MethodGet, "/api/admin/agent/playbook-templates", otherToken, nil)
	if status != http.StatusOK {
		t.Fatalf("other org templates = %d", status)
	}
	if setup := otherTemplates["setup"].(map[string]any); setup["playbooks"].(float64) != 0 || setup["contacts"].(float64) != 0 || setup["channels"].(float64) != 0 {
		t.Fatalf("other org setup should be empty: %v", setup)
	}
}
