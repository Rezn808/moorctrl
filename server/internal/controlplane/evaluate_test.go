package controlplane

import "testing"

func testSkills() map[string]Skill {
	return map[string]Skill{
		"response.draft": {Key: "response.draft", Name: "Response drafting", Stage: "draft", RiskLevel: "medium", Status: "active",
			RequiredPermissions: []string{"ai:draft.create", "ai:memory.read", "ai:data.read"}},
		"message.send": {Key: "message.send", Name: "Approved message send", Stage: "execute", RiskLevel: "high", Status: "active",
			RequiredPermissions: []string{"ai:message.send"}, ExternalSideEffect: true},
		"content.publish": {Key: "content.publish", Name: "Content publishing", Stage: "execute", RiskLevel: "high", Status: "active",
			RequiredPermissions: []string{"ai:content.publish"}, ExternalSideEffect: true, RequiresApproval: true},
		"memory.recall": {Key: "memory.recall", Name: "Memory recall", Stage: "research", RiskLevel: "low", Status: "active",
			RequiredPermissions: []string{"ai:memory.read"}},
		"signal.collect": {Key: "signal.collect", Name: "Signal intake", Stage: "listen", RiskLevel: "low", Status: "disabled",
			RequiredPermissions: []string{"ai:data.read"}},
	}
}

func activeDrafter() Agent {
	return Agent{
		ID: "agent-drafter", Key: "drafter", Name: "Drafter", Status: "active", Autonomy: "draft_only",
		Permissions: []string{"ai:draft.create", "ai:memory.read", "ai:data.read"},
		Skills:      []string{"response.draft"},
		Guardrails:  DefaultGuardrails(),
	}
}

func activeExecutor(autonomy string, guardrails Guardrails) Agent {
	return Agent{
		ID: "agent-executor", Key: "executor", Name: "Executor", Status: "active", Autonomy: autonomy,
		Permissions: []string{"ai:message.send", "ai:content.publish"},
		Skills:      []string{"message.send", "content.publish"},
		Guardrails:  guardrails,
	}
}

func TestEvaluateAgentFlagsMissingPermissionsAndDisabledSkills(t *testing.T) {
	skills := testSkills()
	agent := Agent{
		ID: "a1", Name: "Scout", Status: "draft", Autonomy: "suggest",
		Permissions: []string{"ai:memory.read", "ai:not:real"},
		Skills:      []string{"response.draft", "signal.collect", "ghost.skill", "memory.recall"},
		Guardrails:  DefaultGuardrails(),
	}
	eval := EvaluateAgent(agent, skills)
	if len(eval.EffectivePermissions) != 1 || eval.EffectivePermissions[0] != "ai:memory.read" {
		t.Fatalf("effective permissions = %v; want [ai:memory.read]", eval.EffectivePermissions)
	}
	if len(eval.EffectiveSkills) != 1 || eval.EffectiveSkills[0] != "memory.recall" {
		t.Fatalf("effective skills = %v; want [memory.recall]", eval.EffectiveSkills)
	}
	if len(eval.Skills) != 4 {
		t.Fatalf("expected 4 skill assessments, got %d", len(eval.Skills))
	}
	var draft SkillAssessment
	for _, s := range eval.Skills {
		if s.Key == "response.draft" {
			draft = s
		}
	}
	if draft.Satisfied || len(draft.MissingPermissions) != 2 {
		t.Fatalf("draft skill should miss two permissions: %+v", draft)
	}
	if draft.MissingPermissions[0] != "ai:draft.create" || draft.MissingPermissions[1] != "ai:data.read" {
		t.Fatalf("unexpected missing permissions (expected required order): %v", draft.MissingPermissions)
	}
	if len(eval.Issues) < 4 {
		t.Fatalf("expected at least 4 issues, got %v", eval.Issues)
	}
}

