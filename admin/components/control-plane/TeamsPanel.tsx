"use client";

import { useMemo, useState } from "react";
import {
  adminAPI, ControlPlaneOverview, ControlPlaneStatus, ControlPlaneTeamInput,
  ControlPlaneTeamMemberInput, ControlPlaneTeamView,
} from "@/lib/api";
import { Empty, Panel, extractErr } from "@/components/ui";
import {
  Badge, Btn, CheckChip, Field, FormGrid, InlineNote, PermissionChips, PermissionPicker,
  Select, statusTone, TextArea, TextInput, Toolbar,
} from "./shared";
import { Archive, Pause, Pencil, Play, Plus, Trash2, Users, X } from "lucide-react";

type Props = { overview: ControlPlaneOverview; reload: () => Promise<void>; notify: (msg: string) => void };

type MemberDraft = { agent_id: string; role: string; stage: string; handoff_rule: string };
const EMPTY_MEMBER: MemberDraft = { agent_id: "", role: "specialist", stage: "research", handoff_rule: "" };

export function TeamsPanel({ overview, reload, notify }: Props) {
  const { catalog, operator } = overview;
  const stageByKey = useMemo(() => new Map(catalog.stages.map(s => [s.key, s])), [catalog.stages]);
  const agentByID = useMemo(() => new Map(overview.agents.map(a => [a.id, a])), [overview.agents]);
  const workflows = overview.workflows.filter(w => w.status !== "archived");

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<ControlPlaneTeamView | null>(null);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [formError, setFormError] = useState("");

  const [keyValue, setKeyValue] = useState("");
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [goal, setGoal] = useState("");
  const [mode, setMode] = useState("sequential");
  const [permissions, setPermissions] = useState<string[]>([]);
  const [requireApproval, setRequireApproval] = useState(true);
  const [channels, setChannels] = useState<string[]>([]);
  const [maxActions, setMaxActions] = useState(10);
  const [members, setMembers] = useState<MemberDraft[]>([{ ...EMPTY_MEMBER }]);
  const [addToWorkflow, setAddToWorkflow] = useState(true);
  const [workflowId, setWorkflowId] = useState("");
  const [blockStage, setBlockStage] = useState("");
  const [blockLabel, setBlockLabel] = useState("");

  const resetForm = () => {
    const preferredWorkflow = workflows.find(w => w.status === "published") || workflows[0];
    setKeyValue(""); setName(""); setDescription(""); setGoal(""); setMode("sequential");
    setPermissions([]); setRequireApproval(true); setChannels([]); setMaxActions(10);
    setMembers([{ ...EMPTY_MEMBER }]); setAddToWorkflow(Boolean(preferredWorkflow)); setWorkflowId(preferredWorkflow?.id || "");
    setBlockStage(""); setBlockLabel(""); setFormError("");
  };
  const openCreate = () => { setEditing(null); resetForm(); setFormOpen(true); };
  const openEdit = (team: ControlPlaneTeamView) => {
    setEditing(team);
    setKeyValue(team.key); setName(team.name); setDescription(team.description); setGoal(team.goal);
    setMode(team.orchestration_mode); setPermissions([...team.permissions]);
    setRequireApproval(team.guardrails.require_human_approval);
    setChannels([...team.guardrails.allowed_channels]); setMaxActions(team.guardrails.max_actions_per_day);
    setMembers(team.members.map(m => ({ agent_id: m.agent_id, role: m.role, stage: m.stage, handoff_rule: m.handoff_rule })));
    setAddToWorkflow(false); setWorkflowId(""); setBlockStage(""); setBlockLabel("");
    setFormError(""); setFormOpen(true);
  };
  const closeForm = () => { setFormOpen(false); setEditing(null); setFormError(""); };

  const togglePermission = (key: string) => {
    setPermissions(cur => cur.includes(key) ? cur.filter(k => k !== key) : [...cur, key]);
  };
  const toggleChannel = (ch: string) => {
    setChannels(cur => cur.includes(ch) ? cur.filter(c => c !== ch) : [...cur, ch]);
  };
  const updateMember = (index: number, patch: Partial<MemberDraft>) => {
    setMembers(cur => cur.map((m, i) => {
      if (i !== index) return m;
      const next = { ...m, ...patch };
      if (patch.agent_id !== undefined && patch.agent_id) {
        const agent = agentByID.get(patch.agent_id);
        const firstSkill = agent?.skill_details.find(sd => sd.satisfied) || agent?.skill_details[0];
        if (firstSkill) next.stage = firstSkill.stage;
        if (agent && !m.handoff_rule) next.role = agent.role || "specialist";
      }
      return next;
    }));
  };
  const addMember = () => setMembers(cur => [...cur, { ...EMPTY_MEMBER, role: "specialist" }]);
  const removeMember = (index: number) => setMembers(cur => cur.filter((_, i) => i !== index));

  const firstMemberStage = members.find(m => m.agent_id && stageByKey.has(m.stage))?.stage || "";
  const effectiveBlockStage = blockStage || firstMemberStage;
  const canWaiveApproval = operator.is_super_admin || (editing ? !editing.guardrails.require_human_approval : false);

  const submit = async () => {
    setBusy("submit"); setFormError("");
    try {
      const memberPayload: ControlPlaneTeamMemberInput[] = members
        .filter(m => m.agent_id.trim() !== "")
        .map(m => ({ agent_id: m.agent_id, role: m.role, stage: m.stage, handoff_rule: m.handoff_rule }));
      const payload: ControlPlaneTeamInput = {
        name, description, goal, orchestration_mode: mode, permissions, members: memberPayload,
        guardrails: { require_human_approval: requireApproval, allowed_channels: channels, max_actions_per_day: Number(maxActions) || 0 },
      };
      if (editing) {
        await adminAPI.updateControlPlaneTeam(editing.id, payload);
        notify(`Team ${name} saved.`);
      } else {
        if (keyValue.trim()) payload.key = keyValue.trim();
        if (addToWorkflow) {
          if (!workflowId) throw new Error("Choose a workflow or untick 'Create workflow block'.");
          if (!effectiveBlockStage) throw new Error("Add at least one member with a stage (or choose a block stage) to create the workflow block.");
          payload.workflow_id = workflowId;
          payload.add_to_workflow = true;
          payload.block_stage = effectiveBlockStage;
          if (blockLabel.trim()) payload.block_label = blockLabel.trim();
        }
        const r = await adminAPI.createControlPlaneTeam(payload);
        notify(r.data.workflow
          ? `Team ${name} created as draft and added to workflow "${r.data.workflow.name}" as a new block (pending publish).`
          : `Team ${name} created as draft.`);
      }
      await reload();
      closeForm();
    } catch (e: unknown) {
      setFormError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const changeStatus = async (team: ControlPlaneTeamView, status: ControlPlaneStatus) => {
    if (status === "archived" && !window.confirm(`Archive ${team.name}? Archived teams cannot be modified or used in workflows.`)) return;
    setBusy(`${team.id}:${status}`); setError("");
    try {
      await adminAPI.setControlPlaneTeamStatus(team.id, status);
      notify(`Team ${team.name} moved to ${status}.`);
      await reload();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const activeAgents = overview.agents.filter(a => a.status !== "archived");

  return (
    <div>
      <Panel
        title="AI teams"
        subtitle="Compose agents into teams that cover different workflow stages, with an orchestration mode, a permission ceiling that can only restrict members, and shared guardrails."
        right={
          <Toolbar>
            <Badge>{overview.teams.length} teams</Badge>
            <Badge tone={statusTone("active")}>{overview.teams.filter(t => t.status === "active").length} active</Badge>
            <Btn variant="primary" onClick={openCreate} disabled={!operator.can_mutate}><Plus size={13} /> New team</Btn>
          </Toolbar>
        }
      >
        {error && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8, whiteSpace: "pre-wrap" }}>{error}</div>}
        {!operator.can_mutate && <InlineNote>Read-only: your access group does not include Agent Operations.</InlineNote>}

        {formOpen && (
          <div style={{ border: "1px solid var(--border)", borderLeft: "2px solid var(--accent)", borderRadius: 0, padding: "8px 10px", marginTop: 8, background: "var(--tint-neutral)" }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
              <strong style={{ fontSize: 13 }}>{editing ? `Edit team · ${editing.name}` : "New AI team"}</strong>
              <Btn variant="ghost" onClick={closeForm}><X size={13} /> Close</Btn>
            </div>
            {formError && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8, whiteSpace: "pre-wrap" }}>{formError}</div>}
            <FormGrid cols={3}>
              <Field label="Name" required>
                <TextInput value={name} maxLength={80} onChange={e => setName(e.target.value)} placeholder="e.g. Research pod" />
              </Field>
              <Field label="Key" hint={editing ? "Keys are immutable." : "Optional. Derived from the name when blank."}>
                <TextInput value={keyValue} maxLength={80} disabled={Boolean(editing)} onChange={e => setKeyValue(e.target.value)} placeholder="auto" />
              </Field>
              <Field label="Orchestration mode" hint={catalog.orchestration_modes.find(m => m.key === mode)?.description}>
                <Select value={mode} onChange={e => setMode(e.target.value)}>
                  {catalog.orchestration_modes.map(m => <option key={m.key} value={m.key}>{m.label}</option>)}
                </Select>
              </Field>
            </FormGrid>
            <div style={{ display: "grid", gap: 8, marginTop: 10 }}>
              <FormGrid cols={2}>
                <Field label="Description">
                  <TextInput value={description} maxLength={500} onChange={e => setDescription(e.target.value)} placeholder="What this team is." />
                </Field>
                <Field label="Goal" hint="The outcome this team exists to achieve.">
                  <TextInput value={goal} maxLength={500} onChange={e => setGoal(e.target.value)} placeholder="e.g. Turn a question into a grounded draft for human review." />
                </Field>
              </FormGrid>

              <div>
                <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 6 }}>
                  <span style={{ fontSize: 11, fontWeight: 700 }}>Team members</span>
                  <Btn onClick={addMember} disabled={!operator.can_mutate || members.length >= catalog.limits.max_team_members}><Plus size={12} /> Add member</Btn>
                </div>
                {activeAgents.length === 0 && <InlineNote>No agents exist yet. Create agents in the AI Agents tab first.</InlineNote>}
                <div style={{ display: "grid", gap: 6 }}>
                  {members.map((member, index) => {
                    const agent = agentByID.get(member.agent_id);
                    return (
                      <div key={index} style={{ display: "grid", gridTemplateColumns: "minmax(170px, 1.4fr) minmax(110px, .8fr) minmax(140px, 1fr) minmax(170px, 1.4fr) auto", gap: 6, alignItems: "end", border: "1px solid var(--border)", borderRadius: 0, padding: "5px 7px", background: "var(--tint-neutral)" }}>
                        <Field label={index === 0 ? "Agent" : undefined}>
                          <Select value={member.agent_id} onChange={e => updateMember(index, { agent_id: e.target.value })}>
                            <option value="">Select agent…</option>
                            {activeAgents.map(a => (
                              <option key={a.id} value={a.id}>{a.name} · {a.status}</option>
                            ))}
                          </Select>
                          {agent && (
                            <span style={{ fontSize: 10, color: "var(--text-muted)" }}>
                              {agent.status} · {agent.skills.length ? agent.skills.join(", ") : "no skills"}
                            </span>
                          )}
                        </Field>
                        <Field label={index === 0 ? "Role" : undefined}>
                          <TextInput value={member.role} maxLength={80} onChange={e => updateMember(index, { role: e.target.value })} placeholder="specialist" />
                        </Field>
                        <Field label={index === 0 ? "Stage" : undefined}>
                          <Select value={member.stage} onChange={e => updateMember(index, { stage: e.target.value })}>
                            {catalog.stages.map(st => <option key={st.key} value={st.key}>{st.label}</option>)}
                          </Select>
                        </Field>
                        <Field label={index === 0 ? "Handoff rule" : undefined}>
                          <TextInput value={member.handoff_rule} maxLength={300} onChange={e => updateMember(index, { handoff_rule: e.target.value })} placeholder="Optional condition for handing off" />
                        </Field>
                        <Btn variant="danger" onClick={() => removeMember(index)} disabled={!operator.can_mutate || members.length <= 1} title="Remove member"><Trash2 size={12} /></Btn>
                      </div>
                    );
                  })}
                </div>
              </div>

              <div>
                <div style={{ fontSize: 11, fontWeight: 700, marginBottom: 6 }}>Team permission ceiling</div>
                <PermissionPicker permissions={catalog.ai_permissions} selected={permissions} onToggle={togglePermission}
                  grantable={operator.grantable_ai_permissions} disabled={!operator.can_mutate} />
                <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 6 }}>
                  The ceiling can only restrict what members already hold. Effective team permission = ceiling ∩ member permissions. A ceiling never grants a capability.
                </div>
              </div>

              <FormGrid cols={3}>
                <Field label="Max actions per day" hint="Stricter of team and member caps applies (0–1000).">
                  <TextInput type="number" min={0} max={1000} value={maxActions}
                    onChange={e => setMaxActions(Math.max(0, Math.min(1000, Number(e.target.value) || 0)))} />
                </Field>
                <Field label="Human approval" hint={canWaiveApproval ? "Waiving human approval is super-admin only and audited." : "Only a super admin can waive human approval for a team."}>
                  <CheckChip checked={requireApproval} disabled={!operator.can_mutate || !canWaiveApproval} onChange={() => setRequireApproval(v => !v)}>
                    Require human approval
                  </CheckChip>
                </Field>
                <Field label="Allowed outbound channels" hint="Intersected with each member's allowlist. Empty allows nothing.">
                  <div style={{ display: "flex", gap: 5, flexWrap: "wrap" }}>
                    {catalog.channels.map(ch => (
                      <CheckChip key={ch} checked={channels.includes(ch)} disabled={!operator.can_mutate} onChange={() => toggleChannel(ch)}>{ch}</CheckChip>
                    ))}
                  </div>
                </Field>
              </FormGrid>

              {!editing && (
                <div style={{ border: "1px solid var(--border)", borderRadius: 0, padding: "6px 8px", background: "var(--tint-neutral)" }}>
                  <CheckChip checked={addToWorkflow} disabled={!operator.can_mutate || workflows.length === 0} onChange={() => setAddToWorkflow(v => !v)}>
                    <strong>Create workflow block</strong> — add this team to a workflow as a new block
                  </CheckChip>
                  {addToWorkflow && workflows.length > 0 && (
                    <div style={{ marginTop: 8 }}>
                      <FormGrid cols={3}>
                        <Field label="Workflow" required>
                          <Select value={workflowId} onChange={e => setWorkflowId(e.target.value)}>
                            <option value="">Select workflow…</option>
                            {workflows.map(wf => <option key={wf.id} value={wf.id}>{wf.name} · {wf.status} v{wf.version}</option>)}
                          </Select>
                        </Field>
                        <Field label="Block stage" required hint={firstMemberStage ? "Defaults to the first member's stage." : "Add a member or choose a stage."}>
                          <Select value={effectiveBlockStage} onChange={e => setBlockStage(e.target.value)}>
                            <option value="">Select stage…</option>
                            {catalog.stages.map(st => <option key={st.key} value={st.key}>{st.label} · {st.name}</option>)}
                          </Select>
                        </Field>
                        <Field label="Block label" hint="Optional. Defaults to the team name.">
                          <TextInput value={blockLabel} maxLength={120} onChange={e => setBlockLabel(e.target.value)} placeholder={name || "Team name"} />
                        </Field>
                      </FormGrid>
                    </div>
                  )}
                </div>
              )}
            </div>
            <div style={{ display: "flex", gap: 8, marginTop: 8 }}>
              <Btn variant="primary" onClick={() => void submit()} disabled={busy === "submit" || !operator.can_mutate}>
                {busy === "submit" ? "Saving…" : editing ? "Save team" : addToWorkflow ? "Create team + workflow block" : "Create team"}
              </Btn>
              <Btn onClick={closeForm}>Cancel</Btn>
            </div>
          </div>
        )}

        {!formOpen && overview.teams.length === 0 && (
          <div style={{ marginTop: 8 }}>
            <Empty>No AI teams yet. Create active agents first, then compose them into a team that spans the stages of a workflow.</Empty>
          </div>
        )}
      </Panel>

      <div style={{ display: "grid", gap: 8 }}>
        {overview.teams.map(team => (
          <div key={team.id} style={{ border: "1px solid var(--border)", borderRadius: 0, padding: "8px 10px", background: "var(--tint-neutral)", display: "grid", gap: 8 }}>
            <div style={{ display: "flex", justifyContent: "space-between", gap: 8, alignItems: "flex-start", flexWrap: "wrap" }}>
              <div>
                <div style={{ display: "flex", alignItems: "center", gap: 6, flexWrap: "wrap" }}>
                  <Users size={15} />
                  <strong style={{ fontSize: 13 }}>{team.name}</strong>
                  <Badge tone={statusTone(team.status)}>{team.status}</Badge>
                  <Badge tone="#60a5fa">{catalog.orchestration_modes.find(m => m.key === team.orchestration_mode)?.label || team.orchestration_mode}</Badge>
                  {!team.guardrails.require_human_approval && <Badge tone="#f87171">approval waived</Badge>}
                </div>
                <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 3, fontFamily: "var(--font-mono)" }}>{team.key}</div>
                {team.goal && <div style={{ fontSize: 11, color: "var(--text-secondary)", marginTop: 4 }}><strong>Goal:</strong> {team.goal}</div>}
                {team.description && <div style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 2 }}>{team.description}</div>}
              </div>
              <Toolbar>
                {team.status !== "archived" && (
                  <Btn onClick={() => openEdit(team)} disabled={!operator.can_mutate || busy !== ""}><Pencil size={12} /> Edit</Btn>
                )}
                {(team.status === "draft" || team.status === "paused") && (
                  <Btn variant="success" onClick={() => void changeStatus(team, "active")} disabled={!operator.can_mutate || busy !== ""}>
                    <Play size={12} /> {busy === `${team.id}:active` ? "Activating…" : "Activate"}
                  </Btn>
                )}
                {team.status === "active" && (
                  <Btn onClick={() => void changeStatus(team, "paused")} disabled={!operator.can_mutate || busy !== ""}><Pause size={12} /> Pause</Btn>
                )}
                {team.status !== "archived" && (
                  <Btn variant="danger" onClick={() => void changeStatus(team, "archived")} disabled={!operator.can_mutate || busy !== ""}><Archive size={12} /> Archive</Btn>
                )}
              </Toolbar>
            </div>

            <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "baseline" }}>
              <span style={{ fontSize: 10, textTransform: "uppercase", letterSpacing: 0.4, color: "var(--text-muted)" }}>Effective team permissions</span>
              <PermissionChips keys={team.effective_permissions} catalog={catalog.ai_permissions} />
              <span style={{ fontSize: 10, color: "var(--text-muted)" }}>
                · ceiling: {team.permissions.length ? team.permissions.map(k => catalog.ai_permissions.find(p => p.key === k)?.label || k).join(", ") : "empty"}
              </span>
            </div>
            <div style={{ fontSize: 10, color: "var(--text-muted)" }}>
              Guardrails: {team.guardrails.require_human_approval ? "human approval required" : "approval waived"}
              {" · "}channels: {partIntersect(team.guardrails.allowed_channels, team.members.map(m => agentByID.get(m.agent_id)?.guardrails.allowed_channels || [])).join(", ") || "none"}
              {" · "}cap: {Math.min(team.guardrails.max_actions_per_day, ...team.members.map(m => agentByID.get(m.agent_id)?.guardrails.max_actions_per_day ?? team.guardrails.max_actions_per_day))}/day
            </div>

            <div style={{ overflowX: "auto" }}>
              <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
                <thead>
                  <tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                    <th style={th}>#</th><th style={th}>Member</th><th style={th}>Role</th><th style={th}>Stage</th>
                    <th style={th}>Scoped permissions</th><th style={th}>Satisfied skills</th><th style={th}>Handoff rule</th>
                  </tr>
                </thead>
                <tbody>
                  {team.members.length === 0 && (
                    <tr><td colSpan={7} style={{ ...td, color: "var(--text-muted)" }}>No members yet.</td></tr>
                  )}
                  {team.members.map((member, i) => (
                    <tr key={`${member.agent_id}-${i}`} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                      <td style={td}>{i + 1}</td>
                      <td style={td}>
                        <strong>{member.agent_name || "Unknown agent"}</strong>
                        <div style={{ display: "flex", gap: 4, marginTop: 2, flexWrap: "wrap" }}>
                          <Badge tone={statusTone(member.agent_status)}>{member.agent_status}</Badge>
                          {member.issues.length > 0 && <Badge tone="#f87171" title={member.issues.join("; ")}>{member.issues.length} issue{member.issues.length === 1 ? "" : "s"}</Badge>}
                        </div>
                      </td>
                      <td style={td}>{member.role}</td>
                      <td style={td}>{stageByKey.get(member.stage)?.label || member.stage}</td>
                      <td style={td}><PermissionChips keys={member.scoped_permissions} catalog={catalog.ai_permissions} /></td>
                      <td style={td}>{member.effective_skills.length ? member.effective_skills.join(", ") : <span style={{ color: "#fca5a5" }}>none</span>}</td>
                      <td style={{ ...td, maxWidth: 260 }}>{member.handoff_rule || "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            {team.issues.length > 0 && (
              <div style={{ fontSize: 11, color: "#fca5a5", borderTop: "1px solid var(--border)", paddingTop: 6 }}>
                {team.issues.map((issue, i) => <div key={i}>• {issue}</div>)}
              </div>
            )}
          </div>
        ))}
      </div>
    </div>
  );
}

function partIntersect(primary: string[], others: string[][]): string[] {
  let result = [...primary];
  for (const other of others) {
    if (other.length > 0) result = result.filter(ch => other.includes(ch));
  }
  return result;
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
