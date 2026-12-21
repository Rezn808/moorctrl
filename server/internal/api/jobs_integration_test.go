package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/secret"
	"github.com/moorctl/moorctl/internal/worker"
)

func TestJobsEventsProviderProbesAndConfig(t *testing.T) {
	e := newTestEnv(t)
	token := e.login("admin@moorctl.test", "super-secret-pass")
	box, err := secret.NewBox("integration-test-secret-key-material")
	if err != nil {
		t.Fatal(err)
	}
	// Zero backoff lets ProcessOnce drain retries immediately.
	w := worker.New(e.st, box, 15*60*1e9, time.Second)
	w.Backoff = 0
	ctx := context.Background()

	// ── Configuration endpoint (read-only, non-secret) ──────────────────────
	status, cfgResp := e.do(http.MethodGet, "/api/admin/agent/config", token, nil)
	if status != http.StatusOK {
		t.Fatalf("config = %d %v", status, cfgResp)
	}
	if strings.Contains(mustJSON(t, cfgResp), "test-llm-key") {
		t.Fatal("config endpoint leaked the environment API key")
	}
	fallback := mustObject(t, cfgResp, "model_fallback")
	if fallback["configured"] != true || fallback["has_api_key"] != true || fallback["model"] != "gpt-4o-mini" {
		t.Fatalf("unexpected model fallback config: %v", fallback)
	}
	if mustObject(t, cfgResp, "secret_encryption")["key_source"] != "dedicated" {
		t.Fatalf("unexpected secret encryption info: %v", cfgResp["secret_encryption"])
	}
	if mustObject(t, cfgResp, "worker")["enabled"] != true {
		t.Fatalf("unexpected worker config: %v", cfgResp["worker"])
	}
	if mustObject(t, cfgResp, "catalogs")["tools"].(float64) < 7 {
		t.Fatalf("unexpected catalogs: %v", cfgResp["catalogs"])
	}
	if service := mustObject(t, cfgResp, "service"); service["name"] != "moorctl" || service["app_env"] != "test" {
		t.Fatalf("unexpected service info: %v", service)
	}

	// ── Healthy provider: event → probe job → healthy ───────────────────────
	okFake := &fakeLLM{}
	okServer := httptest.NewServer(http.HandlerFunc(okFake.handler))
	t.Cleanup(okServer.Close)
	status, createResp := e.do(http.MethodPost, "/api/admin/agent/providers", token, map[string]any{
		"name": "Healthy probe", "base_url": okServer.URL + "/v1", "models": []string{"m1"}, "default_model": "m1",
	})
	if status != http.StatusCreated {
		t.Fatalf("create provider = %d %v", status, createResp)
	}
	healthyProvider := mustObject(t, createResp, "provider")
	healthyID := healthyProvider["id"].(string)
	if healthyProvider["health_status"] != "unknown" || healthyProvider["last_checked_at"] != nil {
		t.Fatalf("new provider should start with unknown health: %v", healthyProvider)
	}

	_, eventsResp := e.do(http.MethodGet, "/api/admin/agent/events?topic=provider.created", token, nil)
	events := mustArray(t, eventsResp, "events")
	if len(events) != 1 {
		t.Fatalf("expected one provider.created event, got %v", events)
	}
	createdEvent := events[0].(map[string]any)
	createdEventID := createdEvent["id"].(string)
	if createdEvent["status"] != "pending" || createdEvent["attempts"].(float64) != 0 {
		t.Fatalf("unexpected provider.created event: %v", createdEvent)
	}
	if !strings.Contains(mustJSON(t, createdEvent["payload"]), healthyID) {
		t.Fatalf("event payload should reference the provider: %v", createdEvent["payload"])
	}
	if mustObject(t, eventsResp, "counts")["pending"].(float64) != 1 {
		t.Fatalf("expected one pending event: %v", eventsResp["counts"])
	}
	if _, jobsResp := e.do(http.MethodGet, "/api/admin/agent/jobs", token, nil); len(mustArray(t, jobsResp, "jobs")) != 0 {
		t.Fatalf("no job should exist before the worker runs: %v", jobsResp)
	}

	evCount, jobCount := w.ProcessOnce(ctx)
	if evCount < 1 || jobCount < 1 {
		t.Fatalf("worker should process the event and the probe job: events=%d jobs=%d", evCount, jobCount)
	}

	_, providersResp := e.do(http.MethodGet, "/api/admin/agent/providers", token, nil)
	healthy := mustArray(t, providersResp, "providers")[0].(map[string]any)
	if healthy["health_status"] != "healthy" || healthy["health_error"] != "" || healthy["last_checked_at"] == nil {
		t.Fatalf("provider should be healthy after the probe: %v", healthy)
	}
	_, jobsResp := e.do(http.MethodGet, "/api/admin/agent/jobs?kind=provider.probe", token, nil)
	jobs := mustArray(t, jobsResp, "jobs")
	if len(jobs) != 1 {
		t.Fatalf("expected one probe job, got %v", jobs)
	}
	probeJob := jobs[0].(map[string]any)
	if probeJob["status"] != "succeeded" || probeJob["attempts"].(float64) != 1 || mustObject(t, probeJob, "result")["healthy"] != true {
		t.Fatalf("unexpected probe job result: %v", probeJob)
	}
	if mustObject(t, probeJob, "result")["models"].(float64) != 2 {
		t.Fatalf("probe should record the discovered model count: %v", probeJob["result"])
	}
	if mustObject(t, jobsResp, "counts")["succeeded"].(float64) != 1 {
		t.Fatalf("unexpected job counts: %v", jobsResp["counts"])
	}
	_, eventsResp = e.do(http.MethodGet, "/api/admin/agent/events?topic=provider.created", token, nil)
	processedEvent := mustArray(t, eventsResp, "events")[0].(map[string]any)
	if processedEvent["status"] != "processed" || processedEvent["processed_at"] == nil || processedEvent["attempts"].(float64) != 1 {
		t.Fatalf("provider.created event should be processed: %v", processedEvent)
	}

	// ── Manual probe endpoint dedupes active probe jobs ─────────────────────
	status, probeResp := e.do(http.MethodPost, "/api/admin/agent/providers/"+healthyID+"/probe", token, nil)
	if status != http.StatusAccepted || probeResp["deduplicated"] != false {
		t.Fatalf("first manual probe = %d %v", status, probeResp)
	}
	firstProbeID := mustObject(t, probeResp, "job")["id"].(string)
	status, probeResp = e.do(http.MethodPost, "/api/admin/agent/providers/"+healthyID+"/probe", token, nil)
	if status != http.StatusAccepted || probeResp["deduplicated"] != true || mustObject(t, probeResp, "job")["id"] != firstProbeID {
		t.Fatalf("second manual probe should dedupe: %d %v", status, probeResp)
	}
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/providers/"+uuid.NewString()+"/probe", token, nil); status != http.StatusNotFound {
		t.Fatalf("probe of missing provider = %d; want 404", status)
	}
	// The worker probes again for the scheduled sweep even right after a check
	// only when the interval elapsed; ProcessOnce runs the manual job now.
	w.ProcessOnce(ctx)
	_, jobsResp = e.do(http.MethodGet, "/api/admin/agent/jobs?status=succeeded", token, nil)
	if mustObject(t, jobsResp, "counts")["succeeded"].(float64) != 2 {
		t.Fatalf("expected two succeeded probe jobs: %v", jobsResp["counts"])
	}

	// ── Failing provider: retries drain to dead; health becomes unhealthy ───
	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "upstream down", http.StatusInternalServerError)
	}))
	t.Cleanup(badServer.Close)
	status, badResp := e.do(http.MethodPost, "/api/admin/agent/providers", token, map[string]any{
		"name": "Broken probe", "base_url": badServer.URL + "/v1", "models": []string{"m1"}, "default_model": "m1",
	})
	if status != http.StatusCreated {
		t.Fatalf("create broken provider = %d %v", status, badResp)
	}
	brokenID := mustObject(t, badResp, "provider")["id"].(string)

	w.ProcessOnce(ctx)
	_, badProviders := e.do(http.MethodGet, "/api/admin/agent/providers", token, nil)
	var broken map[string]any
	for _, raw := range mustArray(t, badProviders, "providers") {
		if raw.(map[string]any)["id"] == brokenID {
			broken = raw.(map[string]any)
		}
	}
	if broken == nil || broken["health_status"] != "unhealthy" || broken["last_checked_at"] == nil || !strings.Contains(broken["health_error"].(string), "HTTP 500") {
		t.Fatalf("broken provider should be unhealthy with an error: %v", broken)
	}
	_, deadJobsResp := e.do(http.MethodGet, "/api/admin/agent/jobs?status=dead", token, nil)
	deadJobs := mustArray(t, deadJobsResp, "jobs")
	if len(deadJobs) != 1 {
		t.Fatalf("expected one dead job, got %v", deadJobs)
	}
	deadJob := deadJobs[0].(map[string]any)
	deadJobID := deadJob["id"].(string)
	if deadJob["attempts"].(float64) != 3 || deadJob["max_attempts"].(float64) != 3 || !strings.Contains(deadJob["error"].(string), "HTTP 500") {
		t.Fatalf("unexpected dead job: %v", deadJob)
	}
	if mustObject(t, deadJobsResp, "counts")["dead"].(float64) != 1 {
		t.Fatalf("unexpected job counts: %v", deadJobsResp["counts"])
	}

	// Retrying the dead job queues it again; it fails again until dead.
	status, retryResp := e.do(http.MethodPost, "/api/admin/agent/jobs/"+deadJobID+"/retry", token, nil)
	if status != http.StatusOK {
		t.Fatalf("retry job = %d %v", status, retryResp)
	}
	retried := mustObject(t, retryResp, "job")
	if retried["status"] != "queued" || retried["attempts"].(float64) != 0 || retried["error"] != "" {
		t.Fatalf("retried job should be reset: %v", retried)
	}
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/jobs/"+uuid.NewString()+"/retry", token, nil); status != http.StatusNotFound {
		t.Fatalf("retry missing job = %d; want 404", status)
	}
	w.ProcessOnce(ctx)
	_, jobsResp = e.do(http.MethodGet, "/api/admin/agent/jobs?status=dead", token, nil)
	if again := mustArray(t, jobsResp, "jobs")[0].(map[string]any); again["id"] != deadJobID || again["attempts"].(float64) != 3 {
		t.Fatalf("retried job should fail to dead again: %v", again)
	}

	// A succeeded job cannot be retried.
	succStatus, succResp := e.do(http.MethodGet, "/api/admin/agent/jobs?status=succeeded", token, nil)
	succeededJobs := mustArray(t, mustSecond(t, succStatus, succResp), "jobs")
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/jobs/"+succeededJobs[0].(map[string]any)["id"].(string)+"/retry", token, nil); status != http.StatusConflict {
		t.Fatalf("retry succeeded job = %d; want 409", status)
	}

	// ── Event replay ────────────────────────────────────────────────────────
	status, replayResp := e.do(http.MethodPost, "/api/admin/agent/events/"+createdEventID+"/replay", token, nil)
	if status != http.StatusOK || mustObject(t, replayResp, "event")["status"] != "pending" {
		t.Fatalf("replay event = %d %v", status, replayResp)
	}
	// The provider.created event was already processed, so replaying it
	// enqueues a fresh probe job when the worker runs.
	w.ProcessOnce(ctx)
	_, jobsResp = e.do(http.MethodGet, "/api/admin/agent/jobs?status=succeeded", token, nil)
	if mustObject(t, jobsResp, "counts")["succeeded"].(float64) != 3 {
		t.Fatalf("replayed event should trigger a new probe: %v", jobsResp["counts"])
	}
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/events/"+uuid.NewString()+"/replay", token, nil); status != http.StatusNotFound {
		t.Fatalf("replay missing event = %d; want 404", status)
	}
	// Pending events cannot be replayed.
	status, pendingResp := e.do(http.MethodPost, "/api/admin/agent/providers", token, map[string]any{
		"name": "Pending probe", "base_url": okServer.URL + "/v1", "models": []string{"m1"}, "default_model": "m1",
	})
	if status != http.StatusCreated {
		t.Fatalf("create pending provider = %d %v", status, pendingResp)
	}
	_, pendingEvents := e.do(http.MethodGet, "/api/admin/agent/events?status=pending&limit=1", token, nil)
	pendingEventID := mustArray(t, pendingEvents, "events")[0].(map[string]any)["id"].(string)
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/events/"+pendingEventID+"/replay", token, nil); status != http.StatusConflict {
		t.Fatalf("replay pending event = %d; want 409", status)
	}
	w.ProcessOnce(ctx)

	// ── Run events: completed and failed ────────────────────────────────────
	_, overview := e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	analystID := findAgentByKey(t, overview, "research-analyst")["id"].(string)
	if status, run := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "prompt": "Say hello for events.",
	}); status != http.StatusOK {
		t.Fatalf("run for events = %d %v", status, run)
	}
	_, runEvents := e.do(http.MethodGet, "/api/admin/agent/events?topic=agent.run.completed&limit=5", token, nil)
	completed := mustArray(t, runEvents, "events")[0].(map[string]any)
	if completed["status"] != "pending" || completed["topic"] != "agent.run.completed" {
		t.Fatalf("run should emit an agent.run.completed event: %v", completed)
	}
	completedPayload := mustObject(t, completed, "payload")
	if completedPayload["agent_key"] != "research-analyst" || completedPayload["connection_name"] != "Healthy probe" || completedPayload["trace_id"] == "" {
		t.Fatalf("unexpected run.completed payload: %v", completedPayload)
	}
	if usage := mustObject(t, completedPayload, "usage"); usage["input"].(float64) <= 0 || usage["output"].(float64) <= 0 {
		t.Fatalf("run.completed event should carry token usage: %v", completedPayload)
	}
	w.ProcessOnce(ctx)
	_, runEvents = e.do(http.MethodGet, "/api/admin/agent/events?topic=agent.run.completed&limit=5", token, nil)
	if mustArray(t, runEvents, "events")[0].(map[string]any)["status"] != "processed" {
		t.Fatalf("run.completed event should be processed: %v", runEvents)
	}

	// A failing provider run emits agent.run.failed, which schedules a probe.
	status, failProvResp := e.do(http.MethodPost, "/api/admin/agent/providers", token, map[string]any{
		"name": "Run failure provider", "base_url": badServer.URL + "/v1", "models": []string{"m1"}, "default_model": "m1",
	})
	if status != http.StatusCreated {
		t.Fatalf("create failure provider = %d %v", status, failProvResp)
	}
	failProviderID := mustObject(t, failProvResp, "provider")["id"].(string)
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "connection_id": failProviderID, "prompt": "This model call will fail.",
	}); status != http.StatusBadGateway {
		t.Fatalf("failing provider run = %d; want 502", status)
	}
	_, failedEventsResp := e.do(http.MethodGet, "/api/admin/agent/events?topic=agent.run.failed&limit=5", token, nil)
	failedEvent := mustArray(t, failedEventsResp, "events")[0].(map[string]any)
	failedPayload := mustObject(t, failedEvent, "payload")
	if failedEvent["status"] != "pending" || failedPayload["connection_id"] != failProviderID || failedPayload["stage"] != "model_call" {
		t.Fatalf("unexpected agent.run.failed event: %v", failedEvent)
	}
	w.ProcessOnce(ctx)
	_, failedEventsResp = e.do(http.MethodGet, "/api/admin/agent/events?topic=agent.run.failed&limit=5", token, nil)
	if mustArray(t, failedEventsResp, "events")[0].(map[string]any)["status"] != "processed" {
		t.Fatalf("agent.run.failed event should be processed: %v", failedEventsResp)
	}

	// ── Delegated read-only operator ────────────────────────────────────────
	status, opResp := e.do(http.MethodPost, "/api/admin/operators", token, map[string]any{
		"email": "jobs-reader@moorctl.test", "password": "reader-pass-123", "console_permissions": []string{"agent:/runs"},
	})
	if status != http.StatusCreated {
		t.Fatalf("create reader operator = %d %v", status, opResp)
	}
	readerToken := e.login("jobs-reader@moorctl.test", "reader-pass-123")
	for _, path := range []string{"/api/admin/agent/jobs", "/api/admin/agent/events", "/api/admin/agent/config"} {
		if status, _ := e.do(http.MethodGet, path, readerToken, nil); status != http.StatusOK {
			t.Fatalf("read-only %s = %d; want 200", path, status)
		}
	}
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/admin/agent/jobs/" + deadJobID + "/retry", nil},
		{http.MethodPost, "/api/admin/agent/events/" + createdEventID + "/replay", nil},
		{http.MethodPost, "/api/admin/agent/providers/" + healthyID + "/probe", nil},
	} {
		if status, _ := e.do(tc.method, tc.path, readerToken, tc.body); status != http.StatusForbidden {
			t.Fatalf("read-only %s %s = %d; want 403", tc.method, tc.path, status)
		}
	}
}

func mustSecond(t *testing.T, status int, body map[string]any) map[string]any {
	t.Helper()
	if status < 200 || status >= 300 {
		t.Fatalf("unexpected status %d: %v", status, body)
	}
	return body
}
