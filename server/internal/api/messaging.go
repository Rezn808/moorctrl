package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/messaging"
	"github.com/moorctl/moorctl/internal/playbook"
	"github.com/moorctl/moorctl/internal/store"
)

// ── Contact validation ──────────────────────────────────────────────────────

const (
	maxContactNameLen  = 120
	maxContactEmailLen = 254
	maxContactNotesLen = 1000
	maxContactTags     = 20
	maxContactTagLen   = 40
)

func validateContactFields(name, phone, email, notes, consentStatus, consentSource, timezone string, tags []string) (string, string, string, string, string, string, string, []string, error) {
	name = strings.TrimSpace(name)
	if len(name) > maxContactNameLen {
		return "", "", "", "", "", "", "", nil, cpBadRequest("name must be %d characters or fewer", maxContactNameLen)
	}
	normalized := store.NormalizePhone(phone)
	digits := strings.TrimPrefix(normalized, "+")
	if len(digits) < 7 || len(normalized) > 32 {
		return "", "", "", "", "", "", "", nil, cpBadRequest("phone must contain 7-20 digits (E.164 format such as +15551234567)")
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return "", "", "", "", "", "", "", nil, cpBadRequest("phone must contain digits and an optional leading +")
		}
	}
	email = strings.TrimSpace(email)
	if email != "" && (len(email) > maxContactEmailLen || !emailPattern.MatchString(email)) {
		return "", "", "", "", "", "", "", nil, cpBadRequest("email is not valid")
	}
	notes = strings.TrimSpace(notes)
	if len(notes) > maxContactNotesLen {
		return "", "", "", "", "", "", "", nil, cpBadRequest("notes must be %d characters or fewer", maxContactNotesLen)
	}
	status := strings.ToLower(strings.TrimSpace(consentStatus))
	if status == "" {
		status = "subscribed"
	}
	if status != "subscribed" && status != "pending" && status != "unsubscribed" {
		return "", "", "", "", "", "", "", nil, cpBadRequest("consent_status must be subscribed, pending or unsubscribed")
	}
	consentSource = strings.TrimSpace(consentSource)
	if len(consentSource) > 200 {
		return "", "", "", "", "", "", "", nil, cpBadRequest("consent_source must be 200 characters or fewer")
	}
	timezone = strings.TrimSpace(timezone)
	if len(timezone) > 60 {
		return "", "", "", "", "", "", "", nil, cpBadRequest("timezone must be 60 characters or fewer")
	}
	cleanTags := []string{}
	seen := map[string]bool{}
	for _, raw := range tags {
		tag := strings.TrimSpace(raw)
		if tag == "" || seen[strings.ToLower(tag)] {
			continue
		}
		if len(tag) > maxContactTagLen {
			return "", "", "", "", "", "", "", nil, cpBadRequest("tags must be %d characters or fewer", maxContactTagLen)
		}
		seen[strings.ToLower(tag)] = true
		cleanTags = append(cleanTags, tag)
		if len(cleanTags) > maxContactTags {
			return "", "", "", "", "", "", "", nil, cpBadRequest("at most %d tags are allowed", maxContactTags)
		}
	}
	return name, normalized, email, notes, status, consentSource, timezone, cleanTags, nil
}

func contactUpdateFrom(c *store.Contact, status, source string) store.ContactUpdate {
	return store.ContactUpdate{
		Name: c.Name, Phone: c.Phone, Email: c.Email, Tags: append([]string{}, c.Tags...), Notes: c.Notes,
		ConsentStatus: status, ConsentSource: source, Timezone: c.Timezone, IsActive: c.IsActive,
	}
}

// ── Contacts ────────────────────────────────────────────────────────────────

func (s *Server) handleListContacts(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) > 120 {
		writeErr(w, http.StatusBadRequest, "q is too long (max 120 characters)")
		return
	}
	contacts, err := s.st.ListContacts(r.Context(), q, queryInt(r, "limit", 200, 1, 500))
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"contacts": contacts})
}

