package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/access"
	"github.com/moorctl/moorctl/internal/auth"
	"github.com/moorctl/moorctl/internal/store"
)

var emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

func validateOperatorFields(email, firstName, lastName string) (string, string, string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if len(email) < 3 || len(email) > 254 || !emailPattern.MatchString(email) {
		return "", "", "", cpBadRequest("a valid email is required")
	}
	firstName = strings.TrimSpace(firstName)
	lastName = strings.TrimSpace(lastName)
	if len(firstName) > 80 || len(lastName) > 80 {
		return "", "", "", cpBadRequest("names must be 80 characters or fewer")
	}
	return email, firstName, lastName, nil
}

func validatePassword(password string) error {
	if len(password) < auth.MinPasswordLength {
		return cpBadRequest("password must be at least %d characters", auth.MinPasswordLength)
	}
	if len(password) > 200 {
		return cpBadRequest("password is too long (max 200 characters)")
	}
	return nil
}

func operatorPayload(user *store.AdminUser) userViewPayload {
	return userView(user, effectiveFor(user))
}

// handleListOperators lists the members of the current organization (super admin only).
func (s *Server) handleListOperators(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	users, err := s.st.ListOrgMembers(r.Context(), actx.orgID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	out := make([]userViewPayload, 0, len(users))
	for i := range users {
		out = append(out, operatorPayload(&users[i]))
	}
	writeOK(w, map[string]any{"operators": out})
}

// handleCreateOperator adds a member to the current organization. A new email
// creates a global account with the supplied password; an existing account is
// attached only when the supplied password matches that account, so an org
// admin cannot claim someone else's identity.
func (s *Server) handleCreateOperator(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	var req struct {
		Email              string   `json:"email"`
		FirstName          string   `json:"first_name"`
		LastName           string   `json:"last_name"`
		Password           string   `json:"password"`
		IsSuperAdmin       bool     `json:"is_super_admin"`
		ConsolePermissions []string `json:"console_permissions"`
	}
	if !decodeCPJSON(w, r, &req, 16<<10) {
		return
	}
	email, firstName, lastName, err := validateOperatorFields(req.Email, req.FirstName, req.LastName)
	if err != nil {
		writeCPError(w, err)
		return
	}
	if err := validatePassword(req.Password); err != nil {
		writeCPError(w, err)
		return
	}
	perms := access.AllKeys()
	if !req.IsSuperAdmin {
		normalized, err := access.NormalizePermissions(req.ConsolePermissions)
		if err != nil {
			writeCPError(w, cpBadRequest("%s", err.Error()))
			return
		}
		perms = normalized
	}

	var userID uuid.UUID
	existing, gerr := s.st.GetUserByEmail(r.Context(), email)
	switch {
	case gerr == nil:
		if !existing.IsActive {
			writeCPError(w, cpConflict("An account with this email exists but is inactive"))
			return
		}
		if !auth.CheckPassword(existing.PasswordHash, req.Password) {
			writeCPError(w, cpConflict("An account with this email already exists; enter that account's password to add it to this organization"))
			return
		}
		userID, _ = uuid.Parse(existing.ID)
	case errors.Is(gerr, store.ErrNotFound):
		hash, err := auth.HashPassword(req.Password)
		if err != nil {
			writeCPError(w, err)
			return
		}
		created, err := s.st.CreateUserAccount(r.Context(), email, hash, firstName, lastName)
		if err != nil {
			if errors.Is(err, store.ErrEmailExists) {
				writeCPError(w, cpConflict("An account with this email already exists"))
				return
			}
			writeCPError(w, err)
			return
		}
		userID, _ = uuid.Parse(created.ID)
	default:
		writeCPError(w, gerr)
		return
	}
	if err := s.st.AddOrgMembership(r.Context(), actx.orgID, userID, req.IsSuperAdmin, perms, true); err != nil {
		if errors.Is(err, store.ErrAlreadyMember) {
			writeCPError(w, cpConflict("This account is already a member of the organization"))
			return
		}
		writeCPError(w, err)
		return
	}
	user, err := s.st.GetUserForOrg(r.Context(), actx.orgID, userID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "operator.create", "admin_user", user.ID, nil, operatorPayload(user), "")
	writeJSON(w, http.StatusCreated, map[string]any{"operator": operatorPayload(user)})
}

// handleUpdateOperator updates an organization member's name, password,
// active state or console tabs.
func (s *Server) handleUpdateOperator(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		FirstName          *string   `json:"first_name"`
		LastName           *string   `json:"last_name"`
		Password           *string   `json:"password"`
		IsActive           *bool     `json:"is_active"`
		ConsolePermissions *[]string `json:"console_permissions"`
	}
	if !decodeCPJSON(w, r, &req, 16<<10) {
		return
	}
	targetID, err := uuid.Parse(id)
	if err != nil {
		writeCPError(w, cpBadRequest("Invalid id"))
		return
	}
	target, err := s.st.GetUserForOrg(r.Context(), actx.orgID, targetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Operator not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	before := operatorPayload(target)

	firstName, lastName := target.FirstName, target.LastName
	if req.FirstName != nil {
		firstName = *req.FirstName
	}
	if req.LastName != nil {
		lastName = *req.LastName
	}
	if _, _, _, err := validateOperatorFields(target.Email, firstName, lastName); err != nil {
		writeCPError(w, err)
		return
	}

	nextActive := target.IsActive
	if req.IsActive != nil {
		nextActive = *req.IsActive
	}
	if target.ID == actx.user.ID && !nextActive {
		writeCPError(w, cpBadRequest("You cannot deactivate your own account"))
		return
	}
	if target.IsSuperAdmin && target.IsActive && !nextActive {
		others, err := s.st.CountActiveSuperAdmins(r.Context(), actx.orgID, targetID)
		if err != nil {
			writeCPError(w, err)
			return
		}
		if others == 0 {
			writeCPError(w, cpConflict("At least one active super admin is required"))
			return
		}
	}

	nextPerms := access.AllKeys()
	if !target.IsSuperAdmin {
		if req.ConsolePermissions != nil {
			normalized, err := access.NormalizePermissions(*req.ConsolePermissions)
			if err != nil {
				writeCPError(w, cpBadRequest("%s", err.Error()))
				return
			}
			nextPerms = normalized
		} else {
			nextPerms = effectiveFor(target).Permissions
		}
	}

	if req.FirstName != nil || req.LastName != nil {
		if err := s.st.UpdateUserProfile(r.Context(), targetID, firstName, lastName); err != nil {
			writeCPError(w, err)
			return
		}
	}
	if req.IsActive != nil || req.ConsolePermissions != nil {
		if err := s.st.UpdateOrgMembership(r.Context(), actx.orgID, targetID, nextActive, target.IsSuperAdmin, nextPerms); err != nil {
			writeCPError(w, err)
			return
		}
	}
	if req.Password != nil {
		if err := validatePassword(*req.Password); err != nil {
			writeCPError(w, err)
			return
		}
		hash, err := auth.HashPassword(*req.Password)
		if err != nil {
			writeCPError(w, err)
			return
		}
		if err := s.st.UpdateUserPassword(r.Context(), targetID, hash); err != nil {
			writeCPError(w, err)
			return
		}
	}
	updated, err := s.st.GetUserForOrg(r.Context(), actx.orgID, targetID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	after := operatorPayload(updated)
	s.cpAudit(r, actx.claims, "operator.update", "admin_user", id, before, after, "")
	writeOK(w, map[string]any{"operator": after})
}

// handleDeleteOperator removes a member from the current organization (super admin only).
func (s *Server) handleDeleteOperator(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	targetID, err := uuid.Parse(id)
	if err != nil {
		writeCPError(w, cpBadRequest("Invalid id"))
		return
	}
	if targetID == actx.claims.UserID {
		writeCPError(w, cpBadRequest("You cannot delete your own account"))
		return
	}
	target, err := s.st.GetUserForOrg(r.Context(), actx.orgID, targetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Operator not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	if target.IsSuperAdmin && target.IsActive {
		others, err := s.st.CountActiveSuperAdmins(r.Context(), actx.orgID, targetID)
		if err != nil {
			writeCPError(w, err)
			return
		}
		if others == 0 {
			writeCPError(w, cpConflict("At least one active super admin is required"))
			return
		}
	}
	if err := s.st.RemoveOrgMembership(r.Context(), actx.orgID, targetID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Operator not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "operator.delete", "admin_user", id, operatorPayload(target), nil, "")
	writeOK(w, map[string]any{"ok": true})
}
