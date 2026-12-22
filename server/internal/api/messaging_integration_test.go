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

	"github.com/moorctl/moorctl/internal/config"
	"github.com/moorctl/moorctl/internal/secret"
	"github.com/moorctl/moorctl/internal/worker"
)

type capturedPhotonSend struct {
	SpaceID  string
	SenderID string
	Text     string
	Auth     string
	IdemKey  string
}

func inboundPhotonBody(messageID, platform, fromHandle, text, spaceID, senderID, senderHandle string) []byte {
	payload := map[string]any{
		"id": "evt_" + messageID, "type": "message.received",
		"data": map[string]any{"object": map[string]any{
			"id": messageID, "platform": platform,
			"content":    map[string]any{"type": "text", "text": text},
			"sentBy":     map[string]any{"id": "c1", "handle": fromHandle, "kind": "human"},
			"receivedBy": map[string]any{"id": senderID, "handle": senderHandle, "kind": "agent"},
			"space":      map[string]any{"id": spaceID, "kind": "direct"},
			"createdAt":  time.Now().UTC().Format(time.RFC3339),
		}},
	}
	body, _ := json.Marshal(payload)
	return body
}

// sendToolLLM is a scripted OpenAI-compatible server whose model calls the
// send_message tool and then finishes after receiving the tool result.
type sendToolLLM struct{}

