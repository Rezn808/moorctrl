package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/playbook"
	"github.com/moorctl/moorctl/internal/store"
)

type playbookTemplateView struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Vertical    string   `json:"vertical"`
	TriggerType string   `json:"trigger_type"`
	Agents      []string `json:"agents"`
	Steps       []string `json:"steps"`
	Installed   bool     `json:"installed"`
}

type playbookSetupStatus struct {
	Providers       int `json:"providers"`
	Channels        int `json:"channels"`
	Contacts        int `json:"contacts"`
	Agents          int `json:"agents"`
	Playbooks       int `json:"playbooks"`
	ActivePlaybooks int `json:"active_playbooks"`
}

// handleListPlaybookTemplates returns the starter templates plus whether each
// is installed and the organization's setup progress (onboarding wizard).
func (s *Server) handleListPlaybookTemplates(w http.ResponseWriter, r *http.Request) {
	playbooks, err := s.st.ListPlaybooks(r.Context())
	if err != nil {
		writeCPError(w, err)
		return
	}
	installed := map[string]bool{}
	active := 0
	for _, pb := range playbooks {
		installed[strings.ToLower(pb.Key)] = true
		if pb.TemplateKey != "" {
			installed[strings.ToLower(pb.TemplateKey)] = true
		}
		if pb.Status == "active" {
			active++
		}
	}
	templates := []playbookTemplateView{}
	for _, tpl := range playbook.Templates() {
		agents := []string{}
		for _, a := range tpl.Agents {
			agents = append(agents, a.Name)
		}
		steps := []string{}
		for _, stp := range tpl.Steps {
			label := stp.Label
			if label == "" {
				label = stp.Type
			}
			steps = append(steps, label)
		}
		templates = append(templates, playbookTemplateView{
			Key: tpl.Key, Name: tpl.Name, Description: tpl.Description, Vertical: tpl.Vertical,
			TriggerType: tpl.TriggerType, Agents: agents, Steps: steps, Installed: installed[strings.ToLower(tpl.Key)],
		})
	}
	providers, _ := s.st.ListProviderConnections(r.Context())
	channels, _ := s.st.ListChannelConnections(r.Context())
	configuredChannels := 0
	for _, c := range channels {
		if c.Status == "configured" {
			configuredChannels++
		}
	}
	contacts, _ := s.st.ListContacts(r.Context(), "", 500)
	agents, _ := store.LoadCPAgents(r.Context(), s.st.DB)
	writeOK(w, map[string]any{
		"templates": templates,
		"setup": playbookSetupStatus{
			Providers: len(providers), Channels: configuredChannels, Contacts: len(contacts),
			Agents: len(agents), Playbooks: len(playbooks), ActivePlaybooks: active,
		},
	})
}

// handleInstallPlaybookTemplates installs starter playbooks (and their agents).
func (s *Server) handleInstallPlaybookTemplates(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	var req struct {
		Keys []string `json:"keys"`
	}
	if !decodeCPJSON(w, r, &req, 8<<10) {
		return
	}
	installed, err := playbook.InstallTemplates(r.Context(), s.st, req.Keys, actx.claims.UserID)
	if err != nil {
		writeCPError(w, cpBadRequest("%s", err.Error()))
		return
	}
	keys := make([]string, 0, len(installed))
	for _, pb := range installed {
		keys = append(keys, pb.Key)
	}
	s.cpAudit(r, actx.claims, "playbook.install", "playbook", strings.Join(keys, ","), nil,
		map[string]any{"installed": keys, "requested": req.Keys}, "")
	all, err := s.st.ListPlaybooks(r.Context())
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"installed": installed, "playbooks": all})
}

func (s *Server) handleListPlaybooks(w http.ResponseWriter, r *http.Request) {
	playbooks, err := s.st.ListPlaybooks(r.Context())
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"playbooks": playbooks})
}