func (s *Server) handleCreateContact(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	var req struct {
		Name          string   `json:"name"`
		Phone         string   `json:"phone"`
		Email         string   `json:"email"`
		Tags          []string `json:"tags"`
		Notes         string   `json:"notes"`
		ConsentStatus string   `json:"consent_status"`
		ConsentSource string   `json:"consent_source"`
		Timezone      string   `json:"timezone"`
	}
	if !decodeCPJSON(w, r, &req, 16<<10) {
		return
	}
	name, phone, email, notes, status, source, tz, tags, err := validateContactFields(
		req.Name, req.Phone, req.Email, req.Notes, req.ConsentStatus, req.ConsentSource, req.Timezone, req.Tags)
	if err != nil {
		writeCPError(w, err)
		return
	}
	if status == "subscribed" && source == "" {
		source = "added by operator"
	}
	created, err := s.st.CreateContact(r.Context(), store.Contact{
		Name: name, Phone: phone, Email: email, Tags: tags, Notes: notes,
		ConsentStatus: status, ConsentSource: source, Timezone: tz,
	})
	if err != nil {
		if errors.Is(err, store.ErrContactExists) {
			writeCPError(w, cpConflict("A contact with this phone number already exists"))
			return
		}
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "contact.create", "contact", created.ID, nil, created, "")
	if created.ConsentStatus == "subscribed" {
		if n, terr := playbook.TriggerContactAdded(r.Context(), s.st, created.ID); terr != nil {
			log.Printf("[contacts] playbook trigger failed: %v", terr)
		} else if n > 0 {
			log.Printf("[contacts] started %d playbook run(s) for new contact", n)
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"contact": created})
}

func (s *Server) handleUpdateContact(w http.ResponseWriter, r *http.Request) {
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
		Name          *string   `json:"name"`
		Phone         *string   `json:"phone"`
		Email         *string   `json:"email"`
		Tags          *[]string `json:"tags"`
		Notes         *string   `json:"notes"`
		ConsentStatus *string   `json:"consent_status"`
		ConsentSource *string   `json:"consent_source"`
		Timezone      *string   `json:"timezone"`
		IsActive      *bool     `json:"is_active"`
	}
	if !decodeCPJSON(w, r, &req, 16<<10) {
		return
	}
	existing, err := s.st.GetContact(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Contact not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	next := store.ContactUpdate{
		Name: existing.Name, Phone: existing.Phone, Email: existing.Email, Tags: append([]string{}, existing.Tags...),
		Notes: existing.Notes, ConsentStatus: existing.ConsentStatus, ConsentSource: existing.ConsentSource,
		Timezone: existing.Timezone, IsActive: existing.IsActive,
	}
	if req.Name != nil {
		next.Name = *req.Name
	}
	if req.Phone != nil {
		next.Phone = *req.Phone
	}
	if req.Email != nil {
		next.Email = *req.Email
	}
	if req.Tags != nil {
		next.Tags = *req.Tags
	}
	if req.Notes != nil {
		next.Notes = *req.Notes
	}
	if req.ConsentStatus != nil {
		next.ConsentStatus = *req.ConsentStatus
	}
	if req.ConsentSource != nil {
		next.ConsentSource = *req.ConsentSource
	}
	if req.Timezone != nil {
		next.Timezone = *req.Timezone
	}
	if req.IsActive != nil {
		next.IsActive = *req.IsActive
	}
	name, phone, email, notes, status, source, tz, tags, verr := validateContactFields(
		next.Name, next.Phone, next.Email, next.Notes, next.ConsentStatus, next.ConsentSource, next.Timezone, next.Tags)
	if verr != nil {
		writeCPError(w, verr)
		return
	}
	next.Name, next.Phone, next.Email, next.Notes = name, phone, email, notes
	next.ConsentStatus, next.ConsentSource, next.Timezone, next.Tags = status, source, tz, tags
	updated, err := s.st.UpdateContact(r.Context(), parsed, next)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Contact not found"))
			return
		}
		if errors.Is(err, store.ErrContactExists) {
			writeCPError(w, cpConflict("A contact with this phone number already exists"))
			return
		}
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "contact.update", "contact", id, existing, updated, "")
	writeOK(w, map[string]any{"contact": updated})
}

func (s *Server) handleDeleteContact(w http.ResponseWriter, r *http.Request) {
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
	existing, err := s.st.GetContact(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Contact not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	if err := s.st.DeleteContact(r.Context(), parsed); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Contact not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "contact.delete", "contact", id, existing, nil, "")
	writeOK(w, map[string]any{"ok": true})
}

// ── Conversations ───────────────────────────────────────────────────────────

func (s *Server) handleListConversations(w http.ResponseWriter, r *http.Request) {
	convs, err := s.st.ListConversations(r.Context(), queryInt(r, "limit", 100, 1, 200))
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"conversations": convs})
}

func (s *Server) handleGetConversation(w http.ResponseWriter, r *http.Request) {
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		writeCPError(w, cpBadRequest("Invalid id"))
		return
	}
	conv, err := s.st.GetConversation(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Conversation not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	messages, err := s.st.ListMessages(r.Context(), parsed, queryInt(r, "limit", 200, 1, 500))
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"conversation": conv, "messages": messages})
}

