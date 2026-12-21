package controlplane

import (
	"fmt"
	"sort"
	"strings"
)

// Agent is the control-plane view of a registered AI agent definition.
type Agent struct {
	ID          string
	Key         string
	Name        string
	Status      string
	Autonomy    string
	Permissions []string
	Skills      []string
	Guardrails  Guardrails
}

// TeamMember links one agent to a team with a role and stage ownership.
type TeamMember struct {
	AgentID     string
	Role        string
	Stage       string
	HandoffRule string
	Position    int
}

// Team is the control-plane view of an AI team.
type Team struct {
	ID                string
	Key               string
	Name              string
	Status            string
	OrchestrationMode string
	Permissions       []string
	Guardrails        Guardrails
	Members           []TeamMember
}

// SkillAssessment reports whether one attached skill can actually run.
type SkillAssessment struct {
	Key                string   `json:"key"`
	Name               string   `json:"name"`
	Stage              string   `json:"stage"`
	RiskLevel          string   `json:"risk_level"`
	Status             string   `json:"status"`
	Attached           bool     `json:"attached"`
	Satisfied          bool     `json:"satisfied"`
	MissingPermissions []string `json:"missing_permissions"`
	ExternalSideEffect bool     `json:"external_side_effect"`
	RequiresApproval   bool     `json:"requires_approval"`
}

// AgentEvaluation is the computed permission and skill state of one agent.
type AgentEvaluation struct {
	EffectivePermissions []string          `json:"effective_permissions"`
	Skills               []SkillAssessment `json:"skill_details"`
	EffectiveSkills      []string          `json:"effective_skills"`
	Issues               []string          `json:"issues"`
}

// TeamMemberEvaluation is the computed state of one team member.
type TeamMemberEvaluation struct {
	AgentID           string   `json:"agent_id"`
	AgentKey          string   `json:"agent_key"`
	AgentName         string   `json:"agent_name"`
	AgentStatus       string   `json:"agent_status"`
	AgentAutonomy     string   `json:"agent_autonomy"`
	Role              string   `json:"role"`
	Stage             string   `json:"stage"`
	HandoffRule       string   `json:"handoff_rule"`
	Position          int      `json:"position"`
	ScopedPermissions []string `json:"scoped_permissions"`
	EffectiveSkills   []string `json:"effective_skills"`
	Issues            []string `json:"issues"`
}

// TeamEvaluation is the computed state of one team.
type TeamEvaluation struct {
	EffectivePermissions []string               `json:"effective_permissions"`
	Members              []TeamMemberEvaluation `json:"members"`
	Issues               []string               `json:"issues"`
}

// EvaluateAgent computes effective permissions and per-skill eligibility. A
// skill only runs when it is attached, active and every required AI permission
// is explicitly granted to the agent.
func EvaluateAgent(a Agent, skills map[string]Skill) AgentEvaluation {
	out := AgentEvaluation{
		EffectivePermissions: []string{},
		Skills:               []SkillAssessment{},
		EffectiveSkills:      []string{},
		Issues:               []string{},
	}
	seenGranted := map[string]bool{}
	for _, raw := range a.Permissions {
		key := strings.TrimSpace(raw)
		if key == "" {
			continue
		}
		if _, ok := LookupAIPermission(key); !ok {
			out.Issues = append(out.Issues, fmt.Sprintf("Unknown AI permission stored on agent: %s", key))
			continue
		}
		seenGranted[key] = true
	}
	for _, key := range aiPermissionKeys {
		if seenGranted[key] {
			out.EffectivePermissions = append(out.EffectivePermissions, key)
		}
	}

	seenSkills := map[string]bool{}
	for _, raw := range a.Skills {
		key := strings.TrimSpace(raw)
		if key == "" || seenSkills[key] {
			continue
		}
		seenSkills[key] = true
		skill, ok := skills[key]
		if !ok {
			out.Skills = append(out.Skills, SkillAssessment{
				Key: key, Name: key, Status: "missing", Attached: true,
				MissingPermissions: []string{},
			})
			out.Issues = append(out.Issues, fmt.Sprintf("Attached skill is not registered: %s", key))
			continue
		}
		missing := Missing(skill.RequiredPermissions, out.EffectivePermissions)
		if missing == nil {
			missing = []string{}
		}
		satisfied := skill.Status == "active" && len(missing) == 0
		out.Skills = append(out.Skills, SkillAssessment{
			Key: skill.Key, Name: skill.Name, Stage: skill.Stage, RiskLevel: skill.RiskLevel,
			Status: skill.Status, Attached: true, Satisfied: satisfied,
			MissingPermissions: missing, ExternalSideEffect: skill.ExternalSideEffect,
			RequiresApproval: skill.RequiresApproval,
		})
		if satisfied {
			out.EffectiveSkills = append(out.EffectiveSkills, skill.Key)
		}
		if skill.Status != "active" {
			out.Issues = append(out.Issues, fmt.Sprintf("Skill %s is %s", skill.Key, skill.Status))
		}
		if len(missing) > 0 {
			out.Issues = append(out.Issues, fmt.Sprintf("Skill %s is missing AI permissions: %s", skill.Key, strings.Join(missing, ", ")))
		}
	}
	return out
}

