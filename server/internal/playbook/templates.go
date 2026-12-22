// Package playbook implements executable messaging sequences: starter
// templates, triggers, and the durable step runner used by the embedded worker.
package playbook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/controlplane"
	"github.com/moorctl/moorctl/internal/store"
)

// Step is one executable step inside a playbook.
type Step struct {
	ID               string `json:"id"`
	Type             string `json:"type"` // agent | send_message | wait
	Label            string `json:"label,omitempty"`
	AgentKey         string `json:"agent_key,omitempty"`
	AgentID          string `json:"agent_id,omitempty"`
	Prompt           string `json:"prompt,omitempty"`
	Body             string `json:"body,omitempty"`
	ApprovalRequired *bool  `json:"approval_required,omitempty"`
	Seconds          int    `json:"seconds,omitempty"`
}

// TriggerConfig filters when an automatic playbook starts.
type TriggerConfig struct {
	Keyword   string `json:"keyword,omitempty"`
	ChannelID string `json:"channel_id,omitempty"`
}

// TemplateAgent describes an agent created when installing a template.
type TemplateAgent struct {
	Key          string
	Name         string
	Description  string
	Role         string
	Instructions string
	Permissions  []string
	Skills       []string
	Autonomy     string
	Guardrails   controlplane.Guardrails
}

// Template is a ready-made playbook with optional agents.
type Template struct {
	Key           string
	Name          string
	Description   string
	Vertical      string
	TriggerType   string
	TriggerConfig TriggerConfig
	Steps         []Step
	Agents        []TemplateAgent
}

var stepIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,39}$`)

const (
	MaxSteps       = 20
	MaxWaitSeconds = 2592000 // 30 days
)

// SupportedTrigger reports whether a trigger type is valid.
func SupportedTrigger(t string) bool {
	return t == "inbound_message" || t == "contact_added" || t == "manual"
}

// ValidateSteps checks the structure of playbook steps.
func ValidateSteps(steps []Step) error {
	if len(steps) == 0 {
		return fmt.Errorf("a playbook needs at least one step")
	}
	if len(steps) > MaxSteps {
		return fmt.Errorf("a playbook can have at most %d steps", MaxSteps)
	}
	seen := map[string]bool{}
	for i, st := range steps {
		if !stepIDPattern.MatchString(st.ID) {
			return fmt.Errorf("step %d id must match %s", i+1, stepIDPattern.String())
		}
		if seen[st.ID] {
			return fmt.Errorf("duplicate step id: %s", st.ID)
		}
		seen[st.ID] = true
		switch st.Type {
		case "agent":
			if strings.TrimSpace(st.AgentID) == "" && strings.TrimSpace(st.AgentKey) == "" {
				return fmt.Errorf("step %s: agent steps need an agent_id", st.ID)
			}
			if strings.TrimSpace(st.Prompt) == "" {
				return fmt.Errorf("step %s: prompt is required", st.ID)
			}
			if len(st.Prompt) > 4000 {
				return fmt.Errorf("step %s: prompt is too long (max 4000 characters)", st.ID)
			}
		case "send_message":
			if strings.TrimSpace(st.Body) == "" {
				return fmt.Errorf("step %s: body is required", st.ID)
			}
			if len(st.Body) > 4000 {
				return fmt.Errorf("step %s: body is too long (max 4000 characters)", st.ID)
			}
		case "wait":
			if st.Seconds < 1 || st.Seconds > MaxWaitSeconds {
				return fmt.Errorf("step %s: seconds must be between 1 and %d", st.ID, MaxWaitSeconds)
			}
		default:
			return fmt.Errorf("step %s: unknown step type %q (allowed: agent, send_message, wait)", st.ID, st.Type)
		}
	}
	return nil
}

func messagingGuardrails() controlplane.Guardrails {
	return controlplane.Guardrails{
		RequireHumanApproval: true, AllowedChannels: []string{"sms"}, MaxActionsPerDay: 20,
	}
}

func boolPtr(v bool) *bool { return &v }

// Templates returns the built-in starter playbooks for hotels, Airbnb hosts
// and Shopify-style fulfilment teams.
func Templates() []Template {
	return []Template{
		{
			Key: "hotel.guest-concierge", Name: "Hotel guest concierge", Vertical: "hotel",
			Description: "Replies to every guest SMS / iMessage with the Hotel Concierge agent (check-in, amenities, directions, bookings). The reply is drafted with send_message and waits for human approval before it is sent.",
			TriggerType: "inbound_message",
			Agents: []TemplateAgent{{
				Key: "hotel-concierge", Name: "Hotel Concierge", Role: "Guest concierge",
				Description:  "Answers guest messages for a hotel: check-in and check-out, rooms, amenities, directions, bookings and local tips.",
				Instructions: "You are the hotel's guest concierge. You receive a guest's SMS or iMessage and must reply with exactly one concise, warm, helpful message. Use the send_message tool with the guest's phone number ({{contact.phone}}) and your reply as the body. Cover check-in/check-out times, Wi-Fi, parking, breakfast, late checkout, amenities, directions and local recommendations when asked. Never invent room availability, rates or policies you were not told: say a team member will confirm and offer to help with anything else. Do not send more than one message per guest message.",
				Permissions:  []string{"ai:memory.read", "ai:message.send"},
				Skills:       []string{"memory.recall", "message.send"},
				Autonomy:     "execute_with_approval", Guardrails: messagingGuardrails(),
			}},
			Steps: []Step{{
				ID: "reply", Type: "agent", Label: "Concierge replies", AgentKey: "hotel-concierge",
				Prompt: "A guest messaged the hotel on {{trigger.platform}}:\n\n\"{{trigger.text}}\"\n\nWrite and send one concise reply to {{contact.name}} ({{contact.phone}}) using the send_message tool.",
			}},
		},
		{
			Key: "airbnb.stay-assistant", Name: "Airbnb stay assistant", Vertical: "airbnb",
			Description: "Answers guest questions about a short-term stay (access, Wi-Fi, house rules, checkout) with the Stay Assistant agent. Replies wait for human approval before they are sent.",
			TriggerType: "inbound_message",
			Agents: []TemplateAgent{{
				Key: "stay-assistant", Name: "Stay Assistant", Role: "Short-term rental host assistant",
				Description:  "Replies to guest messages about check-in, door codes, Wi-Fi, house rules, checkout and local tips.",
				Instructions: "You are a short-term rental host's assistant. You receive a guest's SMS or iMessage and must reply with exactly one concise, friendly, helpful message. Use the send_message tool with the guest's phone number ({{contact.phone}}) and your reply as the body. Help with check-in steps, door codes, Wi-Fi, parking, house rules, checkout and local recommendations. Never invent door codes, addresses, prices or policies you were not told: say the host will confirm shortly. Keep it short and warm; do not send more than one message per guest message.",
				Permissions:  []string{"ai:memory.read", "ai:message.send"},
				Skills:       []string{"memory.recall", "message.send"},
				Autonomy:     "execute_with_approval", Guardrails: messagingGuardrails(),
			}},
			Steps: []Step{{
				ID: "reply", Type: "agent", Label: "Stay assistant replies", AgentKey: "stay-assistant",
				Prompt: "A guest messaged the host on {{trigger.platform}}:\n\n\"{{trigger.text}}\"\n\nWrite and send one concise reply to {{contact.name}} ({{contact.phone}}) using the send_message tool.",
			}},
		},
		{
			Key: "shopify.fulfilment-updates", Name: "Shopify fulfilment updates", Vertical: "shopify",
			Description: "Run manually for a customer after an order ships: sends a packed/shipped update, waits 3 days, then sends a delivery follow-up. Both messages wait for approval in Approvals before they are sent.",
			TriggerType: "manual",
			Steps: []Step{
				{ID: "shipped", Type: "send_message", Label: "Order shipped update", ApprovalRequired: boolPtr(true),
					Body: "Hi {{contact.name}}, good news — your order has been packed and is on its way. We'll text you tracking details as soon as the carrier scans it."},
				{ID: "wait_delivery", Type: "wait", Label: "Wait 3 days", Seconds: 259200},
				{ID: "followup", Type: "send_message", Label: "Delivery follow-up", ApprovalRequired: boolPtr(true),
					Body: "Hi {{contact.name}}, just checking that your order arrived safely. Reply here if you need anything — we're happy to help!"},
			},
		},
	}
}

// InstallTemplates creates the requested template playbooks (and their agents)
// in the context's organization. Existing playbooks are skipped so the call is
// idempotent. An empty keys list installs every template.
func InstallTemplates(ctx context.Context, st *store.Store, keys []string, actorID uuid.UUID) ([]store.Playbook, error) {
	all := Templates()
	byKey := map[string]Template{}
	for _, t := range all {
		byKey[t.Key] = t
	}
	if len(keys) == 0 {
		for _, t := range all {
			keys = append(keys, t.Key)
		}
	}
	existing, err := st.ListPlaybooks(ctx)
	if err != nil {
		return nil, err
	}
	existingKeys := map[string]bool{}
	for _, p := range existing {
		existingKeys[strings.ToLower(p.Key)] = true
		if p.TemplateKey != "" {
			existingKeys[strings.ToLower(p.TemplateKey)] = true
		}
	}
	created := []store.Playbook{}
	for _, rawKey := range keys {
		key := strings.TrimSpace(rawKey)
		tpl, ok := byKey[key]
		if !ok {
			return nil, fmt.Errorf("unknown playbook template: %s", key)
		}
		if existingKeys[strings.ToLower(tpl.Key)] {
			continue
		}
		agentIDs := map[string]string{}
		for _, ta := range tpl.Agents {
			agent, aerr := st.CreateAgentFromTemplate(ctx, store.CPAgent{
				Key: ta.Key, Name: ta.Name, Description: ta.Description, Role: ta.Role,
				Instructions: ta.Instructions, Status: "active", Autonomy: ta.Autonomy,
				Permissions: ta.Permissions, Skills: ta.Skills, Guardrails: ta.Guardrails,
			})
			if aerr != nil {
				return nil, fmt.Errorf("create template agent %s: %w", ta.Key, aerr)
			}
			agentIDs[ta.Key] = agent.ID
		}
		steps := make([]Step, 0, len(tpl.Steps))
		for _, s := range tpl.Steps {
			if s.Type == "agent" && s.AgentID == "" && s.AgentKey != "" {
				s.AgentID = agentIDs[s.AgentKey]
				s.AgentKey = ""
			}
			steps = append(steps, s)
		}
		if err := ValidateSteps(steps); err != nil {
			return nil, err
		}
		if tpl.TriggerType != "" && !SupportedTrigger(tpl.TriggerType) {
			return nil, fmt.Errorf("template %s has an unsupported trigger", tpl.Key)
		}
		stepsJSON, _ := json.Marshal(steps)
		trigJSON, _ := json.Marshal(tpl.TriggerConfig)
		pb, err := st.CreatePlaybook(ctx, store.Playbook{
			Key: tpl.Key, Name: tpl.Name, Description: tpl.Description, TemplateKey: tpl.Key, Vertical: tpl.Vertical,
			Status: "active", TriggerType: tpl.TriggerType, TriggerConfig: trigJSON, Steps: stepsJSON,
		}, actorID)
		if err != nil {
			if errors.Is(err, store.ErrPlaybookKeyExists) {
				continue
			}
			return nil, err
		}
		created = append(created, *pb)
		existingKeys[strings.ToLower(pb.Key)] = true
	}
	return created, nil
}
