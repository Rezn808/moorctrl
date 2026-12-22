package tools

import (
	"errors"
	"time"
)

// DefaultRegistry returns the built-in runtime tool registry.
//
// Permission mapping:
//
//	current_time, calculator     no permission required
//	recall_memory, search_memory ai:memory.read
//	store_memory                 ai:memory.write
//	search_web, fetch_url        ai:research.web
//	send_message                 ai:message.send
func DefaultRegistry() *Registry {
	r := NewRegistry()

	r.Register(Tool{
		Name:        "current_time",
		Description: "Return the current date and time. Optionally pass an IANA timezone such as Europe/London.",
		Stage:       "tool",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"timezone": map[string]any{"type": "string", "description": "Optional IANA timezone name (default UTC)."},
			},
			"required": []string{},
		},
		Handler: func(_ *ToolContext, args map[string]any) (string, error) {
			now := time.Now().UTC()
			tz := argString(args, "timezone")
			if tz == "" {
				return now.Format(time.RFC3339) + " (" + now.Format("Monday, 2 January 2006 15:04 MST") + ")", nil
			}
			loc, err := time.LoadLocation(tz)
			if err != nil {
				return "", errors.New("unknown timezone; use an IANA name such as Europe/London")
			}
			local := now.In(loc)
			return local.Format(time.RFC1123) + " (UTC" + local.Format("-07:00") + ")", nil
		},
	})

	r.Register(Tool{
		Name:        "calculator",
		Description: "Evaluate an arithmetic expression with numbers, + - * / % ^ and parentheses.",
		Stage:       "tool",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"expression": map[string]any{"type": "string", "description": "Arithmetic expression, e.g. (12.5 * 4) / 3"},
			},
			"required": []string{"expression"},
		},
		Handler: func(_ *ToolContext, args map[string]any) (string, error) {
			value, err := evalArithmetic(argString(args, "expression"))
			if err != nil {
				return "", err
			}
			return formatNumber(value), nil
		},
	})

	r.Register(Tool{
		Name: "send_message",
		Description: "Send an SMS or iMessage to a contact in the organization's contact list. " +
			"Provide the recipient's phone number (E.164) or contact id in `to` and the message text in `body`. " +
			"Consent, allowed channels, the daily action cap and human approval are enforced by the server; " +
			"the result tells you whether the message was queued or is awaiting human approval.",
		RequiredPermissions: []string{"ai:message.send"},
		Stage:               "execution",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"to":   map[string]any{"type": "string", "description": "Recipient phone number (for example +15551234567) or contact id."},
				"body": map[string]any{"type": "string", "description": "Message text to send."},
			},
			"required": []string{"to", "body"},
		},
		Handler: sendMessage,
	})

	r.Register(Tool{
		Name:                "recall_memory",
		Description:         "List durable facts stored for this agent.",
		RequiredPermissions: []string{"ai:memory.read"},
		Stage:               "retrieval",
		Parameters: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
			"required":   []string{},
		},
		Handler: recallMemory,
	})

	r.Register(Tool{
		Name:                "search_memory",
		Description:         "Search durable facts stored for this agent by keyword. Use when the user references a preference, decision or detail that may not be in the recent conversation.",
		RequiredPermissions: []string{"ai:memory.read"},
		Stage:               "retrieval",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{"type": "string", "description": "What to look for in stored facts."},
			},
			"required": []string{"query"},
		},
		Handler: searchMemory,
	})

	r.Register(Tool{
		Name:                "store_memory",
		Description:         "Store or update a durable fact for this agent. Use a short lowercase key and a self-contained value.",
		RequiredPermissions: []string{"ai:memory.write"},
		Stage:               "learning",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"key":   map[string]any{"type": "string", "description": "Short label, e.g. preferred_currency."},
				"value": map[string]any{"type": "string", "description": "The fact to remember."},
			},
			"required": []string{"key", "value"},
		},
		Handler: storeMemory,
	})

	r.Register(Tool{
		Name:                "search_web",
		Description:         "Look up a topic on the public web using a read-only instant-answer search. Returns a short summary and related links.",
		RequiredPermissions: []string{"ai:research.web"},
		Stage:               "tool",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{"type": "string", "description": "Search query."},
			},
			"required": []string{"query"},
		},
		Handler: searchWeb,
	})

	r.Register(Tool{
		Name:                "fetch_url",
		Description:         "Fetch a public http(s) web page and return its title and readable text. Local and private network addresses are blocked.",
		RequiredPermissions: []string{"ai:research.web"},
		Stage:               "tool",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"url": map[string]any{"type": "string", "description": "Public http or https URL to read."},
			},
			"required": []string{"url"},
		},
		Handler: fetchURL,
	})

	return r
}

// RegisteredNames returns the sorted names of the default runtime tools.
func RegisteredNames() []string {
	return DefaultRegistry().Names()
}
