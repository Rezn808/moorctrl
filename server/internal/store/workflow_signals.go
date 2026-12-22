package store

import (
	"context"

	"github.com/lib/pq"
)

// WorkflowSignalTelemetry returns recorded event counts for the last 7 days
// for each instrumented workflow signal in the current organization.
// connectedTools are the organization's currently connected runtime tool names
// (custom HTTP + enabled MCP tools) used to count connected-tool spans.
func (s *Store) WorkflowSignalTelemetry(ctx context.Context, connectedTools []string) (map[string]int, error) {
	org, err := OrgIDFrom(ctx)
	if err != nil {
		return nil, err
	}
	if connectedTools == nil {
		connectedTools = []string{}
	}
	var inbound, contacts, playbookRuns, manualRuns, agentRuns, toolCalls, webResearch int64
	err = s.DB.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM agent_messages
			WHERE org_id = $1 AND direction = 'inbound' AND created_at >= NOW() - INTERVAL '7 days'),
		(SELECT COUNT(*) FROM agent_contacts
			WHERE org_id = $1 AND created_at >= NOW() - INTERVAL '7 days'),
		(SELECT COUNT(*) FROM agent_playbook_runs
			WHERE org_id = $1 AND created_at >= NOW() - INTERVAL '7 days'),
		(SELECT COUNT(*) FROM agent_playbook_runs
			WHERE org_id = $1 AND trigger_type = 'manual' AND created_at >= NOW() - INTERVAL '7 days'),
		(SELECT COUNT(*) FROM agent_trace_runs
			WHERE org_id = $1 AND kind = 'agent.run' AND started_at >= NOW() - INTERVAL '7 days'),
		(SELECT COUNT(*) FROM agent_trace_spans
			WHERE org_id = $1 AND started_at >= NOW() - INTERVAL '7 days'
			  AND (name = ANY($2::text[]) OR tool_name = ANY($2::text[]))),
		(SELECT COUNT(*) FROM agent_trace_spans
			WHERE org_id = $1 AND started_at >= NOW() - INTERVAL '7 days'
			  AND (name IN ('search_web', 'fetch_url') OR tool_name IN ('search_web', 'fetch_url')))`,
		org, pq.Array(connectedTools)).Scan(&inbound, &contacts, &playbookRuns, &manualRuns, &agentRuns, &toolCalls, &webResearch)
	if err != nil {
		return nil, err
	}
	return map[string]int{
		"inbound_message": int(inbound),
		"contact_added":   int(contacts),
		"playbook_run":    int(playbookRuns),
		"manual_run":      int(manualRuns),
		"agent_run":       int(agentRuns),
		"connected_tool":  int(toolCalls),
		"web_research":    int(webResearch),
	}, nil
}