func validatePlaybookTrigger(triggerType string, cfg json.RawMessage) (string, json.RawMessage, error) {
	if cfg == nil || len(cfg) == 0 {
		cfg = json.RawMessage(`{}`)
	}
	var parsed playbook.TriggerConfig
	if err := json.Unmarshal(cfg, &parsed); err != nil {
		return "", nil, cpBadRequest("trigger_config must be a JSON object")
	}
	if parsed.Keyword != "" && len(parsed.Keyword) > 120 {
		return "", nil, cpBadRequest("trigger keyword must be 120 characters or fewer")
	}
	if parsed.ChannelID != "" {
		if _, err := uuid.Parse(parsed.ChannelID); err != nil {
			return "", nil, cpBadRequest("trigger_config.channel_id must be a valid UUID")
		}
	}
	if triggerType == "" {
		triggerType = "manual"
	}
	if !playbook.SupportedTrigger(triggerType) {
		return "", nil, cpBadRequest("trigger_type must be inbound_message, contact_added or manual")
	}
	clean, _ := json.Marshal(parsed)
	return triggerType, clean, nil
}

func (s *Server) validatePlaybookSteps(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	steps, err := playbook.ParseSteps(raw)
	if err != nil {
		return nil, cpBadRequest("steps must be a JSON array of step objects")
	}
	if err := playbook.ValidateSteps(steps); err != nil {
		return nil, cpBadRequest("%s", err.Error())
	}
	agents, aerr := store.LoadCPAgents(ctx, s.st.DB)
	if aerr != nil {
		return nil, aerr
	}
	known := map[string]bool{}
	for i := range agents {
		known[agents[i].ID] = true
	}
	for i := range steps {
		if steps[i].Type == "agent" {
			if !known[strings.TrimSpace(steps[i].AgentID)] {
				return nil, cpBadRequest("step %s: agent_id does not reference an agent in this organization", steps[i].ID)
			}
		}
	}
	clean, _ := json.Marshal(steps)
	return clean, nil
}

func (s *Server) handleCreatePlaybook(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	var req struct {
		Key           string          `json:"key"`
		Name          string          `json:"name"`
		Description   string          `json:"description"`
		Status        string          `json:"status"`
		TriggerType   string          `json:"trigger_type"`
		TriggerConfig json.RawMessage `json:"trigger_config"`
		Steps         json.RawMessage `json:"steps"`
	}
	if !decodeCPJSON(w, r, &req, 64<<10) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 100 {
		writeCPError(w, cpBadRequest("name must be 1-100 characters"))
		return
	}
	desc := strings.TrimSpace(req.Description)
	if len(desc) > 500 {
		writeCPError(w, cpBadRequest("description must be 500 characters or fewer"))
		return
	}
	status := strings.ToLower(strings.TrimSpace(req.Status))
	if status == "" {
		status = "paused"
	}
	if status != "active" && status != "paused" {
		writeCPError(w, cpBadRequest("status must be active or paused"))
		return
	}
	triggerType, triggerCfg, err := validatePlaybookTrigger(req.TriggerType, req.TriggerConfig)
	if err != nil {
		writeCPError(w, err)
		return
	}
	steps, err := s.validatePlaybookSteps(r.Context(), req.Steps)
	if err != nil {
		writeCPError(w, err)
		return
	}
	key, err := cpNormalizeKey(req.Key, name)
	if err != nil {
		writeCPError(w, err)
		return
	}
	created, err := s.st.CreatePlaybook(r.Context(), store.Playbook{
		Key: key, Name: name, Description: desc, Status: status, TriggerType: triggerType,
		TriggerConfig: triggerCfg, Steps: steps,
	}, actx.claims.UserID)
	if err != nil {
		if errors.Is(err, store.ErrPlaybookKeyExists) {
			writeCPError(w, cpConflict("A playbook with this key already exists"))
			return
		}
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "playbook.create", "playbook", created.ID, nil, created, "")
	writeJSON(w, http.StatusCreated, map[string]any{"playbook": created})
}