func (s *Server) handleUpdateConversation(w http.ResponseWriter, r *http.Request) {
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
		Status           *string `json:"status"`
		AutomationPaused *bool   `json:"automation_paused"`
	}
	if !decodeCPJSON(w, r, &req, 4<<10) {
		return
	}
	if req.Status != nil {
		st := strings.ToLower(strings.TrimSpace(*req.Status))
		if st != "open" && st != "paused" && st != "closed" {
			writeCPError(w, cpBadRequest("status must be open, paused or closed"))
			return
		}
		*req.Status = st
	}
	before, err := s.st.GetConversation(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Conversation not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	updated, err := s.st.UpdateConversationChanges(r.Context(), parsed, req.Status, req.AutomationPaused)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Conversation not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "conversation.update", "conversation", id, before, updated, "")
	writeOK(w, map[string]any{"conversation": updated})
}

func (s *Server) handleSendConversationMessage(w http.ResponseWriter, r *http.Request) {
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
		Body string `json:"body"`
	}
	if !decodeCPJSON(w, r, &req, 16<<10) {
		return
	}
	if strings.TrimSpace(req.Body) == "" {
		writeCPError(w, cpBadRequest("body is required"))
		return
	}
	if len(req.Body) > 4000 {
		writeCPError(w, cpBadRequest("body is too long (max 4000 characters)"))
		return
	}
	conv, err := s.st.GetConversation(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Conversation not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	svc := messaging.New(s.st)
	message, err := svc.QueueManualMessage(r.Context(), conv, req.Body, actx.claims.UserID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Contact or channel not found"))
			return
		}
		writeCPError(w, cpConflict("%s", err.Error()))
		return
	}
	s.cpAudit(r, actx.claims, "message.send", "conversation", id, nil,
		map[string]any{"message_id": message.ID, "to": conv.ContactPhone, "platform": conv.Platform, "via": "inbox"}, "")
	writeJSON(w, http.StatusCreated, map[string]any{"message": message})
}

// ── Approvals ───────────────────────────────────────────────────────────────

func (s *Server) handleListApprovals(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	switch status {
	case "", "pending", "approved", "rejected", "sent", "failed", "cancelled":
	default:
		writeErr(w, http.StatusBadRequest, "status must be pending, approved, rejected, sent, failed or cancelled")
		return
	}
	approvals, err := s.st.ListApprovals(r.Context(), status, queryInt(r, "limit", 100, 1, 200))
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"approvals": approvals})
}

func (s *Server) handleApproveMessage(w http.ResponseWriter, r *http.Request) {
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
		Body string `json:"body"`
	}
	if !decodeCPJSON(w, r, &req, 16<<10) {
		return
	}
	if len(req.Body) > 8000 {
		writeCPError(w, cpBadRequest("body is too long (max 8000 characters)"))
		return
	}
	before, gerr := s.st.GetApproval(r.Context(), parsed)
	if gerr != nil {
		if errors.Is(gerr, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Approval not found"))
			return
		}
		writeCPError(w, gerr)
		return
	}
	approval, err := s.st.DecideApproval(r.Context(), parsed, true, actx.claims.UserID, req.Body, "")
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeCPError(w, cpNotFound("Approval not found"))
		case errors.Is(err, store.ErrApprovalNotPending):
			writeCPError(w, cpConflict("Approval is no longer pending"))
		default:
			writeCPError(w, err)
		}
		return
	}
	var job any
	if approval.MessageID != "" {
		if created, jerr := s.st.EnqueueJob(r.Context(), store.JobKindMessageSend, map[string]any{"message_id": approval.MessageID}, 5); jerr == nil {
			job = created
		} else {
			log.Printf("[messaging] enqueue message.send after approval %s failed: %v", approval.ID, jerr)
			writeCPError(w, jerr)
			return
		}
	}
	s.cpAudit(r, actx.claims, "approval.approve", "message_approval", id, before, approval, "")
	writeOK(w, map[string]any{"approval": approval, "job": job})
}

func (s *Server) handleRejectMessage(w http.ResponseWriter, r *http.Request) {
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
		Reason string `json:"reason"`
	}
	if !decodeCPJSON(w, r, &req, 4<<10) {
		return
	}
	before, gerr := s.st.GetApproval(r.Context(), parsed)
	if gerr != nil {
		if errors.Is(gerr, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Approval not found"))
			return
		}
		writeCPError(w, gerr)
		return
	}
	approval, err := s.st.DecideApproval(r.Context(), parsed, false, actx.claims.UserID, "", req.Reason)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeCPError(w, cpNotFound("Approval not found"))
		case errors.Is(err, store.ErrApprovalNotPending):
			writeCPError(w, cpConflict("Approval is no longer pending"))
		default:
			writeCPError(w, err)
		}
		return
	}
	s.cpAudit(r, actx.claims, "approval.reject", "message_approval", id, before, approval, "")
	writeOK(w, map[string]any{"approval": approval})
}

