package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/controlplane"
	"github.com/moorctl/moorctl/internal/store"
	"github.com/moorctl/moorctl/internal/toolconn"
)

// ── Views (secrets are never included) ──────────────────────────────────────

type customToolView struct {
	ID                  string          `json:"id"`
	Name                string          `json:"name"`
	Description         string          `json:"description"`
	Method              string          `json:"method"`
	URL                 string          `json:"url"`
	HeaderNames         []string        `json:"header_names"`
	HasHeaders          bool            `json:"has_headers"`
	Parameters          json.RawMessage `json:"parameters"`
	RequiredPermissions []string        `json:"required_permissions"`
	TimeoutMS           int             `json:"timeout_ms"`
	Status              string          `json:"status"`
	LastTestedAt        *time.Time      `json:"last_tested_at"`
	LastError           string          `json:"last_error"`
	CreatedAt           time.Time       `json:"created_at"`
	UpdatedAt           time.Time       `json:"updated_at"`
}

func customToolViewOf(t store.CustomTool) customToolView {
	names := t.HeaderNames
	if names == nil {
		names = []string{}
	}
	perms := t.RequiredPermissions
	if perms == nil {
		perms = []string{}
	}
	params := t.Parameters
	if len(params) == 0 {
		params = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return customToolView{
		ID: t.ID, Name: t.Name, Description: t.Description, Method: t.Method, URL: t.URL,
		HeaderNames: names, HasHeaders: t.HeadersCiphertext != "", Parameters: params,
		RequiredPermissions: perms, TimeoutMS: t.TimeoutMS, Status: t.Status,
		LastTestedAt: t.LastTestedAt, LastError: t.LastError, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}

type mcpServerView struct {
	ID                  string          `json:"id"`
	Name                string          `json:"name"`
	Slug                string          `json:"slug"`
	URL                 string          `json:"url"`
	HeaderNames         []string        `json:"header_names"`
	HasHeaders          bool            `json:"has_headers"`
	RequiredPermissions []string        `json:"required_permissions"`
	Status              string          `json:"status"`
	Tools               []store.MCPTool `json:"tools"`
	ProtocolVersion     string          `json:"protocol_version"`
	ServerInfo          json.RawMessage `json:"server_info"`
	LastRefreshedAt     *time.Time      `json:"last_refreshed_at"`
	LastError           string          `json:"last_error"`
	CreatedAt           time.Time       `json:"created_at"`
	UpdatedAt           time.Time       `json:"updated_at"`
}

func mcpServerViewOf(m store.MCPServer) mcpServerView {
	names := m.HeaderNames
	if names == nil {
		names = []string{}
	}
	perms := m.RequiredPermissions
	if perms == nil {
		perms = []string{}
	}
	tools := m.Tools
	if tools == nil {
		tools = []store.MCPTool{}
	}
	for i := range tools {
		if len(tools[i].InputSchema) == 0 {
			tools[i].InputSchema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
	}
	info := m.ServerInfo
	if len(info) == 0 {
		info = json.RawMessage(`{}`)
	}
	return mcpServerView{
		ID: m.ID, Name: m.Name, Slug: m.Slug, URL: m.URL,
		HeaderNames: names, HasHeaders: m.HeadersCiphertext != "",
		RequiredPermissions: perms, Status: m.Status, Tools: tools,
		ProtocolVersion: m.ProtocolVersion, ServerInfo: info, LastRefreshedAt: m.LastRefreshedAt,
		LastError: m.LastError, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// ── Shared validation helpers ───────────────────────────────────────────────

func validateToolDescription(raw string) (string, error) {
	desc := strings.TrimSpace(raw)
	if desc == "" {
		return "", cpBadRequest("description is required (the model reads it to decide when to call the tool)")
	}
	if len(desc) > toolconn.MaxDescriptionLen {
		return "", cpBadRequest("description must be %d characters or fewer", toolconn.MaxDescriptionLen)
	}
	return desc, nil
}

func validateRequiredToolPermissions(raw []string) ([]string, error) {
	perms, err := controlplane.NormalizePermissionKeys(raw)
	if err != nil {
		return nil, cpBadRequest("%s", err.Error())
	}
	if len(perms) == 0 {
		return nil, cpBadRequest("required_permissions must list at least one AI permission")
	}
	return perms, nil
}

func (s *Server) sealToolHeaders(headers map[string]string) (cipher string, names []string, plain map[string]string, err error) {
	plain, names, err = toolconn.NormalizeHeaders(headers)
	if err != nil {
		return "", nil, nil, cpBadRequest("%s", err.Error())
	}
	cipher, names, err = s.toolConn.SealHeaders(plain)
	if err != nil {
		if errors.Is(err, toolconn.ErrHeaderEncryptionUnavailable) {
			return "", nil, nil, &cpError{status: http.StatusServiceUnavailable, msg: err.Error()}
		}
		return "", nil, nil, cpBadRequest("%s", err.Error())
	}
	return cipher, names, plain, nil
}

func validateMCPName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len(name) > 80 {
		return "", cpBadRequest("MCP server name must be 1-80 characters")
	}
	return name, nil
}

func mcpDiscoveryError(err error) error {
	return &cpError{status: http.StatusBadGateway, msg: "Could not connect to the MCP server: " + toolconn.ClipRunes(err.Error(), 400)}
}

// ── Custom HTTP tool handlers ───────────────────────────────────────────────

func (s *Server) handleCreateCustomTool(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	var req struct {
		Name                string            `json:"name"`
		Description         string            `json:"description"`
		Method              string            `json:"method"`
		URL                 string            `json:"url"`
		Headers             map[string]string `json:"headers"`
		Parameters          json.RawMessage   `json:"parameters"`
		RequiredPermissions []string          `json:"required_permissions"`
		TimeoutMS           int               `json:"timeout_ms"`
		Status              string            `json:"status"`
	}
	if !decodeCPJSON(w, r, &req, 64<<10) {
		return
	}
	if err := toolconn.ValidateToolName(req.Name); err != nil {
		writeCPError(w, cpBadRequest("%s", err.Error()))
		return
	}
	description, err := validateToolDescription(req.Description)
	if err != nil {
		writeCPError(w, err)
		return
	}
	method, err := toolconn.ValidateMethod(req.Method)
	if err != nil {
		writeCPError(w, cpBadRequest("%s", err.Error()))
		return
	}
	target, err := toolconn.ValidateURL(req.URL)
	if err != nil {
		writeCPError(w, cpBadRequest("%s", err.Error()))
		return
	}
	cipher, names, _, err := s.sealToolHeaders(req.Headers)
	if err != nil {
		writeCPError(w, err)
		return
	}
	params, err := toolconn.NormalizeParameters(req.Parameters)
	if err != nil {
		writeCPError(w, cpBadRequest("%s", err.Error()))
		return
	}
	perms, err := validateRequiredToolPermissions(req.RequiredPermissions)
	if err != nil {
		writeCPError(w, err)
		return
	}
	timeout, err := toolconn.ValidateTimeoutMS(req.TimeoutMS)
	if err != nil {
		writeCPError(w, cpBadRequest("%s", err.Error()))
		return
	}
	status := strings.ToLower(strings.TrimSpace(req.Status))
	if status == "" {
		status = "active"
	}
	if status != "active" && status != "disabled" {
		writeCPError(w, cpBadRequest("status must be active or disabled"))
		return
	}
	created, err := s.st.CreateCustomTool(r.Context(), store.CustomTool{
		Name: req.Name, Description: description, Method: method, URL: target,
		HeadersCiphertext: cipher, HeaderNames: names, Parameters: params,
		RequiredPermissions: perms, TimeoutMS: timeout, Status: status,
	}, actx.claims.UserID)
	if err != nil {
		if errors.Is(err, store.ErrToolNameExists) {
			writeCPError(w, cpConflict("A tool with this name already exists"))
			return
		}
		writeCPError(w, err)
		return
	}
	view := customToolViewOf(*created)
	s.cpAudit(r, actx.claims, "tool.create", "custom_tool", created.ID, nil, view, "")
	writeJSON(w, http.StatusCreated, map[string]any{"tool": view})
}

func (s *Server) handleUpdateCustomTool(w http.ResponseWriter, r *http.Request) {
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
		Name                *string           `json:"name"`
		Description         *string           `json:"description"`
		Method              *string           `json:"method"`
		URL                 *string           `json:"url"`
		Headers             map[string]string `json:"headers"`
		Parameters          json.RawMessage   `json:"parameters"`
		RequiredPermissions *[]string         `json:"required_permissions"`
		TimeoutMS           *int              `json:"timeout_ms"`
		Status              *string           `json:"status"`
	}
	if !decodeCPJSON(w, r, &req, 64<<10) {
		return
	}
	existing, err := s.st.GetCustomTool(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Tool not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	before := customToolViewOf(*existing)
	next := *existing
	if req.Name != nil && strings.TrimSpace(*req.Name) != existing.Name {
		writeCPError(w, cpBadRequest("Tool name cannot be changed after creation"))
		return
	}
	if req.Description != nil {
		desc, derr := validateToolDescription(*req.Description)
		if derr != nil {
			writeCPError(w, derr)
			return
		}
		next.Description = desc
	}
	if req.Method != nil {
		method, merr := toolconn.ValidateMethod(*req.Method)
		if merr != nil {
			writeCPError(w, cpBadRequest("%s", merr.Error()))
			return
		}
		next.Method = method
	}
	if req.URL != nil {
		target, uerr := toolconn.ValidateURL(*req.URL)
		if uerr != nil {
			writeCPError(w, cpBadRequest("%s", uerr.Error()))
			return
		}
		next.URL = target
	}
	if req.Headers != nil {
		cipher, names, _, herr := s.sealToolHeaders(req.Headers)
		if herr != nil {
			writeCPError(w, herr)
			return
		}
		next.HeadersCiphertext, next.HeaderNames = cipher, names
	}
	if len(req.Parameters) > 0 {
		params, perr := toolconn.NormalizeParameters(req.Parameters)
		if perr != nil {
			writeCPError(w, cpBadRequest("%s", perr.Error()))
			return
		}
		next.Parameters = params
	}
	if req.RequiredPermissions != nil {
		perms, perr := validateRequiredToolPermissions(*req.RequiredPermissions)
		if perr != nil {
			writeCPError(w, perr)
			return
		}
		next.RequiredPermissions = perms
	}
	if req.TimeoutMS != nil {
		timeout, terr := toolconn.ValidateTimeoutMS(*req.TimeoutMS)
		if terr != nil {
			writeCPError(w, cpBadRequest("%s", terr.Error()))
			return
		}
		next.TimeoutMS = timeout
	}
	if req.Status != nil {
		status := strings.ToLower(strings.TrimSpace(*req.Status))
		if status != "active" && status != "disabled" {
			writeCPError(w, cpBadRequest("status must be active or disabled"))
			return
		}
		next.Status = status
	}
	updated, err := s.st.UpdateCustomTool(r.Context(), parsed, next, actx.claims.UserID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Tool not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	view := customToolViewOf(*updated)
	s.cpAudit(r, actx.claims, "tool.update", "custom_tool", id, before, view, "")
	writeOK(w, map[string]any{"tool": view})
}

func (s *Server) handleDeleteCustomTool(w http.ResponseWriter, r *http.Request) {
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
	existing, err := s.st.GetCustomTool(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Tool not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	if err := s.st.DeleteCustomTool(r.Context(), parsed); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Tool not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "tool.delete", "custom_tool", id, customToolViewOf(*existing), nil, "")
	writeOK(w, map[string]any{"ok": true})
}

func (s *Server) handleTestCustomTool(w http.ResponseWriter, r *http.Request) {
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
		Args map[string]any `json:"args"`
	}
	if !decodeCPJSON(w, r, &req, 32<<10) {
		return
	}
	if req.Args == nil {
		req.Args = map[string]any{}
	}
	existing, err := s.st.GetCustomTool(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Tool not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	started := time.Now()
	result, callErr := s.toolConn.TestCustomTool(r.Context(), *existing, req.Args)
	elapsed := time.Since(started).Milliseconds()
	errText := ""
	if callErr != nil {
		errText = callErr.Error()
		if len(errText) > 500 {
			errText = errText[:500]
		}
	}
	if rerr := s.st.RecordCustomToolTest(r.Context(), parsed, errText); rerr != nil {
		writeCPError(w, rerr)
		return
	}
	updated, _ := s.st.GetCustomTool(r.Context(), parsed)
	s.cpAudit(r, actx.claims, "tool.test", "custom_tool", id, nil,
		map[string]any{"ok": callErr == nil, "duration_ms": elapsed}, "")
	resp := map[string]any{
		"ok": callErr == nil, "result": result, "error": errText, "duration_ms": elapsed,
	}
	if updated != nil {
		resp["tool"] = customToolViewOf(*updated)
	}
	writeOK(w, resp)
}

// ── MCP server handlers ─────────────────────────────────────────────────────

func (s *Server) handleCreateMCPServer(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	var req struct {
		Name                string            `json:"name"`
		Slug                string            `json:"slug"`
		URL                 string            `json:"url"`
		Headers             map[string]string `json:"headers"`
		RequiredPermissions []string          `json:"required_permissions"`
	}
	if !decodeCPJSON(w, r, &req, 64<<10) {
		return
	}
	name, err := validateMCPName(req.Name)
	if err != nil {
		writeCPError(w, err)
		return
	}
	slug := strings.TrimSpace(req.Slug)
	if slug == "" {
		slug = toolconn.Slugify(name)
	}
	if err := toolconn.ValidateSlug(slug); err != nil {
		writeCPError(w, cpBadRequest("%s", err.Error()))
		return
	}
	target, err := toolconn.ValidateURL(req.URL)
	if err != nil {
		writeCPError(w, cpBadRequest("%s", err.Error()))
		return
	}
	cipher, names, plain, err := s.sealToolHeaders(req.Headers)
	if err != nil {
		writeCPError(w, err)
		return
	}
	perms, err := validateRequiredToolPermissions(req.RequiredPermissions)
	if err != nil {
		writeCPError(w, err)
		return
	}
	discovery, err := s.toolConn.DiscoverMCP(r.Context(), target, plain)
	if err != nil {
		writeCPError(w, mcpDiscoveryError(err))
		return
	}
	tools := toolconn.BuildMCPTools(slug, discovery.Tools, nil, nil, true)
	created, err := s.st.CreateMCPServer(r.Context(), store.MCPServer{
		Name: name, Slug: slug, URL: target, HeadersCiphertext: cipher, HeaderNames: names,
		RequiredPermissions: perms, Status: "connected", Tools: tools,
		ProtocolVersion: discovery.ProtocolVersion, ServerInfo: discovery.ServerInfo,
	}, actx.claims.UserID)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrMCPServerNameTaken):
			writeCPError(w, cpConflict("An MCP server with this name already exists"))
		case errors.Is(err, store.ErrMCPServerSlugTaken):
			writeCPError(w, cpConflict("An MCP server with this slug already exists; choose another name or slug"))
		default:
			writeCPError(w, err)
		}
		return
	}
	view := mcpServerViewOf(*created)
	s.cpAudit(r, actx.claims, "tool.mcp.connect", "mcp_server", created.ID, nil, view, "")
	writeJSON(w, http.StatusCreated, map[string]any{"server": view})
}

func (s *Server) handleUpdateMCPServer(w http.ResponseWriter, r *http.Request) {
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
		Name                *string           `json:"name"`
		URL                 *string           `json:"url"`
		Headers             map[string]string `json:"headers"`
		RequiredPermissions *[]string         `json:"required_permissions"`
		EnabledTools        *[]string         `json:"enabled_tools"`
		Status              *string           `json:"status"`
	}
	if !decodeCPJSON(w, r, &req, 64<<10) {
		return
	}
	existing, err := s.st.GetMCPServer(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("MCP server not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	before := mcpServerViewOf(*existing)
	next := *existing
	if req.Name != nil {
		name, nerr := validateMCPName(*req.Name)
		if nerr != nil {
			writeCPError(w, nerr)
			return
		}
		next.Name = name
	}
	connectionChanged := false
	var plainHeaders map[string]string
	if req.URL != nil {
		target, uerr := toolconn.ValidateURL(*req.URL)
		if uerr != nil {
			writeCPError(w, cpBadRequest("%s", uerr.Error()))
			return
		}
		if target != existing.URL {
			next.URL = target
			connectionChanged = true
			plainHeaders = nil
		}
	}
	if req.Headers != nil {
		cipher, names, plain, herr := s.sealToolHeaders(req.Headers)
		if herr != nil {
			writeCPError(w, herr)
			return
		}
		next.HeadersCiphertext, next.HeaderNames = cipher, names
		plainHeaders = plain
		connectionChanged = true
	}
	if req.RequiredPermissions != nil {
		perms, perr := validateRequiredToolPermissions(*req.RequiredPermissions)
		if perr != nil {
			writeCPError(w, perr)
			return
		}
		next.RequiredPermissions = perms
	}
	var enabledFilter map[string]bool
	if req.EnabledTools != nil {
		known := map[string]bool{}
		for _, tool := range existing.Tools {
			known[tool.Name] = true
		}
		enabledFilter = map[string]bool{}
		for _, raw := range *req.EnabledTools {
			toolName := strings.TrimSpace(raw)
			if toolName == "" {
				continue
			}
			if !known[toolName] {
				writeCPError(w, cpBadRequest("Unknown MCP tool: %s", toolName))
				return
			}
			enabledFilter[toolName] = true
		}
	}
	if req.Status != nil {
		status := strings.ToLower(strings.TrimSpace(*req.Status))
		if status != "connected" && status != "disabled" {
			writeCPError(w, cpBadRequest("status must be connected or disabled"))
			return
		}
		next.Status = status
	}
	if connectionChanged {
		if plainHeaders == nil {
			opened, oerr := s.toolConn.OpenHeaders(next.HeadersCiphertext)
			if oerr != nil {
				writeCPError(w, &cpError{status: http.StatusServiceUnavailable, msg: oerr.Error()})
				return
			}
			plainHeaders = opened
		}
		discovery, derr := s.toolConn.DiscoverMCP(r.Context(), next.URL, plainHeaders)
		if derr != nil {
			writeCPError(w, mcpDiscoveryError(derr))
			return
		}
		next.Tools = toolconn.BuildMCPTools(next.Slug, discovery.Tools, enabledFilter, existing.Tools, true)
		next.ProtocolVersion = discovery.ProtocolVersion
		next.ServerInfo = discovery.ServerInfo
		now := time.Now().UTC()
		next.LastRefreshedAt = &now
		next.LastError = ""
		if next.Status != "disabled" {
			next.Status = "connected"
		}
	} else if enabledFilter != nil {
		tools := make([]store.MCPTool, len(existing.Tools))
		for i, tool := range existing.Tools {
			tool.Enabled = enabledFilter[tool.Name]
			tools[i] = tool
		}
		next.Tools = tools
	}
	updated, err := s.st.UpdateMCPServer(r.Context(), parsed, next, actx.claims.UserID)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeCPError(w, cpNotFound("MCP server not found"))
		case errors.Is(err, store.ErrMCPServerNameTaken):
			writeCPError(w, cpConflict("An MCP server with this name already exists"))
		default:
			writeCPError(w, err)
		}
		return
	}
	view := mcpServerViewOf(*updated)
	s.cpAudit(r, actx.claims, "tool.mcp.update", "mcp_server", id, before, view, "")
	writeOK(w, map[string]any{"server": view})
}

func (s *Server) handleRefreshMCPServer(w http.ResponseWriter, r *http.Request) {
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
	existing, err := s.st.GetMCPServer(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("MCP server not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	before := mcpServerViewOf(*existing)
	headers, herr := s.toolConn.OpenHeaders(existing.HeadersCiphertext)
	if herr != nil {
		writeCPError(w, &cpError{status: http.StatusServiceUnavailable, msg: herr.Error()})
		return
	}
	now := time.Now().UTC()
	discovery, derr := s.toolConn.DiscoverMCP(r.Context(), existing.URL, headers)
	if derr != nil {
		failed := *existing
		failed.Status = "error"
		failed.LastError = toolconn.ClipRunes(derr.Error(), 500)
		failed.LastRefreshedAt = &now
		failedView := mcpServerViewOf(failed)
		if updated, uerr := s.st.UpdateMCPServer(r.Context(), parsed, failed, actx.claims.UserID); uerr == nil {
			failedView = mcpServerViewOf(*updated)
		}
		s.cpAudit(r, actx.claims, "tool.mcp.refresh", "mcp_server", id, before, failedView, derr.Error())
		writeCPError(w, &cpError{status: http.StatusBadGateway, msg: "MCP refresh failed: " + toolconn.ClipRunes(derr.Error(), 400)})
		return
	}
	next := *existing
	next.Tools = toolconn.BuildMCPTools(existing.Slug, discovery.Tools, nil, existing.Tools, true)
	next.ProtocolVersion = discovery.ProtocolVersion
	next.ServerInfo = discovery.ServerInfo
	next.LastRefreshedAt = &now
	next.LastError = ""
	if next.Status != "disabled" {
		next.Status = "connected"
	}
	updated, uerr := s.st.UpdateMCPServer(r.Context(), parsed, next, actx.claims.UserID)
	if uerr != nil {
		writeCPError(w, uerr)
		return
	}
	view := mcpServerViewOf(*updated)
	s.cpAudit(r, actx.claims, "tool.mcp.refresh", "mcp_server", id, before, view, "")
	writeOK(w, map[string]any{"server": view})
}

func (s *Server) handleDeleteMCPServer(w http.ResponseWriter, r *http.Request) {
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
	existing, err := s.st.GetMCPServer(r.Context(), parsed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("MCP server not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	if err := s.st.DeleteMCPServer(r.Context(), parsed); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("MCP server not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "tool.mcp.delete", "mcp_server", id, mcpServerViewOf(*existing), nil, "")
	writeOK(w, map[string]any{"ok": true})
}
