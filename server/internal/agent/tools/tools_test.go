package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCalculator(t *testing.T) {
	good := map[string]string{
		"1 + 2 * 3":         "7",
		"(1 + 2) * 3":       "9",
		"-4 + 10":           "6",
		"2 ^ 3 ^ 2":         "512",
		"7 % 4":             "3",
		"1.5e2 / 3":         "50",
		"  12.5 * 4 / 100 ": "0.5",
	}
	for expr, want := range good {
		got, err := evalArithmetic(expr)
		if err != nil {
			t.Fatalf("eval %q: %v", expr, err)
		}
		if formatNumber(got) != want {
			t.Fatalf("eval %q = %s; want %s", expr, formatNumber(got), want)
		}
	}
	bad := []string{"", "1 / 0", "1 +", "(1 + 2", "alert(1)", "1 2", "1e", "sqrt(4)"}
	for _, expr := range bad {
		if _, err := evalArithmetic(expr); err == nil {
			t.Fatalf("expected error for %q", expr)
		}
	}
	if _, err := evalArithmetic(strings.Repeat("1+", 150) + "1"); err == nil {
		t.Fatal("oversized expression must be rejected")
	}
}

func TestValidatePublicURLBlocksLocalAndPrivateTargets(t *testing.T) {
	blocked := []string{
		"http://localhost:8080/admin",
		"http://127.0.0.1/",
		"http://[::1]/",
		"http://10.0.0.5/",
		"http://192.168.1.1/",
		"http://169.254.169.254/latest/meta-data/",
		"http://172.16.0.1/",
		"http://100.64.0.1/",
		"http://printer.local/",
		"http://service.internal/",
		"file:///etc/passwd",
		"gopher://example.com/",
		"http://user:pass@example.com/",
		"http:///nohost",
	}
	for _, raw := range blocked {
		if _, err := validatePublicURL(raw); err == nil {
			t.Fatalf("expected %q to be blocked", raw)
		}
	}
	for _, raw := range []string{"https://example.com/page", "http://93.184.216.34/"} {
		if _, err := validatePublicURL(raw); err != nil {
			t.Fatalf("expected %q to be allowed, got %v", raw, err)
		}
	}
	if !isBlockedIP([]byte{127, 0, 0, 1}) || isBlockedIP([]byte{93, 184, 216, 34}) {
		t.Fatal("isBlockedIP classification is wrong")
	}
}

func TestFetchURLBlocksLoopbackServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><head><title>secret</title></head><body>internal</body></html>"))
	}))
	defer srv.Close()
	if _, err := fetchURL(&ToolContext{Ctx: context.Background()}, map[string]any{"url": srv.URL}); err == nil {
		t.Fatal("fetch_url must refuse loopback destinations")
	}
	if _, err := fetchURL(&ToolContext{Ctx: context.Background()}, map[string]any{"url": "http://169.254.169.254/latest/meta-data/"}); err == nil {
		t.Fatal("fetch_url must refuse link-local metadata addresses")
	}
}

func TestHTMLToTextStripsScriptsAndTags(t *testing.T) {
	title, text := htmlToText(`<html><head><title> Hello &amp; Welcome </title><style>.x{color:red}</style></head><body><script>alert("x")</script><h1>Heading</h1><p>Body&nbsp;text</p></body></html>`)
	if title != "Hello & Welcome" {
		t.Fatalf("unexpected title %q", title)
	}
	if strings.Contains(text, "alert") || strings.Contains(text, "color:red") || strings.Contains(text, "<") {
		t.Fatalf("script/style/tags must be stripped: %q", text)
	}
	if !strings.Contains(text, "Heading") || !strings.Contains(text, "Body") {
		t.Fatalf("readable text missing: %q", text)
	}
}

type fakeMemory struct {
	facts   map[string]string
	order   []string
	lastKey string
}

func (f *fakeMemory) ListFacts(_ context.Context, _ uuid.UUID, _ int) ([]MemoryFact, error) {
	out := []MemoryFact{}
	for _, k := range f.order {
		out = append(out, MemoryFact{Key: k, Content: f.facts[k], UpdatedAt: time.Now()})
	}
	return out, nil
}

func (f *fakeMemory) SearchFacts(_ context.Context, _ uuid.UUID, query string, _ int) ([]MemoryFact, error) {
	out := []MemoryFact{}
	for _, k := range f.order {
		if strings.Contains(strings.ToLower(k+": "+f.facts[k]), strings.ToLower(query)) {
			out = append(out, MemoryFact{Key: k, Content: f.facts[k], UpdatedAt: time.Now()})
		}
	}
	return out, nil
}

func (f *fakeMemory) UpsertFact(_ context.Context, _ uuid.UUID, key, content string) error {
	if _, exists := f.facts[key]; !exists {
		f.order = append(f.order, key)
	}
	f.facts[key] = content
	f.lastKey = key
	return nil
}