// ── Inbound Photon message ingestion ────────────────────────────────────────

type photonInbound struct {
	platform   string
	messageID  string
	text       string
	fromHandle string
	toHandle   string
	senderKind string
	senderID   string
	spaceID    string
}

// ingestInboundPhotonMessage upserts the contact and conversation for an
// inbound Photon message, applies STOP/START opt-out keywords and records the
// inbound message in the thread. Failures are logged; the webhook still
// acknowledges so Photon does not retry indefinitely.
func (s *Server) ingestInboundPhotonMessage(ctx context.Context, channel *store.ChannelConnection, channelID uuid.UUID, in photonInbound) {
	handle := strings.TrimSpace(in.fromHandle)
	if handle == "" {
		return
	}
	kind := strings.ToLower(strings.TrimSpace(in.senderKind))
	if kind != "" && kind != "human" && kind != "user" {
		return
	}
	platform := strings.ToLower(strings.TrimSpace(in.platform))
	switch platform {
	case "imessage", "sms", "whatsapp", "telegram", "email":
	default:
		platform = "sms"
	}
	phone := store.NormalizePhone(handle)
	if len(phone) < 7 || len(phone) > 32 {
		phone = handle
		if len(phone) < 7 || len(phone) > 32 {
			return
		}
	}
	body := strings.TrimSpace(in.text)
	if body == "" {
		body = "[non-text message]"
	}
	if len(body) > 8000 {
		body = body[:8000]
	}
	norm := strings.ToUpper(strings.TrimSpace(strings.TrimRight(in.text, ".!")))

	contact, err := s.st.FindContactByPhone(ctx, phone)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			log.Printf("[inbound] find contact failed: %v", err)
			return
		}
		created, cerr := s.st.CreateContact(ctx, store.Contact{
			Name: handle, Phone: phone, ConsentStatus: "subscribed", ConsentSource: "inbound message",
		})
		if cerr != nil {
			if errors.Is(cerr, store.ErrContactExists) {
				created, cerr = s.st.FindContactByPhone(ctx, phone)
			}
			if cerr != nil {
				log.Printf("[inbound] create contact failed: %v", cerr)
				return
			}
		}
		contact = created
	}
	if contactUUID, perr := uuid.Parse(contact.ID); perr == nil {
		switch norm {
		case "STOP", "STOPALL", "UNSUBSCRIBE", "CANCEL", "END", "QUIT":
			if contact.ConsentStatus != "unsubscribed" {
				if updated, uerr := s.st.UpdateContact(ctx, contactUUID, contactUpdateFrom(contact, "unsubscribed", "inbound STOP")); uerr == nil {
					contact = updated
				}
			}
		case "START", "UNSTOP", "YES":
			if contact.ConsentStatus == "unsubscribed" {
				if updated, uerr := s.st.UpdateContact(ctx, contactUUID, contactUpdateFrom(contact, "subscribed", "inbound START")); uerr == nil {
					contact = updated
				}
			}
		}
	}
	contactUUID, cerr := uuid.Parse(contact.ID)
	if cerr != nil {
		return
	}
	conv, err := s.st.FindOrCreateConversation(ctx, store.ConversationUpsert{
		ContactID: contactUUID, ChannelConnectionID: &channelID, Platform: platform,
		ExternalSpaceID: strings.TrimSpace(in.spaceID), ProviderSenderID: strings.TrimSpace(in.senderID),
	})
	if err != nil {
		log.Printf("[inbound] conversation upsert failed: %v", err)
		return
	}
	inserted, err := s.st.InsertMessage(ctx, store.Message{
		ConversationID: conv.ID, ContactID: contact.ID, ChannelConnectionID: channel.ID,
		Direction: "inbound", Status: "received", Body: body, Platform: platform,
		ProviderMessageID: strings.TrimSpace(in.messageID), FromHandle: handle, ToHandle: strings.TrimSpace(in.toHandle),
	})
	if err != nil {
		log.Printf("[inbound] insert message failed: %v", err)
		return
	}
	// Active inbound_message playbooks start automatically unless the contact
	// opted out or automation is paused on the thread.
	if contact.ConsentStatus == "subscribed" && !conv.AutomationPaused && conv.Status != "closed" {
		if n, perr := playbook.TriggerInbound(ctx, s.st, playbook.InboundTrigger{
			ContactID: contact.ID, ConversationID: conv.ID, MessageID: inserted.ID,
			Text: in.text, Platform: platform, ChannelConnectionID: channel.ID,
		}); perr != nil {
			log.Printf("[inbound] playbook trigger failed: %v", perr)
		} else if n > 0 {
			log.Printf("[inbound] started %d playbook run(s)", n)
		}
	}
}
