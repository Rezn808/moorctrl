package playbook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/agent"
	"github.com/moorctl/moorctl/internal/messaging"
	"github.com/moorctl/moorctl/internal/store"
)

// ParseSteps decodes stored or user-supplied playbook steps.
func ParseSteps(raw json.RawMessage) ([]Step, error) {
	steps := []Step{}
	if len(raw) == 0 {
		return steps, nil
	}
	if err := json.Unmarshal(raw, &steps); err != nil {
		return nil, err
	}
	return steps, nil
}

func clipText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// renderTemplate substitutes {{contact.*}}, {{trigger.*}} and {{playbook.name}}.
func renderTemplate(tpl string, vars map[string]string) string {
	out := tpl
	for key, value := range vars {
		out = strings.ReplaceAll(out, "{{"+key+"}}", value)
	}
	return out
}

// InboundTrigger describes an inbound message that may start playbooks.
type InboundTrigger struct {
	ContactID           string
	ConversationID      string
	MessageID           string
	Text                string
	Platform            string
	ChannelConnectionID string
}

// TriggerInbound starts every active inbound_message playbook whose filters
// match the inbound message.
func TriggerInbound(ctx context.Context, st *store.Store, in InboundTrigger) (int, error) {
	playbooks, err := st.ListPlaybooks(ctx)
	if err != nil {
		return 0, err
	}
	text := strings.ToLower(in.Text)
	started := 0
	for i := range playbooks {
		pb := &playbooks[i]
		if pb.Status != "active" || pb.TriggerType != "inbound_message" {
			continue
		}
		var cfg TriggerConfig
		_ = json.Unmarshal(pb.TriggerConfig, &cfg)
		if cfg.Keyword != "" && !strings.Contains(text, strings.ToLower(cfg.Keyword)) {
			continue
		}
		if cfg.ChannelID != "" && cfg.ChannelID != in.ChannelConnectionID {
			continue
		}
		ctxMap := map[string]any{
			"trigger": map[string]any{"type": "inbound_message", "text": in.Text, "platform": in.Platform, "message_id": in.MessageID},
			"steps":   map[string]any{},
		}
		ctxJSON, _ := json.Marshal(ctxMap)
		if _, err := st.CreatePlaybookRun(ctx, store.PlaybookRun{
			PlaybookID: pb.ID, PlaybookName: pb.Name, TriggerType: "inbound_message",
			ContactID: in.ContactID, ConversationID: in.ConversationID, Steps: pb.Steps, Context: ctxJSON,
		}); err != nil {
			log.Printf("[playbook] start inbound run for %s failed: %v", pb.Key, err)
			continue
		}
		started++
	}
	return started, nil
}

// TriggerContactAdded starts every active contact_added playbook for a contact.
func TriggerContactAdded(ctx context.Context, st *store.Store, contactID string) (int, error) {
	playbooks, err := st.ListPlaybooks(ctx)
	if err != nil {
		return 0, err
	}
	started := 0
	for i := range playbooks {
		pb := &playbooks[i]
		if pb.Status != "active" || pb.TriggerType != "contact_added" {
			continue
		}
		ctxMap := map[string]any{"trigger": map[string]any{"type": "contact_added"}, "steps": map[string]any{}}
		ctxJSON, _ := json.Marshal(ctxMap)
		if _, err := st.CreatePlaybookRun(ctx, store.PlaybookRun{
			PlaybookID: pb.ID, PlaybookName: pb.Name, TriggerType: "contact_added",
			ContactID: contactID, Steps: pb.Steps, Context: ctxJSON,
		}); err != nil {
			log.Printf("[playbook] start contact_added run for %s failed: %v", pb.Key, err)
			continue
		}
		started++
	}
	return started, nil
}

// StartManual queues a run of a playbook for one contact.
func StartManual(ctx context.Context, st *store.Store, pb *store.Playbook, contactID uuid.UUID) (*store.PlaybookRun, error) {
	ctxMap := map[string]any{"trigger": map[string]any{"type": "manual"}, "steps": map[string]any{}}
	ctxJSON, _ := json.Marshal(ctxMap)
	return st.CreatePlaybookRun(ctx, store.PlaybookRun{
		PlaybookID: pb.ID, PlaybookName: pb.Name, TriggerType: "manual",
		ContactID: contactID.String(), Steps: pb.Steps, Context: ctxJSON,
	})
}

