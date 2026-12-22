package api_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func photonWebhookBody(messageID, text string) []byte {
	payload := map[string]any{
		"id": "evt_" + messageID, "type": "message.received",
		"data": map[string]any{"object": map[string]any{
			"id": messageID, "platform": "imessage",
			"content":    map[string]any{"type": "text", "text": text},
			"sentBy":     map[string]any{"id": "u1", "handle": "+15550001111", "kind": "human"},
			"receivedBy": map[string]any{"id": "a1", "handle": "+15550002222", "kind": "agent"},
			"space":      map[string]any{"id": "space_1", "kind": "direct"},
			"createdAt":  time.Now().UTC().Format(time.RFC3339),
		}},
	}
	body, _ := json.Marshal(payload)
	return body
}

func signStandardWebhook(secret, id, timestamp string, body []byte) string {
	key := secret
	if strings.HasPrefix(key, "whsec_") {
		key = strings.TrimPrefix(key, "whsec_")
	}
	if decoded, err := base64.StdEncoding.DecodeString(key); err == nil {
		key = string(decoded)
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(id + "." + timestamp + "." + string(body)))
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func postWebhook(t *testing.T, url string, headers map[string]string, body []byte) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return resp.StatusCode, out
}

func webhookPathToken(t *testing.T, webhookURL string) string {
	t.Helper()
	idx := strings.LastIndex(webhookURL, "/webhooks/photon/")
	if idx < 0 {
		t.Fatalf("unexpected webhook URL: %s", webhookURL)
	}
	return webhookURL[idx+len("/webhooks/photon/"):]
}