func (s *Server) handleUpdatePlaybook(w http.ResponseWriter, r *http.Request) {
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
	var req struct {
		Name          *string         `json:"name"`
		Description   *string         `json:"description"`
		Status        *string         `json:"status"`
		TriggerType   *string         `json:"trigger_type"`
		TriggerConfig json.RawMessage `json:"trigger_config"`
		Steps         json.RawMessage `json:"steps"`
	}
	if !decodeCPJSON(w, r, &req, 64<<10) {
		return
	}
	existing, err := s.st.GetPlaybook(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Playbook not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	next := *existing
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || len(name) > 100 {
			writeCPError(w, cpBadRequest("name must be 1-100 characters"))
			return
		}
		next.Name = name
	}
	if req.Description != nil {
		desc := strings.TrimSpace(*req.Description)
		if len(desc) > 500 {
			writeCPError(w, cpBadRequest("description must be 500 characters or fewer"))
			return
		}
		next.Description = desc
	}
	if req.Status != nil {
		status := strings.ToLower(strings.TrimSpace(*req.Status))
		if status != "active" && status != "paused" {
			writeCPError(w, cpBadRequest("status must be active or paused"))
			return
		}
		next.Status = status
	}
	if req.TriggerType != nil || len(req.TriggerConfig) > 0 {
		tt := next.TriggerType
		if req.TriggerType != nil {
			tt = *req.TriggerType
		}
		cfg := next.TriggerConfig
		if len(req.TriggerConfig) > 0 {
			cfg = req.TriggerConfig
		}
		cleanType, cleanCfg, verr := validatePlaybookTrigger(tt, cfg)
		if verr != nil {
			writeCPError(w, verr)
			return
		}
		next.TriggerType, next.TriggerConfig = cleanType, cleanCfg
	}
	if len(req.Steps) > 0 {
		steps, verr := s.validatePlaybookSteps(r.Context(), req.Steps)
		if verr != nil {
			writeCPError(w, verr)
			return
		}
		next.Steps = steps
	}
	updated, err := s.st.UpdatePlaybook(r.Context(), parsed, next, actx.claims.UserID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Playbook not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "playbook.update", "playbook", id, existing, updated, "")
	writeOK(w, map[string]any{"playbook": updated})
}

func (s *Server) handleDeletePlaybook(w http.ResponseWriter, r *http.Request) {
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
	existing, err := s.st.GetPlaybook(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Playbook not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	if err := s.st.DeletePlaybook(r.Context(), parsed); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Playbook not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "playbook.delete", "playbook", id, existing, nil, "")
	writeOK(w, map[string]any{"ok": true})
}

func (s *Server) handleRunPlaybook(w http.ResponseWriter, r *http.Request) {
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
	var req struct {
		ContactID string `json:"contact_id"`
	}
	if !decodeCPJSON(w, r, &req, 4<<10) {
		return
	}
	contactUUID, perr := uuid.Parse(strings.TrimSpace(req.ContactID))
	if perr != nil {
		writeCPError(w, cpBadRequest("contact_id is required and must be a valid UUID"))
		return
	}
	pb, err := s.st.GetPlaybook(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Playbook not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	if _, cerr := s.st.GetContact(r.Context(), contactUUID); cerr != nil {
		if errors.Is(cerr, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Contact not found"))
			return
		}
		writeCPError(w, cerr)
		return
	}
	run, rerr := playbook.StartManual(r.Context(), s.st, pb, contactUUID)
	if rerr != nil {
		writeCPError(w, rerr)
		return
	}
	s.cpAudit(r, actx.claims, "playbook.run", "playbook", id, nil,
		map[string]any{"run_id": run.ID, "contact_id": contactUUID.String(), "trigger": "manual"}, "")
	writeJSON(w, http.StatusCreated, map[string]any{"run": run})
}

func (s *Server) handleListPlaybookRuns(w http.ResponseWriter, r *http.Request) {
	var pbID *uuid.UUID
	if raw := strings.TrimSpace(r.URL.Query().Get("playbook_id")); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "playbook_id must be a valid UUID")
			return
		}
		pbID = &parsed
	}
	runs, err := s.st.ListPlaybookRuns(r.Context(), pbID, queryInt(r, "limit", 50, 1, 200))
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"runs": runs})
}
