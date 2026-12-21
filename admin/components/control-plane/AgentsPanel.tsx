"use client";

import { useMemo, useState } from "react";
import {
  adminAPI, ControlPlaneAgentInput, ControlPlaneAgentView, ControlPlaneOverview,
  ControlPlaneStatus,
} from "@/lib/api";
import { Empty, Panel, extractErr } from "@/components/ui";
import {
  autonomyLabel, autonomyTone, Badge, Btn, CheckChip, Field, FormGrid, InlineNote,
  PermissionChips, PermissionPicker, riskTone, Select, statusTone, TextArea, TextInput, Toolbar,
} from "./shared";
import { Archive, Bot, Pause, Pencil, Play, Plus, X } from "lucide-react";

type Props = { overview: ControlPlaneOverview; reload: () => Promise<void>; notify: (msg: string) => void };

const DEFAULT_AUTONOMY = "draft_only";

export function AgentsPanel({ overview, reload, notify }: Props) {
  const { catalog, operator } = overview;
  const skillByKey = useMemo(() => new Map(overview.skills.map(s => [s.key, s])), [overview.skills]);
  const stageByKey = useMemo(() => new Map(catalog.stages.map(s => [s.key, s])), [catalog.stages]);
  const workflows = overview.workflows.filter(w => w.status !== "archived");

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<ControlPlaneAgentView | null>(null);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [formError, setFormError] = useState("");

  const [keyValue, setKeyValue] = useState("");
  const [name, setName] = useState("");
  const [role, setRole] = useState("");
  const [description, setDescription] = useState("");
  const [instructions, setInstructions] = useState("");
  const [model, setModel] = useState("");
  const [autonomy, setAutonomy] = useState(DEFAULT_AUTONOMY);
  const [permissions, setPermissions] = useState<string[]>([]);
  const [skills, setSkills] = useState<string[]>([]);
  const [requireApproval, setRequireApproval] = useState(true);
  const [channels, setChannels] = useState<string[]>([]);
  const [maxActions, setMaxActions] = useState(10);
  const [addToWorkflow, setAddToWorkflow] = useState(true);
  const [workflowId, setWorkflowId] = useState("");
  const [blockStage, setBlockStage] = useState("");
  const [blockLabel, setBlockLabel] = useState("");

  const resetForm = () => {
    const preferredWorkflow = workflows.find(w => w.status === "published") || workflows[0];
    setKeyValue(""); setName(""); setRole(""); setDescription(""); setInstructions(""); setModel("");
    setAutonomy(DEFAULT_AUTONOMY); setPermissions([]); setSkills([]);
    setRequireApproval(true); setChannels([]); setMaxActions(10);
    setAddToWorkflow(Boolean(preferredWorkflow)); setWorkflowId(preferredWorkflow?.id || "");
    setBlockStage(""); setBlockLabel(""); setFormError("");
  };

  const openCreate = () => { setEditing(null); resetForm(); setFormOpen(true); };
  const openEdit = (agent: ControlPlaneAgentView) => {
    setEditing(agent);
    setKeyValue(agent.key); setName(agent.name); setRole(agent.role); setDescription(agent.description);
    setInstructions(agent.instructions); setModel(agent.model); setAutonomy(agent.autonomy);
    setPermissions([...agent.permissions]); setSkills([...agent.skills]);
    setRequireApproval(agent.guardrails.require_human_approval);
    setChannels([...agent.guardrails.allowed_channels]);
    setMaxActions(agent.guardrails.max_actions_per_day);
    setAddToWorkflow(false); setWorkflowId(""); setBlockStage(""); setBlockLabel("");
    setFormError(""); setFormOpen(true);
  };
  const closeForm = () => { setFormOpen(false); setEditing(null); setFormError(""); };

  const firstSkillStage = useMemo(() => {
    for (const key of skills) {
      const sk = skillByKey.get(key);
      if (sk) return sk.stage;
    }
    return "";
  }, [skills, skillByKey]);
  const effectiveBlockStage = blockStage || firstSkillStage;

  const togglePermission = (key: string) => {
    setPermissions(cur => cur.includes(key) ? cur.filter(k => k !== key) : [...cur, key]);
  };
  const toggleChannel = (ch: string) => {
    setChannels(cur => cur.includes(ch) ? cur.filter(c => c !== ch) : [...cur, ch]);
  };
  const toggleSkill = (key: string) => {
    setFormError("");
    if (skills.includes(key)) { setSkills(cur => cur.filter(k => k !== key)); return; }
    const sk = skillByKey.get(key);
    if (!sk) return;
    const missing = sk.required_permissions.filter(p => !permissions.includes(p));
    const ungrantable = missing.filter(p => !operator.grantable_ai_permissions.includes(p));
    if (ungrantable.length > 0) {
      setFormError(`Skill ${sk.key} requires AI permissions you cannot grant: ${ungrantable.join(", ")}`);
      return;
    }
    setSkills(cur => [...cur, sk.key]);
    if (missing.length > 0) setPermissions(cur => Array.from(new Set([...cur, ...missing])));
  };
  const toggleWorkflow = () => setAddToWorkflow(v => !v);

  const missingBySkill = useMemo(() => {
    const out: Array<{ key: string; missing: string[] }> = [];
    for (const key of skills) {
      const sk = skillByKey.get(key);
      if (!sk) continue;
      const missing = sk.required_permissions.filter(p => !permissions.includes(p));
      if (missing.length > 0) out.push({ key, missing });
    }
    return out;
  }, [skills, skillByKey, permissions]);

  const canWaiveApproval = operator.is_super_admin || (editing ? !editing.guardrails.require_human_approval : false);
  const canSelectAuto = operator.is_super_admin || autonomy === "execute_auto";

  const submit = async () => {
    setBusy("submit"); setFormError("");
    try {
      const payload: ControlPlaneAgentInput = {
        name, role, description, instructions, model, autonomy,
        permissions, skills,
        guardrails: {
          require_human_approval: requireApproval,
          allowed_channels: channels,
          max_actions_per_day: Number(maxActions) || 0,
        },
      };
      if (editing) {
        await adminAPI.updateControlPlaneAgent(editing.id, payload);
        notify(`Agent ${name} saved.`);
      } else {
        if (keyValue.trim()) payload.key = keyValue.trim();
        if (addToWorkflow) {
          if (!workflowId) throw new Error("Choose a workflow or untick 'Create workflow block'.");
          if (!effectiveBlockStage) throw new Error("Select at least one skill (or choose a block stage) to create the workflow block.");
          payload.workflow_id = workflowId;
          payload.add_to_workflow = true;
          payload.block_stage = effectiveBlockStage;
          if (blockLabel.trim()) payload.block_label = blockLabel.trim();
        }
        const r = await adminAPI.createControlPlaneAgent(payload);
        notify(r.data.workflow
          ? `Agent ${name} created as draft and added to workflow "${r.data.workflow.name}" as a new block (pending publish).`
          : `Agent ${name} created as draft.`);
      }
      await reload();
      closeForm();
    } catch (e: unknown) {
      setFormError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const changeStatus = async (agent: ControlPlaneAgentView, status: ControlPlaneStatus) => {
    if (status === "archived" && !window.confirm(`Archive ${agent.name}? Archived agents cannot be modified or used in workflows.`)) return;
    setBusy(`${agent.id}:${status}`); setError("");
    try {
      await adminAPI.setControlPlaneAgentStatus(agent.id, status);
      notify(`Agent ${agent.name} moved to ${status}.`);
      await reload();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const counts = {
    total: overview.agents.length,
    active: overview.agents.filter(a => a.status === "active").length,
    draft: overview.agents.filter(a => a.status === "draft").length,
    paused: overview.agents.filter(a => a.status === "paused").length,
  };

  return (
    <div>
      <Panel
        title="AI agents"
        subtitle="Create and govern reusable AI agents. New agents start as draft with no permissions and human approval required."
        right={
          <Toolbar>
            <Badge>{counts.total} agents</Badge>
            <Badge tone={statusTone("active")}>{counts.active} active</Badge>
            <Badge tone={statusTone("draft")}>{counts.draft} draft</Badge>
            {counts.paused > 0 && <Badge tone={statusTone("paused")}>{counts.paused} paused</Badge>}
            <Btn variant="primary" onClick={openCreate} disabled={!operator.can_mutate}><Plus size={13} /> New agent</Btn>
          </Toolbar>
        }
      >
        {!operator.can_mutate && <InlineNote>Read-only: your access group does not include the Agent Operations tab, so agents cannot be changed here.</InlineNote>}
        {error && <div style={{ marginTop: 8 }}><div style={{ color: "#fca5a5", fontSize: 12, whiteSpace: "pre-wrap" }}>{error}</div></div>}

        {formOpen && (
          <div style={{ border: "1px solid var(--border)", borderLeft: "2px solid var(--accent)", borderRadius: 0, padding: "8px 10px", marginTop: 8, background: "var(--tint-neutral)" }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
              <strong style={{ fontSize: 13 }}>{editing ? `Edit agent · ${editing.name}` : "New AI agent"}</strong>
              <Btn variant="ghost" onClick={closeForm}><X size={13} /> Close</Btn>
            </div>
            {formError && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8, whiteSpace: "pre-wrap" }}>{formError}</div>}
            <FormGrid>
              <Field label="Name" required>
                <TextInput value={name} maxLength={80} onChange={e => setName(e.target.value)} placeholder="e.g. Scout — signal listener" />
              </Field>
              <Field label="Role" hint="Short label shown in teams and blocks.">
                <TextInput value={role} maxLength={80} onChange={e => setRole(e.target.value)} placeholder="e.g. Scout, Analyst, Drafter, Reviewer, Executor" />
              </Field>
              {!editing && (
                <Field label="Key" hint="Optional stable key. Leave blank to derive it from the name.">
                  <TextInput value={keyValue} maxLength={80} onChange={e => setKeyValue(e.target.value)} placeholder="auto" />
                </Field>
              )}
              <Field label="Model override" hint="Optional. Leave blank to use the selected provider connection's default model. You can also pick the provider and model per run.">
                <TextInput value={model} maxLength={80} onChange={e => setModel(e.target.value)} placeholder="e.g. gpt-4o-mini, claude-sonnet-4-5, qwen2.5:14b" />
              </Field>
            </FormGrid>
            <div style={{ display: "grid", gap: 8, marginTop: 10 }}>
              <Field label="Description">
                <TextInput value={description} maxLength={500} onChange={e => setDescription(e.target.value)} placeholder="What this agent is responsible for." />
              </Field>
              <Field label="Operating instructions" hint="Stored with the definition and included in the system prompt whenever this agent runs.">
                <TextArea value={instructions} rows={3} maxLength={16000} onChange={e => setInstructions(e.target.value)} placeholder="Guidance, constraints and tone for this agent." />
              </Field>

              <div>
                <div style={{ fontSize: 11, fontWeight: 700, marginBottom: 6 }}>AI permissions</div>
                <PermissionPicker
                  permissions={catalog.ai_permissions}
                  selected={permissions}
                  onToggle={togglePermission}
                  grantable={operator.grantable_ai_permissions}
                  disabled={!operator.can_mutate}
                />
                <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 6 }}>
                  {operator.is_super_admin
                    ? "You are a super admin and can grant every AI permission."
                    : "Locked capabilities require console tabs your access group does not hold. You cannot grant what you do not control."}
                </div>
              </div>

              <div>
                <div style={{ fontSize: 11, fontWeight: 700, marginBottom: 6 }}>Skills</div>
                <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(270px, 1fr))", gap: 6 }}>
                  {overview.skills.map(sk => {
                    const checked = skills.includes(sk.key);
                    const disabled = (!operator.can_mutate || sk.status !== "active") && !checked;
                    return (
                      <CheckChip key={sk.key} checked={checked} disabled={disabled} onChange={() => toggleSkill(sk.key)}
                        title={`${sk.description} · required permissions: ${sk.required_permissions.join(", ")}${sk.tool_names.length ? ` · tools: ${sk.tool_names.join(", ")}` : ""}`}>
                        <span style={{ fontWeight: 600 }}>{sk.name}</span>
                        <span style={{ color: "var(--text-muted)", fontSize: 10 }}>{stageByKey.get(sk.stage)?.label || sk.stage}</span>
                        <Badge tone={riskTone(sk.risk_level)}>{sk.risk_level}</Badge>
                        {sk.external_side_effect && <Badge tone="#c084fc">external</Badge>}
                        {sk.status !== "active" && <Badge tone={statusTone("disabled")}>disabled</Badge>}
                      </CheckChip>
                    );
                  })}
                </div>
                {missingBySkill.length > 0 && (
                  <div style={{ color: "#fbbf24", fontSize: 11, marginTop: 6 }}>
                    Missing AI permissions for selected skills: {missingBySkill.map(m => `${m.key} → ${m.missing.join(", ")}`).join("; ")}. Grant them above or deselect the skill.
                  </div>
                )}
              </div>

              <FormGrid cols={3}>
                <Field label="Autonomy" hint={catalog.autonomy_levels.find(a => a.key === autonomy)?.requirement}>
                  <Select value={autonomy} onChange={e => setAutonomy(e.target.value)}>
                    {catalog.autonomy_levels.map(level => (
                      <option key={level.key} value={level.key} disabled={level.super_admin_only && !canSelectAuto}>
                        {level.label}{level.super_admin_only ? " (super admin only)" : ""}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label="Max actions per day" hint="Guardrail bound (0–1000). 0 means no autonomous actions.">
                  <TextInput type="number" min={0} max={1000} value={maxActions}
                    onChange={e => setMaxActions(Math.max(0, Math.min(1000, Number(e.target.value) || 0)))} />
                </Field>
                <Field label="Human approval" hint={canWaiveApproval
                  ? "Waiving human approval is a super-admin control and is audited."
                  : "Every new agent requires human approval. Only a super admin can waive it."}>
                  <CheckChip checked={requireApproval} disabled={!operator.can_mutate || !canWaiveApproval}
                    onChange={() => setRequireApproval(v => !v)}>
                    Require human approval
                  </CheckChip>
                </Field>
              </FormGrid>

              <Field label="Allowed outbound channels (guardrail)" hint="Only checked channels may be used by external execution skills. Empty means no channel is allowed.">
                <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                  {catalog.channels.map(ch => (
                    <CheckChip key={ch} checked={channels.includes(ch)} disabled={!operator.can_mutate} onChange={() => toggleChannel(ch)}>{ch}</CheckChip>
                  ))}
                </div>
              </Field>

              {!editing && (
                <div style={{ border: "1px solid var(--border)", borderRadius: 0, padding: "6px 8px", background: "var(--tint-neutral)" }}>
                  <CheckChip checked={addToWorkflow} disabled={!operator.can_mutate || workflows.length === 0} onChange={toggleWorkflow}>
                    <strong>Create workflow block</strong> — add this agent to a workflow as a new block
                  </CheckChip>
                  {workflows.length === 0 && <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 4 }}>No workflow exists yet. Create one in the Workflows tab first.</div>}
                  {addToWorkflow && workflows.length > 0 && (
                    <div style={{ marginTop: 8 }}>
                      <FormGrid cols={3}>
                        <Field label="Workflow" required>
                          <Select value={workflowId} onChange={e => setWorkflowId(e.target.value)}>
                            <option value="">Select workflow…</option>
                            {workflows.map(wf => (
                              <option key={wf.id} value={wf.id}>{wf.name} · {wf.status} v{wf.version}</option>
                            ))}
                          </Select>
                        </Field>
                        <Field label="Block stage" required hint={firstSkillStage ? "Defaults to the first selected skill's stage." : "Select a skill above or choose a stage."}>
                          <Select value={effectiveBlockStage} onChange={e => setBlockStage(e.target.value)}>
                            <option value="">Select stage…</option>
                            {catalog.stages.map(st => <option key={st.key} value={st.key}>{st.label} · {st.name}</option>)}
                          </Select>
                        </Field>
                        <Field label="Block label" hint="Optional. Defaults to the agent name.">
                          <TextInput value={blockLabel} maxLength={120} onChange={e => setBlockLabel(e.target.value)} placeholder={name || "Agent name"} />
                        </Field>
                      </FormGrid>
                      <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 6 }}>
                        Adding a block to a published workflow creates a new draft version that stays pending until you publish it from Workflows. The block resolves only once this agent is active.
                      </div>
                    </div>
                  )}
                </div>
              )}
            </div>
            <div style={{ display: "flex", gap: 8, marginTop: 8 }}>
              <Btn variant="primary" onClick={() => void submit()} disabled={busy === "submit" || !operator.can_mutate}>
                {busy === "submit" ? "Saving…" : editing ? "Save agent" : addToWorkflow ? "Create agent + workflow block" : "Create agent"}
              </Btn>
              <Btn onClick={closeForm}>Cancel</Btn>
            </div>
          </div>
        )}

        {!formOpen && overview.agents.length === 0 && (
          <div style={{ marginTop: 8 }}>
            <Empty>No AI agents yet. Create an agent, assign the skills and AI permissions it needs, then add it to a workflow as a block.</Empty>
          </div>
        )}
      </Panel>

      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(420px, 1fr))", gap: 8 }}>
        {overview.agents.map(agent => {
          const stageCovered = new Set(agent.skill_details.filter(s => s.satisfied).map(s => s.stage));
          return (
            <div key={agent.id} style={{ border: "1px solid var(--border)", borderRadius: 0, padding: "8px 10px", background: "var(--tint-neutral)", display: "grid", gap: 8, alignContent: "start" }}>
              <div style={{ display: "flex", justifyContent: "space-between", gap: 8, alignItems: "flex-start" }}>
                <div style={{ minWidth: 0 }}>
                  <div style={{ display: "flex", alignItems: "center", gap: 6, flexWrap: "wrap" }}>
                    <Bot size={15} />
                    <strong style={{ fontSize: 13 }}>{agent.name}</strong>
                    <Badge tone={statusTone(agent.status)}>{agent.status}</Badge>
                    <Badge tone={autonomyTone(agent.autonomy)}>{autonomyLabel(agent.autonomy)}</Badge>
                    {!agent.guardrails.require_human_approval && <Badge tone="#f87171">approval waived</Badge>}
                  </div>
                  <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 3 }}>
                    <span style={{ fontFamily: "var(--font-mono)" }}>{agent.key}</span>
                    {agent.role ? ` · ${agent.role}` : ""}{agent.model ? ` · model ${agent.model}` : " · runtime default model"}
                  </div>
                </div>
                <Toolbar>
                  {agent.status !== "archived" && (
                    <Btn onClick={() => openEdit(agent)} disabled={!operator.can_mutate || busy !== ""}><Pencil size={12} /> Edit</Btn>
                  )}
                  {(agent.status === "draft" || agent.status === "paused") && (
                    <Btn variant="success" onClick={() => void changeStatus(agent, "active")} disabled={!operator.can_mutate || busy !== ""}>
                      <Play size={12} /> {busy === `${agent.id}:active` ? "Activating…" : "Activate"}
                    </Btn>
                  )}
                  {agent.status === "active" && (
                    <Btn onClick={() => void changeStatus(agent, "paused")} disabled={!operator.can_mutate || busy !== ""}>
                      <Pause size={12} /> Pause
                    </Btn>
                  )}
                  {agent.status !== "archived" && (
                    <Btn variant="danger" onClick={() => void changeStatus(agent, "archived")} disabled={!operator.can_mutate || busy !== ""}>
                      <Archive size={12} /> Archive
                    </Btn>
                  )}
                </Toolbar>
              </div>

              {agent.description && <div style={{ fontSize: 11, color: "var(--text-secondary)", lineHeight: 1.5 }}>{agent.description}</div>}

              <div style={{ display: "grid", gap: 5, fontSize: 11 }}>
                <div style={{ display: "flex", gap: 6, alignItems: "baseline", flexWrap: "wrap" }}>
                  <span style={{ fontSize: 10, textTransform: "uppercase", letterSpacing: 0.4, color: "var(--text-muted)", minWidth: 82 }}>Permissions</span>
                  <PermissionChips keys={agent.effective_permissions} catalog={catalog.ai_permissions} />
                </div>
                <div style={{ display: "flex", gap: 6, alignItems: "baseline", flexWrap: "wrap" }}>
                  <span style={{ fontSize: 10, textTransform: "uppercase", letterSpacing: 0.4, color: "var(--text-muted)", minWidth: 82 }}>Skills</span>
                  {agent.skill_details.length === 0
                    ? <span style={{ fontSize: 10, color: "var(--text-muted)" }}>no skills attached</span>
                    : (
                      <span style={{ display: "inline-flex", flexWrap: "wrap", gap: 4 }}>
                        {agent.skill_details.map(sd => (
                          <Badge key={sd.key} tone={sd.satisfied ? "#4ade80" : "#f87171"}
                            title={sd.satisfied
                              ? `${sd.name} · ${stageByKey.get(sd.stage)?.label || sd.stage}${sd.external_side_effect ? " · external side effect" : ""}${sd.requires_approval ? " · always requires approval" : ""}`
                              : `${sd.name}: ${sd.status !== "active" ? `skill is ${sd.status}` : ""}${sd.missing_permissions.length ? ` missing ${sd.missing_permissions.join(", ")}` : ""}`}>
                            {sd.key} · {stageByKey.get(sd.stage)?.name || sd.stage}
                          </Badge>
                        ))}
                      </span>
                    )}
                </div>
                <div style={{ display: "flex", gap: 6, alignItems: "baseline", flexWrap: "wrap" }}>
                  <span style={{ fontSize: 10, textTransform: "uppercase", letterSpacing: 0.4, color: "var(--text-muted)", minWidth: 82 }}>Guardrails</span>
                  <span style={{ fontSize: 10, color: "var(--text-secondary)" }}>
                    {agent.guardrails.require_human_approval ? "human approval required" : "approval waived"}
                    {" · "}channels: {agent.guardrails.allowed_channels.length ? agent.guardrails.allowed_channels.join(", ") : "none"}
                    {" · "}cap: {agent.guardrails.max_actions_per_day}/day
                    {" · "}stages covered: {stageCovered.size ? Array.from(stageCovered).map(s => stageByKey.get(s)?.name || s).join(", ") : "none"}
                  </span>
                </div>
              </div>

              {agent.issues.length > 0 && (
                <div style={{ fontSize: 11, color: "#fca5a5", borderTop: "1px solid var(--border)", paddingTop: 6 }}>
                  {agent.issues.map((issue, i) => <div key={i}>• {issue}</div>)}
                </div>
              )}
              <div style={{ fontSize: 10, color: "var(--text-muted)" }}>
                {agent.instructions ? "Instructions stored. " : ""}
                Created {new Date(agent.created_at).toLocaleString()} · updated {new Date(agent.updated_at).toLocaleString()}
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