// Engine advances playbook runs through their steps.
type Engine struct {
	st     *store.Store
	runner *agent.Runner
	svc    *messaging.Service
}

// New builds a playbook engine. runner may be nil (agent steps then fail with
// a clear error; send_message and wait steps still work).
func New(st *store.Store, runner *agent.Runner) *Engine {
	return &Engine{st: st, runner: runner, svc: messaging.New(st)}
}

func (e *Engine) templateVars(ctx context.Context, run *store.PlaybookRun, trigger map[string]any) map[string]string {
	vars := map[string]string{"playbook.name": run.PlaybookName}
	if trigger != nil {
		for _, key := range []string{"text", "platform", "type", "message_id"} {
			if v, ok := trigger[key].(string); ok {
				vars["trigger."+key] = v
			}
		}
	}
	if run.ContactID != "" {
		if cid, err := uuid.Parse(run.ContactID); err == nil {
			if contact, cerr := e.st.GetContact(ctx, cid); cerr == nil {
				vars["contact.name"] = contact.Name
				vars["contact.phone"] = contact.Phone
				vars["contact.email"] = contact.Email
				parts := strings.Fields(contact.Name)
				if len(parts) > 0 {
					vars["contact.first_name"] = parts[0]
				}
				if len(parts) > 1 {
					vars["contact.last_name"] = strings.Join(parts[1:], " ")
				}
			}
		}
	}
	return vars
}

func (e *Engine) saveRun(ctx context.Context, run *store.PlaybookRun, ctxMap map[string]any) error {
	raw, err := json.Marshal(ctxMap)
	if err != nil {
		return err
	}
	run.Context = raw
	return e.st.UpdatePlaybookRun(ctx, run)
}

func (e *Engine) failRun(ctx context.Context, run *store.PlaybookRun, message string) error {
	run.Status = "failed"
	run.Error = clipText(message, 1000)
	run.NextRunAt = nil
	now := time.Now().UTC()
	run.FinishedAt = &now
	ctxMap := map[string]any{}
	if len(run.Context) > 0 {
		_ = json.Unmarshal(run.Context, &ctxMap)
	}
	if err := e.saveRun(ctx, run, ctxMap); err != nil {
		return err
	}
	return nil
}

func (e *Engine) resolveAgent(ctx context.Context, step Step) (uuid.UUID, error) {
	if id, err := uuid.Parse(strings.TrimSpace(step.AgentID)); err == nil {
		return id, nil
	}
	if strings.TrimSpace(step.AgentKey) == "" {
		return uuid.Nil, errors.New("agent step has no agent configured")
	}
	agents, err := store.LoadCPAgents(ctx, e.st.DB)
	if err != nil {
		return uuid.Nil, err
	}
	for i := range agents {
		if agents[i].Key == step.AgentKey {
			id, perr := uuid.Parse(agents[i].ID)
			if perr != nil {
				return uuid.Nil, perr
			}
			return id, nil
		}
	}
	return uuid.Nil, fmt.Errorf("agent %q not found", step.AgentKey)
}

