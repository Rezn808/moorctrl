package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

var (
	// ErrContactExists is returned when the organization already has a contact
	// with the same normalized phone number.
	ErrContactExists = errors.New("a contact with this phone number already exists")
	// ErrApprovalNotPending is returned when deciding an approval that is no
	// longer pending.
	ErrApprovalNotPending = errors.New("approval is no longer pending")
)

// NormalizePhone keeps digits and a leading plus sign so numbers can be
// matched consistently (for example "+1 (555) 000-1111" -> "+15550001111").
func NormalizePhone(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && b.Len() == 0:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ── Contacts ────────────────────────────────────────────────────────────────

// Contact is one messaging recipient scoped to an organization.
type Contact struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Phone         string     `json:"phone"`
	Email         string     `json:"email"`
	Tags          []string   `json:"tags"`
	Notes         string     `json:"notes"`
	ConsentStatus string     `json:"consent_status"`
	ConsentSource string     `json:"consent_source"`
	ConsentAt     *time.Time `json:"consent_at"`
	Timezone      string     `json:"timezone"`
	IsActive      bool       `json:"is_active"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

const contactColumns = `id::text, name, phone, email, tags, notes, consent_status, consent_source, consent_at, timezone, is_active, created_at, updated_at`

func scanContact(row interface{ Scan(dest ...any) error }) (*Contact, error) {
	var c Contact
	var tagsRaw []byte
	var consentAt sql.NullTime
	if err := row.Scan(&c.ID, &c.Name, &c.Phone, &c.Email, &tagsRaw, &c.Notes, &c.ConsentStatus,
		&c.ConsentSource, &consentAt, &c.Timezone, &c.IsActive, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	c.Tags = []string{}
	if len(tagsRaw) > 0 {
		_ = json.Unmarshal(tagsRaw, &c.Tags)
		if c.Tags == nil {
			c.Tags = []string{}
		}
	}
	if consentAt.Valid {
		t := consentAt.Time
		c.ConsentAt = &t
	}
	return &c, nil
}

func mapContactUniqueErr(err error) error {
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			return ErrContactExists
		}
	}
	return err
}

// ListContacts returns contacts ordered by name, optionally filtered by a
// keyword over name, phone and email.
func (s *Store) ListContacts(ctx context.Context, query string, limit int) ([]Contact, error) {
	org, err := OrgIDFrom(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	like := "%" + escapeLike(strings.TrimSpace(query)) + "%"
	rows, err := s.DB.QueryContext(ctx, `SELECT `+contactColumns+` FROM agent_contacts
		WHERE org_id = $1 AND ($2 = '%%' OR name ILIKE $2 OR phone ILIKE $2 OR email ILIKE $2 OR notes ILIKE $2)
		ORDER BY lower(name), phone LIMIT $3`, org, like, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Contact{}
	for rows.Next() {
		c, err := scanContact(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func escapeLike(v string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(v)
}

// GetContact loads one contact in the organization.
func (s *Store) GetContact(ctx context.Context, id uuid.UUID) (*Contact, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	row := s.DB.QueryRowContext(ctx, `SELECT `+contactColumns+` FROM agent_contacts WHERE id = $1 AND org_id = $2`, id, org)
	c, err := scanContact(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

// FindContactByPhone loads a contact by phone (normalized) in the organization.
func (s *Store) FindContactByPhone(ctx context.Context, phone string) (*Contact, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	row := s.DB.QueryRowContext(ctx, `SELECT `+contactColumns+` FROM agent_contacts WHERE org_id = $1 AND phone = $2`, org, NormalizePhone(phone))
	c, err := scanContact(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

// CreateContact inserts a contact. Phone numbers are normalized before storage.
func (s *Store) CreateContact(ctx context.Context, c Contact) (*Contact, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	c.Phone = NormalizePhone(c.Phone)
	tags := c.Tags
	if tags == nil {
		tags = []string{}
	}
	tagsJSON, _ := json.Marshal(tags)
	if c.ConsentStatus == "" {
		c.ConsentStatus = "subscribed"
	}
	row := s.DB.QueryRowContext(ctx, `INSERT INTO agent_contacts
		(org_id, name, phone, email, tags, notes, consent_status, consent_source, consent_at, timezone, is_active)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6,$7,$8, CASE WHEN $7 = 'subscribed' AND $8 <> '' THEN NOW() ELSE NULL END, $9, TRUE)
		RETURNING `+contactColumns,
		org, c.Name, c.Phone, c.Email, string(tagsJSON), c.Notes, c.ConsentStatus, c.ConsentSource, c.Timezone)
	created, err := scanContact(row)
	if err != nil {
		return nil, mapContactUniqueErr(err)
	}
	return created, nil
}

// ContactUpdate carries editable contact fields.
type ContactUpdate struct {
	Name          string
	Phone         string
	Email         string
	Tags          []string
	Notes         string
	ConsentStatus string
	ConsentSource string
	Timezone      string
	IsActive      bool
}

// UpdateContact replaces the editable contact fields.
func (s *Store) UpdateContact(ctx context.Context, id uuid.UUID, u ContactUpdate) (*Contact, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	tags := u.Tags
	if tags == nil {
		tags = []string{}
	}
	tagsJSON, _ := json.Marshal(tags)
	row := s.DB.QueryRowContext(ctx, `UPDATE agent_contacts SET
		name=$3, phone=$4, email=$5, tags=$6::jsonb, notes=$7, consent_status=$8, consent_source=$9,
		consent_at = CASE WHEN $8 = 'subscribed' AND consent_status <> 'subscribed' THEN NOW() ELSE consent_at END,
		timezone=$10, is_active=$11, updated_at=NOW()
		WHERE id=$1 AND org_id=$2 RETURNING `+contactColumns,
		id, org, u.Name, NormalizePhone(u.Phone), u.Email, string(tagsJSON), u.Notes, u.ConsentStatus, u.ConsentSource, u.Timezone, u.IsActive)
	updated, err := scanContact(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, mapContactUniqueErr(err)
	}
	return updated, nil
}

// DeleteContact removes a contact (and its conversations and messages).
func (s *Store) DeleteContact(ctx context.Context, id uuid.UUID) error {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return oerr
	}
	res, err := s.DB.ExecContext(ctx, `DELETE FROM agent_contacts WHERE id=$1 AND org_id=$2`, id, org)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ── Conversations ───────────────────────────────────────────────────────────

// Conversation is a message thread between one contact and the organization.
type Conversation struct {
	ID                   string     `json:"id"`
	ContactID            string     `json:"contact_id"`
	ContactName          string     `json:"contact_name"`
	ContactPhone         string     `json:"contact_phone"`
	ChannelConnectionID  string     `json:"channel_connection_id"`
	ChannelName          string     `json:"channel_name"`
	Platform             string     `json:"platform"`
	ExternalSpaceID      string     `json:"external_space_id"`
	ProviderSenderID     string     `json:"provider_sender_id"`
	Status               string     `json:"status"`
	AutomationPaused     bool       `json:"automation_paused"`
	LastMessageAt        *time.Time `json:"last_message_at"`
	LastInboundAt        *time.Time `json:"last_inbound_at"`
	LastMessagePreview   string     `json:"last_message_preview"`
	LastMessageDirection string     `json:"last_message_direction"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