func (f *sendToolLLM) handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "tool-model"}}})
		return
	}
	var req struct {
		Messages []map[string]any `json:"messages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	last := req.Messages[len(req.Messages)-1]
	if role, _ := last["role"].(string); role == "tool" {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":   "tool-model",
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": "Message handled."}}},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
		})
		return
	}
	userText := ""
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i]["role"] == "user" {
			userText, _ = req.Messages[i]["content"].(string)
			break
		}
	}
	lower := strings.ToLower(userText)
	args := map[string]string{"to": "+15550001111", "body": "Hello from the agent!"}
	if strings.Contains(lower, "opted out") {
		args["to"] = "+15550002222"
		args["body"] = "You should not receive this"
	}
	if strings.Contains(lower, "again") {
		args["body"] = "Second draft message"
	}
	argBytes, _ := json.Marshal(args)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"model": "tool-model",
		"choices": []map[string]any{{"message": map[string]any{
			"role": "assistant", "content": nil,
			"tool_calls": []map[string]any{{"id": "call_send_1", "type": "function",
				"function": map[string]any{"name": "send_message", "arguments": string(argBytes)}}},
		}}},
		"usage": map[string]any{"prompt_tokens": 20, "completion_tokens": 10, "total_tokens": 30},
	})
}

func TestMessagingContactsInboundApprovalAndSend(t *testing.T) {
	e := newTestEnv(t)
	token := e.login("admin@moorctl.test", "super-secret-pass")
	box, err := secret.NewBox("integration-test-secret-key-material")
	if err != nil {
		t.Fatal(err)
	}

	// ── Fake Photon outbound API ────────────────────────────────────────────
	var photonMu sync.Mutex
	photonReqs := []capturedPhotonSend{}
	photonFake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/projects/pho_prj_msg/messages" {
			http.NotFound(w, r)
			return
		}
		var body struct {
			SpaceID  string `json:"spaceId"`
			SenderID string `json:"senderId"`
			Content  struct {
				Type   string `json:"type"`
				Format string `json:"format"`
				Text   string `json:"text"`
			} `json:"content"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		photonMu.Lock()
		photonReqs = append(photonReqs, capturedPhotonSend{
			SpaceID: body.SpaceID, SenderID: body.SenderID, Text: body.Content.Text,
			Auth: r.Header.Get("Authorization"), IdemKey: r.Header.Get("Idempotency-Key"),
		})
		n := len(photonReqs)
		photonMu.Unlock()
		if r.Header.Get("Authorization") != "Bearer pho_sk_msg_key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid project key"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": fmt.Sprintf("pm_out_%d", n)})
	}))
	t.Cleanup(photonFake.Close)
	photonCount := func() int {
		photonMu.Lock()
		defer photonMu.Unlock()
		return len(photonReqs)
	}
	lastPhotonReq := func() capturedPhotonSend {
		photonMu.Lock()
		defer photonMu.Unlock()
		return photonReqs[len(photonReqs)-1]
	}

	runWorker := func() {
		w := worker.New(e.st, box, 15*time.Minute, time.Second)
		w.Backoff = 0
		w.ProbeTimeout = 2 * time.Second
		w.PhotonAPIBaseURL = photonFake.URL
		w.ProcessOnce(context.Background())
	}

	// ── Channel with webhook signing secret ─────────────────────────────────
	hookSecret := "whsec_" + base64.StdEncoding.EncodeToString([]byte("msg-hook-secret"))
	status, chResp := e.do(http.MethodPost, "/api/admin/agent/channels", token, map[string]any{
		"provider": "photon", "name": "Photon", "project_id": "pho_prj_msg", "api_key": "pho_sk_msg_key",
		"webhook_secret": hookSecret, "default_sender_id": "sender-default", "capabilities": []string{"imessage", "sms"},
	})
	if status != http.StatusCreated {
		t.Fatalf("create channel = %d %v", status, chResp)
	}
	webhookURL := mustObject(t, chResp, "channel")["webhook_url"].(string)

	// ── Contacts CRUD + normalization + duplicate detection ─────────────────
	status, cResp := e.do(http.MethodPost, "/api/admin/agent/contacts", token, map[string]any{
		"name": "Guest One", "phone": "+1 (555) 000-1111", "consent_status": "subscribed", "tags": []string{"vip"},
	})
	if status != http.StatusCreated {
		t.Fatalf("create contact = %d %v", status, cResp)
	}
	guest := mustObject(t, cResp, "contact")
	if guest["phone"] != "+15550001111" || guest["consent_status"] != "subscribed" {
		t.Fatalf("contact phone should be normalized: %v", guest)
	}
	status, _ = e.do(http.MethodPost, "/api/admin/agent/contacts", token, map[string]any{"name": "Dup", "phone": "+15550001111"})
	if status != http.StatusConflict {
		t.Fatalf("duplicate normalized phone = %d, want 409", status)
	}
	status, _ = e.do(http.MethodPost, "/api/admin/agent/contacts", token, map[string]any{"name": "Bad", "phone": "12ab"})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid phone = %d, want 400", status)
	}
	status, optedResp := e.do(http.MethodPost, "/api/admin/agent/contacts", token, map[string]any{
		"name": "Opted Out", "phone": "+15550002222", "consent_status": "unsubscribed", "consent_source": "verbal request",
	})
	if status != http.StatusCreated {
		t.Fatalf("create unsubscribed contact = %d %v", status, optedResp)
	}
	status, listResp := e.do(http.MethodGet, "/api/admin/agent/contacts?q=Guest", token, nil)
	if status != http.StatusOK || len(listResp["contacts"].([]any)) != 1 {
		t.Fatalf("contact search = %d %v", status, listResp)
	}

	// ── Inbound webhook creates contact/conversation/message ────────────────
	now := fmt.Sprintf("%d", time.Now().Unix())
	inBody := inboundPhotonBody("msg_in_1", "imessage", "+1 555 000 1111", "Hi, is the room free on Friday?", "space_guest_1", "sender-inbound-1", "+15559990000")
	headers := map[string]string{
		"webhook-id": "evt_msg_in_1", "webhook-timestamp": now, "webhook-signature": signStandardWebhook(hookSecret, "evt_msg_in_1", now, inBody),
	}
	status, whResp := postWebhook(t, webhookURL, headers, inBody)
	if status != http.StatusOK {
		t.Fatalf("inbound webhook = %d %v", status, whResp)
	}
	status, convResp := e.do(http.MethodGet, "/api/admin/agent/conversations", token, nil)
	if status != http.StatusOK {
		t.Fatalf("list conversations = %d %v", status, convResp)
	}
	convs := convResp["conversations"].([]any)
	if len(convs) != 1 {
		t.Fatalf("expected 1 conversation, got %v", convs)
	}
	conv := convs[0].(map[string]any)
	convID := conv["id"].(string)
	if conv["contact_phone"] != "+15550001111" || conv["platform"] != "imessage" ||
		conv["external_space_id"] != "space_guest_1" || conv["provider_sender_id"] != "sender-inbound-1" ||
		conv["last_message_direction"] != "inbound" || !strings.Contains(conv["last_message_preview"].(string), "room free on Friday") {
		t.Fatalf("unexpected conversation after inbound: %v", conv)
	}
	status, thread := e.do(http.MethodGet, "/api/admin/agent/conversations/"+convID, token, nil)
	if status != http.StatusOK {
		t.Fatalf("get conversation = %d %v", status, thread)
	}
	msgs := thread["messages"].([]any)
	if len(msgs) != 1 || msgs[0].(map[string]any)["direction"] != "inbound" || msgs[0].(map[string]any)["status"] != "received" {
		t.Fatalf("expected 1 inbound message: %v", msgs)
	}

	// ── Manual inbox reply: queues message.send, worker sends via Photon ────
	status, replyResp := e.do(http.MethodPost, "/api/admin/agent/conversations/"+convID+"/messages", token, map[string]any{
		"body": "Yes! Friday is available.",
	})
	if status != http.StatusCreated {
		t.Fatalf("manual reply = %d %v", status, replyResp)
	}
	replyID := mustObject(t, replyResp, "message")["id"].(string)
	runWorker()
	if photonCount() != 1 {
		t.Fatalf("expected 1 Photon send, got %d", photonCount())
	}
	req1 := lastPhotonReq()
	if req1.SpaceID != "space_guest_1" || req1.SenderID != "sender-inbound-1" || req1.Text != "Yes! Friday is available." ||
		req1.Auth != "Bearer pho_sk_msg_key" || req1.IdemKey != replyID {
		t.Fatalf("unexpected Photon send request: %+v", req1)
	}
	status, thread = e.do(http.MethodGet, "/api/admin/agent/conversations/"+convID, token, nil)
	if status != http.StatusOK {
		t.Fatalf("get conversation after send = %d", status)
	}
	var sentMsg map[string]any
	for _, raw := range thread["messages"].([]any) {
		m := raw.(map[string]any)
		if m["id"] == replyID {
			sentMsg = m
		}
	}
	if sentMsg == nil || sentMsg["status"] != "sent" || sentMsg["provider_message_id"] != "pm_out_1" || sentMsg["sent_at"] == nil {
		t.Fatalf("manual reply should be sent with provider id: %v", sentMsg)
	}

	// ── STOP / START keywords update consent and block/allow sends ──────────
	stopBody := inboundPhotonBody("msg_stop", "imessage", "+15550001111", "STOP", "space_guest_1", "sender-inbound-1", "+15559990000")
	now = fmt.Sprintf("%d", time.Now().Unix())
	status, _ = postWebhook(t, webhookURL, map[string]string{
		"webhook-id": "evt_stop", "webhook-timestamp": now, "webhook-signature": signStandardWebhook(hookSecret, "evt_stop", now, stopBody),
	}, stopBody)
	if status != http.StatusOK {
		t.Fatalf("STOP webhook = %d", status)
	}
	status, contactsResp := e.do(http.MethodGet, "/api/admin/agent/contacts?q=Guest", token, nil)
	if status != http.StatusOK {
		t.Fatalf("contacts after STOP = %d", status)
	}
	if c := contactsResp["contacts"].([]any)[0].(map[string]any); c["consent_status"] != "unsubscribed" {
		t.Fatalf("STOP should mark contact unsubscribed: %v", c)
	}
	status, _ = e.do(http.MethodPost, "/api/admin/agent/conversations/"+convID+"/messages", token, map[string]any{"body": "Are you still there?"})
	if status != http.StatusConflict {
		t.Fatalf("reply to unsubscribed contact = %d, want 409", status)
	}
	startBody := inboundPhotonBody("msg_start", "imessage", "+15550001111", "START", "space_guest_1", "sender-inbound-1", "+15559990000")
	now = fmt.Sprintf("%d", time.Now().Unix())
	status, _ = postWebhook(t, webhookURL, map[string]string{
		"webhook-id": "evt_start", "webhook-timestamp": now, "webhook-signature": signStandardWebhook(hookSecret, "evt_start", now, startBody),
	}, bodyOr(startBody))
	if status != http.StatusOK {
		t.Fatalf("START webhook = %d", status)
	}
	status, contactsResp = e.do(http.MethodGet, "/api/admin/agent/contacts?q=Guest", token, nil)
	if status != http.StatusOK {
		t.Fatalf("contacts after START = %d", status)
	}
	if c := contactsResp["contacts"].([]any)[0].(map[string]any); c["consent_status"] != "subscribed" {
		t.Fatalf("START should mark contact subscribed again: %v", c)
	}

	// ── Agent run through a send_message-capable LLM ────────────────────────
	toolLLM := &sendToolLLM{}
	toolLLMServer := httptest.NewServer(http.HandlerFunc(toolLLM.handler))
	t.Cleanup(toolLLMServer.Close)

	cfg := &config.Config{
		AppEnv: "test", DatabaseURL: "unused", JWTSecret: "integration-test-secret-value",
		SecretKeySource: "dedicated", TokenTTL: time.Hour, AllowedOrigins: []string{"http://localhost:3000"},
		LLMBaseURL: toolLLMServer.URL + "/v1", LLMAPIKey: "tool-key", LLMModel: "tool-model",
		LLMTimeout: 10 * time.Second, MaxAgentIterations: 6,
		WorkerEnabled: true, WorkerIntervalSeconds: 5, ProviderProbeIntervalSeconds: 900,
		PhotonAPIBaseURL: photonFake.URL,
	}
	toolServer := newTestRuntimeServer(t, e, cfg)

	status, cpResp := e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	if status != http.StatusOK {
		t.Fatalf("control-plane = %d", status)
	}
	analystID := ""
	for _, raw := range cpResp["agents"].([]any) {
		if a, _ := raw.(map[string]any); a["name"] == "Analyst" {
			analystID = a["id"].(string)
		}
	}
	if analystID == "" {
		t.Fatal("Analyst agent not found")
	}
	status, patched := e.do(http.MethodPatch, "/api/admin/agent/control-plane/agents/"+analystID, token, map[string]any{
		"permissions": []string{"ai:memory.read", "ai:memory.write", "ai:research.web", "ai:message.send"},
		"skills":      []string{"memory.recall", "web.research", "memory.capture", "message.send"},
		"guardrails":  map[string]any{"require_human_approval": true, "allowed_channels": []string{"sms"}, "max_actions_per_day": 10},
	})
	if status != http.StatusOK {
		t.Fatalf("patch analyst = %d %v", status, patched)
	}

	before := photonCount()
	status, run1 := testJSONRequest(t, toolServer, http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "session_id": "msg-test", "prompt": "Message the guest about Friday.",
	})
	if status != http.StatusOK {
		t.Fatalf("agent run 1 = %d %v", status, run1)
	}
	calls := run1["tool_calls"].([]any)
	if len(calls) != 1 {
		t.Fatalf("expected 1 tool call, got %v", calls)
	}
	call0 := calls[0].(map[string]any)
	if call0["name"] != "send_message" || call0["ok"] != true || !strings.Contains(call0["result_preview"].(string), "awaiting_approval") {
		t.Fatalf("send_message should await approval: %v", call0)
	}
	if photonCount() != before {
		t.Fatal("message must not be sent before approval")
	}

	status, approvalsResp := e.do(http.MethodGet, "/api/admin/agent/approvals?status=pending", token, nil)
	if status != http.StatusOK {
		t.Fatalf("list approvals = %d %v", status, approvalsResp)
	}
	approvals := approvalsResp["approvals"].([]any)
	if len(approvals) != 1 {
		t.Fatalf("expected 1 pending approval, got %v", approvals)
	}
	approval := approvals[0].(map[string]any)
	approvalID := approval["id"].(string)
	if approval["to_handle"] != "+15550001111" || approval["platform"] != "imessage" ||
		approval["body"] != "Hello from the agent!" || approval["agent_name"] != "Analyst" ||
		!strings.Contains(approval["reason"].(string), "guardrails") {
		t.Fatalf("unexpected approval: %v", approval)
	}
	if strings.Contains(mustJSON(t, approvalsResp), "tool-key") {
		t.Fatal("approvals leaked a provider key")
	}

	// Approve with an edited body; the worker sends the edited text.
	status, approvedResp := e.do(http.MethodPost, "/api/admin/agent/approvals/"+approvalID+"/approve", token, map[string]any{
		"body": "Hello Guest One — your room is confirmed for Friday!",
	})
	if status != http.StatusOK {
		t.Fatalf("approve = %d %v", status, approvedResp)
	}
	approved := mustObject(t, approvedResp, "approval")
	if approved["status"] != "approved" || approved["message_id"] == "" || approvedResp["job"] == nil {
		t.Fatalf("unexpected approve response: %v", approvedResp)
	}
	runWorker()
	if photonCount() != before+1 {
		t.Fatalf("expected worker to send the approved message, photon sends=%d", photonCount())
	}
	req2 := lastPhotonReq()
	if req2.Text != "Hello Guest One — your room is confirmed for Friday!" || req2.SpaceID != "space_guest_1" ||
		req2.SenderID != "sender-inbound-1" || req2.IdemKey != approved["message_id"].(string) {
		t.Fatalf("unexpected approved Photon send: %+v", req2)
	}
	status, approvalsResp = e.do(http.MethodGet, "/api/admin/agent/approvals?status=sent", token, nil)
	if status != http.StatusOK || len(approvalsResp["approvals"].([]any)) != 1 {
		t.Fatalf("approval should be marked sent after delivery: %d %v", status, approvalsResp)
	}
	status, thread = e.do(http.MethodGet, "/api/admin/agent/conversations/"+convID, token, nil)
	if status != http.StatusOK {
		t.Fatalf("get thread = %d", status)
	}
	foundEdited := false
	for _, raw := range thread["messages"].([]any) {
		m := raw.(map[string]any)
		if m["body"] == "Hello Guest One — your room is confirmed for Friday!" && m["status"] == "sent" && m["agent_name"] == "Analyst" {
			foundEdited = true
		}
	}
	if !foundEdited {
		t.Fatalf("conversation should contain the approved, sent agent message: %v", thread["messages"])
	}

	// ── Reject path: second draft is rejected and never sent ────────────────
	sentSoFar := photonCount()
	status, run2 := testJSONRequest(t, toolServer, http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "session_id": "msg-test", "prompt": "Send it again please.",
	})
	if status != http.StatusOK {
		t.Fatalf("agent run 2 = %d %v", status, run2)
	}
	status, approvalsResp = e.do(http.MethodGet, "/api/admin/agent/approvals?status=pending", token, nil)
	if status != http.StatusOK || len(approvalsResp["approvals"].([]any)) != 1 {
		t.Fatalf("expected second pending approval: %d %v", status, approvalsResp)
	}
	second := approvalsResp["approvals"].([]any)[0].(map[string]any)
	secondID := second["id"].(string)
	if second["body"] != "Second draft message" {
		t.Fatalf("unexpected second draft: %v", second)
	}
	status, rejectedResp := e.do(http.MethodPost, "/api/admin/agent/approvals/"+secondID+"/reject", token, map[string]any{"reason": "Not appropriate"})
	if status != http.StatusOK {
		t.Fatalf("reject = %d %v", status, rejectedResp)
	}
	if rej := mustObject(t, rejectedResp, "approval"); rej["status"] != "rejected" || rej["reason"] != "Not appropriate" {
		t.Fatalf("unexpected rejection: %v", rej)
	}
	runWorker()
	if photonCount() != sentSoFar {
		t.Fatal("rejected message must never be sent")
	}
	// Deciding an already decided approval conflicts.
	status, _ = e.do(http.MethodPost, "/api/admin/agent/approvals/"+secondID+"/approve", token, map[string]any{})
	if status != http.StatusConflict {
		t.Fatalf("approve after reject = %d, want 409", status)
	}

	// ── Guardrail refusals inside the tool ──────────────────────────────────
	status, run3 := testJSONRequest(t, toolServer, http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "session_id": "msg-test-2", "prompt": "Message the opted out contact.",
	})
	if status != http.StatusOK {
		t.Fatalf("agent run 3 = %d %v", status, run3)
	}
	call3 := run3["tool_calls"].([]any)[0].(map[string]any)
	if call3["ok"] != false || !strings.Contains(call3["result_preview"].(string), "opted out") {
		t.Fatalf("opted-out contact must be refused: %v", call3)
	}
	// Disallowed channel refusal.
	status, _ = e.do(http.MethodPatch, "/api/admin/agent/control-plane/agents/"+analystID, token, map[string]any{
		"guardrails": map[string]any{"require_human_approval": true, "allowed_channels": []string{}, "max_actions_per_day": 10},
	})
	if status != http.StatusOK {
		t.Fatalf("patch guardrails = %d", status)
	}
	status, run4 := testJSONRequest(t, toolServer, http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "session_id": "msg-test-3", "prompt": "Message the guest again.",
	})
	if status != http.StatusOK {
		t.Fatalf("agent run 4 = %d %v", status, run4)
	}
	call4 := run4["tool_calls"].([]any)[0].(map[string]any)
	if call4["ok"] != false || !strings.Contains(call4["result_preview"].(string), "not allowed by this agent's guardrails") {
		t.Fatalf("empty allowed_channels must refuse SMS: %v", call4)
	}

	// ── Cross-organization isolation ────────────────────────────────────────
	status, signup := e.do(http.MethodPost, "/api/auth/signup", "", map[string]any{
		"email": "owner@othermsg.test", "password": "othermsg-password-1", "org_name": "Other Messaging Co",
	})
	if status != http.StatusCreated {
		t.Fatalf("signup = %d %v", status, signup)
	}
	otherToken := signup["token"].(string)
	status, otherContacts := e.do(http.MethodGet, "/api/admin/agent/contacts", otherToken, nil)
	if status != http.StatusOK || len(otherContacts["contacts"].([]any)) != 0 {
		t.Fatalf("other org contacts should be empty: %d %v", status, otherContacts)
	}
	status, otherConvs := e.do(http.MethodGet, "/api/admin/agent/conversations", otherToken, nil)
	if status != http.StatusOK || len(otherConvs["conversations"].([]any)) != 0 {
		t.Fatalf("other org conversations should be empty: %d %v", status, otherConvs)
	}
	status, _ = e.do(http.MethodGet, "/api/admin/agent/conversations/"+convID, otherToken, nil)
	if status != http.StatusNotFound {
		t.Fatalf("cross-org conversation read = %d, want 404", status)
	}
	status, _ = e.do(http.MethodPost, "/api/admin/agent/approvals/"+approvalID+"/approve", otherToken, map[string]any{})
	if status != http.StatusNotFound {
		t.Fatalf("cross-org approval = %d, want 404", status)
	}
	// The duplicate phone number can be reused by another organization.
	status, _ = e.do(http.MethodPost, "/api/admin/agent/contacts", otherToken, map[string]any{"name": "Other Guest", "phone": "+15550001111"})
	if status != http.StatusCreated {
		t.Fatalf("same phone in another org = %d, want 201", status)
	}
}

func bodyOr(b []byte) []byte { return b }
