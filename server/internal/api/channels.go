package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"github.com/moorctl/moorctl/internal/store"
)

const (
	channelProviderPhoton  = "photon"
	maxChannelCapabilities = 8
)

var channelCapabilityOrder = []string{"imessage", "sms", "whatsapp", "telegram", "email"}

// channelView is the API representation of a channel connection. Secrets are
// never returned; only presence flags and masked hints are exposed.
type channelView struct {
	ID                string     `json:"id"`
	Provider          string     `json:"provider"`
	Name              string     `json:"name"`
	Status            string     `json:"status"`
	ProjectID         string     `json:"project_id"`
	HasAPIKey         bool       `json:"has_api_key"`
	APIKeyHint        string     `json:"api_key_hint"`
	HasWebhookSecret  bool       `json:"has_webhook_secret"`
	WebhookSecretHint string     `json:"webhook_secret_hint"`
	WebhookURL        string     `json:"webhook_url"`
	DefaultSenderID   string     `json:"default_sender_id"`
	Capabilities      []string   `json:"capabilities"`
	IsDefault         bool       `json:"is_default"`
	LastEventAt       *time.Time `json:"last_event_at"`
	LastError         string     `json:"last_error"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

func (s *Server) publicAPIBase(r *http.Request) string {
	if strings.TrimSpace(s.cfg.PublicAPIURL) != "" {
		return strings.TrimRight(strings.TrimSpace(s.cfg.PublicAPIURL), "/")
	}
	return requestBaseURL(r)
}

func requestBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); proto == "https" || proto == "http" {
		scheme = proto
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "localhost:8080"
	}
	return scheme + "://" + host + "/api"
}

func channelViewOf(c store.ChannelConnection, apiBase string) channelView {
	caps := c.Capabilities
	if caps == nil {
		caps = []string{}
	}
	return channelView{
		ID: c.ID, Provider: c.Provider, Name: c.Name, Status: c.Status, ProjectID: c.ProjectID,
		HasAPIKey: c.APIKeyCiphertext != "", APIKeyHint: c.APIKeyHint,
		HasWebhookSecret: c.WebhookSecretCiphertext != "", WebhookSecretHint: c.WebhookSecretHint,
		WebhookURL:      strings.TrimRight(apiBase, "/") + "/webhooks/photon/" + c.WebhookToken,
		DefaultSenderID: c.DefaultSenderID, Capabilities: caps, IsDefault: c.IsDefault,
		LastEventAt: c.LastEventAt, LastError: c.LastError, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func validateChannelName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len(name) > 80 {
		return "", cpBadRequest("Channel name must be 1-80 characters")
	}
	return name, nil
}

func validateChannelProvider(raw string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(raw))
	if p == "" {
		p = channelProviderPhoton
	}
	if p != channelProviderPhoton {
		return "", cpBadRequest("Unsupported channel provider: %s", raw)
	}
	return p, nil
}

func validateChannelCapabilities(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return []string{"imessage", "sms"}, nil
	}
	if len(raw) > maxChannelCapabilities {
		return nil, cpBadRequest("Too many capabilities")
	}
	want := map[string]bool{}
	for _, item := range raw {
		key := strings.ToLower(strings.TrimSpace(item))
		valid := false
		for _, allowed := range channelCapabilityOrder {
			if key == allowed {
				valid = true
				break
			}
		}
		if !valid {
			return nil, cpBadRequest("Unknown channel capability: %s (allowed: %s)", item, strings.Join(channelCapabilityOrder, ", "))
		}
		want[key] = true
	}
	out := []string{}
	for _, key := range channelCapabilityOrder {
		if want[key] {
			out = append(out, key)
		}
	}
	return out, nil
}

func validateChannelText(raw, label string, max int, required bool) (string, error) {
	v := strings.TrimSpace(raw)
	if required && v == "" {
		return "", cpBadRequest("%s is required", label)
	}
	if len(v) > max {
		return "", cpBadRequest("%s is too long (max %d characters)", label, max)
	}
	if strings.ContainsAny(v, "\r\n") {
		return "", cpBadRequest("%s must be a single line", label)
	}
	return v, nil
}

func generateWebhookToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// handleListChannels returns the organization's messaging channel connections
// without secrets, including the webhook URL to configure at the provider.
func (s *Server) handleListChannels(w http.ResponseWriter, r *http.Request) {
	channels, err := s.st.ListChannelConnections(r.Context())
	if err != nil {
		writeCPError(w, err)
		return
	}
	apiBase := s.publicAPIBase(r)
	out := make([]channelView, 0, len(channels))
	for _, c := range channels {
		out = append(out, channelViewOf(c, apiBase))
	}
	writeOK(w, map[string]any{"channels": out})
}

// handleCreateChannel connects a messaging provider (Photon) for SMS/iMessage.
func (s *Server) handleCreateChannel(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	var req struct {
		Provider        string   `json:"provider"`
		Name            string   `json:"name"`
		ProjectID       string   `json:"project_id"`
		APIKey          string   `json:"api_key"`
		WebhookSecret   string   `json:"webhook_secret"`
		DefaultSenderID string   `json:"default_sender_id"`
		Capabilities    []string `json:"capabilities"`
		IsDefault       bool     `json:"is_default"`
	}
	if !decodeCPJSON(w, r, &req, 16<<10) {
		return
	}
	name, err := validateChannelName(req.Name)
	if err != nil {
		writeCPError(w, err)
		return
	}
	provider, err := validateChannelProvider(req.Provider)
	if err != nil {
		writeCPError(w, err)
		return
	}
	projectID, err := validateChannelText(req.ProjectID, "project_id", 120, true)
	if err != nil {
		writeCPError(w, err)
		return
	}
	apiKey, err := validateChannelText(req.APIKey, "api_key", 500, true)
	if err != nil {
		writeCPError(w, err)
		return
	}
	webhookSecret, err := validateChannelText(req.WebhookSecret, "webhook_secret", 500, false)
	if err != nil {
		writeCPError(w, err)
		return
	}
	senderID, err := validateChannelText(req.DefaultSenderID, "default_sender_id", 120, false)
	if err != nil {
		writeCPError(w, err)
		return
	}
	caps, err := validateChannelCapabilities(req.Capabilities)
	if err != nil {
		writeCPError(w, err)
		return
	}
	token, err := generateWebhookToken()
	if err != nil {
		writeCPError(w, &cpError{status: http.StatusInternalServerError, msg: "could not generate a webhook token"})
		return
	}
	keyCipher, keyHint, err := s.sealProviderKey(apiKey)
	if err != nil {
		writeCPError(w, err)
		return
	}
	secretCipher, secretHint := "", ""
	if webhookSecret != "" {
		secretCipher, secretHint, err = s.sealProviderKey(webhookSecret)
		if err != nil {
			writeCPError(w, err)
			return
		}
	}
	created, err := s.st.CreateChannelConnection(r.Context(), store.ChannelConnection{
		Provider: provider, Name: name, Status: "configured", ProjectID: projectID,
		APIKeyCiphertext: keyCipher, APIKeyHint: keyHint,
		WebhookSecretCiphertext: secretCipher, WebhookSecretHint: secretHint,
		WebhookToken: token, DefaultSenderID: senderID, Capabilities: caps, IsDefault: req.IsDefault,
	}, actx.claims.UserID)
	if err != nil {
		if errors.Is(err, store.ErrChannelNameExists) {
			writeCPError(w, cpConflict("A channel connection with this name already exists"))
			return
		}
		writeCPError(w, err)
		return
	}
	view := channelViewOf(*created, s.publicAPIBase(r))
	s.cpAudit(r, actx.claims, "channel.create", "channel_connection", created.ID, nil, view, "")
	writeJSON(w, http.StatusCreated, map[string]any{"channel": view})
}

// handleUpdateChannel updates a channel connection. Omitting api_key keeps the
// stored key; clear_webhook_secret removes the signing secret.
func (s *Server) handleUpdateChannel(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		writeCPError(w, cpBadRequest("Invalid id"))
		return
	}
	var req struct {
		Name               *string   `json:"name"`
		Status             *string   `json:"status"`
		ProjectID          *string   `json:"project_id"`
		APIKey             *string   `json:"api_key"`
		WebhookSecret      *string   `json:"webhook_secret"`
		ClearWebhookSecret bool      `json:"clear_webhook_secret"`
		DefaultSenderID    *string   `json:"default_sender_id"`
		Capabilities       *[]string `json:"capabilities"`
		IsDefault          *bool     `json:"is_default"`
	}
	if !decodeCPJSON(w, r, &req, 16<<10) {
		return
	}
	existing, err := s.st.GetChannelConnection(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Channel connection not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	before := channelViewOf(*existing, s.publicAPIBase(r))

	next := store.ChannelUpdate{
		Name: existing.Name, Status: existing.Status, ProjectID: existing.ProjectID,
		APIKeyCiphertext: existing.APIKeyCiphertext, APIKeyHint: existing.APIKeyHint,
		WebhookSecretCiphertext: existing.WebhookSecretCiphertext, WebhookSecretHint: existing.WebhookSecretHint,
		DefaultSenderID: existing.DefaultSenderID, Capabilities: existing.Capabilities,
		IsDefault: existing.IsDefault, UpdatedBy: actx.claims.UserID,
	}
	if req.Name != nil {
		v, err := validateChannelName(*req.Name)
		if err != nil {
			writeCPError(w, err)
			return
		}
		next.Name = v
	}
	if req.Status != nil {
		status := strings.ToLower(strings.TrimSpace(*req.Status))
		if status != "configured" && status != "disabled" {
			writeCPError(w, cpBadRequest("status must be configured or disabled"))
			return
		}
		next.Status = status
	}
	if req.ProjectID != nil {
		v, err := validateChannelText(*req.ProjectID, "project_id", 120, true)
		if err != nil {
			writeCPError(w, err)
			return
		}
		next.ProjectID = v
	}
	if req.DefaultSenderID != nil {
		v, err := validateChannelText(*req.DefaultSenderID, "default_sender_id", 120, false)
		if err != nil {
			writeCPError(w, err)
			return
		}
		next.DefaultSenderID = v
	}
	if req.Capabilities != nil {
		caps, err := validateChannelCapabilities(*req.Capabilities)
		if err != nil {
			writeCPError(w, err)
			return
		}
		next.Capabilities = caps
	}
	if req.APIKey != nil && strings.TrimSpace(*req.APIKey) != "" {
		key, err := validateChannelText(*req.APIKey, "api_key", 500, true)
		if err != nil {
			writeCPError(w, err)
			return
		}
		cipher, hint, err := s.sealProviderKey(key)
		if err != nil {
			writeCPError(w, err)
			return
		}
		next.APIKeyCiphertext, next.APIKeyHint = cipher, hint
	}
	if req.ClearWebhookSecret && req.WebhookSecret != nil && strings.TrimSpace(*req.WebhookSecret) != "" {
		writeCPError(w, cpBadRequest("Enter a new webhook secret or clear the saved one, not both"))
		return
	}
	if req.ClearWebhookSecret {
		next.ClearWebhookSecret = true
		next.WebhookSecretCiphertext, next.WebhookSecretHint = "", ""
	} else if req.WebhookSecret != nil && strings.TrimSpace(*req.WebhookSecret) != "" {
		secret, err := validateChannelText(*req.WebhookSecret, "webhook_secret", 500, true)
		if err != nil {
			writeCPError(w, err)
			return
		}
		cipher, hint, err := s.sealProviderKey(secret)
		if err != nil {
			writeCPError(w, err)
			return
		}
		next.WebhookSecretCiphertext, next.WebhookSecretHint = cipher, hint
	}
	if req.IsDefault != nil {
		next.IsDefault = *req.IsDefault
	}
	updated, err := s.st.UpdateChannelConnection(r.Context(), parsed, next)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Channel connection not found"))
			return
		}
		if errors.Is(err, store.ErrChannelNameExists) {
			writeCPError(w, cpConflict("A channel connection with this name already exists"))
			return
		}
		writeCPError(w, err)
		return
	}
	after := channelViewOf(*updated, s.publicAPIBase(r))
	s.cpAudit(r, actx.claims, "channel.update", "channel_connection", id, before, after, "")
	writeOK(w, map[string]any{"channel": after})
}

// handleDeleteChannel removes a channel connection.
func (s *Server) handleDeleteChannel(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		writeCPError(w, cpBadRequest("Invalid id"))
		return
	}
	existing, err := s.st.GetChannelConnection(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Channel connection not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	before := channelViewOf(*existing, s.publicAPIBase(r))
	if err := s.st.DeleteChannelConnection(r.Context(), parsed); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Channel connection not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "channel.delete", "channel_connection", id, before, nil, "")
	writeOK(w, map[string]any{"ok": true})
}

// verifyStandardWebhook verifies a Standard Webhooks signature (used by
// Photon). The signed content is "<webhook-id>.<webhook-timestamp>.<body>",
// the secret is base64 after an optional whsec_ prefix, and the signature
// header contains one or more space-separated "v1,<base64>" values.
func verifyStandardWebhook(secret string, headers http.Header, body []byte) error {
	if strings.TrimSpace(secret) == "" {
		return errors.New("webhook secret is empty")
	}
	id := headers.Get("webhook-id")
	timestamp := headers.Get("webhook-timestamp")
	signature := headers.Get("webhook-signature")
	if id == "" || timestamp == "" || signature == "" {
		return errors.New("missing webhook signature headers")
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return errors.New("invalid webhook timestamp")
	}
	now := time.Now().UTC().Unix()
	if ts < now-300 || ts > now+300 {
		return errors.New("webhook timestamp outside the allowed window")
	}
	key := secret
	if strings.HasPrefix(key, "whsec_") {
		key = strings.TrimPrefix(key, "whsec_")
	}
	if decoded, err := base64.StdEncoding.DecodeString(key); err == nil {
		key = string(decoded)
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(id + "." + timestamp + "." + string(body)))
	expected := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	for _, candidate := range strings.Split(signature, " ") {
		parts := strings.SplitN(candidate, ",", 2)
		if len(parts) == 2 && parts[0] == "v1" && hmac.Equal([]byte(parts[1]), []byte(expected)) {
			return nil
		}
	}
	return errors.New("webhook signature did not match")
}

// handlePhotonWebhook receives signed Photon events for a channel identified
// by its unguessable webhook token. Inbound messages are recorded as durable
// domain events in the channel's organization; conversation handling builds
// on these events.
func (s *Server) handlePhotonWebhook(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(mux.Vars(r)["token"])
	if len(token) < 16 || len(token) > 128 {
		writeErr(w, http.StatusNotFound, "unknown webhook")
		return
	}
	channel, err := s.st.GetChannelByWebhookToken(r.Context(), token)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "unknown webhook")
			return
		}
		writeErr(w, http.StatusInternalServerError, "webhook lookup failed")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "webhook body is too large")
		return
	}
	if channel.WebhookSecretCiphertext != "" {
		if s.secrets == nil {
			writeErr(w, http.StatusServiceUnavailable, "webhook verification is not configured")
			return
		}
		secret, oerr := s.secrets.Open(channel.WebhookSecretCiphertext)
		if oerr != nil {
			writeErr(w, http.StatusServiceUnavailable, "webhook secret could not be decrypted")
			return
		}
		if verr := verifyStandardWebhook(secret, r.Header, body); verr != nil {
			writeErr(w, http.StatusUnauthorized, "invalid webhook signature")
			return
		}
	}
	if channel.Status == "disabled" {
		writeOK(w, map[string]any{"ok": true, "ignored": "channel disabled"})
		return
	}

	var payload struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Data struct {
			Object struct {
				ID       string `json:"id"`
				Platform string `json:"platform"`
				Content  struct {
					Type  string `json:"type"`
					Text  string `json:"text"`
					Parts []struct {
						Text string `json:"text"`
					} `json:"parts"`
				} `json:"content"`
				SentBy struct {
					ID     string `json:"id"`
					Handle string `json:"handle"`
					Kind   string `json:"kind"`
				} `json:"sentBy"`
				ReceivedBy struct {
					ID     string `json:"id"`
					Handle string `json:"handle"`
					Kind   string `json:"kind"`
				} `json:"receivedBy"`
				Space struct {
					ID   string `json:"id"`
					Kind string `json:"kind"`
				} `json:"space"`
				CreatedAt string `json:"createdAt"`
			} `json:"object"`
		} `json:"data"`
	}
	if len(body) > 0 && !json.Valid(body) {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	_ = json.Unmarshal(body, &payload)
	msg := payload.Data.Object
	eventType := strings.TrimSpace(payload.Type)
	if eventType == "" {
		if msg.ID != "" {
			eventType = "message.received"
		} else {
			eventType = "event"
		}
	}
	eventID := strings.TrimSpace(payload.ID)
	if eventID == "" {
		eventID = strings.TrimSpace(r.Header.Get("webhook-id"))
	}
	text := strings.TrimSpace(msg.Content.Text)
	if text == "" {
		parts := []string{}
		for _, p := range msg.Content.Parts {
			if strings.TrimSpace(p.Text) != "" {
				parts = append(parts, strings.TrimSpace(p.Text))
			}
		}
		text = strings.Join(parts, "\n")
	}
	if len(text) > 500 {
		text = text[:500] + "…"
	}

	orgID, perr := uuid.Parse(channel.OrgID)
	channelID, cerr := uuid.Parse(channel.ID)
	if perr != nil || cerr != nil {
		writeErr(w, http.StatusInternalServerError, "channel record is invalid")
		return
	}
	orgCtx := store.WithOrg(r.Context(), orgID)
	isMessage := msg.ID != "" && strings.Contains(strings.ToLower(eventType), "message")
	topic := store.TopicChannelEvent
	if isMessage {
		topic = store.TopicChannelMessageReceived
	}
	eventPayload := map[string]any{
		"connection_id": channel.ID, "provider": channel.Provider, "event_id": eventID, "event_type": eventType,
	}
	if isMessage {
		eventPayload["message_id"] = msg.ID
		eventPayload["platform"] = msg.Platform
		eventPayload["from"] = msg.SentBy.Handle
		eventPayload["to"] = msg.ReceivedBy.Handle
		eventPayload["space_id"] = msg.Space.ID
		eventPayload["sent_by_kind"] = msg.SentBy.Kind
		eventPayload["summary"] = text
	}
	if err := s.st.AppendEvent(orgCtx, topic, eventPayload); err != nil {
		writeErr(w, http.StatusInternalServerError, "could not record the webhook event")
		return
	}
	_ = s.st.TouchChannelEvent(orgCtx, channelID, "")
	if isMessage {
		s.ingestInboundPhotonMessage(orgCtx, channel, channelID, photonInbound{
			platform: msg.Platform, messageID: msg.ID, text: text,
			fromHandle: msg.SentBy.Handle, toHandle: msg.ReceivedBy.Handle,
			senderKind: msg.SentBy.Kind, senderID: msg.ReceivedBy.ID, spaceID: msg.Space.ID,
		})
	}
	writeOK(w, map[string]any{"ok": true})
}