func TestMemoryTools(t *testing.T) {
	mem := &fakeMemory{facts: map[string]string{}}
	tc := &ToolContext{Ctx: context.Background(), AgentID: uuid.New(), Memory: mem}
	registry := DefaultRegistry()

	result, found := registry.Execute(tc, "recall_memory", `{}`)
	if !found || !strings.Contains(result, "No facts") {
		t.Fatalf("unexpected empty recall result: %q", result)
	}
	result, _ = registry.Execute(tc, "store_memory", `{"key":"  Preferred  Currency ","value":"EUR"}`)
	if mem.lastKey != "preferred currency" {
		t.Fatalf("fact key must be normalized, got %q", mem.lastKey)
	}
	if !strings.Contains(result, "Stored fact") {
		t.Fatalf("unexpected store result: %q", result)
	}
	result, _ = registry.Execute(tc, "recall_memory", `{}`)
	if !strings.Contains(result, "EUR") {
		t.Fatalf("recall should include the stored fact: %q", result)
	}
	result, _ = registry.Execute(tc, "search_memory", `{"query":"currency"}`)
	if !strings.Contains(result, "preferred currency") {
		t.Fatalf("search should match stored fact: %q", result)
	}
	result, _ = registry.Execute(tc, "search_memory", `{"query":"nothinghere"}`)
	if !strings.Contains(result, "No stored facts matched") {
		t.Fatalf("unexpected no-match result: %q", result)
	}
	result, _ = registry.Execute(tc, "store_memory", `{"key":"","value":"x"}`)
	if !strings.HasPrefix(result, "Error: ") {
		t.Fatalf("empty key must return an error result: %q", result)
	}
	// Memory tools must refuse to run without a memory store.
	result, _ = registry.Execute(&ToolContext{Ctx: context.Background()}, "recall_memory", `{}`)
	if !strings.Contains(result, "not available") {
		t.Fatalf("unexpected missing-memory result: %q", result)
	}
}

func TestRegistryFiltersByPermissionAndRecoversPanics(t *testing.T) {
	registry := DefaultRegistry()
	if !contains(registry.Names(), "fetch_url") || !contains(registry.Names(), "store_memory") {
		t.Fatalf("expected built-in tools, got %v", registry.Names())
	}
	// No permissions: only tools without requirements are offered.
	none := registry.Definitions(nil)
	names := defNames(none)
	for _, name := range []string{"current_time", "calculator"} {
		if !contains(names, name) {
			t.Fatalf("free tool %s must be offered without permissions: %v", name, names)
		}
	}
	for _, name := range []string{"recall_memory", "store_memory", "search_web", "fetch_url"} {
		if contains(names, name) {
			t.Fatalf("permissioned tool %s must not be offered without permissions: %v", name, names)
		}
	}
	// Memory read opens recall/search but not write or web tools.
	readOnly := registry.Definitions(func(perm string) bool { return perm == "ai:memory.read" })
	names = defNames(readOnly)
	if !contains(names, "recall_memory") || !contains(names, "search_memory") || contains(names, "store_memory") || contains(names, "search_web") {
		t.Fatalf("unexpected read-only tool set: %v", names)
	}
	// Full permissions expose every registered tool.
	all := registry.Definitions(func(string) bool { return true })
	if len(all) != len(registry.Names()) {
		t.Fatalf("expected %d tools, got %d", len(registry.Names()), len(all))
	}
	encoded, _ := json.Marshal(all[0])
	if !strings.Contains(string(encoded), `"parameters"`) {
		t.Fatalf("tool definitions must be JSON-serializable: %s", encoded)
	}

	// Unknown tools report found=false.
	if result, found := registry.Execute(&ToolContext{Ctx: context.Background()}, "nope", `{}`); found || !strings.Contains(result, "Unknown tool") {
		t.Fatalf("unexpected unknown-tool result: %q %v", result, found)
	}
	// Invalid JSON arguments are reported to the model, not panicked.
	if result, found := registry.Execute(&ToolContext{Ctx: context.Background()}, "calculator", `{bad`); !found || !strings.HasPrefix(result, "Error: ") {
		t.Fatalf("unexpected invalid-args result: %q", result)
	}

	// Panicking tools are recovered.
	panicky := NewRegistry()
	panicky.Register(Tool{Name: "boom", Description: "panics", Handler: func(*ToolContext, map[string]any) (string, error) {
		panic("kaboom")
	}})
	if result, found := panicky.Execute(&ToolContext{Ctx: context.Background()}, "boom", `{}`); !found || !strings.Contains(result, "failed safely") {
		t.Fatalf("panic must be recovered, got %q", result)
	}
}

func TestCurrentTimeAndCalculatorThroughRegistry(t *testing.T) {
	registry := DefaultRegistry()
	tc := &ToolContext{Ctx: context.Background()}
	out, found := registry.Execute(tc, "calculator", `{"expression":"(2 + 3) * 4"}`)
	if !found || out != "20" {
		t.Fatalf("calculator via registry = %q (found=%v)", out, found)
	}
	out, found = registry.Execute(tc, "calculator", `{"expression":"1 / 0"}`)
	if !found || !strings.Contains(out, "division by zero") {
		t.Fatalf("division by zero should surface as a tool error: %q", out)
	}
	out, found = registry.Execute(tc, "current_time", `{}`)
	if !found || !strings.Contains(out, "UTC") && !strings.Contains(out, "GMT") {
		t.Fatalf("unexpected current_time output: %q", out)
	}
	out, _ = registry.Execute(tc, "current_time", `{"timezone":"Not/AZone"}`)
	if !strings.Contains(out, "unknown timezone") {
		t.Fatalf("expected timezone error, got %q", out)
	}
	out, _ = registry.Execute(tc, "current_time", `{"timezone":"Europe/London"}`)
	if strings.Contains(out, "unknown timezone") || out == "" {
		t.Fatalf("expected valid timezone output, got %q", out)
	}
	_ = fmt.Sprint(len(out))
}

func contains(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

func defNames(defs []Def) []string {
	out := make([]string, 0, len(defs))
	for _, d := range defs {
		out = append(out, d.Function.Name)
	}
	return out
}