// EvaluateTeam computes member-level scoped permissions, effective team
// permissions and structural issues. A team ceiling can only restrict what its
// members already hold; it never grants new capabilities.
func EvaluateTeam(t Team, agents map[string]Agent, skills map[string]Skill) TeamEvaluation {
	out := TeamEvaluation{
		EffectivePermissions: []string{},
		Members:              []TeamMemberEvaluation{},
		Issues:               []string{},
	}
	teamPerms := []string{}
	for _, raw := range t.Permissions {
		key := strings.TrimSpace(raw)
		if key == "" {
			continue
		}
		if _, ok := LookupAIPermission(key); !ok {
			out.Issues = append(out.Issues, fmt.Sprintf("Unknown AI permission stored on team ceiling: %s", key))
			continue
		}
		teamPerms = append(teamPerms, key)
	}
	teamPerms, _ = NormalizePermissionKeys(teamPerms)
	teamSet := map[string]bool{}
	for _, key := range teamPerms {
		teamSet[key] = true
	}

	members := append([]TeamMember{}, t.Members...)
	sort.SliceStable(members, func(i, j int) bool { return members[i].Position < members[j].Position })
	union := map[string]bool{}
	seenAgents := map[string]bool{}
	for _, member := range members {
		eval := TeamMemberEvaluation{
			AgentID: member.AgentID, Role: member.Role, Stage: member.Stage,
			HandoffRule: member.HandoffRule, Position: member.Position,
			ScopedPermissions: []string{}, EffectiveSkills: []string{}, Issues: []string{},
		}
		if seenAgents[member.AgentID] {
			eval.Issues = append(eval.Issues, "Agent appears more than once in the team")
			out.Members = append(out.Members, eval)
			out.Issues = append(out.Issues, "Team lists the same agent more than once")
			continue
		}
		seenAgents[member.AgentID] = true
		agent, ok := agents[member.AgentID]
		if !ok {
			eval.Issues = append(eval.Issues, "Agent no longer exists")
			out.Members = append(out.Members, eval)
			out.Issues = append(out.Issues, "Team references an agent that no longer exists")
			continue
		}
		eval.AgentKey = agent.Key
		eval.AgentName = agent.Name
		eval.AgentStatus = agent.Status
		eval.AgentAutonomy = agent.Autonomy
		agentEval := EvaluateAgent(agent, skills)
		scoped := []string{}
		for _, key := range agentEval.EffectivePermissions {
			if teamSet[key] {
				scoped = append(scoped, key)
			}
			union[key] = true
		}
		eval.ScopedPermissions = scoped
		scopedAgent := agent
		scopedAgent.Permissions = scoped
		scopedEval := EvaluateAgent(scopedAgent, skills)
		eval.EffectiveSkills = scopedEval.EffectiveSkills
		if agent.Status != "active" {
			eval.Issues = append(eval.Issues, fmt.Sprintf("Agent is %s", agent.Status))
		}
		if len(scopedEval.EffectiveSkills) == 0 {
			eval.Issues = append(eval.Issues, "No satisfied skill within the team ceiling")
		}
		for _, msg := range agentEval.Issues {
			eval.Issues = append(eval.Issues, msg)
		}
		for _, msg := range eval.Issues {
			out.Issues = append(out.Issues, fmt.Sprintf("%s: %s", agent.Name, msg))
		}
		out.Members = append(out.Members, eval)
	}
	if len(members) == 0 {
		out.Issues = append(out.Issues, "Team has no members")
	}
	for _, key := range aiPermissionKeys {
		if union[key] && teamSet[key] {
			out.EffectivePermissions = append(out.EffectivePermissions, key)
		}
	}
	return out
}