// Advance executes a claimed run until it completes, fails, or has to wait
// (for a delay, a queued delivery or a human approval decision).
func (e *Engine) Advance(ctx context.Context, runID uuid.UUID) error {
	run, err := e.st.GetPlaybookRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.Status == "succeeded" || run.Status == "failed" || run.Status == "cancelled" {
		return nil
	}
	if run.StartedAt == nil {
		now := time.Now().UTC()
		run.StartedAt = &now
	}
	steps, err := ParseSteps(run.Steps)
	if err != nil {
		return e.failRun(ctx, run, "invalid playbook steps: "+err.Error())
	}
	ctxMap := map[string]any{}
	if len(run.Context) > 0 {
		_ = json.Unmarshal(run.Context, &ctxMap)
	}
	stepResults, _ := ctxMap["steps"].(map[string]any)
	if stepResults == nil {
		stepResults = map[string]any{}
		ctxMap["steps"] = stepResults
	}
	trigger, _ := ctxMap["trigger"].(map[string]any)
	vars := e.templateVars(ctx, run, trigger)

	for run.CurrentStep < len(steps) {
		step := steps[run.CurrentStep]
		switch step.Type {
		case "wait":
			seconds := step.Seconds
			if seconds < 1 {
				seconds = 1
			}
			next := time.Now().UTC().Add(time.Duration(seconds) * time.Second)
			run.CurrentStep++
			run.Status = "waiting"
			run.NextRunAt = &next
			stepResults[step.ID] = map[string]any{"status": "succeeded", "waited_seconds": seconds}
			return e.saveRun(ctx, run, ctxMap)

		case "agent":
			agentUUID, aerr := e.resolveAgent(ctx, step)
			if aerr != nil {
				return e.failRun(ctx, run, step.ID+": "+aerr.Error())
			}
			if e.runner == nil {
				return e.failRun(ctx, run, step.ID+": agent runtime is not available")
			}
			prompt := renderTemplate(step.Prompt, vars)
			res, rerr := e.runner.Run(ctx, agent.RunRequest{
				AgentID: agentUUID, Prompt: prompt, SessionID: "playbook-" + run.ID, MaxIterations: 0,
			})
			if rerr != nil {
				return e.failRun(ctx, run, step.ID+": agent run failed: "+rerr.Error())
			}
			stepResults[step.ID] = map[string]any{
				"status": "succeeded", "trace_id": res.TraceID, "response": clipText(res.Response, 600),
				"tool_calls": len(res.ToolCalls),
			}
			run.CurrentStep++
			if err := e.saveRun(ctx, run, ctxMap); err != nil {
				return err
			}

		case "send_message":
			if prev, ok := stepResults[step.ID].(map[string]any); ok {
				msgID, _ := prev["message_id"].(string)
				msgUUID, perr := uuid.Parse(msgID)
				if perr != nil {
					return e.failRun(ctx, run, step.ID+": message record is missing")
				}
				msg, merr := e.st.GetMessage(ctx, msgUUID)
				if merr != nil {
					if errors.Is(merr, store.ErrNotFound) {
						return e.failRun(ctx, run, step.ID+": message no longer exists")
					}
					return merr
				}
				switch msg.Status {
				case "sent", "delivered":
					prev["status"] = "succeeded"
					prev["message_status"] = msg.Status
					prev["provider_message_id"] = msg.ProviderMessageID
					run.CurrentStep++
					if err := e.saveRun(ctx, run, ctxMap); err != nil {
						return err
					}
					continue
				case "failed", "rejected", "cancelled":
					reason := msg.Error
					if reason == "" {
						reason = "message was " + msg.Status
					}
					return e.failRun(ctx, run, step.ID+": "+reason)
				default:
					next := time.Now().UTC().Add(5 * time.Second)
					run.Status = "waiting"
					run.NextRunAt = &next
					return e.saveRun(ctx, run, ctxMap)
				}
			}
			body := strings.TrimSpace(renderTemplate(step.Body, vars))
			approvalRequired := true
			if step.ApprovalRequired != nil {
				approvalRequired = *step.ApprovalRequired
			}
			svc := e.svc
			if svc == nil {
				svc = messaging.New(e.st)
			}
			msg, approvalID, qerr := svc.QueuePlaybookMessage(ctx, messaging.PlaybookMessageInput{
				ContactID: run.ContactID, ConversationID: run.ConversationID, Body: body,
				ApprovalRequired: approvalRequired, RunID: run.ID,
			})
			if qerr != nil {
				return e.failRun(ctx, run, step.ID+": "+qerr.Error())
			}
			run.MessageID = msg.ID
			if msg.ConversationID != "" {
				run.ConversationID = msg.ConversationID
			}
			resMap := map[string]any{"status": msg.Status, "message_id": msg.ID, "conversation_id": msg.ConversationID}
			if approvalID != "" {
				resMap["approval_id"] = approvalID
			}
			stepResults[step.ID] = resMap
			next := time.Now().UTC().Add(5 * time.Second)
			run.Status = "waiting"
			run.NextRunAt = &next
			return e.saveRun(ctx, run, ctxMap)

		default:
			return e.failRun(ctx, run, fmt.Sprintf("%s: unknown step type %q", step.ID, step.Type))
		}
	}
	run.Status = "succeeded"
	run.NextRunAt = nil
	now := time.Now().UTC()
	run.FinishedAt = &now
	return e.saveRun(ctx, run, ctxMap)
}