func TestChannelConnectionsAndPhotonWebhook(t *testing.T) {
	e := newTestEnv(t)
	token := e.login("admin@moorctl.test", "super-secret-pass")

	status, empty := e.do(http.MethodGet, "/api/admin/agent/channels", token, nil)
	if status != http.StatusOK || len(empty["channels"].([]any)) != 0 {
		t.Fatalf("initial channels = %d %v", status, empty)
	}

	// API key is required.
	status, _ = e.do(http.MethodPost, "/api/admin/agent/channels", token, map[string]any{
		"name": "Missing key", "project_id": "pho_prj_1",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("create without api_key = %d, want 400", status)
	}

	// ── Create first Photon channel (becomes default) ───────────────────────
	const secretOne = "whsec_c2VjcmV0LW9uZQ=="
	status, created := e.do(http.MethodPost, "/api/admin/agent/channels", token, map[string]any{
		"provider": "photon", "name": "Photon main", "project_id": "pho_prj_main",
		"api_key": "pho_sk_first_secret_123456", "webhook_secret": secretOne,
		"capabilities": []string{"imessage", "sms"},
	})
	if status != http.StatusCreated {
		t.Fatalf("create channel = %d %v", status, created)
	}
	rawCreated := mustJSON(t, created)
	if strings.Contains(rawCreated, "pho_sk_first_secret_123456") || strings.Contains(rawCreated, secretOne) {
		t.Fatal("channel response leaked secret material")
	}
	first := mustObject(t, created, "channel")
	firstID := first["id"].(string)
	firstURL := first["webhook_url"].(string)
	if first["is_default"] != true || first["has_api_key"] != true || first["has_webhook_secret"] != true ||
		first["provider"] != "photon" || first["api_key_hint"] != "…3456" {
		t.Fatalf("unexpected channel view: %v", first)
	}
	if !strings.HasPrefix(firstURL, "http://") || !strings.Contains(firstURL, "/api/webhooks/photon/") {
		t.Fatalf("unexpected webhook URL: %s", firstURL)
	}
	firstToken := webhookPathToken(t, firstURL)

	// ── Create second channel as default; duplicate name conflicts ──────────
	status, created2 := e.do(http.MethodPost, "/api/admin/agent/channels", token, map[string]any{
		"name": "Photon backup", "project_id": "pho_prj_backup", "api_key": "pho_sk_backup_secret_567890",
		"capabilities": []string{"sms"}, "is_default": true,
	})
	if status != http.StatusCreated {
		t.Fatalf("create second channel = %d %v", status, created2)
	}
	second := mustObject(t, created2, "channel")
	secondID := second["id"].(string)
	secondURL := second["webhook_url"].(string)
	if second["is_default"] != true || second["has_webhook_secret"] != false {
		t.Fatalf("second channel should be default without webhook secret: %v", second)
	}
	status, _ = e.do(http.MethodPost, "/api/admin/agent/channels", token, map[string]any{
		"name": "Photon main", "project_id": "pho_prj_dup", "api_key": "pho_sk_dup",
	})
	if status != http.StatusConflict {
		t.Fatalf("duplicate channel name = %d, want 409", status)
	}
	status, list := e.do(http.MethodGet, "/api/admin/agent/channels", token, nil)
	if status != http.StatusOK || len(list["channels"].([]any)) != 2 {
		t.Fatalf("list channels = %d %v", status, list)
	}
	if strings.Contains(mustJSON(t, list), "pho_sk_") || strings.Contains(mustJSON(t, list), "whsec_") {
		t.Fatal("channel list leaked secret material")
	}
	if chans := list["channels"].([]any); chans[0].(map[string]any)["id"] != secondID || chans[0].(map[string]any)["is_default"] != true {
		t.Fatalf("default channel should be listed first: %v", chans)
	}

	// ── Update first: rename, rotate key, clear secret, promote to default ──
	status, updated := e.do(http.MethodPatch, "/api/admin/agent/channels/"+firstID, token, map[string]any{
		"name": "Photon primary", "api_key": "pho_sk_rotated_secret_9999",
		"clear_webhook_secret": true, "is_default": true,
	})
	if status != http.StatusOK {
		t.Fatalf("update channel = %d %v", status, updated)
	}
	firstUpdated := mustObject(t, updated, "channel")
	if firstUpdated["name"] != "Photon primary" || firstUpdated["is_default"] != true ||
		firstUpdated["has_webhook_secret"] != false || firstUpdated["api_key_hint"] != "…9999" {
		t.Fatalf("unexpected updated channel: %v", firstUpdated)
	}
	if strings.Contains(mustJSON(t, updated), "pho_sk_rotated_secret_9999") {
		t.Fatal("channel update leaked the rotated API key")
	}

	// ── Webhook: unknown token ──────────────────────────────────────────────
	base := strings.TrimSuffix(firstURL, firstToken)
	status, _ = postWebhook(t, base+"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", nil, photonWebhookBody("m0", "hi"))
	if status != http.StatusNotFound {
		t.Fatalf("unknown webhook token = %d, want 404", status)
	}

	// ── Webhook without a saved secret accepts unsigned requests ────────────
	status, whResp := postWebhook(t, secondURL, nil, photonWebhookBody("msg_backup_1", "Table for two tonight?"))
	if status != http.StatusOK {
		t.Fatalf("unsigned webhook (no secret) = %d %v", status, whResp)
	}

	// ── Signed webhook on the first channel ─────────────────────────────────
	signingSecret := "whsec_" + base64.StdEncoding.EncodeToString([]byte("channel-webhook-signing-key"))
	status, _ = e.do(http.MethodPatch, "/api/admin/agent/channels/"+firstID, token, map[string]any{
		"webhook_secret": signingSecret,
	})
	if status != http.StatusOK {
		t.Fatalf("set webhook secret = %d", status)
	}
	body := photonWebhookBody("msg_main_1", "Hi, is the room available tonight?")
	// Unsigned request is rejected.
	status, _ = postWebhook(t, firstURL, nil, body)
	if status != http.StatusUnauthorized {
		t.Fatalf("unsigned webhook with saved secret = %d, want 401", status)
	}
	// Wrong signature is rejected.
	now := strconv.FormatInt(time.Now().Unix(), 10)
	status, _ = postWebhook(t, firstURL, map[string]string{
		"webhook-id": "evt_wrong", "webhook-timestamp": now, "webhook-signature": "v1,AAAA",
	}, body)
	if status != http.StatusUnauthorized {
		t.Fatalf("bad signature = %d, want 401", status)
	}
	// Expired timestamp is rejected even with a valid signature.
	oldTS := strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)
	status, _ = postWebhook(t, firstURL, map[string]string{
		"webhook-id": "evt_old", "webhook-timestamp": oldTS, "webhook-signature": signStandardWebhook(signingSecret, "evt_old", oldTS, body),
	}, body)
	if status != http.StatusUnauthorized {
		t.Fatalf("expired signature = %d, want 401", status)
	}
	// Valid signature is accepted.
	headers := map[string]string{
		"webhook-id": "evt_main_1", "webhook-timestamp": now, "webhook-signature": signStandardWebhook(signingSecret, "evt_main_1", now, body),
	}
	status, whResp = postWebhook(t, firstURL, headers, body)
	if status != http.StatusOK {
		t.Fatalf("signed webhook = %d %v", status, whResp)
	}

	// ── Inbound events recorded in the org; channel last_event_at updated ───
	status, events := e.do(http.MethodGet, "/api/admin/agent/events?topic=channel.message.received&limit=10", token, nil)
	if status != http.StatusOK {
		t.Fatalf("events = %d %v", status, events)
	}
	rawEvents := mustJSON(t, events)
	if !strings.Contains(rawEvents, "msg_main_1") || !strings.Contains(rawEvents, "+15550001111") ||
		!strings.Contains(rawEvents, "is the room available tonight?") || !strings.Contains(rawEvents, "msg_backup_1") {
		t.Fatalf("inbound webhook events missing or incomplete: %s", rawEvents)
	}
	status, list = e.do(http.MethodGet, "/api/admin/agent/channels", token, nil)
	if status != http.StatusOK {
		t.Fatalf("channels after webhooks = %d", status)
	}
	for _, raw := range list["channels"].([]any) {
		ch := raw.(map[string]any)
		if ch["last_event_at"] == nil {
			t.Fatalf("channel %v should have last_event_at after a webhook", ch["name"])
		}
	}

	// ── Disabled channel acknowledges but ignores events ────────────────────
	status, _ = e.do(http.MethodPatch, "/api/admin/agent/channels/"+secondID, token, map[string]any{"status": "disabled"})
	if status != http.StatusOK {
		t.Fatalf("disable channel = %d", status)
	}
	status, whResp = postWebhook(t, secondURL, nil, photonWebhookBody("msg_backup_2", "Should be ignored"))
	if status != http.StatusOK || whResp["ignored"] == nil {
		t.Fatalf("disabled channel webhook = %d %v", status, whResp)
	}
	status, events = e.do(http.MethodGet, "/api/admin/agent/events?topic=channel.message.received&limit=10", token, nil)
	if strings.Contains(mustJSON(t, events), "msg_backup_2") {
		t.Fatal("disabled channel webhook should not record an event")
	}

	// ── Delegated operator: can read channels, cannot mutate them ───────────
	status, opResp := e.do(http.MethodPost, "/api/admin/operators", token, map[string]any{
		"email": "viewer@moorctl.test", "password": "viewer-password-1", "is_super_admin": false,
		"console_permissions": []string{"agent:/runs"},
	})
	if status != http.StatusCreated {
		t.Fatalf("create viewer = %d %v", status, opResp)
	}
	viewerToken := e.login("viewer@moorctl.test", "viewer-password-1")
	status, _ = e.do(http.MethodGet, "/api/admin/agent/channels", viewerToken, nil)
	if status != http.StatusOK {
		t.Fatalf("viewer list channels = %d", status)
	}
	status, _ = e.do(http.MethodPost, "/api/admin/agent/channels", viewerToken, map[string]any{
		"name": "Viewer channel", "project_id": "pho_prj_v", "api_key": "pho_sk_v",
	})
	if status != http.StatusForbidden {
		t.Fatalf("viewer create channel = %d, want 403", status)
	}

	// ── Tenant isolation: another org cannot see or change these channels ───
	status, signup := e.do(http.MethodPost, "/api/auth/signup", "", map[string]any{
		"email": "owner@otherco.test", "password": "otherco-password-1", "org_name": "Other Co",
	})
	if status != http.StatusCreated {
		t.Fatalf("signup other org = %d %v", status, signup)
	}
	otherToken := signup["token"].(string)
	status, otherChannels := e.do(http.MethodGet, "/api/admin/agent/channels", otherToken, nil)
	if status != http.StatusOK || len(otherChannels["channels"].([]any)) != 0 {
		t.Fatalf("other org should have no channels: %d %v", status, otherChannels)
	}
	status, _ = e.do(http.MethodPatch, "/api/admin/agent/channels/"+firstID, otherToken, map[string]any{"name": "Hijacked"})
	if status != http.StatusNotFound {
		t.Fatalf("cross-org channel update = %d, want 404", status)
	}
	status, _ = e.do(http.MethodDelete, "/api/admin/agent/channels/"+firstID, otherToken, nil)
	if status != http.StatusNotFound {
		t.Fatalf("cross-org channel delete = %d, want 404", status)
	}
	status, otherEvents := e.do(http.MethodGet, "/api/admin/agent/events?limit=20", otherToken, nil)
	if status != http.StatusOK || strings.Contains(mustJSON(t, otherEvents), "msg_main_1") {
		t.Fatalf("other org can see default org channel events: %d %v", status, otherEvents)
	}

	// ── Delete: default is promoted to the remaining channel ────────────────
	status, _ = e.do(http.MethodDelete, "/api/admin/agent/channels/"+firstID, token, nil)
	if status != http.StatusOK {
		t.Fatalf("delete first channel = %d", status)
	}
	status, afterDelete := e.do(http.MethodGet, "/api/admin/agent/channels", token, nil)
	chans := afterDelete["channels"].([]any)
	if status != http.StatusOK || len(chans) != 1 {
		t.Fatalf("channels after delete = %d %v", status, afterDelete)
	}
	if remaining := chans[0].(map[string]any); remaining["id"] != secondID || remaining["is_default"] != true {
		t.Fatalf("remaining channel should be promoted to default: %v", remaining)
	}
	status, _ = e.do(http.MethodDelete, "/api/admin/agent/channels/"+secondID, token, nil)
	if status != http.StatusOK {
		t.Fatalf("delete second channel = %d", status)
	}
	status, empty = e.do(http.MethodGet, "/api/admin/agent/channels", token, nil)
	if status != http.StatusOK || len(empty["channels"].([]any)) != 0 {
		t.Fatalf("channels after deleting all = %d %v", status, empty)
	}
}
