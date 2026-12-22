// Package messaging turns agent and operator intent into guarded outbound
// messages (consent, allowed channels, daily caps, human approval) and sends
// queued messages through the configured channel provider (Photon).
package messaging

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/agent/tools"
	"github.com/moorctl/moorctl/internal/store"
)

// Service implements tools.Messaging against the store.
type Service struct {
	st *store.Store
}

// New builds a messaging service over the store.
func New(st *store.Store) *Service {
	return &Service{st: st}
}

// transportChannel maps a messaging platform to the guardrail channel key.
// Guardrail channels come from the control-plane catalog; "sms" covers both
// SMS and iMessage (phone messaging), "chat" covers WhatsApp/Telegram.
func transportChannel(platform string) string {
	switch platform {
	case "imessage", "sms":
		return "sms"
	case "whatsapp", "telegram":
		return "chat"
	case "email":
		return "email"
	default:
		return platform
	}
}

func platformAllowed(platform string, allowed []string) bool {
	if len(allowed) == 0 {
		return false
	}
	want := transportChannel(platform)
	for _, raw := range allowed {
		ch := strings.ToLower(strings.TrimSpace(raw))
		if ch == want || ch == platform {
			return true
		}
	}
	return false
}

func preferredPlatform(ch *store.ChannelConnection) string {
	for _, cap := range ch.Capabilities {
		if cap == "imessage" {
			return "imessage"
		}
	}
	for _, cap := range ch.Capabilities {
		if cap == "sms" {
			return "sms"
		}
	}
	for _, cap := range ch.Capabilities {
		if cap == "whatsapp" || cap == "telegram" || cap == "email" {
			return cap
		}
	}
	return "sms"
}

func defaultConfiguredChannel(channels []store.ChannelConnection) *store.ChannelConnection {
	for i := range channels {
		if channels[i].IsDefault && channels[i].Status == "configured" {
			return &channels[i]
		}
	}
	for i := range channels {
		if channels[i].Status == "configured" {
			return &channels[i]
		}
	}
	return nil
}