const conversationSelect = `SELECT c.id::text, c.contact_id::text, ct.name, ct.phone,
	COALESCE(c.channel_connection_id::text, ''), COALESCE(ch.name, ''),
	c.platform, c.external_space_id, c.provider_sender_id, c.status, c.automation_paused,
	c.last_message_at, c.last_inbound_at, COALESCE(m.body, ''), COALESCE(m.direction, ''),
	c.created_at, c.updated_at
	FROM agent_conversations c
	JOIN agent_contacts ct ON ct.id = c.contact_id
	LEFT JOIN agent_channel_connections ch ON ch.id = c.channel_connection_id
	LEFT JOIN LATERAL (
		SELECT body, direction FROM agent_messages WHERE conversation_id = c.id ORDER BY created_at DESC, id DESC LIMIT 1
	) m ON TRUE`

func scanConversation(row interface{ Scan(dest ...any) error }) (*Conversation, error) {
	var c Conversation
	var lastMsg, lastIn sql.NullTime
	if err := row.Scan(&c.ID, &c.ContactID, &c.ContactName, &c.ContactPhone,
		&c.ChannelConnectionID, &c.ChannelName, &c.Platform, &c.ExternalSpaceID, &c.ProviderSenderID,
		&c.Status, &c.AutomationPaused, &lastMsg, &lastIn,
		&c.LastMessagePreview, &c.LastMessageDirection, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	if lastMsg.Valid {
		t := lastMsg.Time
		c.LastMessageAt = &t
	}
	if lastIn.Valid {
		t := lastIn.Time
		c.LastInboundAt = &t
	}
	if len(c.LastMessagePreview) > 240 {
		c.LastMessagePreview = c.LastMessagePreview[:240] + "…"
	}
	return &c, nil
}

// ListConversations returns conversations ordered by latest activity.
func (s *Store) ListConversations(ctx context.Context, limit int) ([]Conversation, error) {
	org, err := OrgIDFrom(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, conversationSelect+`
		WHERE c.org_id = $1
		ORDER BY c.last_message_at DESC NULLS LAST, c.created_at DESC LIMIT $2`, org, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Conversation{}
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// GetConversation loads one conversation in the organization.
func (s *Store) GetConversation(ctx context.Context, id uuid.UUID) (*Conversation, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	row := s.DB.QueryRowContext(ctx, conversationSelect+` WHERE c.id = $1 AND c.org_id = $2`, id, org)
	c, err := scanConversation(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

// LatestConversationForContact returns the most recent conversation for a
// contact, or ErrNotFound when the contact has never been messaged.
func (s *Store) LatestConversationForContact(ctx context.Context, contactID uuid.UUID) (*Conversation, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	row := s.DB.QueryRowContext(ctx, conversationSelect+`
		WHERE c.org_id = $1 AND c.contact_id = $2
		ORDER BY c.last_message_at DESC NULLS LAST, c.created_at DESC LIMIT 1`, org, contactID)
	c, err := scanConversation(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

// ConversationUpsert describes the lookup/create inputs for a thread.
type ConversationUpsert struct {
	ContactID           uuid.UUID
	ChannelConnectionID *uuid.UUID
	Platform            string
	ExternalSpaceID     string
	ProviderSenderID    string
}

// FindOrCreateConversation reuses the latest conversation for a contact on the
// same channel/platform, filling in the provider space/sender ids when known.
func (s *Store) FindOrCreateConversation(ctx context.Context, in ConversationUpsert) (*Conversation, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var existingID string
	err = tx.QueryRowContext(ctx, `SELECT id::text FROM agent_conversations
		WHERE org_id=$1 AND contact_id=$2 AND platform=$3 AND channel_connection_id IS NOT DISTINCT FROM $4
		ORDER BY last_message_at DESC NULLS LAST, created_at DESC LIMIT 1`,
		org, in.ContactID, in.Platform, uuidArg(derefUUID(in.ChannelConnectionID))).Scan(&existingID)
	var convID string
	if err == nil {
		convID = existingID
		if _, uerr := tx.ExecContext(ctx, `UPDATE agent_conversations SET
			external_space_id = CASE WHEN $3 <> '' THEN $3 ELSE external_space_id END,
			provider_sender_id = CASE WHEN $4 <> '' THEN $4 ELSE provider_sender_id END,
			updated_at = updated_at
			WHERE id=$1 AND org_id=$2`, convID, org, in.ExternalSpaceID, in.ProviderSenderID); uerr != nil {
			return nil, uerr
		}
	} else if !IsNoRows(err) {
		return nil, err
	} else {
		if err := tx.QueryRowContext(ctx, `INSERT INTO agent_conversations
			(org_id, contact_id, channel_connection_id, platform, external_space_id, provider_sender_id)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id::text`,
			org, in.ContactID, uuidArg(derefUUID(in.ChannelConnectionID)), in.Platform, in.ExternalSpaceID, in.ProviderSenderID).Scan(&convID); err != nil {
			return nil, err
		}
	}
	row := tx.QueryRowContext(ctx, conversationSelect+` WHERE c.id = $1 AND c.org_id = $2`, convID, org)
	conv, err := scanConversation(row)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return conv, nil
}

func derefUUID(p *uuid.UUID) uuid.UUID {
	if p == nil {
		return uuid.Nil
	}
	return *p
}

// UpdateConversationChanges sets the conversation status and/or automation flag.
func (s *Store) UpdateConversationChanges(ctx context.Context, id uuid.UUID, status *string, automationPaused *bool) (*Conversation, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE agent_conversations SET
		status = COALESCE($3, status),
		automation_paused = COALESCE($4, automation_paused),
		updated_at = NOW()
		WHERE id=$1 AND org_id=$2`, id, org, nullStringPtr(status), nullBoolPtr(automationPaused)); err != nil {
		return nil, err
	}
	return s.GetConversation(ctx, id)
}

func nullStringPtr(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullBoolPtr(v *bool) any {
	if v == nil {
		return nil
	}
	return *v
}

// ── Messages ────────────────────────────────────────────────────────────────

// Message is one inbound or outbound message in a conversation.
type Message struct {
	ID                  string     `json:"id"`
	ConversationID      string     `json:"conversation_id"`
	ContactID           string     `json:"contact_id"`
	ChannelConnectionID string     `json:"channel_connection_id"`
	Direction           string     `json:"direction"`
	Status              string     `json:"status"`
	Body                string     `json:"body"`
	Platform            string     `json:"platform"`
	ProviderMessageID   string     `json:"provider_message_id"`
	FromHandle          string     `json:"from_handle"`
	ToHandle            string     `json:"to_handle"`
	AgentID             string     `json:"agent_id"`
	AgentName           string     `json:"agent_name"`
	TraceID             string     `json:"trace_id"`
	ApprovalID          string     `json:"approval_id"`
	Error               string     `json:"error"`
	SentAt              *time.Time `json:"sent_at"`
	DeliveredAt         *time.Time `json:"delivered_at"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

const messageSelect = `SELECT m.id::text, m.conversation_id::text, COALESCE(m.contact_id::text, ''),
	COALESCE(m.channel_connection_id::text, ''), m.direction, m.status, m.body, m.platform,
	m.provider_message_id, m.from_handle, m.to_handle, COALESCE(m.agent_id::text, ''), COALESCE(a.name, ''),
	m.trace_id, COALESCE(m.approval_id::text, ''), m.error, m.sent_at, m.delivered_at, m.created_at, m.updated_at
	FROM agent_messages m
	LEFT JOIN agent_definitions a ON a.id = m.agent_id`

func scanMessage(row interface{ Scan(dest ...any) error }) (*Message, error) {
	var m Message
	var sentAt, deliveredAt sql.NullTime
	if err := row.Scan(&m.ID, &m.ConversationID, &m.ContactID, &m.ChannelConnectionID, &m.Direction, &m.Status,
		&m.Body, &m.Platform, &m.ProviderMessageID, &m.FromHandle, &m.ToHandle, &m.AgentID, &m.AgentName,
		&m.TraceID, &m.ApprovalID, &m.Error, &sentAt, &deliveredAt, &m.CreatedAt, &m.UpdatedAt); err != nil {
		return nil, err
	}
	if sentAt.Valid {
		t := sentAt.Time
		m.SentAt = &t
	}
	if deliveredAt.Valid {
		t := deliveredAt.Time
		m.DeliveredAt = &t
	}
	return &m, nil
}

// InsertMessage stores a message and touches the conversation's activity time.
func (s *Store) InsertMessage(ctx context.Context, m Message) (*Message, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	if m.Status == "" {
		if m.Direction == "inbound" {
			m.Status = "received"
		} else {
			m.Status = "queued"
		}
	}
	if m.Platform == "" {
		m.Platform = "sms"
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var id string
	if err := tx.QueryRowContext(ctx, `INSERT INTO agent_messages
		(org_id, conversation_id, contact_id, channel_connection_id, direction, status, body, platform,
		 provider_message_id, from_handle, to_handle, agent_id, trace_id, approval_id, error)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING id::text`,
		org, m.ConversationID, uuidArg(uuidOrNil(m.ContactID)), uuidArg(uuidOrNil(m.ChannelConnectionID)),
		m.Direction, m.Status, m.Body, m.Platform, m.ProviderMessageID, m.FromHandle, m.ToHandle,
		uuidArg(uuidOrNil(m.AgentID)), m.TraceID, uuidArg(uuidOrNil(m.ApprovalID)), m.Error).Scan(&id); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE agent_conversations SET
		last_message_at = NOW(),
		last_inbound_at = CASE WHEN $3 = 'inbound' THEN NOW() ELSE last_inbound_at END,
		updated_at = NOW() WHERE id = $1 AND org_id = $2`, m.ConversationID, org, m.Direction); err != nil {
		return nil, err
	}
	row := tx.QueryRowContext(ctx, messageSelect+` WHERE m.id = $1 AND m.org_id = $2`, id, org)
	created, err := scanMessage(row)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return created, nil
}

func uuidOrNil(raw string) uuid.UUID {
	parsed, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return uuid.Nil
	}
	return parsed
}

// ListMessages returns the messages of one conversation in chronological order.
func (s *Store) ListMessages(ctx context.Context, conversationID uuid.UUID, limit int) ([]Message, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.DB.QueryContext(ctx, messageSelect+`
		WHERE m.org_id = $1 AND m.conversation_id = $2
		ORDER BY m.created_at ASC, m.id ASC LIMIT $3`, org, conversationID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

// GetMessage loads one message in the organization.
func (s *Store) GetMessage(ctx context.Context, id uuid.UUID) (*Message, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	row := s.DB.QueryRowContext(ctx, messageSelect+` WHERE m.id = $1 AND m.org_id = $2`, id, org)
	m, err := scanMessage(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return m, nil
}

// MarkMessageSending moves a queued or previously failed message into sending.
func (s *Store) MarkMessageSending(ctx context.Context, id uuid.UUID) error {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return oerr
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE agent_messages SET status='sending', error='', updated_at=NOW()
		WHERE id=$1 AND org_id=$2 AND status IN ('queued', 'failed')`, id, org)
	return err
}

// MarkMessageSent records successful delivery to the provider and completes the
// matching approval (if any).
func (s *Store) MarkMessageSent(ctx context.Context, id uuid.UUID, providerMessageID string) error {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return oerr
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE agent_messages SET status='sent', provider_message_id=$3,
		sent_at=NOW(), error='', updated_at=NOW() WHERE id=$1 AND org_id=$2`, id, org, truncateString(providerMessageID, 200)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE agent_message_approvals SET status='sent', updated_at=NOW()
		WHERE org_id=$1 AND message_id=$2 AND status='approved'`, org, id); err != nil {
		return err
	}
	return tx.Commit()
}

// MarkMessageFailed records a send failure.
func (s *Store) MarkMessageFailed(ctx context.Context, id uuid.UUID, errText string) error {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return oerr
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE agent_messages SET status='failed', error=$3, updated_at=NOW()
		WHERE id=$1 AND org_id=$2 AND status IN ('sending', 'queued')`, id, org, truncateString(errText, 1000)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE agent_message_approvals SET status='failed', updated_at=NOW()
		WHERE org_id=$1 AND message_id=$2 AND status='approved'`, org, id); err != nil {
		return err
	}
	return tx.Commit()
}

// CountAgentOutboundSince counts outbound messages created by an agent since a
// point in time (used to enforce the daily action cap).
func (s *Store) CountAgentOutboundSince(ctx context.Context, agentID uuid.UUID, since time.Time) (int, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return 0, oerr
	}
	var count int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_messages
		WHERE org_id=$1 AND agent_id=$2 AND direction='outbound'
		  AND status NOT IN ('rejected', 'cancelled', 'failed') AND created_at >= $3`, org, agentID, since).Scan(&count)
	return count, err
}

// ── Approvals ───────────────────────────────────────────────────────────────

// MessageApproval is a pending or decided outbound-message approval.
type MessageApproval struct {
	ID                  string     `json:"id"`
	ConversationID      string     `json:"conversation_id"`
	ContactID           string     `json:"contact_id"`
	ContactName         string     `json:"contact_name"`
	ContactPhone        string     `json:"contact_phone"`
	ChannelConnectionID string     `json:"channel_connection_id"`
	AgentID             string     `json:"agent_id"`
	AgentName           string     `json:"agent_name"`
	TraceID             string     `json:"trace_id"`
	ToHandle            string     `json:"to_handle"`
	Platform            string     `json:"platform"`
	Body                string     `json:"body"`
	Status              string     `json:"status"`
	Reason              string     `json:"reason"`
	MessageID           string     `json:"message_id"`
	DecidedBy           string     `json:"decided_by"`
	DecidedAt           *time.Time `json:"decided_at"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

const approvalSelect = `SELECT ap.id::text, COALESCE(ap.conversation_id::text, ''), COALESCE(ap.contact_id::text, ''),
	COALESCE(ct.name, ''), COALESCE(ct.phone, ''), COALESCE(ap.channel_connection_id::text, ''),
	COALESCE(ap.agent_id::text, ''), COALESCE(a.name, ''), ap.trace_id, ap.to_handle, ap.platform, ap.body,
	ap.status, ap.reason, COALESCE(ap.message_id::text, ''), COALESCE(ap.decided_by::text, ''), ap.decided_at,
	ap.created_at, ap.updated_at
	FROM agent_message_approvals ap
	LEFT JOIN agent_contacts ct ON ct.id = ap.contact_id
	LEFT JOIN agent_definitions a ON a.id = ap.agent_id`

func scanApproval(row interface{ Scan(dest ...any) error }) (*MessageApproval, error) {
	var a MessageApproval
	var decidedAt sql.NullTime
	if err := row.Scan(&a.ID, &a.ConversationID, &a.ContactID, &a.ContactName, &a.ContactPhone,
		&a.ChannelConnectionID, &a.AgentID, &a.AgentName, &a.TraceID, &a.ToHandle, &a.Platform, &a.Body,
		&a.Status, &a.Reason, &a.MessageID, &a.DecidedBy, &decidedAt, &a.CreatedAt, &a.UpdatedAt); err != nil {
		return nil, err
	}
	if decidedAt.Valid {
		t := decidedAt.Time
		a.DecidedAt = &t
	}
	return &a, nil
}

// CreateApproval inserts a pending approval and links it to the draft message.
func (s *Store) CreateApproval(ctx context.Context, a MessageApproval) (*MessageApproval, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var id string
	if err := tx.QueryRowContext(ctx, `INSERT INTO agent_message_approvals
		(org_id, conversation_id, contact_id, channel_connection_id, agent_id, trace_id, to_handle, platform, body, status, reason, message_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending',$10,$11) RETURNING id::text`,
		org, uuidArg(uuidOrNil(a.ConversationID)), uuidArg(uuidOrNil(a.ContactID)), uuidArg(uuidOrNil(a.ChannelConnectionID)),
		uuidArg(uuidOrNil(a.AgentID)), a.TraceID, a.ToHandle, a.Platform, a.Body, truncateString(a.Reason, 500), uuidArg(uuidOrNil(a.MessageID))).Scan(&id); err != nil {
		return nil, err
	}
	if a.MessageID != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE agent_messages SET approval_id=$3, updated_at=NOW() WHERE id=$1 AND org_id=$2`,
			a.MessageID, org, id); err != nil {
			return nil, err
		}
	}
	row := tx.QueryRowContext(ctx, approvalSelect+` WHERE ap.id = $1 AND ap.org_id = $2`, id, org)
	created, err := scanApproval(row)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return created, nil
}

// ListApprovals returns approvals newest first, optionally filtered by status.
func (s *Store) ListApprovals(ctx context.Context, status string, limit int) ([]MessageApproval, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, approvalSelect+`
		WHERE ap.org_id = $1 AND ($2 = '' OR ap.status = $2)
		ORDER BY CASE WHEN ap.status = 'pending' THEN 0 ELSE 1 END, ap.created_at DESC, ap.id DESC LIMIT $3`, org, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MessageApproval{}
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// GetApproval loads one approval in the organization.
func (s *Store) GetApproval(ctx context.Context, id uuid.UUID) (*MessageApproval, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	row := s.DB.QueryRowContext(ctx, approvalSelect+` WHERE ap.id = $1 AND ap.org_id = $2`, id, org)
	a, err := scanApproval(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return a, nil
}

// DecideApproval approves or rejects a pending approval. Approving moves the
// linked message to queued (optionally with edited text); rejecting marks the
// message rejected with the supplied reason.
func (s *Store) DecideApproval(ctx context.Context, id uuid.UUID, approve bool, decidedBy uuid.UUID, newBody, reason string) (*MessageApproval, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var status, body, messageID string
	err = tx.QueryRowContext(ctx, `SELECT status, body, COALESCE(message_id::text, '') FROM agent_message_approvals
		WHERE id=$1 AND org_id=$2 FOR UPDATE`, id, org).Scan(&status, &body, &messageID)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if status != "pending" {
		return nil, ErrApprovalNotPending
	}
	if approve {
		nextBody := strings.TrimSpace(newBody)
		if nextBody == "" {
			nextBody = body
		}
		if len(nextBody) > 8000 {
			nextBody = nextBody[:8000]
		}
		if _, err := tx.ExecContext(ctx, `UPDATE agent_message_approvals SET status='approved', body=$3,
			decided_by=$4, decided_at=NOW(), reason='', updated_at=NOW() WHERE id=$1 AND org_id=$2`,
			id, org, nextBody, uuidArg(decidedBy)); err != nil {
			return nil, err
		}
		if messageID != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE agent_messages SET body=$3, status='queued', error='', updated_at=NOW()
				WHERE id=$1 AND org_id=$2`, messageID, org, nextBody); err != nil {
				return nil, err
			}
		}
	} else {
		reason = truncateString(strings.TrimSpace(reason), 500)
		if _, err := tx.ExecContext(ctx, `UPDATE agent_message_approvals SET status='rejected', reason=$3,
			decided_by=$4, decided_at=NOW(), updated_at=NOW() WHERE id=$1 AND org_id=$2`,
			id, org, reason, uuidArg(decidedBy)); err != nil {
			return nil, err
		}
		if messageID != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE agent_messages SET status='rejected', error=$3, updated_at=NOW()
				WHERE id=$1 AND org_id=$2`, messageID, org, reason); err != nil {
				return nil, err
			}
		}
	}
	row := tx.QueryRowContext(ctx, approvalSelect+` WHERE ap.id = $1 AND ap.org_id = $2`, id, org)
	updated, err := scanApproval(row)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return updated, nil
}