func TestEvaluateTeamCeilingOnlyRestricts(t *testing.T) {
	skills := testSkills()
	drafter := activeDrafter()
	executor := activeExecutor("execute_with_approval", DefaultGuardrails())
	agents := map[string]Agent{drafter.ID: drafter, executor.ID: executor}
	team := Team{
		ID: "team-1", Name: "Review pod", Status: "active", OrchestrationMode: "sequential",
		Permissions: []string{"ai:memory.read", "ai:draft.create", "ai:data.read"},
		Guardrails:  DefaultGuardrails(),
		Members: []TeamMember{
			{AgentID: drafter.ID, Role: "drafter", Stage: "draft", Position: 0},
			{AgentID: executor.ID, Role: "executor", Stage: "execute", Position: 1},
		},
	}
	eval := EvaluateTeam(team, agents, skills)
	if len(eval.EffectivePermissions) != 3 {
		t.Fatalf("team effective permissions = %v; want 3 scoped permissions", eval.EffectivePermissions)
	}
	for _, perm := range eval.EffectivePermissions {
		if perm == "ai:message.send" || perm == "ai:content.publish" {
			t.Fatalf("team ceiling must exclude external permission %s", perm)
		}
	}
	if len(eval.Members) != 2 {
		t.Fatalf("expected 2 members, got %d", len(eval.Members))
	}
	execEval := eval.Members[1]
	if execEval.AgentName != "Executor" || len(execEval.ScopedPermissions) != 0 {
		t.Fatalf("executor should be scoped to nothing by the ceiling: %+v", execEval)
	}
	if len(execEval.EffectiveSkills) != 0 {
		t.Fatalf("executor should have no satisfied skills inside the ceiling: %v", execEval.EffectiveSkills)
	}
	emptyAgent := Agent{ID: "empty", Name: "Empty", Status: "active", Autonomy: "suggest", Guardrails: DefaultGuardrails()}
	teamNoMembers := Team{ID: "t2", Name: "Empty team", Status: "active", Permissions: []string{"ai:message.send"}}
	evalEmpty := EvaluateTeam(teamNoMembers, map[string]Agent{emptyAgent.ID: emptyAgent}, skills)
	if len(evalEmpty.EffectivePermissions) != 0 {
		t.Fatalf("team ceiling must not create permissions: %v", evalEmpty.EffectivePermissions)
	}
	if len(evalEmpty.Issues) == 0 {
		t.Fatal("empty team must report an issue")
	}
}