// SendAgentMessage applies consent, channel, cap and approval rules to an
// outbound message requested by an agent. It either queues a message.send job
// (execute_auto agents) or parks the message in the human approval queue.
func (s *Service) SendAgentMessage(ctx context.Context, req tools.AgentMessageRequest) (tools.AgentMessageResult, error) {
	if _, err := store.OrgIDFrom(ctx); err != nil {
		return tools.AgentMessageResult{}, errors.New("no organization context")
	}
	body := strings.TrimSpace(req.Body)
	if body == "" {
		return tools.AgentMessageResult{}, errors.New("message body is required")
	}

	// ── Resolve the recipient contact ───────────────────────────────────────
	var contact *store.Contact
	if parsed, err := uuid.Parse(strings.TrimSpace(req.To)); err == nil {
		contact, err = s.st.GetContact(ctx, parsed)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return tools.AgentMessageResult{}, fmt.Errorf("no contact found with id %s", req.To)
			}
			return tools.AgentMessageResult{}, err
		}
	} else {
		phone := store.NormalizePhone(req.To)
		if len(phone) < 7 {
			return tools.AgentMessageResult{}, fmt.Errorf("%q is not a valid phone number or contact id", req.To)
		}
		var err error
		contact, err = s.st.FindContactByPhone(ctx, phone)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return tools.AgentMessageResult{}, fmt.Errorf("no contact found for %s — add the contact in Contacts first", phone)
			}
			return tools.AgentMessageResult{}, err
		}
	}
	if !contact.IsActive {
		return tools.AgentMessageResult{}, fmt.Errorf("contact %s is inactive", contact.Phone)
	}
	if contact.ConsentStatus == "unsubscribed" {
		return tools.AgentMessageResult{}, fmt.Errorf("contact %s has opted out (unsubscribed) and cannot be messaged", contact.Phone)
	}
	if contact.ConsentStatus != "subscribed" {
		return tools.AgentMessageResult{}, fmt.Errorf("contact %s has consent status %q; only subscribed contacts can be messaged", contact.Phone, contact.ConsentStatus)
	}

	// ── Resolve channel + platform ──────────────────────────────────────────
	channels, err := s.st.ListChannelConnections(ctx)
	if err != nil {
		return tools.AgentMessageResult{}, err
	}
	fallback := defaultConfiguredChannel(channels)
	contactID, _ := uuid.Parse(contact.ID)

	var latest *store.Conversation
	if conv, cerr := s.st.LatestConversationForContact(ctx, contactID); cerr == nil {
		latest = conv
	}

	platform := ""
	var channel *store.ChannelConnection
	if latest != nil {
		platform = latest.Platform
		if latest.ChannelConnectionID != "" {
			for i := range channels {
				if channels[i].ID == latest.ChannelConnectionID && channels[i].Status == "configured" {
					channel = &channels[i]
					break
				}
			}
		}
	}
	if channel == nil {
		if fallback == nil {
			return tools.AgentMessageResult{}, errors.New("no messaging channel is configured — connect SMS / iMessage on the Command Centre first")
		}
		channel = fallback
		if platform == "" || !channelSupports(channel, platform) {
			platform = preferredPlatform(channel)
		}
	}
	if !platformAllowed(platform, req.AllowedChannels) {
		allowed := "none"
		if len(req.AllowedChannels) > 0 {
			allowed = strings.Join(req.AllowedChannels, ", ")
		}
		return tools.AgentMessageResult{}, fmt.Errorf("channel %q is not allowed by this agent's guardrails (allowed channels: %s); add \"sms\" to the agent's allowed channels to send SMS/iMessage", transportChannel(platform), allowed)
	}

	// ── Daily action cap ────────────────────────────────────────────────────
	if req.MaxActionsPerDay > 0 {
		count, cerr := s.st.CountAgentOutboundSince(ctx, req.AgentID, time.Now().Add(-24*time.Hour))
		if cerr != nil {
			return tools.AgentMessageResult{}, cerr
		}
		if count >= req.MaxActionsPerDay {
			return tools.AgentMessageResult{}, fmt.Errorf("daily action cap reached (%d messages in the last 24h for this agent)", req.MaxActionsPerDay)
		}
	}

	// ── Conversation + draft message ────────────────────────────────────────
	channelUUID, _ := uuid.Parse(channel.ID)
	conv, err := s.st.FindOrCreateConversation(ctx, store.ConversationUpsert{
		ContactID: contactID, ChannelConnectionID: &channelUUID, Platform: platform,
	})
	if err != nil {
		return tools.AgentMessageResult{}, err
	}

	requireApproval := req.RequireApproval || s.effectiveAutonomy(req) != "execute_auto"
	msgStatus := "queued"
	if requireApproval {
		msgStatus = "awaiting_approval"
	}
	message, err := s.st.InsertMessage(ctx, store.Message{
		ConversationID: conv.ID, ContactID: contact.ID, ChannelConnectionID: channel.ID,
		Direction: "outbound", Status: msgStatus, Body: body, Platform: platform,
		FromHandle: channel.DefaultSenderID, ToHandle: contact.Phone,
		AgentID: req.AgentID.String(), TraceID: req.TraceID,
	})
	if err != nil {
		return tools.AgentMessageResult{}, err
	}

	if requireApproval {
		reason := "Agent autonomy is " + s.effectiveAutonomy(req) + " (not execute_auto)"
		if req.RequireApproval {
			reason = "Agent guardrails require human approval"
		}
		approval, aerr := s.st.CreateApproval(ctx, store.MessageApproval{
			ConversationID: conv.ID, ContactID: contact.ID, ChannelConnectionID: channel.ID,
			AgentID: req.AgentID.String(), TraceID: req.TraceID, ToHandle: contact.Phone,
			Platform: platform, Body: body, Reason: reason, MessageID: message.ID,
		})
		if aerr != nil {
			return tools.AgentMessageResult{}, aerr
		}
		return tools.AgentMessageResult{
			Status: "awaiting_approval", MessageID: message.ID, ApprovalID: approval.ID,
			To: contact.Phone, Platform: platform,
			Detail: "Message is awaiting human approval. An operator must approve or reject it in Approvals before it is sent.",
		}, nil
	}

	job, jerr := s.st.EnqueueJob(ctx, store.JobKindMessageSend, map[string]any{"message_id": message.ID}, 5)
	if jerr != nil {
		_ = s.st.MarkMessageFailed(ctx, uuid.MustParse(message.ID), "could not queue message: "+jerr.Error())
		return tools.AgentMessageResult{}, jerr
	}
	return tools.AgentMessageResult{
		Status: "queued", MessageID: message.ID, To: contact.Phone, Platform: platform,
		Detail: fmt.Sprintf("Message queued for sending (job %s). The worker will deliver it through %s.", job.ID, channel.Name),
	}, nil
}

