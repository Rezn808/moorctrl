package store

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/moorctl/moorctl/internal/agent/tools"
)

// ConversationTurn is one stored conversation turn.
type ConversationTurn struct {
	Role       string
	Content    string
	TokenCount int
	CreatedAt  time.Time
}

// MemoryFactView is a durable fact with storage metadata for the memory explorer.
type MemoryFactView struct {
	ID        string    `json:"id"`
	AgentID   string    `json:"agent_id"`
	Key       string    `json:"key"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AppendTurn records one conversation turn for an agent session.
func (s *Store) AppendTurn(ctx context.Context, agentID uuid.UUID, sessionID, role, content string, tokenCount int) error {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return oerr
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO agent_turns (org_id, agent_id, session_id, role, content, token_count)
		VALUES ($1,$2,$3,$4,$5,$6)`, org, agentID, sessionID, role, content, tokenCount)
	return err
}

// RecentTurns returns the newest turns for one agent session in chronological
// order (oldest first) so they can be replayed as chat history.
func (s *Store) RecentTurns(ctx context.Context, agentID uuid.UUID, sessionID string, limit int) ([]ConversationTurn, error) {
	if limit <= 0 || limit > 100 {
		limit = 12
	}
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT role, content, token_count, created_at
		FROM (
			SELECT role, content, token_count, created_at, id
			FROM agent_turns
			WHERE org_id = $4 AND agent_id = $1 AND session_id = $2
			ORDER BY created_at DESC, id DESC
			LIMIT $3
		) recent
		ORDER BY created_at ASC, id ASC`, agentID, sessionID, limit, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ConversationTurn{}
	for rows.Next() {
		var t ConversationTurn
		if err := rows.Scan(&t.Role, &t.Content, &t.TokenCount, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListFacts returns the most recently updated durable facts for an agent.
func (s *Store) ListFacts(ctx context.Context, agentID uuid.UUID, limit int) ([]tools.MemoryFact, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT memory_key, content, updated_at
		FROM agent_memories WHERE org_id = $3 AND agent_id = $1 ORDER BY updated_at DESC, memory_key LIMIT $2`, agentID, limit, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []tools.MemoryFact{}
	for rows.Next() {
		var f tools.MemoryFact
		if err := rows.Scan(&f.Key, &f.Content, &f.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

var memoryWordRe = regexp.MustCompile(`[a-z0-9][a-z0-9_-]{2,}`)

// memorySearchPatterns turns a free-text query into bounded ILIKE patterns.
// Words shorter than three characters are ignored; LIKE wildcards are escaped.
func memorySearchPatterns(query string) []string {
	seen := map[string]bool{}
	patterns := []string{}
	escaper := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	for _, word := range memoryWordRe.FindAllString(strings.ToLower(query), -1) {
		if seen[word] {
			continue
		}
		seen[word] = true
		patterns = append(patterns, "%"+escaper.Replace(word)+"%")
		if len(patterns) >= 8 {
			break
		}
	}
	return patterns
}

// SearchFacts performs a keyword search over an agent's durable facts. Queries
// without searchable keywords fall back to the most recent facts.
func (s *Store) SearchFacts(ctx context.Context, agentID uuid.UUID, query string, limit int) ([]tools.MemoryFact, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	patterns := memorySearchPatterns(query)
	if len(patterns) == 0 {
		return s.ListFacts(ctx, agentID, limit)
	}
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT memory_key, content, updated_at
		FROM agent_memories
		WHERE org_id = $4 AND agent_id = $1 AND (memory_key ILIKE ANY($2) OR content ILIKE ANY($2))
		ORDER BY updated_at DESC, memory_key LIMIT $3`, agentID, pq.Array(patterns), limit, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []tools.MemoryFact{}
	for rows.Next() {
		var f tools.MemoryFact
		if err := rows.Scan(&f.Key, &f.Content, &f.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// UpsertFact stores or replaces one durable fact for an agent.
func (s *Store) UpsertFact(ctx context.Context, agentID uuid.UUID, key, content string) error {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return oerr
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO agent_memories (org_id, agent_id, memory_key, content)
		VALUES ($4,$1,$2,$3)
		ON CONFLICT (agent_id, memory_key)
		DO UPDATE SET content = EXCLUDED.content, updated_at = NOW()`, agentID, key, content, org)
	return err
}

// ListFactsDetailed returns facts with storage metadata, optionally filtered by
// a keyword query.
func (s *Store) ListFactsDetailed(ctx context.Context, agentID uuid.UUID, query string, limit int) ([]MemoryFactView, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	patterns := memorySearchPatterns(query)
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id::text, agent_id::text, memory_key, content, created_at, updated_at
		FROM agent_memories
		WHERE org_id = $4 AND agent_id = $1
		  AND (cardinality($2::text[]) = 0 OR memory_key ILIKE ANY($2) OR content ILIKE ANY($2))
		ORDER BY updated_at DESC, memory_key LIMIT $3`, agentID, pq.Array(patterns), limit, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MemoryFactView{}
	for rows.Next() {
		var f MemoryFactView
		if err := rows.Scan(&f.ID, &f.AgentID, &f.Key, &f.Content, &f.CreatedAt, &f.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
