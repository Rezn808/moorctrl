"use client";

import Link from "next/link";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import {
  adminAPI, ControlPlaneAgentView, ControlPlaneBlockInput, ControlPlaneGuardrails, ControlPlaneOverview,
  ControlPlaneStage, ControlPlaneTeamView, ControlPlaneWorkflowBlock, ControlPlaneWorkflowIssue,
} from "@/lib/api";
import { Empty, Panel, extractErr, fmtDate } from "@/components/ui";
import {
  Badge, Btn, CheckChip, Field, FormGrid, InlineNote, Select, statusTone, TextInput, Toolbar,
} from "./shared";
import { WorkflowSequenceCanvas } from "./WorkflowSequenceCanvas";
import {
  ChevronDown, ChevronUp, GitBranch, Layers, LayoutDashboard, ListTree, Plus, RefreshCw, Rocket, Save,
  Trash2, Users, X,
} from "lucide-react";

type Props = { overview: ControlPlaneOverview; reload: () => Promise<void>; notify: (msg: string) => void };

type TabKey = "overview" | "stages" | "blocks" | "sequence" | "ai-team";

const TABS: Array<{ key: TabKey; label: string; icon: typeof GitBranch }> = [
  { key: "overview", label: "Overview", icon: LayoutDashboard },
  { key: "stages", label: "Stages", icon: Layers },
  { key: "blocks", label: "Blocks", icon: ListTree },
  { key: "sequence", label: "Sequence", icon: GitBranch },
  { key: "ai-team", label: "AI & Team", icon: Users },
];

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
  const out: ControlPlaneBlockInput = {
    id: block.id, type: block.type, label: block.label, stage: block.stage || undefined,
    agent_id: block.agent_id || undefined, team_id: block.team_id || undefined,
    approval_gate: block.approval_gate, on_failure: block.on_failure, note: block.note || undefined,
  };
  if (typeof block.x === "number") out.x = block.x;
  if (typeof block.y === "number") out.y = block.y;
  return out;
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

// ── Small presentational helpers (campaign-workflow style sections) ─────────

function Section({ title, subtitle, right, children }: { title: string; subtitle?: string; right?: ReactNode; children: ReactNode }) {
  return (
    <section style={{ border: "1px solid var(--border)", borderLeft: "2px solid var(--accent)", background: "var(--tint-neutral)", padding: "7px 9px" }}>
      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 8, marginBottom: 6, flexWrap: "wrap" }}>
        <div style={{ minWidth: 0 }}>
          <h4 style={{ fontFamily: "var(--font-mono)", fontSize: 10, textTransform: "uppercase", letterSpacing: "0.12em", color: "var(--accent)", fontWeight: 700 }}>{title}</h4>
          {subtitle && <p style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 2, lineHeight: 1.45 }}>{subtitle}</p>}
        </div>
        {right}
      </div>
      {children}
    </section>
  );
}

function Info({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div style={{ display: "grid", gap: 2, minWidth: 0 }}>
      <span style={{ fontFamily: "var(--font-mono)", fontSize: 8.5, textTransform: "uppercase", letterSpacing: "0.12em", color: "var(--text-muted)" }}>{label}</span>
      <span style={{ fontSize: 11, color: "var(--text-primary)", lineHeight: 1.45, wordBreak: "break-word" }}>{children}</span>
    </div>
  );
}

function StatCell({ label, value, tone }: { label: string; value: string | number; tone?: string }) {
  return (
    <div className="stat-cell">
      <div className="kv-label" style={{ marginBottom: 2 }}>{label}</div>
      <div className="stat-value" style={{ fontSize: 18, color: tone }}>{value}</div>
    </div>
  );
}

function GuardrailLine({ guardrails }: { guardrails?: ControlPlaneGuardrails }) {
  if (!guardrails) return <span style={{ fontSize: 10, color: "var(--text-muted)" }}>guardrails unavailable</span>;
  return (
    <span style={{ fontSize: 10, color: "var(--text-muted)", lineHeight: 1.5 }}>
      {guardrails.require_human_approval ? "human approval required" : "human approval waived"}
      {" · "}channels: {guardrails.allowed_channels.length ? guardrails.allowed_channels.join(", ") : "none"}
      {" · "}cap: {guardrails.max_actions_per_day}/day
    </span>
  );
}

function OwnerDetail({ block, agentByID, teamByID, stageByKey }: {
  block: ControlPlaneWorkflowBlock;
  agentByID: Map<string, ControlPlaneAgentView>;
  teamByID: Map<string, ControlPlaneTeamView>;
  stageByKey: Map<string, ControlPlaneStage>;
}) {
  const agent = block.type === "agent" && block.agent_id ? agentByID.get(block.agent_id) : undefined;
  const team = block.type === "team" && block.team_id ? teamByID.get(block.team_id) : undefined;
  const stage = stageByKey.get(block.stage || "");
  const status = block.type === "agent" ? agent?.status : block.type === "team" ? team?.status : "";
  const kindColor = block.type === "agent" ? "#4ade80" : block.type === "team" ? "#c084fc" : block.type === "gate" ? "#fbbf24" : "#60a5fa";
  return (
    <div style={{ display: "grid", gap: 3 }}>
      <div style={{ display: "flex", gap: 5, alignItems: "center", flexWrap: "wrap" }}>
        <strong style={{ fontSize: 12 }}>
          {block.type === "agent" ? (agent?.name || "(missing agent)") :
            block.type === "team" ? (team?.name || "(missing team)") :
              block.type === "gate" ? (block.label || "Approval gate") :
                (block.label || stage?.label || "Stage")}
        </strong>
        <span style={{ fontFamily: "var(--font-mono)", fontSize: 8.5, textTransform: "uppercase", letterSpacing: "0.08em", color: kindColor }}>{block.type}</span>
        {status && <Badge tone={statusTone(status)}>{status}</Badge>}
        {block.stage && <Badge tone="#94a3b8">{stage?.label || block.stage}</Badge>}
        {block.approval_gate && block.type !== "gate" && <Badge tone="#fbbf24">human approval</Badge>}
      </div>
      {block.type === "agent" && agent && (
        <div style={{ fontSize: 10, color: "var(--text-muted)", lineHeight: 1.5 }}>
          autonomy: {agent.autonomy} · skills: {agent.effective_skills.length ? agent.effective_skills.join(", ") : "none"}
        </div>
      )}
      {block.type === "agent" && !agent && (
        <div style={{ fontSize: 10, color: "#fca5a5" }}>Agent block references an agent that no longer exists.</div>
      )}
      {block.type === "team" && team && (
        <div style={{ fontSize: 10, color: "var(--text-muted)", lineHeight: 1.5 }}>
          mode: {team.orchestration_mode} · {team.members.length} member(s){team.members.length ? `: ${team.members.map(m => m.agent_name).join(", ")}` : ""}
          {" · "}skills: {Array.from(new Set(team.members.flatMap(m => m.effective_skills))).join(", ") || "none"}
        </div>
      )}
      {block.type === "team" && !team && (
        <div style={{ fontSize: 10, color: "#fca5a5" }}>Team block references a team that no longer exists.</div>
      )}
      {agent && <GuardrailLine guardrails={agent.guardrails} />}
      {team && <GuardrailLine guardrails={team.guardrails} />}
      {block.type === "gate" && (
        <div style={{ fontSize: 10, color: "var(--text-muted)", lineHeight: 1.45 }}>
          Human approval gate · always requires review{block.note ? ` · ${block.note}` : ""}
        </div>
      )}
      {block.type === "stage" && stage?.description && (
        <div style={{ fontSize: 10, color: "var(--text-muted)", lineHeight: 1.45 }}>{stage.description}</div>
      )}
      {status && status !== "active" && (
        <span style={{ fontSize: 10, color: "#fbbf24" }}>Not active — publish checks block until it is activated.</span>
      )}
    </div>
  );
}