func (s *Service) effectiveAutonomy(req tools.AgentMessageRequest) string {
	if strings.TrimSpace(req.Autonomy) != "" {
		return req.Autonomy
	}
	return "suggest"
}

func channelSupports(channel *store.ChannelConnection, platform string) bool {
	for _, cap := range channel.Capabilities {
		if cap == platform {
			return true
		}
	}
	// SMS and iMessage are both phone messaging; a channel with either can
	// carry the other platform name as a fallback.
	if platform == "imessage" || platform == "sms" {
		for _, cap := range channel.Capabilities {
			if cap == "imessage" || cap == "sms" {
				return true
			}
		}
	}
	return false
}

// QueueManualMessage sends a human-authored reply in an existing conversation
// immediately (no agent approval gate), still respecting opt-out and channel
// availability. Used by the inbox reply box.
func (s *Service) QueueManualMessage(ctx context.Context, conv *store.Conversation, body string, actorID uuid.UUID) (*store.Message, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return nil, errors.New("message body is required")
	}
	if len(body) > 4000 {
		return nil, errors.New("message body is too long (max 4000 characters)")
	}
	contactUUID, err := uuid.Parse(conv.ContactID)
	if err != nil {
		return nil, errors.New("conversation contact is invalid")
	}
	contact, err := s.st.GetContact(ctx, contactUUID)
	if err != nil {
		return nil, err
	}
	if contact.ConsentStatus == "unsubscribed" {
		return nil, errors.New("the contact has opted out (unsubscribed) and cannot be messaged")
	}
	channelUUID, err := uuid.Parse(conv.ChannelConnectionID)
	if err != nil {
		return nil, errors.New("this conversation has no messaging channel; connect one in Connect SMS / iMessage")
	}
	channel, err := s.st.GetChannelConnection(ctx, channelUUID)
	if err != nil {
		return nil, errors.New("the channel for this conversation no longer exists")
	}
	if channel.Status != "configured" {
		return nil, errors.New("the channel for this conversation is disabled")
	}
	message, err := s.st.InsertMessage(ctx, store.Message{
		ConversationID: conv.ID, ContactID: conv.ContactID, ChannelConnectionID: conv.ChannelConnectionID,
		Direction: "outbound", Status: "queued", Body: body, Platform: conv.Platform,
		FromHandle: channel.DefaultSenderID, ToHandle: contact.Phone,
	})
	if err != nil {
		return nil, err
	}
	if _, err := s.st.EnqueueJob(ctx, store.JobKindMessageSend, map[string]any{"message_id": message.ID}, 5); err != nil {
		_ = s.st.MarkMessageFailed(ctx, uuid.MustParse(message.ID), "could not queue message: "+err.Error())
		return nil, err
	}
	log.Printf("[messaging] manual message %s queued in conversation %s", message.ID, conv.ID)
	return message, nil
}

// PlaybookMessageInput describes a message sent by a playbook step.
type PlaybookMessageInput struct {
	ContactID        string
	ConversationID   string
	Body             string
	ApprovalRequired bool
	RunID            string
}

