"use client";

import { useEffect, useMemo, useState } from "react";
import {
  adminAPI, ControlPlaneBlockInput, ControlPlaneOverview, ControlPlaneWorkflowBlock,
  ControlPlaneWorkflowIssue,
} from "@/lib/api";
import { Empty, Panel, extractErr } from "@/components/ui";
import {
  Badge, Btn, CheckChip, Field, FormGrid, InlineNote, Select, statusTone, TextInput, Toolbar,
} from "./shared";
import { ChevronDown, ChevronUp, Plus, Rocket, Save, Trash2, X } from "lucide-react";

type Props = { overview: ControlPlaneOverview; reload: () => Promise<void>; notify: (msg: string) => void };

function newBlockID(): string {
  try {
    if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") return `blk-${crypto.randomUUID()}`;
  } catch { /* fall through */ }
  return `blk-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;
}

function typeTone(type: string): string {
  switch (type) {
    case "agent": return "#4ade80";
    case "team": return "#c084fc";
    case "gate": return "#fbbf24";
    case "stage": return "#60a5fa";
    default: return "var(--text-muted)";
  }
}

function truncateLabel(value: string): string {
  const trimmed = value.trim();
  return trimmed.length > 120 ? trimmed.slice(0, 120).trim() : trimmed;
}

function cloneBlocks(blocks: ControlPlaneWorkflowBlock[]): ControlPlaneWorkflowBlock[] {
  return blocks.map(b => ({ ...b }));
}

function toBlockInput(block: ControlPlaneWorkflowBlock): ControlPlaneBlockInput {
  return {
    id: block.id, type: block.type, label: block.label, stage: block.stage || undefined,
    agent_id: block.agent_id || undefined, team_id: block.team_id || undefined,
    approval_gate: block.approval_gate, on_failure: block.on_failure, note: block.note || undefined,
  };
}

function computeLocalIssues(blocks: ControlPlaneWorkflowBlock[], overview: ControlPlaneOverview): ControlPlaneWorkflowIssue[] {
  const issues: ControlPlaneWorkflowIssue[] = [];
  const agents = new Map(overview.agents.map(a => [a.id, a]));
  const teams = new Map(overview.teams.map(t => [t.id, t]));
  const stageByKey = new Map(overview.catalog.stages.map(s => [s.key, s]));
  const skillStage = new Map(overview.skills.map(s => [s.key, s.stage]));
  if (blocks.length === 0) issues.push({ severity: "error", message: "Workflow has no blocks" });
  const seen = new Set<string>();
  for (const block of blocks) {
    if (!block.id) issues.push({ severity: "error", message: "Block is missing an id" });
    else if (seen.has(block.id)) issues.push({ block_id: block.id, severity: "error", message: `Duplicate block id: ${block.id}` });
    seen.add(block.id);
    if (block.type === "stage" || block.type === "agent" || block.type === "team") {
      if (!block.stage || !stageByKey.has(block.stage)) issues.push({ block_id: block.id, severity: "error", message: "Block needs a valid stage" });
    }
    if (block.type === "agent") {
      const agent = agents.get(block.agent_id || "");
      if (!agent) issues.push({ block_id: block.id, severity: "error", message: "Agent block references an agent that no longer exists" });
      else {
        if (agent.status !== "active") issues.push({ block_id: block.id, severity: "error", message: `Agent ${agent.name} is not active (status: ${agent.status})` });
        const covered = agent.skill_details.some(sd => sd.satisfied && sd.stage === block.stage);
        if (!covered) issues.push({ block_id: block.id, severity: "error", message: `Agent ${agent.name} has no satisfied skill for stage ${block.stage || "?"}` });
        if (agent.autonomy === "execute_auto") issues.push({ block_id: block.id, severity: "warning", message: `Agent ${agent.name} can execute automatically; confirm the guardrail waiver is intended` });
      }
    }
    if (block.type === "team") {
      const team = teams.get(block.team_id || "");
      if (!team) issues.push({ block_id: block.id, severity: "error", message: "Team block references a team that does not exist" });
      else {
        if (team.status !== "active") issues.push({ block_id: block.id, severity: "error", message: `Team ${team.name} is not active (status: ${team.status})` });
        const covered = team.members.some(m => m.agent_status === "active" && m.effective_skills.some(k => skillStage.get(k) === block.stage));
        if (!covered) issues.push({ block_id: block.id, severity: "error", message: `Team ${team.name} has no active member with a satisfied skill for stage ${block.stage || "?"}` });
      }
    }
    if ((block.type === "agent" || block.type === "team") && block.stage === "execute" && !block.approval_gate) {
      issues.push({ block_id: block.id, severity: "warning", message: "Execute block has no approval gate; runtime execution policy still gates external sends" });
    }
  }
  return issues;
}

export function WorkflowsPanel({ overview, reload, notify }: Props) {
  const { catalog, operator } = overview;
  const stageByKey = useMemo(() => new Map(catalog.stages.map(s => [s.key, s])), [catalog.stages]);
  const agentByID = useMemo(() => new Map(overview.agents.map(a => [a.id, a])), [overview.agents]);
  const teamByID = useMemo(() => new Map(overview.teams.map(t => [t.id, t])), [overview.teams]);
  const activeAgents = overview.agents.filter(a => a.status !== "archived");
  const activeTeams = overview.teams.filter(t => t.status !== "archived");

  const [selectedID, setSelectedID] = useState<string>(overview.workflows[0]?.id || "");
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");

  const [createOpen, setCreateOpen] = useState(false);
  const [newName, setNewName] = useState("");
  const [newDescription, setNewDescription] = useState("");
  const [startCanonical, setStartCanonical] = useState(true);

  const selected = overview.workflows.find(w => w.id === selectedID) || overview.workflows[0] || null;

  const [draftBlocks, setDraftBlocks] = useState<ControlPlaneWorkflowBlock[]>([]);
  const [draftName, setDraftName] = useState("");
  const [draftDescription, setDraftDescription] = useState("");
  const [changeNote, setChangeNote] = useState("");

  const [blockType, setBlockType] = useState("stage");
  const [blockStageKey, setBlockStageKey] = useState("listen");
  const [blockAgentID, setBlockAgentID] = useState("");
  const [blockTeamID, setBlockTeamID] = useState("");
  const [blockLabel, setBlockLabel] = useState("");
  const [blockGate, setBlockGate] = useState(false);
  const [blockOnFailure, setBlockOnFailure] = useState("stop");
  const [blockNote, setBlockNote] = useState("");
  const [addError, setAddError] = useState("");

  useEffect(() => {
    if (!selected && overview.workflows.length > 0) setSelectedID(overview.workflows[0].id);
  }, [selected, overview.workflows]);

  useEffect(() => {
    if (!selected) { setDraftBlocks([]); setDraftName(""); setDraftDescription(""); return; }
    setDraftBlocks(cloneBlocks(selected.blocks));
    setDraftName(selected.name);
    setDraftDescription(selected.description);
    setChangeNote("");
    setAddError("");
  }, [selectedID, selected?.version, selected?.id]);

  const dirty = Boolean(selected) && (
    JSON.stringify(draftBlocks) !== JSON.stringify(selected?.blocks || []) ||
    draftName.trim() !== (selected?.name || "") ||
    draftDescription.trim() !== (selected?.description || "")
  );
  const canMutate = operator.can_mutate;

  const localIssues = useMemo(() => computeLocalIssues(draftBlocks, overview), [draftBlocks, overview]);
  const displayIssues = dirty ? localIssues : (selected?.issues || []);
  const blockingErrors = displayIssues.filter(i => i.severity === "error");
  const warnings = displayIssues.filter(i => i.severity === "warning");
  const pendingPublish = Boolean(selected) && selected?.status !== "published" && selected?.published_version !== null;

  const createWorkflow = async () => {
    setBusy("create"); setError("");
    try {
      if (!newName.trim()) throw new Error("Workflow name is required.");
      const r = await adminAPI.createControlPlaneWorkflow({
        name: newName.trim(), description: newDescription.trim(), start_canonical: startCanonical,
      });
      notify(`Workflow "${r.data.workflow.name}" created as draft v${r.data.workflow.version}.`);
      setSelectedID(r.data.workflow.id);
      setCreateOpen(false); setNewName(""); setNewDescription(""); setStartCanonical(true);
      await reload();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const addBlock = () => {
    setAddError("");
    const stage = stageByKey.get(blockStageKey);
    const block: ControlPlaneWorkflowBlock = {
      id: newBlockID(), type: blockType, label: "", approval_gate: blockGate,
      on_failure: blockOnFailure,
    };
    if (blockType !== "gate" || blockStageKey) block.stage = blockStageKey || undefined;
    if (blockType === "agent") {
      const agent = agentByID.get(blockAgentID);
      if (!agent) { setAddError("Choose an agent for this block."); return; }
      if (!stage) { setAddError("Choose a workflow stage for this agent block."); return; }
      block.agent_id = agent.id;
      block.label = truncateLabel(blockLabel) || truncateLabel(`${agent.name} · ${stage.label}`);
    } else if (blockType === "team") {
      const team = teamByID.get(blockTeamID);
      if (!team) { setAddError("Choose a team for this block."); return; }
      if (!stage) { setAddError("Choose a workflow stage for this team block."); return; }
      block.team_id = team.id;
      block.label = truncateLabel(blockLabel) || truncateLabel(`${team.name} · ${stage.label}`);
    } else if (blockType === "stage") {
      if (!stage) { setAddError("Choose a workflow stage."); return; }
      block.label = truncateLabel(blockLabel) || stage.label;
    } else {
      block.label = truncateLabel(blockLabel) || "Approval gate";
      block.approval_gate = true;
    }
    if (blockNote.trim()) block.note = blockNote.trim().slice(0, 300);
    setDraftBlocks(cur => [...cur, block]);
    setBlockLabel(""); setBlockNote(""); setAddError("");
  };

  const moveBlock = (index: number, direction: -1 | 1) => {
    setDraftBlocks(cur => {
      const target = index + direction;
      if (target < 0 || target >= cur.length) return cur;
      const next = [...cur];
      [next[index], next[target]] = [next[target], next[index]];
      return next;
    });
  };
  const removeBlock = (index: number) => setDraftBlocks(cur => cur.filter((_, i) => i !== index));

  const saveWorkflow = async () => {
    if (!selected) return;
    setBusy("save"); setError("");
    try {
      if (!draftName.trim()) throw new Error("Workflow name is required.");
      if (draftBlocks.length > catalog.limits.max_workflow_blocks) throw new Error(`A workflow can have at most ${catalog.limits.max_workflow_blocks} blocks.`);
      await adminAPI.updateControlPlaneWorkflow(selected.id, {
        name: draftName.trim(), description: draftDescription.trim(),
        blocks: draftBlocks.map(toBlockInput), change_note: changeNote.trim() || undefined,
      });
      notify(`Workflow "${draftName.trim()}" saved as a new draft version.`);
      await reload();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const discardChanges = () => {
    if (!selected) return;
    setDraftBlocks(cloneBlocks(selected.blocks));
    setDraftName(selected.name); setDraftDescription(selected.description); setChangeNote(""); setError("");
  };

  const publishWorkflow = async () => {
    if (!selected) return;
    setBusy("publish"); setError("");
    try {
      const r = await adminAPI.publishControlPlaneWorkflow(selected.id);
      notify(r.data.unchanged
        ? `Workflow "${selected.name}" is already published at v${r.data.workflow.published_version}.`
        : `Workflow "${selected.name}" published at v${r.data.workflow.published_version}.`);
      await reload();
    } catch (e: unknown) {
      setError(extractErr(e));
      await reload();
    } finally {
      setBusy("");
    }
  };

  const onBlockTypeChange = (value: string) => {
    setBlockType(value);
    setAddError("");
    if (value === "gate") setBlockGate(true);
    else if (value === "stage") setBlockGate(false);
    else setBlockGate(blockStageKey === "execute");
  };
  const onBlockStageChange = (value: string) => {
    setBlockStageKey(value);
    if (blockType === "agent" || blockType === "team") setBlockGate(value === "execute");
  };

  return (
    <div>
      <Panel
        title="Workflows & blocks"
        subtitle="Compose workflows from canonical stages, AI agent blocks, AI team blocks and approval gates. Every save creates a new version; published changes are pending until you publish them."
        right={
          <Toolbar>
            <Badge>{overview.workflows.length} workflows</Badge>
            <Badge tone={statusTone("published")}>{overview.workflows.filter(w => w.status === "published").length} published</Badge>
            <Btn variant="primary" onClick={() => { setCreateOpen(v => !v); setError(""); }} disabled={!canMutate}><Plus size={13} /> New workflow</Btn>
          </Toolbar>
        }
      >
        {error && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8, whiteSpace: "pre-wrap" }}>{error}</div>}
        {!canMutate && <InlineNote>Read-only: your access group does not include Agent Operations.</InlineNote>}

        {createOpen && (
          <div style={{ border: "1px solid var(--border)", borderLeft: "2px solid var(--accent)", borderRadius: 0, padding: "8px 10px", marginBottom: 8, background: "var(--tint-neutral)" }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
              <strong style={{ fontSize: 13 }}>New workflow</strong>
              <Btn variant="ghost" onClick={() => setCreateOpen(false)}><X size={13} /> Close</Btn>
            </div>
            <FormGrid cols={2}>
              <Field label="Name" required>
                <TextInput value={newName} maxLength={100} onChange={e => setNewName(e.target.value)} placeholder="e.g. Inbound partnership qualification" />
              </Field>
              <Field label="Description">
                <TextInput value={newDescription} maxLength={500} onChange={e => setNewDescription(e.target.value)} placeholder="What this workflow achieves." />
              </Field>
            </FormGrid>
            <div style={{ marginTop: 8 }}>
              <CheckChip checked={startCanonical} onChange={() => setStartCanonical(v => !v)}>
                Start from the canonical 11-stage pipeline (listen → learn)
              </CheckChip>
              {!startCanonical && <InlineNote>Starts blank. Add stage, agent, team and approval-gate blocks below, then publish when ready.</InlineNote>}
            </div>
            <div style={{ display: "flex", gap: 8, marginTop: 10 }}>
              <Btn variant="primary" onClick={() => void createWorkflow()} disabled={busy === "create"}>{busy === "create" ? "Creating…" : "Create workflow"}</Btn>
              <Btn onClick={() => setCreateOpen(false)}>Cancel</Btn>
            </div>
          </div>
        )}

        <div style={{ border: "1px solid var(--border)", borderLeft: "2px solid var(--accent)", borderRadius: 0, padding: "6px 8px", background: "var(--tint-neutral)", marginBottom: 8, fontSize: 11, color: "var(--text-secondary)", lineHeight: 1.55 }}>
          <strong>Compose the pipeline that fits your process.</strong>{" "}
          Stage blocks mark where work happens along the canonical listen → learn pipeline, AI agent and AI team blocks assign ownership of a stage, and approval gates force human review before the next step. Every save creates a new version; editing a published workflow moves it to draft until you publish the new version.
        </div>
        {overview.workflows.length === 0 ? (
          <Empty>No workflows exist yet. Create one to start composing agent and team blocks.</Empty>
        ) : (
          <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
            {overview.workflows.map(wf => {
              const active = selected?.id === wf.id;
              const errors = wf.issues.filter(i => i.severity === "error").length;
              return (
                <button key={wf.id} type="button" onClick={() => { setSelectedID(wf.id); setError(""); }} style={{
                  textAlign: "left", padding: "8px 10px", borderRadius: 0, cursor: "pointer", fontFamily: "inherit",
                  border: `1px solid ${active ? "var(--accent)" : "var(--border)"}`,
                  background: active ? "var(--bg-tertiary, var(--bg-primary))" : "var(--bg-primary)",
                  color: "var(--text-primary)", minWidth: 190, maxWidth: 280,
                }}>
                  <div style={{ display: "flex", gap: 5, alignItems: "center", flexWrap: "wrap" }}>
                    <strong style={{ fontSize: 12 }}>{wf.name}</strong>
                    <Badge tone={statusTone(wf.status)}>{wf.status}</Badge>
                    {wf.builtin && <Badge tone="#60a5fa">canonical</Badge>}
                  </div>
                  <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 3 }}>
                    v{wf.version}{wf.published_version !== null ? ` · published v${wf.published_version}` : " · never published"} · {wf.blocks.length} block{wf.blocks.length === 1 ? "" : "s"}
                    {errors > 0 ? ` · ${errors} blocking` : ""}
                  </div>
                </button>
              );
            })}
          </div>
        )}
      </Panel>

      {selected && (
        <>
          <Panel
            title={`Composer · ${selected.name}`}
            subtitle={selected.description || "No description."}
            right={
              <Toolbar>
                <Badge tone={statusTone(selected.status)}>{selected.status} v{selected.version}</Badge>
                {selected.published_version !== null && <Badge tone={statusTone("published")}>published v{selected.published_version}</Badge>}
                {dirty && <Badge tone="#fbbf24">unsaved changes</Badge>}
                {selected.status !== "archived" && (
                  <>
                    <Btn onClick={() => void saveWorkflow()} disabled={!canMutate || busy !== "" || !dirty}><Save size={12} /> {busy === "save" ? "Saving…" : "Save new version"}</Btn>
                    <Btn variant="primary" onClick={() => void publishWorkflow()} disabled={!canMutate || busy !== "" || dirty || selected.status === "published" && selected.published_version === selected.version} title={dirty ? "Save your draft edits before publishing" : blockingErrors.length ? "Resolve blocking issues first" : "Publish the current version"}>
                      <Rocket size={12} /> {busy === "publish" ? "Publishing…" : "Publish"}
                    </Btn>
                    {dirty && <Btn variant="ghost" onClick={discardChanges} disabled={busy !== ""}>Discard</Btn>}
                  </>
                )}
              </Toolbar>
            }
          >
            {pendingPublish && !dirty && (
              <div style={{ marginBottom: 10 }}>
                <InlineNote>
                  This workflow has draft changes at v{selected.version} that are not live yet (last published v{selected.published_version}). Publish to make this version the published workflow.
                </InlineNote>
              </div>
            )}
            {dirty && <div style={{ marginBottom: 10 }}><InlineNote>You are editing a local draft. Save creates a new version; published workflows move to draft until you publish again.</InlineNote></div>}

            <FormGrid cols={2}>
              <Field label="Workflow name" required>
                <TextInput value={draftName} maxLength={100} disabled={!canMutate || selected.status === "archived"} onChange={e => setDraftName(e.target.value)} />
              </Field>
              <Field label="Description">
                <TextInput value={draftDescription} maxLength={500} disabled={!canMutate || selected.status === "archived"} onChange={e => setDraftDescription(e.target.value)} />
              </Field>
            </FormGrid>

            <div style={{ marginTop: 8 }}>
              <div style={{ fontSize: 10, textTransform: "uppercase", letterSpacing: 0.5, color: "var(--text-muted)", marginBottom: 5 }}>Pipeline</div>
              {draftBlocks.length === 0 ? <Empty>No blocks yet.</Empty> : (
                <div style={{ display: "flex", gap: 5, overflowX: "auto", paddingBottom: 4, alignItems: "center" }}>
                  {draftBlocks.map((b, i) => (
                    <span key={b.id} style={{ display: "inline-flex", alignItems: "center", gap: 5, flexShrink: 0 }}>
                      {i > 0 && <span style={{ color: "var(--text-muted)", fontSize: 10 }}>→</span>}
                      <span title={`${b.type} · ${b.label}`} style={{
                        display: "inline-flex", alignItems: "center", gap: 4, padding: "2px 8px", borderRadius: 0,
                        border: `1px solid ${typeTone(b.type)}66`, background: "var(--bg-primary)", fontSize: 10, whiteSpace: "nowrap",
                      }}>
                        <span style={{ color: typeTone(b.type), fontWeight: 700, textTransform: "uppercase", fontSize: 8 }}>{b.type}</span>
                        <span style={{ color: "var(--text-primary)" }}>{b.label.length > 34 ? `${b.label.slice(0, 32)}…` : b.label}</span>
                        {b.approval_gate && <span title="Human approval gate" style={{ color: "#fbbf24" }}>⛉</span>}
                      </span>
                    </span>
                  ))}
                </div>
              )}
            </div>
          </Panel>

          <Panel
            title="Workflow blocks"
            subtitle={`${draftBlocks.length} of ${catalog.limits.max_workflow_blocks} blocks. Reorder or remove blocks, then save a new version.`}
          >
            {draftBlocks.length === 0 ? <Empty>Add a stage, agent, team or approval gate below.</Empty> : (
              <div style={{ display: "grid", gap: 6 }}>
                {draftBlocks.map((block, index) => {
                  const agent = block.agent_id ? agentByID.get(block.agent_id) : undefined;
                  const team = block.team_id ? teamByID.get(block.team_id) : undefined;
                  const blockErrors = displayIssues.filter(i => i.block_id === block.id && i.severity === "error");
                  const blockWarnings = displayIssues.filter(i => i.block_id === block.id && i.severity === "warning");
                  return (
                    <div key={block.id} style={{
                      display: "flex", gap: 8, alignItems: "flex-start", border: `1px solid ${blockErrors.length ? "#f8717155" : "var(--border)"}`,
                      borderRadius: 0, padding: "5px 7px", background: "var(--tint-neutral)",
                    }}>
                      <div style={{ fontSize: 10, color: "var(--text-muted)", width: 20, paddingTop: 2, textAlign: "right" }}>{index + 1}</div>
                      <div style={{ flex: 1, minWidth: 0 }}>
                        <div style={{ display: "flex", gap: 5, alignItems: "center", flexWrap: "wrap" }}>
                          <Badge tone={typeTone(block.type)}>{block.type}</Badge>
                          <strong style={{ fontSize: 12 }}>{block.label || "(no label)"}</strong>
                          {block.stage && <Badge tone="#94a3b8">{stageByKey.get(block.stage)?.label || block.stage}</Badge>}
                          {block.approval_gate && <Badge tone="#fbbf24">approval gate</Badge>}
                          <Badge>on failure: {block.on_failure || "stop"}</Badge>
                          <span style={{ fontFamily: "var(--font-mono)", fontSize: 9, color: "var(--text-muted)" }}>{block.id}</span>
                        </div>
                        <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 3 }}>
                          {block.type === "agent" && (agent
                            ? <>Agent: {agent.name} · {agent.status} · {agent.autonomy} · skills: {agent.effective_skills.length ? agent.effective_skills.join(", ") : "none"}</>
                            : <>Agent: {block.agent_id || "—"} (missing)</>)}
                          {block.type === "team" && (team
                            ? <>Team: {team.name} · {team.status} · {team.orchestration_mode} · {team.members.length} member{team.members.length === 1 ? "" : "s"}</>
                            : <>Team: {block.team_id || "—"} (missing)</>)}
                          {block.type === "stage" && (stageByKey.get(block.stage || "")?.description || "")}
                          {block.type === "gate" && "Human approval checkpoint. Always requires review."}
                          {block.note ? ` · ${block.note}` : ""}
                        </div>
                        {blockErrors.map((issue, i) => <div key={`e${i}`} style={{ fontSize: 10, color: "#fca5a5", marginTop: 3 }}>✕ {issue.message}</div>)}
                        {blockWarnings.map((issue, i) => <div key={`w${i}`} style={{ fontSize: 10, color: "#fbbf24", marginTop: 3 }}>! {issue.message}</div>)}
                      </div>
                      {canMutate && selected.status !== "archived" && (
                        <div style={{ display: "flex", gap: 3 }}>
                          <Btn variant="ghost" onClick={() => moveBlock(index, -1)} disabled={index === 0} title="Move up"><ChevronUp size={13} /></Btn>
                          <Btn variant="ghost" onClick={() => moveBlock(index, 1)} disabled={index === draftBlocks.length - 1} title="Move down"><ChevronDown size={13} /></Btn>
                          <Btn variant="danger" onClick={() => removeBlock(index)} title="Remove block"><Trash2 size={12} /></Btn>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </Panel>

          {canMutate && selected.status !== "archived" && (
            <Panel title="Add block" subtitle="Add a stage, AI agent, AI team or approval gate to the local draft. New blocks default to a human approval gate on the Execute stage.">
              {addError && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8 }}>{addError}</div>}
              <FormGrid cols={3}>
                <Field label="Block type" required>
                  <Select value={blockType} onChange={e => onBlockTypeChange(e.target.value)}>
                    {catalog.block_types.map(bt => <option key={bt.key} value={bt.key}>{bt.label} — {bt.description}</option>)}
                  </Select>
                </Field>
                <Field label={blockType === "gate" ? "Stage (optional)" : "Stage"} required={blockType !== "gate"}>
                  <Select value={blockStageKey} onChange={e => onBlockStageChange(e.target.value)}>
                    {blockType === "gate" && <option value="">(any stage)</option>}
                    {catalog.stages.map(st => <option key={st.key} value={st.key}>{st.label} · {st.name}</option>)}
                  </Select>
                </Field>
                {blockType === "agent" && (
                  <Field label="Agent" required hint="Only active agents with a satisfied skill for the stage pass publish checks.">
                    <Select value={blockAgentID} onChange={e => setBlockAgentID(e.target.value)}>
                      <option value="">Select agent…</option>
                      {activeAgents.map(a => <option key={a.id} value={a.id}>{a.name} · {a.status} · {a.autonomy}</option>)}
                    </Select>
                  </Field>
                )}
                {blockType === "team" && (
                  <Field label="Team" required hint="Only active teams with an active member covering the stage pass publish checks.">
                    <Select value={blockTeamID} onChange={e => setBlockTeamID(e.target.value)}>
                      <option value="">Select team…</option>
                      {activeTeams.map(t => <option key={t.id} value={t.id}>{t.name} · {t.status} · {t.orchestration_mode}</option>)}
                    </Select>
                  </Field>
                )}
                <Field label="Label" hint="Optional. A default label is built from the block type.">
                  <TextInput value={blockLabel} maxLength={120} onChange={e => setBlockLabel(e.target.value)} placeholder="e.g. Qualification pod" />
                </Field>
                <Field label="On failure">
                  <Select value={blockOnFailure} onChange={e => setBlockOnFailure(e.target.value)}>
                    {catalog.on_failure_modes.map(m => <option key={m} value={m}>{m}</option>)}
                  </Select>
                </Field>
                <Field label="Approval gate" hint={blockType === "gate" ? "Approval gates always require human review." : "Required for human review before the next block acts."}>
                  <CheckChip checked={blockType === "gate" ? true : blockGate} disabled={blockType === "gate"}
                    onChange={() => setBlockGate(v => !v)}>
                    Require human approval
                  </CheckChip>
                </Field>
              </FormGrid>
              <div style={{ marginTop: 10 }}>
                <Field label="Note" hint="Optional short note shown on the block (max 300 characters).">
                  <TextInput value={blockNote} maxLength={300} onChange={e => setBlockNote(e.target.value)} placeholder="Why this block exists." />
                </Field>
              </div>
              <div style={{ display: "flex", gap: 8, marginTop: 10, alignItems: "center" }}>
                <Btn variant="primary" onClick={addBlock}><Plus size={13} /> Add block to draft</Btn>
                <InlineNote>Not saved yet — use “Save new version” above to persist the draft.</InlineNote>
              </div>
            </Panel>
          )}

          <Panel title="Publish checks & versions" subtitle="Blocking errors must be resolved before publishing. Warnings do not block publishing.">
            {displayIssues.length === 0 && (
              <div style={{ fontSize: 12, color: "#4ade80", marginBottom: 10 }}>
                {dirty ? "Local draft preview: no blocking issues detected." : "No blocking issues. Every block resolves to active agents or teams with satisfied skills for its stage."}
              </div>
            )}
            {blockingErrors.length > 0 && (
              <div style={{ marginBottom: 10 }}>
                <div style={{ fontSize: 11, fontWeight: 700, color: "#fca5a5", marginBottom: 4 }}>Blocking errors ({blockingErrors.length})</div>
                {blockingErrors.map((issue, i) => <div key={i} style={{ fontSize: 11, color: "#fca5a5" }}>✕ {issue.block_id ? `[${issue.block_id}] ` : ""}{issue.message}</div>)}
              </div>
            )}
            {warnings.length > 0 && (
              <div style={{ marginBottom: 10 }}>
                <div style={{ fontSize: 11, fontWeight: 700, color: "#fbbf24", marginBottom: 4 }}>Warnings ({warnings.length})</div>
                {warnings.map((issue, i) => <div key={i} style={{ fontSize: 11, color: "#fbbf24" }}>! {issue.block_id ? `[${issue.block_id}] ` : ""}{issue.message}</div>)}
              </div>
            )}

            <FormGrid cols={2}>
              <Field label="Change note for the next save" hint="Optional note stored on the new workflow version (max 300 characters).">
                <TextInput value={changeNote} maxLength={300} disabled={!canMutate || selected.status === "archived"} onChange={e => setChangeNote(e.target.value)} placeholder="e.g. Add reviewer agent to Validate stage" />
              </Field>
            </FormGrid>

            <div style={{ marginTop: 8, overflowX: "auto" }}>
              <div style={{ fontSize: 10, textTransform: "uppercase", letterSpacing: 0.5, color: "var(--text-muted)", marginBottom: 5 }}>Version history</div>
              {selected.versions.length === 0 ? <Empty>No saved versions recorded.</Empty> : (
                <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
                  <thead>
                    <tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                      <th style={th}>Version</th><th style={th}>Status at save</th><th style={th}>Change note</th>
                      <th style={th}>Saved by</th><th style={th}>Saved at</th><th style={th}>Blocks</th>
                    </tr>
                  </thead>
                  <tbody>
                    {selected.versions.map(v => (
                      <tr key={v.version} style={{ borderTop: "1px solid var(--border)" }}>
                        <td style={td}><strong>v{v.version}</strong>{v.version === selected.published_version ? <span style={{ color: "#4ade80" }}> · published</span> : ""}</td>
                        <td style={td}><Badge tone={statusTone(v.status)}>{v.status}</Badge></td>
                        <td style={td}>{v.change_note || "—"}</td>
                        <td style={td}>{v.created_by_email || "—"}</td>
                        <td style={td}>{new Date(v.created_at).toLocaleString()}</td>
                        <td style={td}>{v.version === selected.version ? `${draftBlocks.length}${dirty ? " (draft edits)" : ""}` : "—"}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </div>
          </Panel>
        </>
      )}
    </div>
  );
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