function SubjectCard({ title, blocks, agentByID, teamByID, stageByKey }: {
  title: string;
  blocks: ControlPlaneWorkflowBlock[];
  agentByID: Map<string, ControlPlaneAgentView>;
  teamByID: Map<string, ControlPlaneTeamView>;
  stageByKey: Map<string, ControlPlaneStage>;
}) {
  return (
    <div style={{ border: "1px solid var(--border)", background: "var(--bg-primary)", padding: "6px 8px", display: "grid", gap: 5, alignContent: "start" }}>
      <div style={{ fontFamily: "var(--font-mono)", fontSize: 8.5, textTransform: "uppercase", letterSpacing: "0.12em", color: "var(--text-muted)" }}>{title}</div>
      {blocks.length === 0 ? (
        <span style={{ fontSize: 11, color: "var(--text-muted)", lineHeight: 1.45 }}>
          Not assigned — add an agent or team block for this stage in Blocks or Sequence.
        </span>
      ) : blocks.map((block, index) => (
        <div key={block.id} style={{ borderTop: index === 0 ? "none" : "1px solid var(--border)", paddingTop: index === 0 ? 0 : 5 }}>
          <OwnerDetail block={block} agentByID={agentByID} teamByID={teamByID} stageByKey={stageByKey} />
        </div>
      ))}
    </div>
  );
}

// ── Main panel ──────────────────────────────────────────────────────────────