// QueuePlaybookMessage sends a playbook-authored message to a contact. When
// ApprovalRequired is true the message waits in the approval queue; otherwise
// it is queued for immediate delivery. Consent, opt-out and channel rules are
// still enforced.
func (s *Service) QueuePlaybookMessage(ctx context.Context, in PlaybookMessageInput) (*store.Message, string, error) {
	if _, err := store.OrgIDFrom(ctx); err != nil {
		return nil, "", errors.New("no organization context")
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return nil, "", errors.New("message body is required")
	}
	if len(body) > 4000 {
		return nil, "", errors.New("message body is too long (max 4000 characters)")
	}
	contactUUID, err := uuid.Parse(strings.TrimSpace(in.ContactID))
	if err != nil {
		return nil, "", errors.New("a contact is required to send a playbook message")
	}
	contact, err := s.st.GetContact(ctx, contactUUID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, "", errors.New("contact not found")
		}
		return nil, "", err
	}
	if contact.ConsentStatus == "unsubscribed" {
		return nil, "", fmt.Errorf("contact %s has opted out (unsubscribed) and cannot be messaged", contact.Phone)
	}
	if contact.ConsentStatus != "subscribed" {
		return nil, "", fmt.Errorf("contact %s has consent status %q; only subscribed contacts can be messaged", contact.Phone, contact.ConsentStatus)
	}
	channels, err := s.st.ListChannelConnections(ctx)
	if err != nil {
		return nil, "", err
	}
	fallback := defaultConfiguredChannel(channels)
	var conv *store.Conversation
	if id, perr := uuid.Parse(strings.TrimSpace(in.ConversationID)); perr == nil {
		if c, cerr := s.st.GetConversation(ctx, id); cerr == nil {
			conv = c
		}
	}
	if conv == nil {
		if latest, lerr := s.st.LatestConversationForContact(ctx, contactUUID); lerr == nil {
			conv = latest
		}
	}
	var channel *store.ChannelConnection
	platform := ""
	if conv != nil {
		platform = conv.Platform
		if conv.ChannelConnectionID != "" {
			for i := range channels {
				if channels[i].ID == conv.ChannelConnectionID && channels[i].Status == "configured" {
					channel = &channels[i]
					break
				}
			}
		}
	}
	if channel == nil {
		if fallback == nil {
			return nil, "", errors.New("no messaging channel is configured — connect SMS / iMessage on the Command Centre first")
		}
		channel = fallback
		if platform == "" || !channelSupports(channel, platform) {
			platform = preferredPlatform(channel)
		}
	}
	channelUUID, _ := uuid.Parse(channel.ID)
	conv, err = s.st.FindOrCreateConversation(ctx, store.ConversationUpsert{
		ContactID: contactUUID, ChannelConnectionID: &channelUUID, Platform: platform,
	})
	if err != nil {
		return nil, "", err
	}
	status := "queued"
	if in.ApprovalRequired {
		status = "awaiting_approval"
	}
	message, err := s.st.InsertMessage(ctx, store.Message{
		ConversationID: conv.ID, ContactID: contact.ID, ChannelConnectionID: channel.ID,
		Direction: "outbound", Status: status, Body: body, Platform: platform,
		FromHandle: channel.DefaultSenderID, ToHandle: contact.Phone,
	})
	if err != nil {
		return nil, "", err
	}
	if in.ApprovalRequired {
		approval, aerr := s.st.CreateApproval(ctx, store.MessageApproval{
			ConversationID: conv.ID, ContactID: contact.ID, ChannelConnectionID: channel.ID,
			ToHandle: contact.Phone, Platform: platform, Body: body,
			Reason: "Playbook step requires human approval", MessageID: message.ID,
		})
		if aerr != nil {
			return nil, "", aerr
		}
		return message, approval.ID, nil
	}
	if _, jerr := s.st.EnqueueJob(ctx, store.JobKindMessageSend, map[string]any{"message_id": message.ID}, 5); jerr != nil {
		_ = s.st.MarkMessageFailed(ctx, uuid.MustParse(message.ID), "could not queue message: "+jerr.Error())
		return nil, "", jerr
	}
	return message, "", nil
}