// AuthorizeInput asks whether an agent (optionally in team context) may use a
// permission, a skill, or operate at a workflow stage.
type AuthorizeInput struct {
	AgentID       string
	TeamID        string
	SkillKey      string
	PermissionKey string
	Stage         string
	Channel       string
	ActionType    string
	Agents        map[string]Agent
	Teams         map[string]Team
	Skills        map[string]Skill
	PolicyVersion string
}

// AuthCheck is one explainable step in an authorization decision.
type AuthCheck struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail"`
}

// AuthorizationDecision is the explainable result of the permission simulator.
type AuthorizationDecision struct {
	Allowed              bool        `json:"allowed"`
	Decision             string      `json:"decision"`
	Reasons              []string    `json:"reasons"`
	Checks               []AuthCheck `json:"checks"`
	AgentID              *string     `json:"agent_id"`
	AgentName            string      `json:"agent_name"`
	TeamID               *string     `json:"team_id"`
	TeamName             string      `json:"team_name"`
	EffectivePermissions []string    `json:"effective_permissions"`
	EffectiveSkills      []string    `json:"effective_skills"`
	ApprovalRequired     bool        `json:"approval_required"`
	Autonomy             string      `json:"autonomy"`
	Guardrails           *Guardrails `json:"guardrails,omitempty"`
	PolicyVersion        string      `json:"policy_version"`
	Note                 string      `json:"note"`
}

const authorizationNote = "Control-plane decision only. Actions that reach an external system must still pass runtime approval and guardrail checks before anything is sent."

func authDetailf(format string, args ...any) string { return fmt.Sprintf(format, args...) }