export function WorkflowsPanel({ overview, reload, notify }: Props) {
  const { catalog, operator } = overview;
  const canMutate = operator.can_mutate;
  const stageByKey = useMemo(() => new Map(catalog.stages.map(s => [s.key, s])), [catalog.stages]);
  const agentByID = useMemo(() => new Map(overview.agents.map(a => [a.id, a])), [overview.agents]);
  const teamByID = useMemo(() => new Map(overview.teams.map(t => [t.id, t])), [overview.teams]);
  const activeAgents = overview.agents.filter(a => a.status !== "archived");
  const activeTeams = overview.teams.filter(t => t.status !== "archived");

  const [selectedID, setSelectedID] = useState<string>(overview.workflows[0]?.id || "");
  const [tab, setTab] = useState<TabKey>("overview");
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [msg, setMsg] = useState("");
  const [refreshing, setRefreshing] = useState(false);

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

  const editable = canMutate && Boolean(selected) && selected?.status !== "archived";

  const dirty = Boolean(selected) && (
    JSON.stringify(draftBlocks) !== JSON.stringify(selected?.blocks || []) ||
    draftName.trim() !== (selected?.name || "") ||
    draftDescription.trim() !== (selected?.description || "")
  );

  const localIssues = useMemo(() => computeLocalIssues(draftBlocks, overview), [draftBlocks, overview]);
  const displayIssues = dirty ? localIssues : (selected?.issues || []);
  const blockingErrors = displayIssues.filter(i => i.severity === "error");
  const warnings = displayIssues.filter(i => i.severity === "warning");
  const pendingPublish = Boolean(selected) && selected?.status !== "published" && selected?.published_version !== null;

  const coveredStages = useMemo(() => new Set(draftBlocks.map(b => b.stage).filter((s): s is string => Boolean(s))), [draftBlocks]);
  const coveredCount = catalog.stages.filter(s => coveredStages.has(s.key)).length;
  const stageBlocksCount = draftBlocks.filter(b => b.type === "stage").length;
  const agentBlocksCount = draftBlocks.filter(b => b.type === "agent").length;
  const teamBlocksCount = draftBlocks.filter(b => b.type === "team").length;
  const gateBlocksCount = draftBlocks.filter(b => b.type === "gate").length;
  const reviewBlocksCount = draftBlocks.filter(b => b.type === "gate" || b.approval_gate).length;
  const ownedStagesCount = new Set(draftBlocks.filter(b => (b.type === "agent" || b.type === "team") && b.stage).map(b => b.stage)).size;

  // ── Actions ───────────────────────────────────────────────────────────────

  const refreshAll = async () => {
    setRefreshing(true); setError("");
    try {
      await reload();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setRefreshing(false);
    }
  };

  const createWorkflow = async () => {
    setBusy("create"); setError(""); setMsg("");
    try {
      if (!newName.trim()) throw new Error("Workflow name is required.");
      const r = await adminAPI.createControlPlaneWorkflow({
        name: newName.trim(), description: newDescription.trim(), start_canonical: startCanonical,
      });
      notify(`Workflow "${r.data.workflow.name}" created as draft v${r.data.workflow.version}.`);
      setSelectedID(r.data.workflow.id);
      setCreateOpen(false); setNewName(""); setNewDescription(""); setStartCanonical(true);
      setTab("overview");
      await reload();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const addBlock = () => {
    setAddError(""); setMsg("");
    if (draftBlocks.length >= catalog.limits.max_workflow_blocks) {
      setAddError(`A workflow can have at most ${catalog.limits.max_workflow_blocks} blocks.`);
      return;
    }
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
    setMsg(`Added "${block.label}" to the local draft — save a new version to persist it.`);
  };

  const addStageBlock = (stageKey: string) => {
    const stage = stageByKey.get(stageKey);
    if (!stage) return;
    if (draftBlocks.length >= catalog.limits.max_workflow_blocks) {
      setError(`A workflow can have at most ${catalog.limits.max_workflow_blocks} blocks.`);
      return;
    }
    const block: ControlPlaneWorkflowBlock = {
      id: newBlockID(), type: "stage", stage: stage.key, label: stage.label,
      approval_gate: false, on_failure: "stop", note: stage.description.slice(0, 300),
    };
    setDraftBlocks(cur => [...cur, block]);
    setError("");
    setMsg(`Added "${stage.label}" stage block to the local draft — save a new version to persist it.`);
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
  const removeBlock = (index: number) => {
    setDraftBlocks(cur => cur.filter((_, i) => i !== index));
    setMsg("");
  };

  const discardChanges = () => {
    if (!selected) return;
    setDraftBlocks(cloneBlocks(selected.blocks));
    setDraftName(selected.name); setDraftDescription(selected.description); setChangeNote(""); setError("");
    notify("Local draft edits discarded.");
  };

  const saveWorkflow = async () => {
    if (!selected) return;
    setBusy("save"); setError(""); setMsg("");
    try {
      if (!draftName.trim()) throw new Error("Workflow name is required.");
      if (draftBlocks.length > catalog.limits.max_workflow_blocks) throw new Error(`A workflow can have at most ${catalog.limits.max_workflow_blocks} blocks.`);
      const r = await adminAPI.updateControlPlaneWorkflow(selected.id, {
        name: draftName.trim(), description: draftDescription.trim(),
        blocks: draftBlocks.map(toBlockInput), change_note: changeNote.trim() || undefined,
      });
      notify(`Workflow "${draftName.trim()}" saved as draft v${r.data.workflow.version}.`);
      await reload();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const publishWorkflow = async () => {
    if (!selected) return;
    setBusy("publish"); setError(""); setMsg("");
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

  const summaryName = draftName || selected?.name || "";

  return (
    <div>
      <Panel
        title="Workflow & sequence"
        subtitle="Compose the pipeline that fits your process: mark canonical stages, assign AI agents and teams to own a stage, add approval gates, then arrange the visual sequence. Every save creates a version; published changes stay pending until you publish them."
        right={
          <div style={{ display: "flex", gap: 4, alignItems: "center", flexWrap: "wrap" }}>
            <select
              value={selected?.id || ""}
              onChange={e => { setSelectedID(e.target.value); setError(""); setMsg(""); }}
              aria-label="Workflow"
              style={selectStyle}
              disabled={overview.workflows.length === 0}
            >
              {overview.workflows.length === 0 && <option value="">No workflows yet</option>}
              {overview.workflows.map(wf => (
                <option key={wf.id} value={wf.id}>{wf.name} · {wf.status} · v{wf.version}</option>
              ))}
            </select>
            <button type="button" onClick={() => void refreshAll()} disabled={refreshing} className="pill-button" aria-label="Refresh workflows">
              <RefreshCw size={12} /> {refreshing ? "Refreshing…" : "Refresh"}
            </button>
            <Btn variant="primary" onClick={() => { setCreateOpen(v => !v); setError(""); setMsg(""); }} disabled={!canMutate}>
              <Plus size={12} /> New workflow
            </Btn>
          </div>
        }
      >
        {error && (
          <div style={{ marginBottom: 7 }}>
            <div style={{ color: "#fca5a5", fontSize: 12, whiteSpace: "pre-wrap", lineHeight: 1.45 }}>{error}</div>
          </div>
        )}
        {msg && (
          <div style={{ marginBottom: 7 }}>
            <div style={{ color: "#4ade80", fontSize: 11.5, lineHeight: 1.45 }}>{msg}</div>
          </div>
        )}
        {!canMutate && (
          <div style={{ marginBottom: 8 }}>
            <InlineNote>Read-only: your access group does not include the Agent Operations console permission. You can inspect workflows, stages, blocks and the visual sequence.</InlineNote>
          </div>
        )}

        {createOpen && (
          <div style={{ marginBottom: 8 }}>
            <Section
              title="New workflow"
              subtitle="Start blank or from the canonical 11-stage pipeline; add stage, agent, team and approval-gate blocks once it exists."
              right={<button type="button" className="pill-button" onClick={() => setCreateOpen(false)}><X size={12} /> Close</button>}
            >
              <FormGrid cols={2}>
                <Field label="Name" required>
                  <TextInput value={newName} maxLength={100} onChange={e => setNewName(e.target.value)} placeholder="e.g. Inbound partnership qualification" aria-label="New workflow name" />
                </Field>
                <Field label="Description">
                  <TextInput value={newDescription} maxLength={500} onChange={e => setNewDescription(e.target.value)} placeholder="What this workflow achieves." aria-label="New workflow description" />
                </Field>
              </FormGrid>
              <div style={{ marginTop: 8 }}>
                <CheckChip checked={startCanonical} onChange={() => setStartCanonical(v => !v)}>
                  Start from the canonical 11-stage pipeline (listen → learn)
                </CheckChip>
                {!startCanonical && <InlineNote>Starts blank. Add stage, agent, team and approval-gate blocks in the Blocks or Sequence tab, then publish when ready.</InlineNote>}
              </div>
              <div style={{ display: "flex", gap: 8, marginTop: 10 }}>
                <Btn variant="primary" onClick={() => void createWorkflow()} disabled={busy === "create"}>{busy === "create" ? "Creating…" : "Create workflow"}</Btn>
                <Btn onClick={() => setCreateOpen(false)}>Cancel</Btn>
              </div>
            </Section>
          </div>
        )}

        {!selected && (
          <Empty>No workflows yet. {canMutate ? "Click New workflow to compose the first pipeline, or create one from an agent or team." : "Ask an operator with Agent Operations to create one."}</Empty>
        )}

        {selected && (
          <>
            <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginBottom: 7 }}>
              <GitBranch size={15} style={{ color: "var(--accent)" }} />
              <strong style={{ fontSize: 13 }}>{summaryName}</strong>
              <Badge tone={statusTone(selected.status)}>{selected.status}</Badge>
              <Badge tone={statusTone("published")}>v{selected.version}</Badge>
              {selected.published_version !== null && <Badge tone="#4ade80">published v{selected.published_version}</Badge>}
              {dirty && <Badge tone="#fbbf24">unsaved changes</Badge>}
              {selected.builtin && <Badge tone="#60a5fa">canonical</Badge>}
              <span style={{ fontSize: 10, color: "var(--text-muted)", fontFamily: "var(--font-mono)" }}>{selected.key}</span>
              <span style={{ flex: 1 }} />
              {editable && (
                <Toolbar>
                  <Btn onClick={() => void saveWorkflow()} disabled={!canMutate || busy !== "" || !dirty}>
                    <Save size={12} /> {busy === "save" ? "Saving…" : "Save new version"}
                  </Btn>
                  <Btn
                    variant="primary"
                    onClick={() => void publishWorkflow()}
                    disabled={!canMutate || busy !== "" || dirty || (selected.status === "published" && selected.published_version === selected.version)}
                    title={dirty ? "Save your draft edits before publishing" : blockingErrors.length ? "Resolve blocking issues first" : "Publish the current version"}
                  >
                    <Rocket size={12} /> {busy === "publish" ? "Publishing…" : "Publish"}
                  </Btn>
                  {dirty && <Btn variant="ghost" onClick={discardChanges} disabled={busy !== ""}>Discard</Btn>}
                </Toolbar>
              )}
              {selected.status === "archived" && <Badge tone="#94a3b8">archived · read-only</Badge>}
            </div>

            {pendingPublish && !dirty && (
              <div style={{ marginBottom: 7, fontSize: 11, color: "#fbbf24", lineHeight: 1.45 }}>
                This workflow has draft changes at v{selected.version} that are not live yet (last published v{selected.published_version}). Publish to make this version live.
              </div>
            )}
            {dirty && (
              <div style={{ marginBottom: 7, fontSize: 11, color: "var(--text-muted)", lineHeight: 1.45 }}>
                You are editing a local draft. Save new version stores the blocks, layout and names above; published workflows move to draft until you publish again.
              </div>
            )}

            <div role="tablist" aria-label="Workflow sections" style={{
              display: "flex", gap: 5, flexWrap: "wrap", padding: 5, marginBottom: 10,
              background: "var(--bg-secondary)", border: "1px solid var(--border)",
            }}>
              {TABS.map(t => {
                const active = tab === t.key;
                const Icon = t.icon;
                return (
                  <button
                    key={t.key}
                    type="button"
                    role="tab"
                    aria-selected={active}
                    onClick={() => { setTab(t.key); setMsg(""); setError(""); }}
                    style={{
                      display: "inline-flex", alignItems: "center", gap: 5, padding: "6px 12px",
                      border: `1px solid ${active ? "var(--accent)" : "var(--border)"}`,
                      background: active ? "rgba(138, 180, 248, 0.16)" : "var(--bg-primary)",
                      boxShadow: active ? "inset 0 -3px 0 var(--accent)" : "none",
                      cursor: "pointer", fontFamily: "inherit",
                      color: active ? "#ffffff" : "var(--text-secondary)",
                      fontSize: 12, fontWeight: active ? 700 : 600,
                    }}
                  >
                    <Icon size={12} /> {t.label}
                  </button>
                );
              })}
            </div>

            {/* ── Overview ─────────────────────────────────────────────────── */}
            {tab === "overview" && (
              <div style={{ display: "grid", gap: 7 }}>
                <Section
                  title="Workflow details"
                  subtitle="Draft name and description are saved with the next version. Status, version and publish state are read-only."
                >
                  <FormGrid cols={2}>
                    <Field label="Workflow name" required>
                      <TextInput value={draftName} maxLength={100} disabled={!editable} onChange={e => setDraftName(e.target.value)} aria-label="Workflow name" />
                    </Field>
                    <Field label="Description">
                      <TextInput value={draftDescription} maxLength={500} disabled={!editable} onChange={e => setDraftDescription(e.target.value)} aria-label="Workflow description" />
                    </Field>
                  </FormGrid>
                  <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(min(150px, 100%), 1fr))", gap: 7, marginTop: 7 }}>
                    <Info label="Status"><Badge tone={statusTone(selected.status)}>{selected.status}</Badge></Info>
                    <Info label="Version">v{selected.version}{selected.builtin ? " · canonical" : ""}</Info>
                    <Info label="Published">{selected.published_version !== null ? `v${selected.published_version}` : "never"}</Info>
                    <Info label="Key"><code>{selected.key}</code></Info>
                    <Info label="Blocks">{draftBlocks.length} / {catalog.limits.max_workflow_blocks}</Info>
                    <Info label="Stage coverage">{coveredCount} of {catalog.stages.length} stages</Info>
                    <Info label="Checks"><span style={{ color: blockingErrors.length ? "#fca5a5" : "#4ade80" }}>{blockingErrors.length} error(s)</span> · <span style={{ color: warnings.length ? "#fbbf24" : "var(--text-muted)" }}>{warnings.length} warning(s)</span></Info>
                    <Info label="Updated">{fmtDate(selected.updated_at)}</Info>
                  </div>
                </Section>

                <Section
                  title="AI agents & teams"
                  subtitle="Who is assigned to draft, execute and review in this workflow. Edit assignments in AI & Team or by selecting blocks in the Sequence."
                  right={<button type="button" onClick={() => setTab("ai-team")} style={linkButtonStyle}>Edit in AI & Team</button>}
                >
                  <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(min(230px, 100%), 1fr))", gap: 6 }}>
                    <SubjectCard
                      title="Drafting"
                      blocks={draftBlocks.filter(b => (b.type === "agent" || b.type === "team") && b.stage === "draft")}
                      agentByID={agentByID} teamByID={teamByID} stageByKey={stageByKey}
                    />
                    <SubjectCard
                      title="Execution"
                      blocks={draftBlocks.filter(b => (b.type === "agent" || b.type === "team") && b.stage === "execute")}
                      agentByID={agentByID} teamByID={teamByID} stageByKey={stageByKey}
                    />
                    <SubjectCard
                      title="Review & approval"
                      blocks={draftBlocks.filter(b => b.type === "gate" || ((b.type === "agent" || b.type === "team") && (b.stage === "approve" || b.stage === "validate")))}
                      agentByID={agentByID} teamByID={teamByID} stageByKey={stageByKey}
                    />
                  </div>
                </Section>

                <Section
                  title="Pipeline & sequence"
                  subtitle="Stage coverage and the ordered draft blocks executed by this workflow."
                  right={
                    <span style={{ display: "inline-flex", gap: 4, flexWrap: "wrap" }}>
                      <button type="button" onClick={() => setTab("blocks")} style={linkButtonStyle}>Edit blocks</button>
                      <button type="button" onClick={() => setTab("sequence")} style={linkButtonStyle}>Edit sequence</button>
                    </span>
                  }
                >
                  <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(min(280px, 100%), 1fr))", gap: 8 }}>
                    <div style={{ display: "grid", gap: 5 }}>
                      <div style={{ fontFamily: "var(--font-mono)", fontSize: 8.5, textTransform: "uppercase", letterSpacing: "0.12em", color: "var(--text-muted)" }}>Stages</div>
                      <div style={{ display: "flex", gap: 10, flexWrap: "wrap", fontSize: 11 }}>
                        <span><strong>{coveredCount}</strong> of {catalog.stages.length} covered</span>
                        <span><strong>{draftBlocks.length}</strong> block{draftBlocks.length === 1 ? "" : "s"}</span>
                        <span><strong>{gateBlocksCount}</strong> gate{gateBlocksCount === 1 ? "" : "s"}</span>
                        <span><strong>{reviewBlocksCount}</strong> requiring review</span>
                      </div>
                      {coveredCount === 0 ? (
                        <span style={{ fontSize: 10, color: "var(--text-muted)" }}>No stages covered yet — add stage blocks in Blocks or Sequence.</span>
                      ) : (
                        <div style={{ display: "flex", gap: 3, flexWrap: "wrap" }}>
                          {catalog.stages.filter(st => coveredStages.has(st.key)).map(st => (
                            <span key={st.key} style={{ ...chipStyle, borderColor: `${typeTone("stage")}66` }}>
                              {st.label} <span style={{ color: typeTone("stage"), fontSize: 8 }}>covered</span>
                            </span>
                          ))}
                        </div>
                      )}
                    </div>
                    <div style={{ display: "grid", gap: 5 }}>
                      <div style={{ fontFamily: "var(--font-mono)", fontSize: 8.5, textTransform: "uppercase", letterSpacing: "0.12em", color: "var(--text-muted)" }}>Sequence</div>
                      {draftBlocks.length === 0 ? (
                        <span style={{ fontSize: 10, color: "var(--text-muted)" }}>No blocks yet — apply a template in Sequence.</span>
                      ) : (
                        <>
                          <div style={{ display: "flex", gap: 4, flexWrap: "wrap", alignItems: "center" }}>
                            {draftBlocks.map((b, i) => (
                              <span key={b.id} style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                                {i > 0 && <span style={{ color: "var(--text-muted)", fontSize: 10 }}>→</span>}
                                <span title={`${b.type} · ${b.label}`} style={{ ...chipStyle, borderColor: `${typeTone(b.type)}66` }}>
                                  <span style={{ color: typeTone(b.type), fontSize: 8, textTransform: "uppercase", fontWeight: 700 }}>{b.type}</span>
                                  {b.label.length > 30 ? `${b.label.slice(0, 28)}…` : b.label}
                                  {b.approval_gate && <span title="Human approval gate" style={{ color: "#fbbf24" }}>⛉</span>}
                                </span>
                              </span>
                            ))}
                          </div>
                          <span style={{ fontSize: 10, color: "var(--text-muted)" }}>
                            {draftBlocks.length} blocks · {agentBlocksCount} agent · {teamBlocksCount} team · {stageBlocksCount} stage · {gateBlocksCount} gate
                          </span>
                        </>
                      )}
                    </div>
                  </div>
                </Section>

                <Section
                  title="Publish checks & versions"
                  subtitle="Blocking errors must be resolved before publishing. Warnings do not block publishing."
                  right={<span style={{ fontSize: 10, color: "var(--text-muted)" }}>{dirty ? "Previewing local draft checks" : "Checks for saved version"}</span>}
                >
                  {displayIssues.length === 0 && (
                    <div style={{ fontSize: 12, color: "#4ade80", marginBottom: 8 }}>
                      {dirty ? "Local draft preview: no blocking issues detected." : "No blocking issues. Every block resolves to active agents or teams with satisfied skills for its stage."}
                    </div>
                  )}
                  {blockingErrors.length > 0 && (
                    <div style={{ marginBottom: 8 }}>
                      <div style={{ fontSize: 11, fontWeight: 700, color: "#fca5a5", marginBottom: 4 }}>Blocking errors ({blockingErrors.length})</div>
                      {blockingErrors.map((issue, i) => <div key={i} style={{ fontSize: 11, color: "#fca5a5", lineHeight: 1.5 }}>✕ {issue.block_id ? `[${issue.block_id}] ` : ""}{issue.message}</div>)}
                    </div>
                  )}
                  {warnings.length > 0 && (
                    <div style={{ marginBottom: 8 }}>
                      <div style={{ fontSize: 11, fontWeight: 700, color: "#fbbf24", marginBottom: 4 }}>Warnings ({warnings.length})</div>
                      {warnings.map((issue, i) => <div key={i} style={{ fontSize: 11, color: "#fbbf24", lineHeight: 1.5 }}>! {issue.block_id ? `[${issue.block_id}] ` : ""}{issue.message}</div>)}
                    </div>
                  )}

                  <div style={{ maxWidth: 520 }}>
                    <Field label="Change note for the next save" hint="Optional note stored on the new workflow version (max 300 characters).">
                      <TextInput value={changeNote} maxLength={300} disabled={!editable} onChange={e => setChangeNote(e.target.value)} placeholder="e.g. Add reviewer agent to Validate stage" aria-label="Change note" />
                    </Field>
                  </div>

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
                </Section>
              </div>
            )}

            {/* ── Stages ───────────────────────────────────────────────────── */}
            {tab === "stages" && (
              <div style={{ display: "grid", gap: 7 }}>
                <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(min(130px, 100%), 1fr))", gap: 6 }}>
                  <StatCell label="Stages covered" value={`${coveredCount} / ${catalog.stages.length}`} tone={coveredCount === catalog.stages.length ? "#4ade80" : undefined} />
                  <StatCell label="Stage blocks" value={stageBlocksCount} tone="#60a5fa" />
                  <StatCell label="Agent blocks" value={agentBlocksCount} tone="#4ade80" />
                  <StatCell label="Team blocks" value={teamBlocksCount} tone="#c084fc" />
                  <StatCell label="Approval gates" value={gateBlocksCount} tone="#fbbf24" />
                  <StatCell label="Coverage" value={`${Math.round((coveredCount / Math.max(1, catalog.stages.length)) * 100)}%`} />
                </div>
                <Section
                  title="Canonical pipeline"
                  subtitle="Every canonical stage from Listen to Learn. Add a stage block to cover a missing stage; agent and team blocks assign ownership to the stage they are placed on."
                  right={<span style={{ fontSize: 10, color: "var(--text-muted)" }}>{editable ? "Draft edits — save a new version to persist" : "Read-only"}</span>}
                >
                  <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(min(250px, 100%), 1fr))", gap: 6 }}>
                    {catalog.stages.map(st => {
                      const atStage = draftBlocks.filter(b => b.stage === st.key);
                      const hasStageBlock = atStage.some(b => b.type === "stage");
                      const covered = atStage.length > 0;
                      return (
                        <div key={st.key} style={{
                          border: `1px solid ${covered ? "#4ade8055" : "var(--border)"}`,
                          borderLeft: `2px solid ${covered ? "#4ade80" : "var(--border)"}`,
                          background: "var(--bg-primary)", padding: "7px 8px", display: "grid", gap: 4, alignContent: "start",
                        }}>
                          <div style={{ display: "flex", gap: 5, alignItems: "center", flexWrap: "wrap" }}>
                            <span style={{ fontFamily: "var(--font-mono)", fontSize: 9, color: "var(--text-muted)" }}>{String(st.index).padStart(2, "0")}</span>
                            <strong style={{ fontSize: 12 }}>{st.name}</strong>
                            <Badge tone={covered ? "#4ade80" : "#94a3b8"}>{covered ? "covered" : "not covered"}</Badge>
                            <span style={{ fontFamily: "var(--font-mono)", fontSize: 9, color: "var(--text-muted)" }}>{st.key}</span>
                          </div>
                          <p style={{ fontSize: 10.5, color: "var(--text-muted)", lineHeight: 1.5, margin: 0 }}>{st.description}</p>
                          {atStage.length > 0 ? (
                            <div style={{ display: "flex", gap: 3, flexWrap: "wrap" }}>
                              {atStage.map(b => (
                                <span key={b.id} style={{ ...chipStyle, borderColor: `${typeTone(b.type)}66` }}>
                                  <span style={{ color: typeTone(b.type), fontSize: 8, textTransform: "uppercase", fontWeight: 700 }}>{b.type}</span>
                                  {b.label}
                                </span>
                              ))}
                            </div>
                          ) : (
                            <span style={{ fontSize: 10, color: "var(--text-muted)" }}>No block covers this stage yet.</span>
                          )}
                          {editable && !hasStageBlock && (
                            <div>
                              <button type="button" onClick={() => addStageBlock(st.key)} style={smallButtonStyle} aria-label={`Add stage block for ${st.name}`}>
                                <Plus size={11} /> Add stage block
                              </button>
                            </div>
                          )}
                        </div>
                      );
                    })}
                  </div>
                </Section>
              </div>
            )}

            {/* ── Blocks ───────────────────────────────────────────────────── */}
            {tab === "blocks" && (
              <div style={{ display: "grid", gap: 7 }}>
                <Section
                  title="Blocks"
                  subtitle={`${draftBlocks.length} of ${catalog.limits.max_workflow_blocks} blocks. Reorder or remove blocks, or edit fields in the Sequence inspector, then save a new version.`}
                >
                  {draftBlocks.length === 0 ? <Empty>No blocks yet. Add a stage, AI agent, AI team or approval gate below, or apply a template in Sequence.</Empty> : (
                    <div style={{ display: "grid", gap: 6 }}>
                      {draftBlocks.map((block, index) => {
                        const agent = block.agent_id ? agentByID.get(block.agent_id) : undefined;
                        const team = block.team_id ? teamByID.get(block.team_id) : undefined;
                        const blockErrors = displayIssues.filter(i => i.block_id === block.id && i.severity === "error");
                        const blockWarnings = displayIssues.filter(i => i.block_id === block.id && i.severity === "warning");
                        return (
                          <div key={block.id} style={{
                            display: "flex", gap: 8, alignItems: "flex-start",
                            border: `1px solid ${blockErrors.length ? "#f8717155" : "var(--border)"}`,
                            borderRadius: 0, padding: "5px 7px", background: "var(--bg-primary)",
                          }}>
                            <div style={{ fontSize: 10, color: "var(--text-muted)", width: 20, paddingTop: 2, textAlign: "right" }}>{index + 1}</div>
                            <div style={{ flex: 1, minWidth: 0 }}>
                              <div style={{ display: "flex", gap: 5, alignItems: "center", flexWrap: "wrap" }}>
                                <Badge tone={typeTone(block.type)}>{block.type}</Badge>
                                <strong style={{ fontSize: 12 }}>{block.label || "(no label)"}</strong>
                                {block.stage && <Badge tone="#94a3b8">{stageByKey.get(block.stage)?.label || block.stage}</Badge>}
                                {block.approval_gate && <Badge tone="#fbbf24">approval gate</Badge>}
                                <Badge>on failure: {block.on_failure || "stop"}</Badge>
                                {typeof block.x === "number" && typeof block.y === "number" && (
                                  <span style={{ fontFamily: "var(--font-mono)", fontSize: 9, color: "var(--text-muted)" }}>x {Math.round(block.x)} · y {Math.round(block.y)}</span>
                                )}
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
                            {editable && (
                              <div style={{ display: "flex", gap: 3 }}>
                                <Btn variant="ghost" onClick={() => moveBlock(index, -1)} disabled={index === 0} title="Move up" aria-label={`Move ${block.label || block.type} up`}><ChevronUp size={13} /></Btn>
                                <Btn variant="ghost" onClick={() => moveBlock(index, 1)} disabled={index === draftBlocks.length - 1} title="Move down" aria-label={`Move ${block.label || block.type} down`}><ChevronDown size={13} /></Btn>
                                <Btn variant="danger" onClick={() => removeBlock(index)} title="Remove block" aria-label={`Remove ${block.label || block.type}`}><Trash2 size={12} /></Btn>
                              </div>
                            )}
                          </div>
                        );
                      })}
                    </div>
                  )}
                </Section>

                {editable && (
                  <Section
                    title="Add block"
                    subtitle="Add a stage, AI agent, AI team or approval gate to the local draft. New blocks default to a human approval gate on the Execute stage; you can also drag blocks from the Sequence library."
                  >
                    {addError && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8 }}>{addError}</div>}
                    <FormGrid cols={3}>
                      <Field label="Block type" required>
                        <Select value={blockType} onChange={e => onBlockTypeChange(e.target.value)} aria-label="New block type">
                          {catalog.block_types.map(bt => <option key={bt.key} value={bt.key}>{bt.label} — {bt.description}</option>)}
                        </Select>
                      </Field>
                      <Field label={blockType === "gate" ? "Stage (optional)" : "Stage"} required={blockType !== "gate"}>
                        <Select value={blockStageKey} onChange={e => onBlockStageChange(e.target.value)} aria-label="New block stage">
                          {blockType === "gate" && <option value="">(any stage)</option>}
                          {catalog.stages.map(st => <option key={st.key} value={st.key}>{st.label} · {st.name}</option>)}
                        </Select>
                      </Field>
                      {blockType === "agent" && (
                        <Field label="Agent" required hint="Only active agents with a satisfied skill for the stage pass publish checks.">
                          <Select value={blockAgentID} onChange={e => setBlockAgentID(e.target.value)} aria-label="New block agent">
                            <option value="">Select agent…</option>
                            {activeAgents.map(a => <option key={a.id} value={a.id}>{a.name} · {a.status} · {a.autonomy}</option>)}
                          </Select>
                        </Field>
                      )}
                      {blockType === "team" && (
                        <Field label="Team" required hint="Only active teams with an active member covering the stage pass publish checks.">
                          <Select value={blockTeamID} onChange={e => setBlockTeamID(e.target.value)} aria-label="New block team">
                            <option value="">Select team…</option>
                            {activeTeams.map(t => <option key={t.id} value={t.id}>{t.name} · {t.status} · {t.orchestration_mode}</option>)}
                          </Select>
                        </Field>
                      )}
                      <Field label="Label" hint="Optional. A default label is built from the block type.">
                        <TextInput value={blockLabel} maxLength={120} onChange={e => setBlockLabel(e.target.value)} placeholder="e.g. Qualification pod" aria-label="New block label" />
                      </Field>
                      <Field label="On failure">
                        <Select value={blockOnFailure} onChange={e => setBlockOnFailure(e.target.value)} aria-label="New block on failure">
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
                        <TextInput value={blockNote} maxLength={300} onChange={e => setBlockNote(e.target.value)} placeholder="Why this block exists." aria-label="New block note" />
                      </Field>
                    </div>
                    <div style={{ display: "flex", gap: 8, marginTop: 10, alignItems: "center", flexWrap: "wrap" }}>
                      <Btn variant="primary" onClick={addBlock}><Plus size={13} /> Add block to draft</Btn>
                      <InlineNote>Not saved yet — use “Save new version” above to persist the draft.</InlineNote>
                    </div>
                  </Section>
                )}
              </div>
            )}

            {/* ── Sequence ─────────────────────────────────────────────────── */}
            {tab === "sequence" && (
              <WorkflowSequenceCanvas
                key={selected.id}
                blocks={draftBlocks}
                onChange={setDraftBlocks}
                overview={overview}
                editable={editable}
              />
            )}

            {/* ── AI & Team ────────────────────────────────────────────────── */}
            {tab === "ai-team" && (
              <div style={{ display: "grid", gap: 7 }}>
                <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(min(130px, 100%), 1fr))", gap: 6 }}>
                  <StatCell label="Stages with an owner" value={`${ownedStagesCount} / ${catalog.stages.length}`} tone={ownedStagesCount > 0 ? "#4ade80" : undefined} />
                  <StatCell label="Agent blocks" value={agentBlocksCount} tone="#4ade80" />
                  <StatCell label="Team blocks" value={teamBlocksCount} tone="#c084fc" />
                  <StatCell label="Agents in org" value={overview.agents.length} />
                  <StatCell label="Teams in org" value={overview.teams.length} />
                  <StatCell label="Approval gates" value={gateBlocksCount} tone="#fbbf24" />
                </div>
                <Section
                  title="Stage ownership"
                  subtitle="Which AI agents and teams own each stage of this workflow. Assign owners by adding agent or team blocks in Blocks or the Sequence inspector."
                  right={
                    <span style={{ display: "inline-flex", gap: 5, flexWrap: "wrap" }}>
                      <Link href="/operations?tab=agents" style={linkButtonStyle}>AI Agents →</Link>
                      <Link href="/operations?tab=teams" style={linkButtonStyle}>AI Teams →</Link>
                    </span>
                  }
                >
                  <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(min(250px, 100%), 1fr))", gap: 6 }}>
                    {catalog.stages.map(st => {
                      const atStage = draftBlocks.filter(b => b.stage === st.key);
                      const owners = atStage.filter(b => b.type === "agent" || b.type === "team");
                      const gates = atStage.filter(b => b.type === "gate");
                      const stageOnly = atStage.filter(b => b.type === "stage");
                      if (atStage.length === 0) return null;
                      return (
                        <div key={st.key} style={{
                          border: "1px solid var(--border)",
                          borderLeft: `2px solid ${owners.length ? "#4ade80" : gates.length ? "#fbbf24" : "var(--border)"}`,
                          background: "var(--bg-primary)", padding: "7px 8px", display: "grid", gap: 5, alignContent: "start",
                        }}>
                          <div style={{ display: "flex", gap: 5, alignItems: "center", flexWrap: "wrap" }}>
                            <span style={{ fontFamily: "var(--font-mono)", fontSize: 9, color: "var(--text-muted)" }}>{st.label}</span>
                            <strong style={{ fontSize: 12 }}>{st.name}</strong>
                            <Badge tone={owners.length ? "#4ade80" : "#94a3b8"}>{owners.length ? `${owners.length} owner${owners.length === 1 ? "" : "s"}` : "no owner"}</Badge>
                            {gates.length > 0 && <Badge tone="#fbbf24">{gates.length} gate{gates.length === 1 ? "" : "s"}</Badge>}
                            {stageOnly.length > 0 && <Badge tone="#60a5fa">{stageOnly.length} stage block{stageOnly.length === 1 ? "" : "s"}</Badge>}
                          </div>
                          {atStage.map((block, idx) => (
                            <div key={block.id} style={{ borderTop: idx === 0 ? "none" : "1px solid var(--border)", paddingTop: idx === 0 ? 0 : 5 }}>
                              <OwnerDetail block={block} agentByID={agentByID} teamByID={teamByID} stageByKey={stageByKey} />
                            </div>
                          ))}
                        </div>
                      );
                    })}
                  </div>
                  {ownedStagesCount === 0 && (
                    <div style={{ fontSize: 11, color: "var(--text-muted)", lineHeight: 1.5, marginTop: 6 }}>
                      No agent or team block owns a stage yet. Add one from the Sequence block library or the Blocks tab so this workflow can pass publish checks.
                    </div>
                  )}
                </Section>
                <Section
                  title="Ready to assign"
                  subtitle="Non-archived agents and teams available to this organization. Edit their permissions, skills and guardrails in AI Agents and AI Teams."
                >
                  <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(min(250px, 100%), 1fr))", gap: 8 }}>
                    <div style={{ display: "grid", gap: 4 }}>
                      <div style={{ fontFamily: "var(--font-mono)", fontSize: 8.5, textTransform: "uppercase", letterSpacing: "0.12em", color: "var(--text-muted)" }}>AI agents · {activeAgents.length}</div>
                      {activeAgents.length === 0 ? <span style={{ fontSize: 10.5, color: "var(--text-muted)" }}>No agents yet — create one under AI Agents.</span> : activeAgents.map(a => (
                        <div key={a.id} style={{ display: "flex", gap: 5, alignItems: "center", flexWrap: "wrap", fontSize: 11 }}>
                          <strong>{a.name}</strong>
                          <Badge tone={statusTone(a.status)}>{a.status}</Badge>
                          <span style={{ fontSize: 10, color: "var(--text-muted)" }}>{a.autonomy} · skills: {a.effective_skills.length ? a.effective_skills.join(", ") : "none"}</span>
                        </div>
                      ))}
                    </div>
                    <div style={{ display: "grid", gap: 4, alignContent: "start" }}>
                      <div style={{ fontFamily: "var(--font-mono)", fontSize: 8.5, textTransform: "uppercase", letterSpacing: "0.12em", color: "var(--text-muted)" }}>AI teams · {activeTeams.length}</div>
                      {activeTeams.length === 0 ? <span style={{ fontSize: 10.5, color: "var(--text-muted)" }}>No teams yet — create one under AI Teams.</span> : activeTeams.map(t => (
                        <div key={t.id} style={{ display: "flex", gap: 5, alignItems: "center", flexWrap: "wrap", fontSize: 11 }}>
                          <strong>{t.name}</strong>
                          <Badge tone={statusTone(t.status)}>{t.status}</Badge>
                          <span style={{ fontSize: 10, color: "var(--text-muted)" }}>{t.orchestration_mode} · {t.members.length} member{t.members.length === 1 ? "" : "s"}</span>
                        </div>
                      ))}
                    </div>
                  </div>
                </Section>
              </div>
            )}
          </>
        )}
      </Panel>
    </div>
  );
}

