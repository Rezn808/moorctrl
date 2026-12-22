"use client";

import { useMemo, useState } from "react";
import {
  adminAPI, ControlPlaneOverview, ControlPlaneSkillInput, ControlPlaneSkillView,
} from "@/lib/api";
import { Empty, Panel, extractErr } from "@/components/ui";
import {
  Badge, Btn, CheckChip, Field, FormGrid, InlineNote, PermissionChips, PermissionPicker,
  riskTone, Select, statusTone, TextArea, TextInput, Toolbar,
} from "./shared";
import { Pencil, Plus, X } from "lucide-react";

type Props = { overview: ControlPlaneOverview; reload: () => Promise<void>; notify: (msg: string) => void };

const RISKS = ["low", "medium", "high", "critical"] as const;

export function SkillsPanel({ overview, reload, notify }: Props) {
  const { catalog, operator } = overview;
  const stageByKey = useMemo(() => new Map(catalog.stages.map(s => [s.key, s])), [catalog.stages]);

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<ControlPlaneSkillView | null>(null);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [formError, setFormError] = useState("");

  const [keyValue, setKeyValue] = useState("");
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [category, setCategory] = useState("General");
  const [stage, setStage] = useState("research");
  const [risk, setRisk] = useState("low");
  const [requiredPermissions, setRequiredPermissions] = useState<string[]>([]);
  const [toolNames, setToolNames] = useState<string[]>([]);
  const [external, setExternal] = useState(false);
  const [requiresApproval, setRequiresApproval] = useState(false);
  const [status, setStatus] = useState("active");

  const openCreate = () => {
    setEditing(null);
    setKeyValue(""); setName(""); setDescription(""); setCategory("General"); setStage("research"); setRisk("low");
    setRequiredPermissions([]); setToolNames([]); setExternal(false); setRequiresApproval(false); setStatus("active");
    setFormError(""); setFormOpen(true);
  };
  const openEdit = (skill: ControlPlaneSkillView) => {
    setEditing(skill);
    setKeyValue(skill.key); setName(skill.name); setDescription(skill.description); setCategory(skill.category);
    setStage(skill.stage); setRisk(skill.risk_level); setRequiredPermissions([...skill.required_permissions]);
    setToolNames([...skill.tool_names]); setExternal(skill.external_side_effect);
    setRequiresApproval(skill.requires_approval); setStatus(skill.status);
    setFormError(""); setFormOpen(true);
  };
  const closeForm = () => { setFormOpen(false); setEditing(null); setFormError(""); };

  const submit = async () => {
    setBusy("submit"); setFormError("");
    try {
      const payload: ControlPlaneSkillInput = {
        name, description, category, stage, risk_level: risk,
        required_permissions: requiredPermissions, tool_names: toolNames,
        requires_approval: requiresApproval,
      };
      if (editing) {
        payload.status = status;
        await adminAPI.updateControlPlaneSkill(editing.id, payload);
        notify(`Skill ${name} saved.`);
      } else {
        if (keyValue.trim()) payload.key = keyValue.trim();
        payload.external_side_effect = external;
        payload.status = "active";
        await adminAPI.createControlPlaneSkill(payload);
        notify(`Custom skill ${name} created.`);
      }
      await reload();
      closeForm();
    } catch (e: unknown) {
      setFormError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const toggleStatus = async (skill: ControlPlaneSkillView) => {
    const next = skill.status === "active" ? "disabled" : "active";
    setBusy(`${skill.id}:status`); setError("");
    try {
      await adminAPI.updateControlPlaneSkill(skill.id, { status: next });
      notify(`Skill ${skill.name} is now ${next}.`);
      await reload();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const counts = {
    builtin: overview.skills.filter(s => s.builtin).length,
    custom: overview.skills.filter(s => !s.builtin).length,
    disabled: overview.skills.filter(s => s.status !== "active").length,
  };

  return (
    <div>
      <Panel
        title="Skills registry"
        subtitle="Reusable, stage-scoped capabilities. Each skill declares the AI permissions it needs and references registered runtime tools where they exist."
        right={
          <Toolbar>
            <Badge>{overview.skills.length} skills</Badge>
            <Badge>{counts.builtin} built-in</Badge>
            <Badge>{counts.custom} custom</Badge>
            {counts.disabled > 0 && <Badge tone={statusTone("disabled")}>{counts.disabled} disabled</Badge>}
            <Btn variant="primary" onClick={openCreate} disabled={!operator.can_mutate}><Plus size={13} /> New custom skill</Btn>
          </Toolbar>
        }
      >
        {error && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8, whiteSpace: "pre-wrap" }}>{error}</div>}
        {!operator.can_mutate && <InlineNote>Read-only: your access group does not include Agent Operations.</InlineNote>}

        {formOpen && (
          <div style={{ border: "1px solid var(--border)", borderLeft: "2px solid var(--accent)", borderRadius: 0, padding: "8px 10px", marginBottom: 8, background: "var(--tint-neutral)" }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
              <strong style={{ fontSize: 13 }}>{editing ? `Edit custom skill · ${editing.name}` : "New custom skill"}</strong>
              <Btn variant="ghost" onClick={closeForm}><X size={13} /> Close</Btn>
            </div>
            {formError && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8, whiteSpace: "pre-wrap" }}>{formError}</div>}
            <FormGrid cols={3}>
              <Field label="Name" required>
                <TextInput value={name} maxLength={80} onChange={e => setName(e.target.value)} placeholder="e.g. Competitor price scan" />
              </Field>
              <Field label="Key" hint={editing ? "Keys are immutable." : "Optional. Lowercase letters, digits, dot, dash, underscore."}>
                <TextInput value={keyValue} maxLength={80} disabled={Boolean(editing)} onChange={e => setKeyValue(e.target.value)} placeholder="auto from name" />
              </Field>
              <Field label="Category">
                <TextInput value={category} maxLength={60} onChange={e => setCategory(e.target.value)} placeholder="Intelligence" />
              </Field>
              <Field label="Workflow stage" required>
                <Select value={stage} onChange={e => setStage(e.target.value)}>
                  {catalog.stages.map(st => <option key={st.key} value={st.key}>{st.label} · {st.name}</option>)}
                </Select>
              </Field>
              <Field label="Risk level" required>
                <Select value={risk} onChange={e => setRisk(e.target.value)}>
                  {RISKS.map(r => <option key={r} value={r}>{r}</option>)}
                </Select>
              </Field>
              {editing && (
                <Field label="Status">
                  <Select value={status} onChange={e => setStatus(e.target.value)}>
                    <option value="active">active</option>
                    <option value="disabled">disabled</option>
                  </Select>
                </Field>
              )}
            </FormGrid>
            <div style={{ marginTop: 10 }}>
              <Field label="Description">
                <TextArea value={description} rows={2} maxLength={500} onChange={e => setDescription(e.target.value)} placeholder="What this skill does and when it should be used." />
              </Field>
            </div>
            <div style={{ marginTop: 10 }}>
              <div style={{ fontSize: 11, fontWeight: 700, marginBottom: 6 }}>Required AI permissions (at least one)</div>
              <PermissionPicker
                permissions={catalog.ai_permissions}
                selected={requiredPermissions}
                onToggle={key => setRequiredPermissions(cur => cur.includes(key) ? cur.filter(k => k !== key) : [...cur, key])}
                grantable={operator.grantable_ai_permissions}
                disabled={!operator.can_mutate}
              />
            </div>
            <div style={{ marginTop: 10 }}>
              <div style={{ fontSize: 11, fontWeight: 700, marginBottom: 6 }}>Registered runtime tools</div>
              <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                {catalog.tool_names.map(tool => (
                  <CheckChip key={tool} checked={toolNames.includes(tool)} disabled={!operator.can_mutate}
                    onChange={() => setToolNames(cur => cur.includes(tool) ? cur.filter(t => t !== tool) : [...cur, tool])}>
                    <span style={{ fontFamily: "var(--font-mono)", fontSize: 10 }}>{tool}</span>
                  </CheckChip>
                ))}
              </div>
              <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 5 }}>Only tools registered on the runtime (built-in or connected in the Tool Registry) can be referenced. A skill with no tool is a workflow capability.</div>
            </div>
            <div style={{ display: "flex", gap: 8, flexWrap: "wrap", marginTop: 10 }}>
              <CheckChip checked={external} disabled={Boolean(editing) || !operator.can_mutate} onChange={() => setExternal(v => !v)}
                title="External side effects can reach providers. This cannot be changed after creation.">
                External side effect{editing ? " (immutable)" : ""}
              </CheckChip>
              <CheckChip checked={requiresApproval} disabled={!operator.can_mutate} onChange={() => setRequiresApproval(v => !v)}
                title="When checked, the skill always requires human approval regardless of agent autonomy.">
                Always requires human approval
              </CheckChip>
            </div>
            <div style={{ display: "flex", gap: 8, marginTop: 8 }}>
              <Btn variant="primary" onClick={() => void submit()} disabled={busy === "submit" || !operator.can_mutate}>
                {busy === "submit" ? "Saving…" : editing ? "Save skill" : "Create skill"}
              </Btn>
              <Btn onClick={closeForm}>Cancel</Btn>
            </div>
          </div>
        )}

        {overview.skills.length === 0 ? <Empty>No skills registered yet. Built-in skills are seeded when the server applies its migrations.</Empty> : (
          <div style={{ overflowX: "auto" }}>
            <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
              <thead>
                <tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                  <th style={th}>Skill</th><th style={th}>Stage</th><th style={th}>Risk</th>
                  <th style={th}>Required AI permissions</th><th style={th}>Runtime tools</th>
                  <th style={th}>Policy</th><th style={th}>Agents</th><th style={th}>Status</th><th style={th}>Actions</th>
                </tr>
              </thead>
              <tbody>
                {overview.skills.map(skill => (
                  <tr key={skill.id} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                    <td style={td}>
                      <strong style={{ fontSize: 12 }}>{skill.name}</strong>{" "}
                      {skill.builtin ? <Badge tone="#60a5fa">built-in</Badge> : <Badge tone="#c084fc">custom</Badge>}
                      <div style={{ fontSize: 10, color: "var(--text-muted)", fontFamily: "var(--font-mono)" }}>{skill.key}{skill.category ? ` · ${skill.category}` : ""}</div>
                      <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 2, maxWidth: 320, lineHeight: 1.45 }}>{skill.description}</div>
                    </td>
                    <td style={td}>{stageByKey.get(skill.stage)?.label || skill.stage}<div style={{ fontSize: 10, color: "var(--text-muted)" }}>{stageByKey.get(skill.stage)?.name || ""}</div></td>
                    <td style={td}><Badge tone={riskTone(skill.risk_level)}>{skill.risk_level}</Badge></td>
                    <td style={td}><PermissionChips keys={skill.required_permissions} catalog={catalog.ai_permissions} /></td>
                    <td style={td}>
                      {skill.tool_names.length === 0
                        ? <span style={{ fontSize: 10, color: "var(--text-muted)" }}>workflow capability</span>
                        : <span style={{ display: "inline-flex", flexWrap: "wrap", gap: 4 }}>{skill.tool_names.map(t => <Badge key={t} tone="#94a3b8">{t}</Badge>)}</span>}
                    </td>
                    <td style={td}>
                      <div style={{ display: "grid", gap: 3 }}>
                        {skill.external_side_effect && <Badge tone="#c084fc">external side effect</Badge>}
                        {skill.requires_approval && <Badge tone="#fbbf24">always requires approval</Badge>}
                        {!skill.external_side_effect && !skill.requires_approval && <span style={{ fontSize: 10, color: "var(--text-muted)" }}>no external effect</span>}
                      </div>
                    </td>
                    <td style={td}>{skill.agent_count}</td>
                    <td style={td}><Badge tone={statusTone(skill.status)}>{skill.status}</Badge></td>
                    <td style={td}>
                      <div style={{ display: "flex", gap: 5, flexWrap: "wrap" }}>
                        {!skill.builtin && (
                          <Btn onClick={() => openEdit(skill)} disabled={!operator.can_mutate || busy !== ""}><Pencil size={12} /> Edit</Btn>
                        )}
                        <Btn variant={skill.status === "active" ? "secondary" : "success"} onClick={() => void toggleStatus(skill)} disabled={!operator.can_mutate || busy !== ""}>
                          {skill.status === "active" ? "Disable" : "Enable"}
                        </Btn>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>
    </div>
  );
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
