package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// DemoSeedKey marks that demo data has been seeded once.
const DemoSeedKey = "demo_seeded"

const demoGuardrails = `{"require_human_approval": true, "allowed_channels": [], "max_actions_per_day": 10}`

// SeedDemo inserts a small, safe starter workspace once: two read/draft-only
// agents, one team and a published starter workflow. Everything is idempotent
// and skipped if any agent already exists. Returns true when rows were created.
func (s *Store) SeedDemo(ctx context.Context) (bool, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return false, oerr
	}
	seedKey := DemoSeedKey + ":" + org.String()
	if _, seeded, err := s.GetMeta(ctx, seedKey); err != nil {
		return false, err
	} else if seeded {
		return false, nil
	}
	var agentCount int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_definitions WHERE org_id = $1`, org).Scan(&agentCount); err != nil {
		return false, err
	}
	if agentCount > 0 {
		_ = s.SetMeta(ctx, seedKey, map[string]any{"seeded": false, "reason": "agents already exist"})
		return false, nil
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	insertAgent := func(key, name, description, role, instructions string, permissions, skills []string) (string, error) {
		permsJSON, _ := json.Marshal(permissions)
		skillsJSON, _ := json.Marshal(skills)
		var id string
		err := tx.QueryRowContext(ctx, `INSERT INTO agent_definitions
			(org_id, key, name, description, role, instructions, model, status, autonomy, permissions, skills, guardrails)
			VALUES ($9,$1,$2,$3,$4,$5,'','active','draft_only',$6::jsonb,$7::jsonb,$8::jsonb)
			RETURNING id::text`,
			key, name, description, role, instructions, string(permsJSON), string(skillsJSON), demoGuardrails, org).Scan(&id)
		return id, err
	}

	analystID, err := insertAgent(
		"research-analyst", "Analyst",
		"Gathers context from memory and public web research, then summarises findings with sources.",
		"Researcher",
		"Prefer primary sources and cite URLs you fetched. If a question needs current facts you do not have, use search_web and fetch_url before answering. Store durable facts and preferences with store_memory so later runs remember them. Never claim an external action was taken.",
		[]string{"ai:memory.read", "ai:memory.write", "ai:research.web"},
		[]string{"memory.recall", "web.research", "memory.capture"},
	)
	if err != nil {
		return false, fmt.Errorf("seed research analyst: %w", err)
	}
	writerID, err := insertAgent(
		"brief-writer", "Writer",
		"Turns research and context into a clear draft for human review.",
		"Drafter",
		"Draft concise, well-structured briefs for a human reviewer. Recall stored facts about the requester with recall_memory before drafting. Separate facts from assumptions, list open questions, and never claim an external action was taken.",
		[]string{"ai:memory.read", "ai:data.read", "ai:draft.create"},
		[]string{"memory.recall", "response.draft"},
	)
	if err != nil {
		return false, fmt.Errorf("seed brief writer: %w", err)
	}

	teamPerms, _ := json.Marshal([]string{"ai:memory.read", "ai:memory.write", "ai:research.web", "ai:data.read", "ai:draft.create"})
	var teamID string
	if err := tx.QueryRowContext(ctx, `INSERT INTO agent_teams
		(org_id, key, name, description, goal, orchestration_mode, status, permissions, guardrails)
		VALUES ($7,$1,$2,$3,$4,'sequential','active',$5::jsonb,$6::jsonb) RETURNING id::text`,
		"research-pod", "Research pod",
		"Researcher and writer that take a question from evidence to reviewed draft.",
		"Produce a grounded draft answer for human review.",
		string(teamPerms), demoGuardrails, org).Scan(&teamID); err != nil {
		return false, fmt.Errorf("seed team: %w", err)
	}
	members := []struct {
		agentID, role, stage, handoff string
		position                      int
	}{
		{analystID, "researcher", "research", "Hand off a source-backed summary to the writer.", 0},
		{writerID, "writer", "draft", "Draft from the summary; flag anything unverified.", 1},
	}
	for _, m := range members {
		if _, err := tx.ExecContext(ctx, `INSERT INTO agent_team_members (org_id, team_id, agent_id, role, stage, handoff_rule, position)
			VALUES ($7,$1,$2,$3,$4,$5,$6)`, teamID, m.agentID, m.role, m.stage, m.handoff, m.position, org); err != nil {
			return false, fmt.Errorf("seed team member: %w", err)
		}
	}

	blocks := []CPWorkflowBlock{
		{ID: "stage-listen", Type: "stage", Label: "01 Listen", Stage: "listen", OnFailure: "stop", Note: "Capture the request and its source."},
		{ID: "stage-research", Type: "stage", Label: "04 Research", Stage: "research", OnFailure: "stop", Note: "Gather evidence from memory and the public web."},
		{ID: "blk-research-analyst", Type: "agent", Label: "Analyst · 04 Research", Stage: "research", AgentID: analystID, OnFailure: "stop"},
		{ID: "blk-brief-writer", Type: "agent", Label: "Writer · 07 Draft", Stage: "draft", AgentID: writerID, OnFailure: "stop"},
		{ID: "gate-approve", Type: "gate", Label: "Human review", Stage: "approve", ApprovalGate: true, OnFailure: "stop", Note: "A human reviews the draft before anything leaves the workspace."},
		{ID: "stage-learn", Type: "stage", Label: "11 Learn", Stage: "learn", OnFailure: "stop", Note: "Capture outcomes and durable facts."},
	}
	blocksJSON, _ := json.Marshal(blocks)
	var workflowID string
	if err := tx.QueryRowContext(ctx, `INSERT INTO agent_workflows
		(org_id, key, name, description, status, builtin, version, published_version, blocks)
		VALUES ($5,$1,$2,$3,'published',FALSE,1,1,$4::jsonb) RETURNING id::text`,
		"starter.research-brief", "Research brief",
		"Starter workflow: capture the request, research it, draft a brief and route it for human review.",
		string(blocksJSON), org).Scan(&workflowID); err != nil {
		return false, fmt.Errorf("seed workflow: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO agent_workflow_versions
		(org_id, workflow_id, version, name, description, blocks, status, change_note)
		VALUES ($6,$1,1,$2,$3,$4::jsonb,'published',$5)`,
		workflowID, "Research brief",
		"Starter workflow: capture the request, research it, draft a brief and route it for human review.",
		string(blocksJSON), "Seeded starter workflow", org); err != nil {
		return false, fmt.Errorf("seed workflow version: %w", err)
	}

	seededJSON, _ := json.Marshal(map[string]any{"seeded": true})
	if _, err := tx.ExecContext(ctx, `INSERT INTO agent_meta (key, value, updated_at) VALUES ($1,$2::jsonb,NOW())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`, seedKey, string(seededJSON)); err != nil {
		return false, fmt.Errorf("mark demo seeded: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