// Authorize evaluates whether a target agent (and optional team context) is
// allowed to perform the requested capability. It never mutates anything and
// returns every check so the operator sees exactly why a decision was made.
func Authorize(in AuthorizeInput) AuthorizationDecision {
	d := AuthorizationDecision{
		Decision: "deny", Reasons: []string{}, Checks: []AuthCheck{},
		EffectivePermissions: []string{}, EffectiveSkills: []string{},
		PolicyVersion: in.PolicyVersion, Note: authorizationNote,
	}
	add := func(name string, passed bool, detail string) {
		d.Checks = append(d.Checks, AuthCheck{Name: name, Passed: passed, Detail: detail})
		if !passed {
			d.Reasons = append(d.Reasons, detail)
		}
	}
	finish := func() AuthorizationDecision {
		allowed := len(d.Checks) > 0
		for _, check := range d.Checks {
			if !check.Passed {
				allowed = false
				break
			}
		}
		d.Allowed = allowed
		if allowed {
			d.Decision = "allow"
		}
		return d
	}

	var agent *Agent
	var team *Team
	if in.AgentID != "" {
		found, ok := in.Agents[in.AgentID]
		if !ok {
			add("target", false, "Agent not found")
			return finish()
		}
		agent = &found
	}
	if in.TeamID != "" {
		found, ok := in.Teams[in.TeamID]
		if !ok {
			add("target", false, "Team not found")
			return finish()
		}
		team = &found
	}
	if agent == nil && team == nil {
		add("target", false, "agent_id or team_id is required")
		return finish()
	}
	if in.PermissionKey != "" {
		if _, ok := LookupAIPermission(in.PermissionKey); !ok {
			add("target", false, "Unknown AI permission: "+in.PermissionKey)
			return finish()
		}
	}
	var skill Skill
	skillRegistered := false
	if in.SkillKey != "" {
		skill, skillRegistered = in.Skills[in.SkillKey]
	}

	var subject Agent
	if agent != nil && team != nil {
		if _, ok := findTeamMember(*team, agent.ID); !ok {
			add("team_membership", false, authDetailf("Agent %s is not a member of team %s", agent.Name, team.Name))
			return finish()
		}
		subject = *agent
	} else if agent != nil {
		subject = *agent
	}
	if team != nil {
		id := team.ID
		d.TeamID = &id
		d.TeamName = team.Name
	}

	if subject.ID == "" && team != nil {
		picked, ok := pickTeamCandidate(*team, in)
		if !ok {
			add("team_member", false, "No active team member satisfies the requested skill or permission")
			return finish()
		}
		subject = picked
	}

	agentID := subject.ID
	d.AgentID = &agentID
	d.AgentName = subject.Name
	d.Autonomy = subject.Autonomy

	combined := subject.Guardrails
	scoped := subject
	if team != nil {
		teamPerms, _ := NormalizePermissionKeys(team.Permissions)
		ceiling := map[string]bool{}
		for _, key := range teamPerms {
			ceiling[key] = true
		}
		scopedPerms := []string{}
		for _, key := range subject.Permissions {
			key = strings.TrimSpace(key)
			if ceiling[key] {
				scopedPerms = append(scopedPerms, key)
			}
		}
		scopedPerms, _ = NormalizePermissionKeys(scopedPerms)
		scoped.Permissions = scopedPerms
		combined = StricterGuardrails(subject.Guardrails, team.Guardrails)
	}
	d.Guardrails = &combined
	eval := EvaluateAgent(scoped, in.Skills)
	d.EffectivePermissions = eval.EffectivePermissions
	d.EffectiveSkills = eval.EffectiveSkills

	// Status gates: paused, draft and archived targets never act.
	if subject.Status == "active" {
		add("agent_status", true, authDetailf("Agent %s is active", subject.Name))
	} else {
		add("agent_status", false, authDetailf("Agent %s is not active (status: %s)", subject.Name, subject.Status))
	}
	if team != nil {
		if team.Status == "active" {
			add("team_status", true, authDetailf("Team %s is active", team.Name))
		} else {
			add("team_status", false, authDetailf("Team %s is not active (status: %s)", team.Name, team.Status))
		}
	}

	permExternal := in.PermissionKey != "" && IsExternalPermission(in.PermissionKey)
	skillExternal := skillRegistered && skill.ExternalSideEffect
	isExternal := permExternal || skillExternal || in.ActionType != ""

	if in.PermissionKey != "" {
		held := containsString(d.EffectivePermissions, in.PermissionKey)
		heldByAgent := containsString(eval.EffectivePermissions, in.PermissionKey)
		switch {
		case held:
			add("permission", true, authDetailf("Agent holds %s", in.PermissionKey))
		case team != nil && heldByAgent:
			add("permission", false, authDetailf("Permission %s is held by the agent but excluded by the team ceiling", in.PermissionKey))
		default:
			add("permission", false, authDetailf("Agent lacks AI permission %s", in.PermissionKey))
		}
	}

	if in.SkillKey != "" {
		if !skillRegistered {
			add("skill", false, "Skill not registered: "+in.SkillKey)
		} else {
			missing := Missing(skill.RequiredPermissions, d.EffectivePermissions)
			problems := []string{}
			if skill.Status != "active" {
				problems = append(problems, "skill is "+skill.Status)
			}
			if !containsString(subject.Skills, skill.Key) {
				problems = append(problems, "skill is not attached to the agent")
			}
			if len(missing) > 0 {
				problems = append(problems, "missing AI permissions: "+strings.Join(missing, ", "))
			}
			if len(problems) == 0 {
				add("skill", true, authDetailf("Skill %s is attached, active and fully permitted", skill.Key))
			} else {
				add("skill", false, authDetailf("Skill %s cannot run: %s", skill.Key, strings.Join(problems, "; ")))
			}
			if in.Stage != "" {
				if skill.Stage == in.Stage {
					add("skill_stage", true, authDetailf("Skill %s belongs to stage %s", skill.Key, in.Stage))
				} else {
					add("skill_stage", false, authDetailf("Skill %s belongs to stage %s, not %s", skill.Key, skill.Stage, in.Stage))
				}
			}
		}
	}

	if in.Stage != "" {
		stageSkills := []string{}
		for _, key := range d.EffectiveSkills {
			if s, ok := in.Skills[key]; ok && s.Stage == in.Stage {
				stageSkills = append(stageSkills, key)
			}
		}
		if len(stageSkills) > 0 {
			add("stage_coverage", true, authDetailf("Stage %s is covered by: %s", in.Stage, strings.Join(stageSkills, ", ")))
		} else {
			add("stage_coverage", false, authDetailf("No satisfied skill covers stage %s", in.Stage))
		}
	}

	// Autonomy: suggest cannot draft; only execute autonomy can reach external providers.
	needAutonomyCheck := isExternal || (skillRegistered && skill.Stage == "draft")
	if needAutonomyCheck {
		passed := true
		detail := authDetailf("Autonomy %s permits this work", subject.Autonomy)
		if skillRegistered && skill.Stage == "draft" && subject.Autonomy == "suggest" {
			passed = false
			detail = "Autonomy suggest does not permit drafting"
		}
		if isExternal && !IsExecuteAutonomy(subject.Autonomy) {
			passed = false
			detail = authDetailf("Autonomy %s does not permit external execution", subject.Autonomy)
		}
		add("autonomy", passed, detail)
	}

	// Channel guardrail applies only to external execution.
	if isExternal && in.Channel != "" {
		switch {
		case len(combined.AllowedChannels) == 0:
			add("channel_guardrail", false, "Guardrails allow no outbound channels")
		case !containsString(combined.AllowedChannels, in.Channel):
			add("channel_guardrail", false, authDetailf("Channel %s is not in the guardrail allowlist (%s)", in.Channel, strings.Join(combined.AllowedChannels, ", ")))
		default:
			add("channel_guardrail", true, authDetailf("Channel %s is allowed by guardrails", in.Channel))
		}
	}

	if isExternal {
		d.ApprovalRequired = combined.RequireHumanApproval || subject.Autonomy != "execute_auto" || (skillRegistered && skill.RequiresApproval)
	}
	return finish()
}

