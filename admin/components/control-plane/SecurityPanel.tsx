"use client";

import { useMemo, useState } from "react";
import {
  adminAPI, ControlPlaneAuthorizationDecision, ControlPlaneAuthorizationInput,
  ControlPlaneOverview,
} from "@/lib/api";
import { Empty, Panel, Stat, extractErr } from "@/components/ui";
import {
  Badge, Btn, Field, FormGrid, InlineNote, PermissionChips, riskTone, Select,
} from "./shared";
import { OperatorsPanel } from "./OperatorsPanel";
import { KeyRound, Play, ShieldCheck } from "lucide-react";

type Props = { overview: ControlPlaneOverview };

export function SecurityPanel({ overview }: Props) {
  const { catalog, operator, security } = overview;
  const totals = security.totals;
  const stageByKey = useMemo(() => new Map(catalog.stages.map(s => [s.key, s])), [catalog.stages]);
  const skillByKey = useMemo(() => new Map(overview.skills.map(s => [s.key, s])), [overview.skills]);

  const [simAgent, setSimAgent] = useState("");
  const [simTeam, setSimTeam] = useState("");
  const [simSkill, setSimSkill] = useState("");
  const [simPermission, setSimPermission] = useState("");
  const [simStage, setSimStage] = useState("");
  const [simChannel, setSimChannel] = useState("");
  const [simAction, setSimAction] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [decision, setDecision] = useState<ControlPlaneAuthorizationDecision | null>(null);

  const grantCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const agent of overview.agents) {
      for (const key of agent.effective_permissions) counts.set(key, (counts.get(key) || 0) + 1);
    }
    return counts;
  }, [overview.agents]);

  const runSimulation = async () => {
    setBusy(true); setError(""); setDecision(null);
    try {
      if (!simAgent && !simTeam) throw new Error("Choose an agent and/or a team to evaluate.");
      const payload: ControlPlaneAuthorizationInput = {};
      if (simAgent) payload.agent_id = simAgent;
      if (simTeam) payload.team_id = simTeam;
      if (simSkill) payload.skill_key = simSkill;
      if (simPermission) payload.permission = simPermission;
      if (simStage) payload.stage = simStage;
      if (simChannel) payload.channel = simChannel;
      if (simAction) payload.action_type = simAction;
      const r = await adminAPI.authorizeControlPlane(payload);
      setDecision(r.data);
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(150px, 1fr))", gap: 8, marginBottom: 16 }}>
        <Stat label="Active agents" value={`${totals.agents_active} / ${totals.agents}`} sub={`${totals.agents_draft} draft · ${totals.agents_paused} paused`} />
        <Stat label="Sensitive grants" value={totals.sensitive_grants ?? 0} tone={(totals.sensitive_grants ?? 0) > 0 ? "#fb923c" : undefined} sub="high + critical AI permissions held by agents" />
        <Stat label="External grants" value={totals.external_grants ?? 0} sub="permissions that can reach providers" />
        <Stat label="Auto-execution agents" value={totals.auto_execution_agents ?? 0} tone={(totals.auto_execution_agents ?? 0) > 0 ? "#f87171" : undefined} sub="super-admin waivers only" />
        <Stat label="Waived approval" value={totals.waived_approval_agents ?? 0} tone={(totals.waived_approval_agents ?? 0) > 0 ? "#fbbf24" : undefined} sub="agents with require_human_approval=false" />
        <Stat label="Teams active" value={`${totals.teams_active} / ${totals.teams}`} />
        <Stat label="Published workflows" value={`${totals.workflows_published} / ${totals.workflows}`} />
        <Stat label="Policy version" value={overview.policy_version} sub="simulator and runtime authorization" />
      </div>

      <Panel
        title="Your operator authority"
        subtitle="Console tabs decide what people can do in moorCtlr. AI permissions are bounded by what your own console access can grant."
        right={<Badge tone={operator.is_super_admin ? "#f87171" : "#60a5fa"}>{operator.is_super_admin ? "Super admin" : "Delegated operator"}</Badge>}
      >
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(260px, 1fr))", gap: 10, fontSize: 11 }}>
          <div style={{ border: "1px solid var(--border)", borderRadius: 8, padding: 10, background: "var(--bg-primary)" }}>
            <div style={{ fontWeight: 700, marginBottom: 4 }}>Account</div>
            <div style={{ color: "var(--text-secondary)" }}>{operator.email}</div>
            <div style={{ color: "var(--text-muted)", marginTop: 4, lineHeight: 1.5 }}>
              {operator.is_super_admin
                ? "Break-glass access: every console tab, every AI permission, and the only role that can waive human approval or enable execute_auto."
                : operator.can_mutate
                  ? "Can read and change the control plane through the Agent Operations tab."
                  : "Read-only for the control plane: your console tabs do not include Agent Operations."}
            </div>
          </div>
          <div style={{ border: "1px solid var(--border)", borderRadius: 8, padding: 10, background: "var(--bg-primary)" }}>
            <div style={{ fontWeight: 700, marginBottom: 4 }}>Your console permissions</div>
            <div style={{ display: "flex", flexWrap: "wrap", gap: 4 }}>
              {operator.console_permissions.length === 0
                ? <span style={{ color: "var(--text-muted)" }}>none</span>
                : operator.console_permissions.map(key => <Badge key={key} tone="#94a3b8">{key}</Badge>)}
            </div>
          </div>
          <div style={{ border: "1px solid var(--border)", borderRadius: 8, padding: 10, background: "var(--bg-primary)" }}>
            <div style={{ fontWeight: 700, marginBottom: 4 }}>AI permissions you can grant</div>
            <PermissionChips keys={operator.grantable_ai_permissions} catalog={catalog.ai_permissions} max={8} />
            <div style={{ color: "var(--text-muted)", marginTop: 5, lineHeight: 1.5 }}>
              {operator.grantable_ai_permissions.length} of {catalog.ai_permissions.length} capabilities. High-risk capabilities require matching console tabs.
            </div>
          </div>
        </div>
      </Panel>

      <Panel
        title="AI permission simulator"
        subtitle="Ask whether an agent or team may use a permission, run a skill or operate at a stage. This is a pure, explainable control-plane decision — nothing is recorded or executed."
        right={<Badge tone="#60a5fa"><KeyRound size={11} /> {overview.policy_version}</Badge>}
      >
        <FormGrid cols={4}>
          <Field label="Agent" hint="Optional when a team is selected.">
            <Select value={simAgent} onChange={e => setSimAgent(e.target.value)}>
              <option value="">— none —</option>
              {overview.agents.map(a => <option key={a.id} value={a.id}>{a.name} · {a.status}</option>)}
            </Select>
          </Field>
          <Field label="Team" hint="Applies the team ceiling and guardrails.">
            <Select value={simTeam} onChange={e => setSimTeam(e.target.value)}>
              <option value="">— none —</option>
              {overview.teams.map(t => <option key={t.id} value={t.id}>{t.name} · {t.status}</option>)}
            </Select>
          </Field>
          <Field label="Skill">
            <Select value={simSkill} onChange={e => setSimSkill(e.target.value)}>
              <option value="">— none —</option>
              {overview.skills.map(s => <option key={s.id} value={s.key}>{s.name} · {stageByKey.get(s.stage)?.name || s.stage} · {s.risk_level}</option>)}
            </Select>
          </Field>
          <Field label="AI permission">
            <Select value={simPermission} onChange={e => setSimPermission(e.target.value)}>
              <option value="">— none —</option>
              {catalog.ai_permissions.map(p => <option key={p.key} value={p.key}>{p.label} · {p.risk}{p.external ? " · external" : ""}</option>)}
            </Select>
          </Field>
          <Field label="Stage">
            <Select value={simStage} onChange={e => setSimStage(e.target.value)}>
              <option value="">— none —</option>
              {catalog.stages.map(s => <option key={s.key} value={s.key}>{s.label} · {s.name}</option>)}
            </Select>
          </Field>
          <Field label="Channel" hint="Checked against guardrail allowlists for external execution.">
            <Select value={simChannel} onChange={e => setSimChannel(e.target.value)}>
              <option value="">— none —</option>
              {catalog.channels.map(ch => <option key={ch} value={ch}>{ch}</option>)}
            </Select>
          </Field>
          <Field label="Action type" hint="Selecting an action marks this as external execution.">
            <Select value={simAction} onChange={e => setSimAction(e.target.value)}>
              <option value="">— none —</option>
              {catalog.action_types.map(at => <option key={at} value={at}>{at}</option>)}
            </Select>
          </Field>
          <div style={{ display: "flex", alignItems: "flex-end" }}>
            <Btn variant="primary" onClick={() => void runSimulation()} disabled={busy || (!simAgent && !simTeam)}>
              <Play size={12} /> {busy ? "Evaluating…" : "Evaluate"}
            </Btn>
          </div>
        </FormGrid>
        {error && <div style={{ color: "#fca5a5", fontSize: 12, marginTop: 8 }}>{error}</div>}

        {decision && (
          <div style={{ marginTop: 12, border: `1px solid ${decision.allowed ? "#4ade8066" : "#f8717166"}`, borderRadius: 8, padding: 10, background: "var(--bg-primary)" }}>
            <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", marginBottom: 8 }}>
              <Badge tone={decision.allowed ? "#4ade80" : "#f87171"}>{decision.decision.toUpperCase()}</Badge>
              {decision.approval_required && <Badge tone="#fbbf24">human approval required</Badge>}
              {decision.agent_name && <span style={{ fontSize: 12 }}><strong>Agent:</strong> {decision.agent_name}</span>}
              {decision.team_name && <span style={{ fontSize: 12 }}><strong>Team:</strong> {decision.team_name}</span>}
              {decision.autonomy && <span style={{ fontSize: 11, color: "var(--text-muted)" }}>autonomy: {decision.autonomy}</span>}
            </div>
            {decision.reasons.length > 0 && (
              <div style={{ marginBottom: 8 }}>
                {decision.reasons.map((reason, i) => <div key={i} style={{ fontSize: 11, color: "#fca5a5" }}>✕ {reason}</div>)}
              </div>
            )}
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))", gap: 8, marginBottom: 8, fontSize: 11 }}>
              <div><span style={{ color: "var(--text-muted)" }}>Effective permissions: </span><PermissionChips keys={decision.effective_permissions} catalog={catalog.ai_permissions} /></div>
              <div><span style={{ color: "var(--text-muted)" }}>Effective skills: </span>{decision.effective_skills.length ? decision.effective_skills.map(k => <Badge key={k} tone="#4ade80">{k}</Badge>) : <span style={{ color: "var(--text-muted)" }}>none</span>}</div>
              {decision.guardrails && (
                <div style={{ color: "var(--text-secondary)" }}>
                  Guardrails: {decision.guardrails.require_human_approval ? "approval required" : "approval waived"} · channels: {decision.guardrails.allowed_channels.length ? decision.guardrails.allowed_channels.join(", ") : "none"} · cap: {decision.guardrails.max_actions_per_day}/day
                </div>
              )}
            </div>
            <div style={{ display: "grid", gap: 3, marginBottom: 8 }}>
              {decision.checks.map((check, i) => (
                <div key={i} style={{ display: "flex", gap: 6, fontSize: 11, lineHeight: 1.45 }}>
                  <span style={{ color: check.passed ? "#4ade80" : "#f87171", width: 14 }}>{check.passed ? "✓" : "✕"}</span>
                  <span style={{ fontFamily: "monospace", color: "var(--text-muted)", minWidth: 124 }}>{check.name}</span>
                  <span style={{ color: "var(--text-secondary)" }}>{check.detail}</span>
                </div>
              ))}
            </div>
            <div style={{ fontSize: 10, color: "var(--text-muted)", borderTop: "1px solid var(--border)", paddingTop: 6 }}>
              {decision.note}{decision.policy_version ? ` Policy: ${decision.policy_version}.` : ""}
            </div>
          </div>
        )}
        <div style={{ marginTop: 10 }}>
          <InlineNote>
            Simulator presets: choose an agent and a skill (and stage) to test skill eligibility; choose a team only to resolve whichever member can perform the request; add a channel and action type to test external execution guardrails.
            {simSkill && skillByKey.get(simSkill) ? ` Selected skill requires: ${skillByKey.get(simSkill)?.required_permissions.join(", ")}.` : ""}
          </InlineNote>
        </div>
      </Panel>

      <Panel title="AI permission catalog" subtitle="Explicit capability grants for AI agents. AI permissions are separate from human console tabs; the last columns show what console access is needed to grant each capability and how many agents hold it.">
        <div style={{ overflowX: "auto" }}>
          <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
            <thead>
              <tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                <th style={th}>Capability</th><th style={th}>Key</th><th style={th}>Group</th><th style={th}>Risk</th>
                <th style={th}>Side effect</th><th style={th}>Console access required to grant</th><th style={th}>Held by agents</th>
              </tr>
            </thead>
            <tbody>
              {catalog.ai_permissions.map(perm => (
                <tr key={perm.key} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                  <td style={td}><strong>{perm.label}</strong><div style={{ fontSize: 10, color: "var(--text-muted)", maxWidth: 320, lineHeight: 1.45 }}>{perm.description}</div></td>
                  <td style={{ ...td, fontFamily: "monospace", fontSize: 10 }}>{perm.key}</td>
                  <td style={td}>{perm.group}</td>
                  <td style={td}><Badge tone={riskTone(perm.risk)}>{perm.risk}</Badge></td>
                  <td style={td}>{perm.external ? <Badge tone="#c084fc">external</Badge> : <span style={{ color: "var(--text-muted)" }}>none</span>}</td>
                  <td style={td}>
                    {perm.requires.length === 0
                      ? <span style={{ fontSize: 10, color: "var(--text-muted)" }}>Agent Operations (any control-plane operator)</span>
                      : <span style={{ display: "inline-flex", flexWrap: "wrap", gap: 4 }}>{perm.requires.map(req => <Badge key={req} tone="#94a3b8">{req}</Badge>)}</span>}
                    <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 2 }}>or super admin</div>
                  </td>
                  <td style={td}>{grantCounts.get(perm.key) || 0}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Panel>

      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(340px, 1fr))", gap: 16 }}>
        <Panel title="Security rules enforced by the control plane" subtitle="Implemented in the server, not just documented.">
          <div style={{ display: "grid", gap: 6 }}>
            {security.rules.map((rule, i) => (
              <div key={i} style={{ display: "flex", gap: 8, fontSize: 11, lineHeight: 1.5, color: "var(--text-secondary)" }}>
                <ShieldCheck size={13} style={{ flexShrink: 0, marginTop: 2, color: "#4ade80" }} />
                <span>{rule}</span>
              </div>
            ))}
          </div>
        </Panel>

        <Panel title="How the pieces fit together" subtitle="One access model, one evaluation engine, one audit trail.">
          <div style={{ display: "grid", gap: 8, fontSize: 11, color: "var(--text-secondary)", lineHeight: 1.55 }}>
            <div><strong style={{ color: "var(--text-primary)" }}>Human access → console tabs.</strong> API routes are guarded by the console tab catalog. Control-plane mutations and runs require Agent Operations; Policies &amp; Permissions can read and simulate; Runs &amp; Telemetry and Audit Log cover read-only inspection.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>AI permissions → agent definitions.</strong> Agents only use a skill when it is attached, active and every required AI permission is granted. Team contexts intersect with the team ceiling, both in the simulator and at runtime.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>Runtime → permission-filtered tools.</strong> A run is authorized again on every execution. The model only receives tool definitions the agent&apos;s effective permissions allow, and refused tool calls are recorded as failed spans.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>Approval &amp; guardrails.</strong> Autonomy, human approval, channel allowlists and daily caps are stored on every agent and team. External capabilities remain representational here — connect your own executor and approval gate to act on them.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>Telemetry → traces, spans, model calls.</strong> The 11-stage workflow view and topology read recorded spans only; stages without recorded spans are shown as skipped, never inferred.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>Audit → agent_admin_audit.</strong> Every create, update, status change, workflow version, block add, publish and operator change records actor, before/after snapshot and reason.</div>
          </div>
        </Panel>
      </div>

      {operator.is_super_admin && <OperatorsPanel overview={overview} />}

      {overview.agents.length === 0 && (
        <Panel title="Nothing to simulate yet">
          <Empty>Create an agent in the AI Agents tab, attach a skill and activate it, then run a permission simulation here.</Empty>
        </Panel>
      )}
    </div>
  );
}

const th: React.CSSProperties = { padding: "6px 8px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap" };
const td: React.CSSProperties = { padding: "7px 8px", verticalAlign: "top" };
