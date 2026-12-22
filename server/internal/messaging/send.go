package messaging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/secret"
	"github.com/moorctl/moorctl/internal/store"
)

const defaultPhotonBaseURL = "https://api.photon.codes"

func truncateText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// photonErrorText extracts a bounded error message from a Photon response.
func photonErrorText(raw []byte, status int) string {
	var parsed struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	msg := ""
	if json.Unmarshal(raw, &parsed) == nil {
		if len(parsed.Error) > 0 {
			var obj struct {
				Message string `json:"message"`
			}
			var str string
			if json.Unmarshal(parsed.Error, &obj) == nil && strings.TrimSpace(obj.Message) != "" {
				msg = obj.Message
			} else if json.Unmarshal(parsed.Error, &str) == nil && strings.TrimSpace(str) != "" {
				msg = str
			}
		}
		if msg == "" {
			msg = strings.TrimSpace(parsed.Message)
		}
	}
	if msg == "" {
		msg = strings.Join(strings.Fields(string(raw)), " ")
	}
	if msg == "" {
		msg = http.StatusText(status)
	}
	return truncateText(strings.TrimSpace(msg), 300)
}

func extractProviderMessageID(raw []byte) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	if id, ok := m["id"].(string); ok && id != "" {
		return id
	}
	for _, key := range []string{"message", "data", "object"} {
		nested, ok := m[key].(map[string]any)
		if !ok {
			continue
		}
		if id, ok := nested["id"].(string); ok && id != "" {
			return id
		}
		if inner, ok := nested["object"].(map[string]any); ok {
			if id, ok := inner["id"].(string); ok && id != "" {
				return id
			}
		}
	}
	return ""
}

// SendQueuedMessage executes the message.send job for one outbound message:
// it decrypts the channel key, calls Photon's project messages endpoint and
// records the provider message id (or the failure) on the message.
func SendQueuedMessage(ctx context.Context, st *store.Store, secrets *secret.Box, photonBase string, messageID uuid.UUID) (map[string]any, error) {
	msg, err := st.GetMessage(ctx, messageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return map[string]any{"skipped": true, "reason": "message no longer exists"}, nil
		}
		return nil, err
	}
	if msg.Direction != "outbound" {
		return map[string]any{"skipped": true, "reason": "not an outbound message"}, nil
	}
	if msg.Status == "sent" || msg.Status == "delivered" {
		return map[string]any{"skipped": true, "reason": "already " + msg.Status, "provider_message_id": msg.ProviderMessageID}, nil
	}
	if msg.Status == "rejected" || msg.Status == "cancelled" {
		return map[string]any{"skipped": true, "reason": "message was " + msg.Status}, nil
	}
	fail := func(reason string) (map[string]any, error) {
		_ = st.MarkMessageFailed(ctx, messageID, reason)
		return nil, errors.New(reason)
	}
	if strings.TrimSpace(msg.ChannelConnectionID) == "" {
		return fail("message has no channel connection")
	}
	channelUUID, err := uuid.Parse(msg.ChannelConnectionID)
	if err != nil {
		return fail("message has no valid channel connection")
	}
	channel, err := st.GetChannelConnection(ctx, channelUUID)
	if err != nil {
		return fail("channel connection for this message no longer exists")
	}
	if channel.Status != "configured" {
		return fail("channel connection is disabled")
	}
	if strings.TrimSpace(channel.ProjectID) == "" || channel.APIKeyCiphertext == "" {
		return fail("channel connection is missing a Photon project id or API key")
	}
	convUUID, err := uuid.Parse(msg.ConversationID)
	if err != nil {
		return fail("message conversation is invalid")
	}
	conv, err := st.GetConversation(ctx, convUUID)
	if err != nil {
		return fail("conversation for this message no longer exists")
	}
	spaceID := strings.TrimSpace(conv.ExternalSpaceID)
	senderID := strings.TrimSpace(conv.ProviderSenderID)
	if senderID == "" {
		senderID = strings.TrimSpace(channel.DefaultSenderID)
	}
	if spaceID == "" {
		return fail("no Photon conversation space exists yet for this contact — the contact must message your number first so the agent can reply in that thread")
	}
	if senderID == "" {
		return fail("channel has no sender id; set a Default sender ID on the channel (Connect SMS / iMessage) or wait for an inbound message")
	}
	if secrets == nil {
		return fail("channel key encryption is not configured; set MOORCTL_SECRET_KEY")
	}
	key, err := secrets.Open(channel.APIKeyCiphertext)
	if err != nil {
		return fail("saved channel API key could not be decrypted; re-save it in Connect SMS / iMessage")
	}
	if err := st.MarkMessageSending(ctx, messageID); err != nil {
		return nil, err
	}
	base := strings.TrimRight(strings.TrimSpace(photonBase), "/")
	if base == "" {
		base = defaultPhotonBaseURL
	}
	endpoint := base + "/v1/projects/" + url.PathEscape(channel.ProjectID) + "/messages"
	payload, _ := json.Marshal(map[string]any{
		"spaceId":  spaceID,
		"senderId": senderID,
		"content":  map[string]any{"type": "text", "format": "plain", "text": msg.Body},
	})
	reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return fail("could not build the Photon request")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Idempotency-Key", msg.ID)
	resp, err := (&http.Client{Timeout: 25 * time.Second}).Do(req)
	if err != nil {
		return fail("could not reach Photon: " + err.Error())
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fail(fmt.Sprintf("Photon rejected the message (HTTP %d): %s", resp.StatusCode, photonErrorText(raw, resp.StatusCode)))
	}
	providerID := extractProviderMessageID(raw)
	if err := st.MarkMessageSent(ctx, messageID, providerID); err != nil {
		return nil, err
	}
	return map[string]any{"sent": true, "message_id": msg.ID, "provider_message_id": providerID}, nil
}
