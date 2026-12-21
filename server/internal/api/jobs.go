package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/store"
)

// handleListJobs returns recent background jobs and counts per status.
func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	switch status {
	case "", store.JobQueued, store.JobRunning, store.JobSucceeded, store.JobFailed, store.JobDead:
	default:
		writeErr(w, http.StatusBadRequest, "status must be queued, running, succeeded, failed or dead")
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	if len(kind) > 80 {
		writeErr(w, http.StatusBadRequest, "kind is too long")
		return
	}
	jobs, err := s.st.ListJobs(r.Context(), queryInt(r, "limit", 30, 1, 100), status, kind)
	if err != nil {
		writeCPError(w, err)
		return
	}
	counts, err := s.st.JobCounts(r.Context())
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"jobs": jobs, "counts": counts})
}

// handleRetryJob resets a failed or dead job so it runs again.
func (s *Server) handleRetryJob(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		writeCPError(w, cpBadRequest("Invalid id"))
		return
	}
	job, err := s.st.RetryJob(r.Context(), parsed)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeCPError(w, cpNotFound("Job not found"))
		case errors.Is(err, store.ErrJobNotRetryable):
			writeCPError(w, cpConflict("Only failed or dead jobs can be retried"))
		default:
			writeCPError(w, err)
		}
		return
	}
	s.cpAudit(r, actx.claims, "job.retry", "job", id, nil, map[string]any{"kind": job.Kind, "status": job.Status}, "")
	writeOK(w, map[string]any{"job": job})
}

// handleListEvents returns recent domain events and counts per status.
func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	switch status {
	case "", store.EventPending, store.EventProcessing, store.EventProcessed, store.EventFailed, store.EventDead:
	default:
		writeErr(w, http.StatusBadRequest, "status must be pending, processing, processed, failed or dead")
		return
	}
	topic := strings.TrimSpace(r.URL.Query().Get("topic"))
	if len(topic) > 120 {
		writeErr(w, http.StatusBadRequest, "topic is too long")
		return
	}
	events, err := s.st.ListEvents(r.Context(), queryInt(r, "limit", 30, 1, 100), status, topic)
	if err != nil {
		writeCPError(w, err)
		return
	}
	counts, err := s.st.EventCounts(r.Context())
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"events": events, "counts": counts})
}

// handleReplayEvent queues a processed, failed or dead event for processing again.
func (s *Server) handleReplayEvent(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		writeCPError(w, cpBadRequest("Invalid id"))
		return
	}
	ev, err := s.st.ReplayEvent(r.Context(), parsed)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeCPError(w, cpNotFound("Event not found"))
		case errors.Is(err, store.ErrEventNotReplayable):
			writeCPError(w, cpConflict("Only processed, failed or dead events can be replayed"))
		default:
			writeCPError(w, err)
		}
		return
	}
	s.cpAudit(r, actx.claims, "event.replay", "event", id, nil, map[string]any{"topic": ev.Topic, "status": ev.Status}, "")
	writeOK(w, map[string]any{"event": ev})
}