// ── Shared styles ───────────────────────────────────────────────────────────

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
const chipStyle: React.CSSProperties = {
  display: "inline-flex", alignItems: "center", gap: 4, padding: "2px 6px", borderRadius: 0,
  border: "1px solid var(--border)", background: "var(--bg-secondary)", color: "var(--text-primary)",
  fontSize: 10, whiteSpace: "nowrap",
};
const selectStyle: React.CSSProperties = {
  padding: "5px 7px", borderRadius: 0, border: "1px solid var(--border)",
  background: "var(--bg-secondary)", color: "var(--text-primary)", fontSize: 11, maxWidth: 340, fontFamily: "inherit",
};
const linkButtonStyle: React.CSSProperties = {
  display: "inline-flex", gap: 4, alignItems: "center", padding: "5px 8px", borderRadius: 0,
  border: "1px solid var(--border)", background: "var(--bg-secondary)", color: "var(--accent)",
  textDecoration: "none", fontSize: 11, fontFamily: "inherit", cursor: "pointer",
};
const smallButtonStyle: React.CSSProperties = {
  display: "inline-flex", gap: 3, alignItems: "center", padding: "3px 6px", borderRadius: 0,
  border: "1px solid var(--border)", background: "var(--bg-secondary)", color: "var(--text-primary)",
  cursor: "pointer", fontSize: 10, fontFamily: "inherit",
};
