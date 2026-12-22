// Package worker runs moorCtlr's durable background queues: domain events and
// jobs. It is embedded in the API server process and safe to run with
// PostgreSQL row locking (FOR UPDATE SKIP LOCKED).
package worker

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
	"github.com/moorctl/moorctl/internal/playbook"
	"github.com/moorctl/moorctl/internal/secret"
	"github.com/moorctl/moorctl/internal/store"
)

// Worker processes due events and jobs.
type Worker struct {
	st            *store.Store
	secrets       *secret.Box
	ProbeInterval time.Duration
	Backoff       time.Duration
	ProbeTimeout  time.Duration
	BatchSize     int
	// PhotonAPIBaseURL is the outbound messaging API base used by message.send
	// jobs (defaults to https://api.photon.codes).
	PhotonAPIBaseURL string
	// Runner executes the agent steps of playbook runs. When nil, agent steps
	// fail with a clear error while send_message and wait steps still work.
	Runner *agent.Runner
}

// New builds a worker. probeInterval controls how often providers are
// re-probed; backoff is the delay before retrying a failed job or event.
func New(st *store.Store, secrets *secret.Box, probeInterval, backoff time.Duration) *Worker {
	if probeInterval <= 0 {
		probeInterval = 15 * time.Minute
	}
	if backoff <= 0 {
		backoff = 20 * time.Second
	}
	return &Worker{
		st: st, secrets: secrets, ProbeInterval: probeInterval, Backoff: backoff,
		ProbeTimeout: 15 * time.Second, BatchSize: 10, PhotonAPIBaseURL: "https://api.photon.codes",
	}
}

// Run processes the queues until the context is cancelled. It schedules an
// initial provider health sweep and then repeats it every ProbeInterval.
func (w *Worker) Run(ctx context.Context, tick time.Duration) {
	if tick <= 0 {
		tick = 5 * time.Second
	}
	if n, err := w.ScheduleProviderProbesAll(ctx); err != nil {
		log.Printf("[worker] schedule provider probes failed: %v", err)
	} else if n > 0 {
		log.Printf("[worker] scheduled %d provider probe(s)", n)
	}
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	sweep := time.NewTicker(w.ProbeInterval)
	defer sweep.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sweep.C:
			if n, err := w.ScheduleProviderProbesAll(ctx); err != nil {
				log.Printf("[worker] schedule provider probes failed: %v", err)
			} else if n > 0 {
				log.Printf("[worker] scheduled %d provider probe(s)", n)
			}
		case <-ticker.C:
			w.ProcessOnce(ctx)
		}
	}
}

// withEntityOrg scopes a worker context to the organization that owns an event
// or job so tenant-scoped store calls succeed.
func withEntityOrg(ctx context.Context, orgID string) context.Context {
	if parsed, err := uuid.Parse(strings.TrimSpace(orgID)); err == nil {
		return store.WithOrg(ctx, parsed)
	}
	return ctx
}

// ScheduleProviderProbesAll runs ScheduleProviderProbes for every organization.
func (w *Worker) ScheduleProviderProbesAll(ctx context.Context) (int, error) {
	orgs, err := w.st.ListOrganizations(ctx)
	if err != nil {
		return 0, err
	}
	scheduled := 0
	for _, org := range orgs {
		id, err := uuid.Parse(org.ID)
		if err != nil {
			continue
		}
		n, err := w.ScheduleProviderProbes(store.WithOrg(ctx, id))
		scheduled += n
		if err != nil {
			return scheduled, err
		}
	}
	return scheduled, nil
}

// ScheduleProviderProbes queues a probe job for every provider connection in
// the context's organization whose health check is missing or older than
// ProbeInterval. Connections that already have an active probe job are skipped
// by the dedupe in the store.
func (w *Worker) ScheduleProviderProbes(ctx context.Context) (int, error) {
	connections, err := w.st.ListProviderConnections(ctx)
	if err != nil {
		return 0, err
	}
	scheduled := 0
	cutoff := time.Now().Add(-w.ProbeInterval)
	for _, conn := range connections {
		if conn.LastCheckedAt != nil && conn.LastCheckedAt.After(cutoff) {
			continue
		}
		id, err := uuid.Parse(conn.ID)
		if err != nil {
			continue
		}
		_, created, err := w.st.EnqueueProviderProbe(ctx, id)
		if err != nil {
			return scheduled, err
		}
		if created {
			scheduled++
		}
	}
	return scheduled, nil
}