func findTeamMember(t Team, agentID string) (TeamMember, bool) {
	for _, member := range t.Members {
		if member.AgentID == agentID {
			return member, true
		}
	}
	return TeamMember{}, false
}

func pickTeamCandidate(t Team, in AuthorizeInput) (Agent, bool) {
	members := append([]TeamMember{}, t.Members...)
	sort.SliceStable(members, func(i, j int) bool { return members[i].Position < members[j].Position })
	for _, member := range members {
		agent, ok := in.Agents[member.AgentID]
		if !ok || agent.Status != "active" {
			continue
		}
		teamPerms, _ := NormalizePermissionKeys(t.Permissions)
		scoped := []string{}
		ceiling := map[string]bool{}
		for _, key := range teamPerms {
			ceiling[key] = true
		}
		for _, key := range agent.Permissions {
			if ceiling[strings.TrimSpace(key)] {
				scoped = append(scoped, key)
			}
		}
		scoped, _ = NormalizePermissionKeys(scoped)
		if in.SkillKey != "" {
			skill, ok := in.Skills[in.SkillKey]
			if !ok || skill.Status != "active" {
				continue
			}
			if !containsString(agent.Skills, skill.Key) || len(Missing(skill.RequiredPermissions, scoped)) > 0 {
				continue
			}
			if in.Stage != "" && skill.Stage != in.Stage {
				continue
			}
		}
		if in.PermissionKey != "" && !containsString(scoped, in.PermissionKey) {
			continue
		}
		return agent, true
	}
	return Agent{}, false
}
