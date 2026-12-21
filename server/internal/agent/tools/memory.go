package tools

import (
	"errors"
	"fmt"
	"strings"
)

const (
	maxFactKeyLen     = 80
	maxFactContentLen = 2000
)

func normalizeFactKey(raw string) string {
	key := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(raw)), " "))
	return key
}

func formatFacts(facts []MemoryFact) string {
	if len(facts) == 0 {
		return ""
	}
	var b strings.Builder
	for _, fact := range facts {
		content := strings.TrimSpace(fact.Content)
		if len(content) > 400 {
			content = content[:400] + "…"
		}
		when := ""
		if !fact.UpdatedAt.IsZero() {
			when = " (updated " + fact.UpdatedAt.UTC().Format("2006-01-02") + ")"
		}
		fmt.Fprintf(&b, "- %s: %s%s\n", fact.Key, content, when)
	}
	return strings.TrimRight(b.String(), "\n")
}

func recallMemory(tc *ToolContext, _ map[string]any) (string, error) {
	if tc == nil || tc.Memory == nil {
		return "Memory is not available in this run.", nil
	}
	facts, err := tc.Memory.ListFacts(tc.context(), tc.AgentID, 50)
	if err != nil {
		return "", fmt.Errorf("memory lookup failed")
	}
	if len(facts) == 0 {
		return "No facts are stored yet for this agent.", nil
	}
	return "Stored facts:\n" + formatFacts(facts), nil
}

func searchMemory(tc *ToolContext, args map[string]any) (string, error) {
	if tc == nil || tc.Memory == nil {
		return "Memory is not available in this run.", nil
	}
	query := argString(args, "query")
	if query == "" {
		return "", errors.New("query is required")
	}
	if len(query) > 300 {
		query = query[:300]
	}
	facts, err := tc.Memory.SearchFacts(tc.context(), tc.AgentID, query, 10)
	if err != nil {
		return "", fmt.Errorf("memory search failed")
	}
	if len(facts) == 0 {
		return fmt.Sprintf("No stored facts matched %q.", query), nil
	}
	return fmt.Sprintf("Facts matching %q:\n%s", query, formatFacts(facts)), nil
}

func storeMemory(tc *ToolContext, args map[string]any) (string, error) {
	if tc == nil || tc.Memory == nil {
		return "Memory is not available in this run.", nil
	}
	key := normalizeFactKey(argString(args, "key"))
	value := argString(args, "value")
	if key == "" {
		return "", errors.New("key is required")
	}
	if len(key) > maxFactKeyLen {
		return "", fmt.Errorf("key is too long (max %d characters)", maxFactKeyLen)
	}
	if value == "" {
		return "", errors.New("value is required")
	}
	if len(value) > maxFactContentLen {
		return "", fmt.Errorf("value is too long (max %d characters)", maxFactContentLen)
	}
	if err := tc.Memory.UpsertFact(tc.context(), tc.AgentID, key, value); err != nil {
		return "", fmt.Errorf("storing the fact failed")
	}
	return fmt.Sprintf("Stored fact %q.", key), nil
}