// ProcessOnce drains due events and due jobs (including retries with zero
// backoff) and returns how many events and jobs were handled.
func (w *Worker) ProcessOnce(ctx context.Context) (eventsProcessed, jobsProcessed int) {
	for i := 0; i < 10; i++ {
		events, err := w.st.ClaimDueEvents(ctx, w.BatchSize)
		if err != nil {
			log.Printf("[worker] claim events failed: %v", err)
			break
		}
		if len(events) == 0 {
			break
		}
		for _, ev := range events {
			w.processEvent(withEntityOrg(ctx, ev.OrgID), ev)
			eventsProcessed++
		}
	}
	for i := 0; i < 10; i++ {
		jobs, err := w.st.ClaimDueJobs(ctx, w.BatchSize)
		if err != nil {
			log.Printf("[worker] claim jobs failed: %v", err)
			break
		}
		if len(jobs) == 0 {
			break
		}
		for _, job := range jobs {
			w.processJob(withEntityOrg(ctx, job.OrgID), job)
			jobsProcessed++
		}
	}
	// Advance due playbook runs (send_message, wait and agent steps).
	engine := playbook.New(w.st, w.Runner)
	for i := 0; i < 10; i++ {
		runs, err := w.st.ClaimDuePlaybookRuns(ctx, w.BatchSize)
		if err != nil {
			log.Printf("[worker] claim playbook runs failed: %v", err)
			break
		}
		if len(runs) == 0 {
			break
		}
		for _, run := range runs {
			id, perr := uuid.Parse(run.ID)
			if perr != nil {
				continue
			}
			if aerr := engine.Advance(withEntityOrg(ctx, run.OrgID), id); aerr != nil {
				log.Printf("[worker] playbook run %s advance failed: %v", run.ID, aerr)
			}
		}
	}
	return eventsProcessed, jobsProcessed
}

func (w *Worker) processEvent(ctx context.Context, ev store.Event) {
	id, err := uuid.Parse(ev.ID)
	if err != nil {
		return
	}
	if err := w.handleEvent(ctx, ev); err != nil {
		log.Printf("[worker] event %s (%s) failed: %v", ev.ID, ev.Topic, err)
		_ = w.st.FailEvent(ctx, id, ev.Attempts, ev.MaxAttempts, err.Error(), w.Backoff)
		return
	}
	if err := w.st.MarkEventProcessed(ctx, id); err != nil {
		log.Printf("[worker] mark event %s processed failed: %v", ev.ID, err)
	}
}

func (w *Worker) processJob(ctx context.Context, job store.Job) {
	id, err := uuid.Parse(job.ID)
	if err != nil {
		return
	}
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("[worker] job %s (%s) panicked: %v", job.ID, job.Kind, rec)
			_ = w.st.FailJob(ctx, id, job.Attempts, job.MaxAttempts, fmt.Sprintf("job panicked: %v", rec), w.Backoff)
		}
	}()
	result, err := w.executeJob(ctx, job)
	if err != nil {
		log.Printf("[worker] job %s (%s) attempt %d/%d failed: %v", job.ID, job.Kind, job.Attempts, job.MaxAttempts, err)
		_ = w.st.FailJob(ctx, id, job.Attempts, job.MaxAttempts, err.Error(), w.Backoff)
		return
	}
	if result == nil {
		result = map[string]any{"ok": true}
	}
	if err := w.st.CompleteJob(ctx, id, result); err != nil {
		log.Printf("[worker] complete job %s failed: %v", job.ID, err)
	}
}

// handleEvent performs the side effects for one event. Events that only need
// to be recorded are acknowledged without further work.
func (w *Worker) handleEvent(ctx context.Context, ev store.Event) error {
	switch ev.Topic {
	case store.TopicProviderCreated, store.TopicProviderUpdated:
		var p struct {
			ProviderID string `json:"provider_id"`
		}
		_ = json.Unmarshal(ev.Payload, &p)
		if id, err := uuid.Parse(strings.TrimSpace(p.ProviderID)); err == nil {
			_, _, err = w.st.EnqueueProviderProbe(ctx, id)
			return err
		}
		return nil
	case store.TopicRunFailed:
		var p struct {
			ConnectionID string `json:"connection_id"`
		}
		_ = json.Unmarshal(ev.Payload, &p)
		id, err := uuid.Parse(strings.TrimSpace(p.ConnectionID))
		if err != nil {
			return nil
		}
		// The provider may have been deleted since the failure.
		if _, err := w.st.GetProviderConnection(ctx, id); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			return err
		}
		_, _, err = w.st.EnqueueProviderProbe(ctx, id)
		return err
	default:
		return nil
	}
}

