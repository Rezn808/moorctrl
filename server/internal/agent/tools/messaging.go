package tools

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
)

// AgentMessageRequest describes an outbound message an agent wants to send
// through the organization's messaging channel.
type AgentMessageRequest struct {
	AgentID          uuid.UUID
	AgentName        string
	Autonomy         string
	RequireApproval  bool
	AllowedChannels  []string
	MaxActionsPerDay int
	TraceID          string
	To               string
	Body             string
}

// AgentMessageResult reports what happened to a requested message.
type AgentMessageResult struct {
	Status     string `json:"status"` // "awaiting_approval" or "queued"
	MessageID  string `json:"message_id,omitempty"`
	ApprovalID string `json:"approval_id,omitempty"`
	To         string `json:"to,omitempty"`
	Platform   string `json:"platform,omitempty"`
	Detail     string `json:"detail"`
}

// Messaging is the service used by the send_message tool. It is implemented
// by the messaging package and wired into the runner at startup.
type Messaging interface {
	SendAgentMessage(ctx context.Context, req AgentMessageRequest) (AgentMessageResult, error)
}

func sendMessage(tc *ToolContext, args map[string]any) (string, error) {
	if tc == nil || tc.Messaging == nil {
		return "", errors.New("messaging is not configured on this runtime")
	}
	to := argString(args, "to")
	body := argString(args, "body")
	conversationID := argString(args, "conversation_id")
	if to == "" && conversationID == "" {
		return "", errors.New("to is required (contact phone number or contact id)")
	}
	if body == "" {
		return "", errors.New("body is required")
	}
	if len(body) > 4000 {
		return "", errors.New("body is too long (max 4000 characters)")
	}
	res, err := tc.Messaging.SendAgentMessage(tc.context(), AgentMessageRequest{
		AgentID: tc.AgentID, AgentName: tc.AgentName, Autonomy: tc.Autonomy,
		RequireApproval: tc.RequireApproval, AllowedChannels: tc.AllowedChannels,
		MaxActionsPerDay: tc.MaxActionsPerDay, TraceID: tc.RunID,
		To: to, Body: body,
	})
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(res)
	return string(raw), nil
}