func TestAuthorizeDraftAgentDeniedUntilActive(t *testing.T) {
	skills := testSkills()
	drafter := activeDrafter()
	drafter.Status = "draft"
	decision := Authorize(AuthorizeInput{
		AgentID: drafter.ID, SkillKey: "response.draft", Stage: "draft",
		Agents: map[string]Agent{drafter.ID: drafter}, Teams: map[string]Team{}, Skills: skills,
		PolicyVersion: PolicyVersion,
	})
	if decision.Allowed || decision.Decision != "deny" {
		t.Fatalf("draft agent must be denied: %+v", decision)
	}
	found := false
	for _, check := range decision.Checks {
		if check.Name == "agent_status" && !check.Passed {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected failed agent_status check: %+v", decision.Checks)
	}

	drafter.Status = "active"
	decision = Authorize(AuthorizeInput{
		AgentID: drafter.ID, SkillKey: "response.draft", Stage: "draft",
		Agents: map[string]Agent{drafter.ID: drafter}, Teams: map[string]Team{}, Skills: skills,
		PolicyVersion: PolicyVersion,
	})
	if !decision.Allowed || decision.Decision != "allow" {
		t.Fatalf("active drafter with satisfied skill must be allowed: %+v", decision)
	}
	if decision.ApprovalRequired {
		t.Fatal("drafting is not an external action, approval must not be required")
	}
}

func TestAuthorizeSkillChecksPermissionsAndStage(t *testing.T) {
	skills := testSkills()
	agent := activeDrafter()
	agent.Permissions = []string{"ai:draft.create", "ai:memory.read"} // missing ai:data.read
	decision := Authorize(AuthorizeInput{
		AgentID: agent.ID, SkillKey: "response.draft",
		Agents: map[string]Agent{agent.ID: agent}, Teams: map[string]Team{}, Skills: skills,
	})
	if decision.Allowed {
		t.Fatalf("skill with missing permissions must be denied: %+v", decision)
	}
	if len(decision.EffectiveSkills) != 0 {
		t.Fatalf("no skill should be effective: %v", decision.EffectiveSkills)
	}
	agent.Permissions = []string{"ai:draft.create", "ai:memory.read", "ai:data.read"}
	decision = Authorize(AuthorizeInput{
		AgentID: agent.ID, SkillKey: "response.draft", Stage: "execute",
		Agents: map[string]Agent{agent.ID: agent}, Teams: map[string]Team{}, Skills: skills,
	})
	if decision.Allowed {
		t.Fatalf("skill requested at wrong stage must be denied: %+v", decision)
	}
	if len(decision.Reasons) == 0 {
		t.Fatal("expected deny reasons")
	}
}

func TestAuthorizeSuggestCannotDraft(t *testing.T) {
	skills := testSkills()
	agent := activeDrafter()
	agent.Autonomy = "suggest"
	decision := Authorize(AuthorizeInput{
		AgentID: agent.ID, SkillKey: "response.draft",
		Agents: map[string]Agent{agent.ID: agent}, Teams: map[string]Team{}, Skills: skills,
	})
	if decision.Allowed {
		t.Fatalf("suggest autonomy must not draft: %+v", decision)
	}
}

func TestAuthorizeExternalExecutionRequiresAutonomyChannelAndApproval(t *testing.T) {
	skills := testSkills()
	executor := activeExecutor("draft_only", Guardrails{RequireHumanApproval: true, AllowedChannels: []string{"slack"}, MaxActionsPerDay: 5})
	decision := Authorize(AuthorizeInput{
		AgentID: executor.ID, PermissionKey: "ai:message.send", SkillKey: "message.send",
		Channel: "slack", ActionType: "send_message",
		Agents: map[string]Agent{executor.ID: executor}, Teams: map[string]Team{}, Skills: skills,
	})
	if decision.Allowed {
		t.Fatalf("draft_only must not execute externally: %+v", decision)
	}

	executor.Autonomy = "execute_with_approval"
	decision = Authorize(AuthorizeInput{
		AgentID: executor.ID, PermissionKey: "ai:message.send", SkillKey: "message.send",
		Channel: "email", ActionType: "send_message",
		Agents: map[string]Agent{executor.ID: executor}, Teams: map[string]Team{}, Skills: skills,
	})
	if decision.Allowed {
		t.Fatalf("channel outside guardrail allowlist must be denied: %+v", decision)
	}

	executor.Guardrails.AllowedChannels = nil
	decision = Authorize(AuthorizeInput{
		AgentID: executor.ID, PermissionKey: "ai:message.send", Channel: "slack",
		Agents: map[string]Agent{executor.ID: executor}, Teams: map[string]Team{}, Skills: skills,
	})
	if decision.Allowed {
		t.Fatalf("empty channel allowlist must fail closed: %+v", decision)
	}

	executor.Guardrails.AllowedChannels = []string{"slack"}
	decision = Authorize(AuthorizeInput{
		AgentID: executor.ID, PermissionKey: "ai:message.send", SkillKey: "message.send",
		Channel: "slack", ActionType: "send_message",
		Agents: map[string]Agent{executor.ID: executor}, Teams: map[string]Team{}, Skills: skills,
	})
	if !decision.Allowed || decision.Decision != "allow" {
		t.Fatalf("expected allow with approval: %+v", decision)
	}
	if !decision.ApprovalRequired {
		t.Fatal("execute_with_approval must require human approval")
	}

	auto := activeExecutor("execute_auto", Guardrails{RequireHumanApproval: false, AllowedChannels: []string{"slack"}, MaxActionsPerDay: 5})
	decision = Authorize(AuthorizeInput{
		AgentID: auto.ID, PermissionKey: "ai:message.send", SkillKey: "message.send",
		Channel: "slack", ActionType: "send_message",
		Agents: map[string]Agent{auto.ID: auto}, Teams: map[string]Team{}, Skills: skills,
	})
	if !decision.Allowed || decision.ApprovalRequired {
		t.Fatalf("execute_auto with waiver should allow without approval: %+v", decision)
	}
	decision = Authorize(AuthorizeInput{
		AgentID: auto.ID, PermissionKey: "ai:content.publish", SkillKey: "content.publish",
		Channel: "slack", ActionType: "content_publish",
		Agents: map[string]Agent{auto.ID: auto}, Teams: map[string]Team{}, Skills: skills,
	})
	if !decision.Allowed || !decision.ApprovalRequired {
		t.Fatalf("content.publish must always require approval: %+v", decision)
	}
}

func TestAuthorizeTeamCeilingAndMembership(t *testing.T) {
	skills := testSkills()
	executor := activeExecutor("execute_with_approval", Guardrails{RequireHumanApproval: true, AllowedChannels: []string{"slack"}, MaxActionsPerDay: 5})
	other := activeDrafter()
	agents := map[string]Agent{executor.ID: executor, other.ID: other}
	team := Team{
		ID: "team-1", Name: "Review pod", Status: "active",
		Permissions: []string{"ai:message.send"},
		Guardrails:  Guardrails{RequireHumanApproval: true, AllowedChannels: []string{"slack"}, MaxActionsPerDay: 5},
		Members:     []TeamMember{{AgentID: executor.ID, Role: "executor", Stage: "execute", Position: 0}},
	}
	teams := map[string]Team{team.ID: team}

	teamNoExec := team
	teamNoExec.Permissions = []string{"ai:memory.read"}
	decision := Authorize(AuthorizeInput{
		AgentID: executor.ID, TeamID: team.ID, PermissionKey: "ai:message.send",
		Agents: agents, Teams: map[string]Team{team.ID: teamNoExec}, Skills: skills,
	})
	if decision.Allowed {
		t.Fatalf("team ceiling must exclude the execution permission: %+v", decision)
	}

	decision = Authorize(AuthorizeInput{
		AgentID: other.ID, TeamID: team.ID, PermissionKey: "ai:message.send",
		Agents: agents, Teams: teams, Skills: skills,
	})
	if decision.Allowed {
		t.Fatalf("non-member must be denied: %+v", decision)
	}

	decision = Authorize(AuthorizeInput{
		TeamID: team.ID, SkillKey: "message.send", Stage: "execute", Channel: "slack", ActionType: "send_message",
		Agents: agents, Teams: teams, Skills: skills,
	})
	if !decision.Allowed || decision.AgentID == nil || *decision.AgentID != executor.ID {
		t.Fatalf("team-only request should resolve the executor: %+v", decision)
	}
	if !decision.ApprovalRequired {
		t.Fatal("team context execution should still require approval")
	}
}

func TestAuthorizeStageCoverageAndUnknownInputs(t *testing.T) {
	skills := testSkills()
	drafter := activeDrafter()
	agents := map[string]Agent{drafter.ID: drafter}
	decision := Authorize(AuthorizeInput{
		AgentID: drafter.ID, Stage: "execute",
		Agents: agents, Teams: map[string]Team{}, Skills: skills,
	})
	if decision.Allowed {
		t.Fatalf("stage without coverage must be denied: %+v", decision)
	}
	decision = Authorize(AuthorizeInput{
		AgentID: drafter.ID, PermissionKey: "ai:root",
		Agents: agents, Teams: map[string]Team{}, Skills: skills,
	})
	if decision.Allowed {
		t.Fatalf("unknown permission must be denied: %+v", decision)
	}
	decision = Authorize(AuthorizeInput{Agents: agents, Teams: map[string]Team{}, Skills: skills})
	if decision.Allowed || decision.Decision != "deny" {
		t.Fatalf("missing target must be denied: %+v", decision)
	}
	if decision.Note == "" {
		t.Fatalf("decision must carry the policy note: %+v", decision)
	}
}