func (w *Worker) executeJob(ctx context.Context, job store.Job) (map[string]any, error) {
	switch job.Kind {
	case store.JobKindProviderProbe:
		var p struct {
			ProviderID string `json:"provider_id"`
		}
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			return nil, fmt.Errorf("invalid provider.probe payload")
		}
		id, err := uuid.Parse(strings.TrimSpace(p.ProviderID))
		if err != nil {
			return nil, fmt.Errorf("invalid provider_id in payload")
		}
		return w.probeProvider(ctx, id)
	case store.JobKindMessageSend:
		var p struct {
			MessageID string `json:"message_id"`
		}
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			return nil, fmt.Errorf("invalid message.send payload")
		}
		id, err := uuid.Parse(strings.TrimSpace(p.MessageID))
		if err != nil {
			return nil, fmt.Errorf("invalid message_id in payload")
		}
		return messaging.SendQueuedMessage(ctx, w.st, w.secrets, w.PhotonAPIBaseURL, id)
	default:
		return nil, fmt.Errorf("unknown job kind: %s", job.Kind)
	}
}

// probeProvider checks that a provider connection is reachable and its
// credentials are accepted by listing its models. Providers that do not expose
// a models endpoint (HTTP 404/405) are still considered healthy. The result is
// written back to the connection's health columns.
func (w *Worker) probeProvider(ctx context.Context, providerID uuid.UUID) (map[string]any, error) {
	conn, err := w.st.GetProviderConnection(ctx, providerID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return map[string]any{"skipped": true, "reason": "provider connection no longer exists"}, nil
		}
		return nil, err
	}
	key := ""
	if conn.APIKeyCiphertext != "" {
		if w.secrets == nil {
			msg := "saved API key cannot be decrypted: encryption key is not configured"
			_ = w.st.UpdateProviderHealth(ctx, providerID, "unhealthy", msg)
			return nil, errors.New(msg)
		}
		plain, err := w.secrets.Open(conn.APIKeyCiphertext)
		if err != nil {
			msg := "saved API key could not be decrypted; re-save it in Model providers"
			_ = w.st.UpdateProviderHealth(ctx, providerID, "unhealthy", msg)
			return nil, errors.New(msg)
		}
		key = plain
	}
	client := agent.NewLLMClient(conn.Kind, conn.BaseURL, key, w.ProbeTimeout)
	probeCtx, cancel := context.WithTimeout(ctx, w.ProbeTimeout+2*time.Second)
	defer cancel()
	started := time.Now()
	models, err := client.ListModels(probeCtx)
	durationMS := time.Since(started).Milliseconds()
	if err != nil {
		// A missing models endpoint means the provider is reachable but does
		// not support listing models; treat it as healthy.
		msg := err.Error()
		if strings.Contains(msg, "HTTP 404") || strings.Contains(msg, "HTTP 405") || strings.Contains(msg, "HTTP 501") {
			if uerr := w.st.UpdateProviderHealth(ctx, providerID, "healthy", ""); uerr != nil {
				return nil, uerr
			}
			return map[string]any{
				"provider_id": providerID.String(), "name": conn.Name, "kind": conn.Kind,
				"healthy": true, "models": 0, "duration_ms": durationMS,
				"note": "provider does not expose a models endpoint",
			}, nil
		}
		_ = w.st.UpdateProviderHealth(ctx, providerID, "unhealthy", msg)
		return nil, fmt.Errorf("provider probe failed: %s", msg)
	}
	if uerr := w.st.UpdateProviderHealth(ctx, providerID, "healthy", ""); uerr != nil {
		return nil, uerr
	}
	return map[string]any{
		"provider_id": providerID.String(), "name": conn.Name, "kind": conn.Kind,
		"healthy": true, "models": len(models), "duration_ms": durationMS,
	}, nil
}
