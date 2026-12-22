"use client";

import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import type {
  ControlPlaneAgentView, ControlPlaneOverview, ControlPlaneTeamView, ControlPlaneWorkflowBlock,
} from "@/lib/api";

// ── Canvas geometry ─────────────────────────────────────────────────────────

const NODE_W = 200;
const NODE_H = 66;
const CANVAS_PAD_X = 1400;
const CANVAS_PAD_Y = 1200;
const ORIGIN_X = CANVAS_PAD_X;
const ORIGIN_Y = CANVAS_PAD_Y;
const STEP_Y = 110;
const MIN_NODE_X = -ORIGIN_X + 20;
const MIN_NODE_Y = -ORIGIN_Y + 20;
const MAX_NODE_COORD = 9500;

type BlockKind = "stage" | "agent" | "team" | "gate";
type TemplateKey = "scratch" | "canonical" | "inbound" | "fulfilment" | "brief" | "outreach";
type Pos = { x: number; y: number };

const TEMPLATES: Array<{ key: TemplateKey; label: string; hint: string }> = [
  { key: "scratch", label: "Start from scratch", hint: "One Listen stage block." },
  { key: "canonical", label: "Canonical 11-stage pipeline", hint: "All canonical stages listen → learn." },
  { key: "inbound", label: "Inbound guest concierge", hint: "Listen → Research → agent Draft → approval gate → agent Execute → Learn." },
  { key: "fulfilment", label: "Order & fulfilment updates", hint: "Listen → Identify → Research → agent Draft → Validate → gate → agent Execute → Learn." },
  { key: "brief", label: "Research brief with human review", hint: "Listen → agent Research → agent Draft → Validate → gate → Learn." },
  { key: "outreach", label: "Approval-gated outreach", hint: "Identify → agent Research → agent Draft → Validate → gate → agent Execute → Learn." },
];

type TemplateStep = { kind: BlockKind; stage: string; label?: string; note?: string };

const TEMPLATE_STEPS: Record<TemplateKey, TemplateStep[]> = {
  scratch: [{ kind: "stage", stage: "listen" }],
  canonical: [], // resolved from catalog stages
  inbound: [
    { kind: "stage", stage: "listen" },
    { kind: "stage", stage: "research" },
    { kind: "agent", stage: "draft" },
    { kind: "gate", stage: "approve", label: "Human review" },
    { kind: "agent", stage: "execute" },
    { kind: "stage", stage: "learn" },
  ],
  fulfilment: [
    { kind: "stage", stage: "listen" },
    { kind: "stage", stage: "identify" },
    { kind: "stage", stage: "research" },
    { kind: "agent", stage: "draft" },
    { kind: "stage", stage: "validate" },
    { kind: "gate", stage: "approve", label: "Human review" },
    { kind: "agent", stage: "execute" },
    { kind: "stage", stage: "learn" },
  ],
  brief: [
    { kind: "stage", stage: "listen" },
    { kind: "agent", stage: "research" },
    { kind: "agent", stage: "draft" },
    { kind: "stage", stage: "validate" },
    { kind: "gate", stage: "approve", label: "Human review" },
    { kind: "stage", stage: "learn" },
  ],
  outreach: [
    { kind: "stage", stage: "identify" },
    { kind: "agent", stage: "research" },
    { kind: "agent", stage: "draft" },
    { kind: "stage", stage: "validate" },
    { kind: "gate", stage: "approve", label: "Human review" },
    { kind: "agent", stage: "execute" },
    { kind: "stage", stage: "learn" },
  ],
};

type LibraryItem = {
  key: string;
  label: string;
  description: string;
  category: string;
  status: "available" | "unavailable";
  kind?: BlockKind;
};

const LIBRARY: LibraryItem[] = [
  {
    key: "stage", label: "Stage", kind: "stage", category: "Pipeline", status: "available",
    description: "A canonical workflow stage (listen → learn). Marks where work happens along the pipeline.",
  },
  {
    key: "agent", label: "AI agent", kind: "agent", category: "Owners", status: "available",
    description: "Assign an AI agent to own a stage. Publish checks require an active agent with a satisfied skill for that stage.",
  },
  {
    key: "team", label: "AI team", kind: "team", category: "Owners", status: "available",
    description: "Assign an AI team to own a stage. Publish checks require an active team with an active member covering the stage.",
  },
  {
    key: "gate", label: "Approval gate", kind: "gate", category: "Control", status: "available",
    description: "Human approval checkpoint. Always requires review before the workflow proceeds past this block.",
  },
  {
    key: "condition", label: "Condition / branch", category: "Planned · not available yet", status: "unavailable",
    description: "Branch the sequence on an evaluated condition. Needs conditional routing in the workflow runtime.",
  },
  {
    key: "wait", label: "Delay / wait", category: "Planned · not available yet", status: "unavailable",
    description: "Pause before the next block runs until a timer elapses. Needs durable wait scheduling.",
  },
  {
    key: "webhook", label: "Webhook call", category: "Planned · not available yet", status: "unavailable",
    description: "Call an external endpoint as a workflow step. Needs outbound action execution and approval policy.",
  },
  {
    key: "handoff", label: "Human handoff", category: "Planned · not available yet", status: "unavailable",
    description: "Pause and assign the item to a human operator. Needs ownership assignment.",
  },
  {
    key: "loop", label: "Loop / retry", category: "Planned · not available yet", status: "unavailable",
    description: "Repeat a block until an exit condition holds. Needs bounded loop execution.",
  },
];

// ── Helpers ─────────────────────────────────────────────────────────────────

function stageTone(index: number): string {
  const tones = ["#60a5fa", "#818cf8", "#a78bfa", "#c084fc", "#f472b6", "#fb923c", "#fbbf24", "#4ade80", "#2dd4bf", "#38bdf8", "#94a3b8"];
  return tones[index % tones.length];
}

function typeStyle(type: string): { border: string; bg: string; text: string } {
  switch (type) {
    case "stage": return { border: "#3b82f6", bg: "rgba(96, 165, 250, 0.10)", text: "#93c5fd" };
    case "agent": return { border: "#4ade80", bg: "rgba(74, 222, 128, 0.10)", text: "#4ade80" };
    case "team": return { border: "#c084fc", bg: "rgba(192, 132, 252, 0.10)", text: "#c084fc" };
    case "gate": return { border: "#fbbf24", bg: "rgba(251, 191, 36, 0.10)", text: "#fbbf24" };
    default: return { border: "var(--border)", bg: "var(--bg-secondary)", text: "var(--text-muted)" };
  }
}

function clipNote(value: string, max = 300): string {
  const trimmed = value.trim();
  return trimmed.length > max ? `${trimmed.slice(0, max - 1)}…` : trimmed;
}

function newBlockID(prefix = "blk"): string {
  try {
    if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") return `${prefix}-${crypto.randomUUID()}`;
  } catch { /* fall through */ }
  return `${prefix}-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;
}

// resolvePositions returns the canvas position of every block. Blocks without
// saved x/y are stacked vertically below the previous block (legacy auto
// layout) so workflows created before the visual composer still render cleanly.
function resolvePositions(blocks: ControlPlaneWorkflowBlock[]): Pos[] {
  const out: Pos[] = [];
  let nextY = 0;
  for (const block of blocks) {
    if (typeof block.x === "number" && typeof block.y === "number") {
      out.push({ x: block.x, y: block.y });
      nextY = Math.max(nextY, block.y + STEP_Y);
    } else {
      out.push({ x: 0, y: nextY });
      nextY += STEP_Y;
    }
  }
  return out;
}

function agentCoversStage(agent: ControlPlaneAgentView, stage: string): boolean {
  return agent.skill_details.some(sd => sd.satisfied && sd.stage === stage);
}

function teamStages(team: ControlPlaneTeamView, skillStage: Map<string, string>): string[] {
  const out = new Set<string>();
  for (const member of team.members) {
    if (member.agent_status !== "active") continue;
    for (const skillKey of member.effective_skills) {
      const stage = skillStage.get(skillKey);
      if (stage) out.add(stage);
    }
  }
  return Array.from(out);
}

function teamCoversStage(team: ControlPlaneTeamView, stage: string, skillStage: Map<string, string>): boolean {
  return teamStages(team, skillStage).includes(stage);
}

function findAgentForStage(agents: ControlPlaneAgentView[], stage: string): ControlPlaneAgentView | undefined {
  const candidates = agents.filter(a => a.status !== "archived");
  return candidates.find(a => a.status === "active" && agentCoversStage(a, stage)) ||
    candidates.find(a => agentCoversStage(a, stage));
}

function findTeamForStage(teams: ControlPlaneTeamView[], stage: string, skillStage: Map<string, string>): ControlPlaneTeamView | undefined {
  const candidates = teams.filter(t => t.status !== "archived");
  return candidates.find(t => t.status === "active" && teamCoversStage(t, stage, skillStage)) ||
    candidates.find(t => teamCoversStage(t, stage, skillStage));
}

function pickAgentAssignment(
  agents: ControlPlaneAgentView[], stages: Array<{ key: string }>, blocks: ControlPlaneWorkflowBlock[],
): { agent: ControlPlaneAgentView; stage: string } | null {
  const candidates = agents.filter(a => a.status !== "archived");
  if (candidates.length === 0) return null;
  for (const stage of stages) {
    if (blocks.some(b => b.type === "agent" && b.stage === stage.key)) continue;
    const agent = candidates.find(a => a.status === "active" && agentCoversStage(a, stage.key));
    if (agent) return { agent, stage: stage.key };
  }
  const agent = candidates.find(a => a.status === "active") || candidates[0];
  const covered = agent.skill_details.find(sd => sd.satisfied)?.stage;
  return { agent, stage: covered || stages[0]?.key || "listen" };
}

function pickTeamAssignment(
  teams: ControlPlaneTeamView[], stages: Array<{ key: string }>, blocks: ControlPlaneWorkflowBlock[], skillStage: Map<string, string>,
): { team: ControlPlaneTeamView; stage: string } | null {
  const candidates = teams.filter(t => t.status !== "archived");
  if (candidates.length === 0) return null;
  for (const stage of stages) {
    if (blocks.some(b => b.type === "team" && b.stage === stage.key)) continue;
    const team = candidates.find(t => t.status === "active" && teamCoversStage(t, stage.key, skillStage));
    if (team) return { team, stage: stage.key };
  }
  const team = candidates.find(t => t.status === "active") || candidates[0];
  return { team, stage: teamStages(team, skillStage)[0] || stages[0]?.key || "listen" };
}

function buildTemplateBlocks(key: TemplateKey, overview: ControlPlaneOverview): ControlPlaneWorkflowBlock[] {
  const { catalog, agents, teams, skills } = overview;
  const stageByKey = new Map(catalog.stages.map(s => [s.key, s]));
  const skillStage = new Map(skills.map(s => [s.key, s.stage]));
  const runID = newBlockID("tpl");
  const steps: TemplateStep[] = key === "canonical"
    ? catalog.stages.map(s => ({ kind: "stage" as BlockKind, stage: s.key }))
    : TEMPLATE_STEPS[key];
  const out: ControlPlaneWorkflowBlock[] = [];
  steps.forEach((step, index) => {
    const stage = stageByKey.get(step.stage) || catalog.stages[0];
    if (!stage) return;
    const base: ControlPlaneWorkflowBlock = {
      id: `${runID}-${index}`,
      type: "stage",
      label: stage.label,
      stage: stage.key,
      approval_gate: false,
      on_failure: "stop",
      note: clipNote(stage.description, 300),
      x: 0,
      y: index * STEP_Y,
    };
    if (step.kind === "agent") {
      const agent = findAgentForStage(agents, stage.key);
      if (agent) {
        out.push({
          ...base, type: "agent", label: `${agent.name} · ${stage.label}`, agent_id: agent.id,
          approval_gate: stage.key === "execute", note: "",
        });
        return;
      }
    } else if (step.kind === "team") {
      const team = findTeamForStage(teams, stage.key, skillStage);
      if (team) {
        out.push({
          ...base, type: "team", label: `${team.name} · ${stage.label}`, team_id: team.id,
          approval_gate: stage.key === "execute", note: "",
        });
        return;
      }
    } else if (step.kind === "gate") {
      out.push({
        ...base, type: "gate", label: step.label || "Human review", approval_gate: true,
        note: step.note || "A human reviews the draft before anything continues.", agent_id: undefined, team_id: undefined,
      });
      return;
    }
    out.push(base);
  });
  return out;
}

// ── Component ───────────────────────────────────────────────────────────────

type Props = {
  blocks: ControlPlaneWorkflowBlock[];
  onChange: (next: ControlPlaneWorkflowBlock[]) => void;
  overview: ControlPlaneOverview;
  editable: boolean;
};

export function WorkflowSequenceCanvas({ blocks, onChange, overview, editable }: Props) {
  const { catalog, agents, teams, skills } = overview;
  const stageByKey = useMemo(() => new Map(catalog.stages.map(s => [s.key, s])), [catalog.stages]);
  const agentByID = useMemo(() => new Map(agents.map(a => [a.id, a])), [agents]);
  const teamByID = useMemo(() => new Map(teams.map(t => [t.id, t])), [teams]);
  const skillStage = useMemo(() => new Map(skills.map(s => [s.key, s.stage])), [skills]);

  const blocksRef = useRef(blocks);
  blocksRef.current = blocks;
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;

  const [selectedID, setSelectedID] = useState("");
  const [asideTab, setAsideTab] = useState<"blocks" | "inspect">("blocks");
  const [showUnavailable, setShowUnavailable] = useState(true);
  const [template, setTemplate] = useState<TemplateKey | "">("");
  const [templateMsg, setTemplateMsg] = useState("");
  const [libraryError, setLibraryError] = useState("");
  const [draggingID, setDraggingID] = useState("");
  const [panning, setPanning] = useState(false);
  const viewportRef = useRef<HTMLDivElement>(null);
  const blockListRef = useRef<HTMLDivElement>(null);
  const dragRef = useRef<{ id: string; pointerId: number; startX: number; startY: number; origX: number; origY: number } | null>(null);
  const panRef = useRef<{ pointerId: number; startX: number; startY: number; scrollLeft: number; scrollTop: number } | null>(null);
  const cleanupRef = useRef<(() => void) | null>(null);

  const positions = useMemo(() => resolvePositions(blocks), [blocks]);
  const posByID = useMemo(() => {
    const map = new Map<string, Pos>();
    blocks.forEach((block, index) => map.set(block.id, positions[index]));
    return map;
  }, [blocks, positions]);
  const selected = blocks.find(b => b.id === selectedID) || null;
  const selectedPos = selected ? posByID.get(selected.id) : undefined;
  const selectedIndex = selected ? blocks.findIndex(b => b.id === selected.id) : -1;
  const nextBlock = selected && selectedIndex >= 0 ? blocks[selectedIndex + 1] || null : null;

  const executeBlocks = blocks.filter(b => (b.type === "agent" || b.type === "team") && b.stage === "execute");
  const executeReviewAll = executeBlocks.every(b => b.approval_gate);

  useEffect(() => {
    if (selectedID && !blocks.some(b => b.id === selectedID)) setSelectedID("");
  }, [blocks, selectedID]);

  const fitCanvas = useCallback(() => {
    const viewport = viewportRef.current;
    if (!viewport) return;
    const current = blocksRef.current;
    if (current.length === 0) {
      viewport.scrollLeft = Math.max(0, ORIGIN_X - viewport.clientWidth / 2);
      viewport.scrollTop = Math.max(0, ORIGIN_Y - viewport.clientHeight / 2);
      return;
    }
    const ps = resolvePositions(current);
    const minX = Math.min(...ps.map(p => p.x + ORIGIN_X));
    const maxX = Math.max(...ps.map(p => p.x + ORIGIN_X + NODE_W));
    const minY = Math.min(...ps.map(p => p.y + ORIGIN_Y));
    const maxY = Math.max(...ps.map(p => p.y + ORIGIN_Y + NODE_H));
    // Center small sequences; when the sequence is larger than the viewport,
    // align its start near the top-left so the first blocks are visible.
    viewport.scrollLeft = maxX - minX <= viewport.clientWidth
      ? Math.max(0, (minX + maxX) / 2 - viewport.clientWidth / 2)
      : Math.max(0, minX - 24);
    viewport.scrollTop = maxY - minY <= viewport.clientHeight
      ? Math.max(0, (minY + maxY) / 2 - viewport.clientHeight / 2)
      : Math.max(0, minY - 24);
  }, []);

  useEffect(() => {
    const id = requestAnimationFrame(fitCanvas);
    return () => {
      cancelAnimationFrame(id);
      cleanupRef.current?.();
    };
  }, [fitCanvas]);

  const bounds = useMemo(() => {
    const xs = positions.map(p => p.x + ORIGIN_X + NODE_W + CANVAS_PAD_X);
    const ys = positions.map(p => p.y + ORIGIN_Y + NODE_H + CANVAS_PAD_Y);
    return {
      width: Math.max(3200, ...xs),
      height: Math.max(2400, ...ys),
    };
  }, [positions]);

  const updateBlock = (id: string, patch: Partial<ControlPlaneWorkflowBlock>) => {
    onChange(blocks.map(b => (b.id === id ? { ...b, ...patch } : b)));
  };

  const nextFreePos = (): Pos => {
    if (positions.length === 0) return { x: 0, y: 0 };
    const maxY = Math.max(...positions.map(p => p.y));
    return { x: 0, y: maxY + STEP_Y };
  };

  const createLibraryBlock = (kind: BlockKind, pos: Pos): ControlPlaneWorkflowBlock | null => {
    setLibraryError("");
    if (kind === "stage") {
      const nextStage = catalog.stages.find(st => !blocks.some(b => b.type === "stage" && b.stage === st.key)) || catalog.stages[0];
      if (!nextStage) return null;
      return {
        id: newBlockID("stage"), type: "stage", label: nextStage.label, stage: nextStage.key,
        approval_gate: false, on_failure: "stop", note: clipNote(nextStage.description, 300), x: pos.x, y: pos.y,
      };
    }
    if (kind === "agent") {
      const picked = pickAgentAssignment(agents, catalog.stages, blocks);
      if (!picked) {
        setLibraryError("No AI agent exists yet. Create one first under Orchestration → AI Agents.");
        return null;
      }
      const { agent, stage } = picked;
      const label = stageByKey.get(stage)?.label || stage;
      return {
        id: newBlockID("agent"), type: "agent", stage, agent_id: agent.id,
        label: `${agent.name} · ${label}`, approval_gate: stage === "execute", on_failure: "stop",
        note: "", x: pos.x, y: pos.y,
      };
    }
    if (kind === "team") {
      const picked = pickTeamAssignment(teams, catalog.stages, blocks, skillStage);
      if (!picked) {
        setLibraryError("No AI team exists yet. Create one first under Orchestration → AI Teams.");
        return null;
      }
      const { team, stage } = picked;
      const label = stageByKey.get(stage)?.label || stage;
      return {
        id: newBlockID("team"), type: "team", stage, team_id: team.id,
        label: `${team.name} · ${label}`, approval_gate: stage === "execute", on_failure: "stop",
        note: "", x: pos.x, y: pos.y,
      };
    }
    return {
      id: newBlockID("gate"), type: "gate", stage: "approve", label: "Approval gate",
      approval_gate: true, on_failure: "stop",
      note: "Human approval checkpoint before the workflow proceeds.", x: pos.x, y: pos.y,
    };
  };

  const addFromLibrary = (item: LibraryItem, at?: Pos) => {
    if (!editable || item.status !== "available" || !item.kind) return;
    if (blocks.length >= catalog.limits.max_workflow_blocks) {
      setLibraryError(`A workflow can have at most ${catalog.limits.max_workflow_blocks} blocks.`);
      return;
    }
    const block = createLibraryBlock(item.kind, at ?? nextFreePos());
    if (!block) return;
    onChange([...blocks, block]);
    setSelectedID(block.id);
    setAsideTab("inspect");
    setTemplateMsg("");
    setLibraryError("");
  };

  const removeBlock = (id: string) => {
    if (!editable) return;
    onChange(blocks.filter(b => b.id !== id));
    if (selectedID === id) setSelectedID("");
  };

  // Reorder the linear workflow so `id` immediately precedes `nextID`
  // (empty nextID moves it to the end).
  const connectToNext = (id: string, nextID: string) => {
    if (!editable) return;
    const current = blocks.find(b => b.id === id);
    if (!current) return;
    const rest = blocks.filter(b => b.id !== id);
    if (!nextID) {
      onChange([...rest, current]);
      return;
    }
    const at = rest.findIndex(b => b.id === nextID);
    if (at === -1) return;
    rest.splice(at, 0, current);
    onChange(rest);
  };

  const toggleExecuteReview = (checked: boolean) => {
    if (!editable) return;
    onChange(blocks.map(b => ((b.type === "agent" || b.type === "team") && b.stage === "execute" ? { ...b, approval_gate: checked } : b)));
  };

  const applyTemplate = () => {
    if (!template || !editable) return;
    if (blocks.length > 0 && !window.confirm("Replace the draft blocks with this template? Unsaved blocks and positions will be replaced.")) return;
    const built = buildTemplateBlocks(template, overview);
    onChange(built);
    setSelectedID(built[0]?.id || "");
    setAsideTab("inspect");
    setLibraryError("");
    setTemplateMsg(`Template applied (${built.length} block${built.length === 1 ? "" : "s"}) to the local draft — save a new version to persist it.`);
    window.setTimeout(fitCanvas, 30);
  };

  const startNodeDrag = (event: React.PointerEvent<HTMLButtonElement>, block: ControlPlaneWorkflowBlock, pos: Pos) => {
    if (event.button !== 0) return;
    event.stopPropagation();
    setSelectedID(block.id);
    setAsideTab("inspect");
    if (!editable) return;
    event.preventDefault();
    const state = {
      id: block.id, pointerId: event.pointerId, startX: event.clientX, startY: event.clientY, origX: pos.x, origY: pos.y,
    };
    dragRef.current = state;
    setDraggingID(block.id);
    const move = (ev: PointerEvent) => {
      const current = dragRef.current;
      if (!current || ev.pointerId !== current.pointerId) return;
      const x = Math.min(MAX_NODE_COORD, Math.max(MIN_NODE_X, current.origX + ev.clientX - current.startX));
      const y = Math.min(MAX_NODE_COORD, Math.max(MIN_NODE_Y, current.origY + ev.clientY - current.startY));
      onChangeRef.current(blocksRef.current.map(b => (b.id === current.id ? { ...b, x, y } : b)));
    };
    const end = (ev: PointerEvent) => {
      if (ev.pointerId !== state.pointerId) return;
      dragRef.current = null;
      setDraggingID("");
      cleanupRef.current = null;
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", end);
      window.removeEventListener("pointercancel", end);
    };
    cleanupRef.current?.();
    cleanupRef.current = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", end);
      window.removeEventListener("pointercancel", end);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", end);
    window.addEventListener("pointercancel", end);
  };

  const startPan = (event: React.PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0 || !viewportRef.current) return;
    if ((event.target as HTMLElement).closest("[data-sequence-node]")) return;
    event.preventDefault();
    const viewport = viewportRef.current;
    const state = {
      pointerId: event.pointerId, startX: event.clientX, startY: event.clientY,
      scrollLeft: viewport.scrollLeft, scrollTop: viewport.scrollTop,
    };
    panRef.current = state;
    setPanning(true);
    const move = (ev: PointerEvent) => {
      const current = panRef.current;
      const vp = viewportRef.current;
      if (!current || !vp || ev.pointerId !== current.pointerId) return;
      vp.scrollLeft = current.scrollLeft - (ev.clientX - current.startX);
      vp.scrollTop = current.scrollTop - (ev.clientY - current.startY);
    };
    const end = (ev: PointerEvent) => {
      const current = panRef.current;
      if (current && ev.pointerId !== current.pointerId) return;
      panRef.current = null;
      setPanning(false);
      cleanupRef.current = null;
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", end);
      window.removeEventListener("pointercancel", end);
    };
    cleanupRef.current?.();
    cleanupRef.current = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", end);
      window.removeEventListener("pointercancel", end);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", end);
    window.addEventListener("pointercancel", end);
  };

  const dropBlock = (event: React.DragEvent<HTMLDivElement>) => {
    event.preventDefault();
    if (!editable) return;
    const key = event.dataTransfer.getData("application/x-moorctl-block");
    const item = LIBRARY.find(entry => entry.key === key && entry.status === "available" && entry.kind);
    if (!item) return;
    const rect = event.currentTarget.getBoundingClientRect();
    const at = {
      x: Math.min(MAX_NODE_COORD, Math.max(MIN_NODE_X, event.clientX - rect.left - ORIGIN_X - NODE_W / 2)),
      y: Math.min(MAX_NODE_COORD, Math.max(MIN_NODE_Y, event.clientY - rect.top - ORIGIN_Y - NODE_H / 2)),
    };
    addFromLibrary(item, at);
  };

  const categories = useMemo(() => {
    const out: string[] = [];
    for (const item of LIBRARY) {
      if (item.status === "unavailable" && !showUnavailable) continue;
      if (!out.includes(item.category)) out.push(item.category);
    }
    return out;
  }, [showUnavailable]);

  const selectedTypeTone = selected ? typeStyle(selected.type) : null;
  const selectedAgent = selected?.agent_id ? agentByID.get(selected.agent_id) : undefined;
  const selectedTeam = selected?.team_id ? teamByID.get(selected.team_id) : undefined;
  const selectedExecute = Boolean(selected && (selected.type === "agent" || selected.type === "team") && selected.stage === "execute");
  const effectiveReview = selected
    ? selected.type === "gate"
      ? true
      : selected.approval_gate || (selectedExecute && executeReviewAll)
    : false;
  const effectiveReason = selected?.type === "gate"
    ? "Approval gates always require human review."
    : selectedExecute
      ? (executeReviewAll
        ? "Every Execute block requires review while “Require review on every Execute block” is on."
        : selected?.approval_gate
          ? "This block requires human approval."
          : "This block may skip review; publish checks still warn if the gate is waived.")
      : selected?.approval_gate
        ? "This block requires human approval."
        : "This block does not set an approval gate of its own.";

  const changeStage = (stage: string) => {
    if (!selected) return;
    const stageObj = stageByKey.get(stage);
    const patches: Partial<ControlPlaneWorkflowBlock> = { stage };
    if ((selected.type === "agent" && selectedAgent && selected.label === `${selectedAgent.name} · ${stageLabel(selected.stage)}`) ||
      (selected.type === "team" && selectedTeam && selected.label === `${selectedTeam.name} · ${stageLabel(selected.stage)}`)) {
      const ownerName = selected.type === "agent" ? selectedAgent?.name : selectedTeam?.name;
      if (ownerName) patches.label = `${ownerName} · ${stageObj?.label || stage}`;
    }
    updateBlock(selected.id, patches);
  };

  const changeAgent = (agentID: string) => {
    if (!selected) return;
    const next = agentByID.get(agentID);
    const patches: Partial<ControlPlaneWorkflowBlock> = { agent_id: agentID };
    if (next && (!selected.label || selected.label === `${selectedAgent?.name || ""} · ${stageLabel(selected.stage)}`)) {
      patches.label = `${next.name} · ${stageLabel(selected.stage)}`;
    }
    updateBlock(selected.id, patches);
  };

  const changeTeam = (teamID: string) => {
    if (!selected) return;
    const next = teamByID.get(teamID);
    const patches: Partial<ControlPlaneWorkflowBlock> = { team_id: teamID };
    if (next && (!selected.label || selected.label === `${selectedTeam?.name || ""} · ${stageLabel(selected.stage)}`)) {
      patches.label = `${next.name} · ${stageLabel(selected.stage)}`;
    }
    updateBlock(selected.id, patches);
  };

  function stageLabel(stage?: string): string {
    if (!stage) return "";
    return stageByKey.get(stage)?.label || stage;
  }

  const nodeTitle = (block: ControlPlaneWorkflowBlock): string => {
    const st = stageByKey.get(block.stage || "");
    if (block.type === "agent") {
      const agent = block.agent_id ? agentByID.get(block.agent_id) : undefined;
      return agent
        ? `AI agent ${agent.name} (${agent.status}) · ${st?.label || block.stage || "no stage"} · autonomy ${agent.autonomy} · skills: ${agent.effective_skills.join(", ") || "none"}`
        : "Agent block referencing a missing agent";
    }
    if (block.type === "team") {
      const team = block.team_id ? teamByID.get(block.team_id) : undefined;
      return team
        ? `AI team ${team.name} (${team.status}) · ${st?.label || block.stage || "no stage"} · ${team.members.length} member(s)`
        : "Team block referencing a missing team";
    }
    if (block.type === "gate") {
      return `Approval gate · ${st?.label || "any stage"} · always requires human review`;
    }
    return `Stage ${st?.label || block.stage || ""}${st?.description ? ` · ${st.description}` : ""}`;
  };

  return (
    <div className="sequence-layout">
      <div style={{ display: "grid", gap: 6, minWidth: 0, alignContent: "start" }}>
        <div style={toolbarStyle}>
          <div style={toolbarGroup}>
            <span style={toolbarLabel}>Template</span>
            <select
              value={template}
              onChange={e => setTemplate(e.target.value as TemplateKey | "")}
              style={toolbarSelect}
              aria-label="Sequence template"
              disabled={!editable}
            >
              <option value="">Choose a template...</option>
              {TEMPLATES.map(tpl => <option key={tpl.key} value={tpl.key}>{tpl.label}</option>)}
            </select>
            <button type="button" onClick={applyTemplate} disabled={!editable || !template} style={smallButton} aria-label="Apply sequence template">
              Apply
            </button>
          </div>
          <div style={toolbarGroup}>
            <span style={toolbarLabel}>Review</span>
            <label style={{ display: "flex", alignItems: "center", gap: 4, fontSize: 11, color: "var(--text-primary)", cursor: editable ? "pointer" : "not-allowed" }}>
              <input
                type="checkbox"
                checked={executeReviewAll}
                disabled={!editable}
                onChange={e => toggleExecuteReview(e.target.checked)}
                aria-label="Require review on every Execute block"
                style={{ accentColor: "var(--accent)" }}
              />
              Require review on every Execute block
            </label>
          </div>
          <div style={{ ...toolbarGroup, marginLeft: "auto" }}>
            <button type="button" onClick={fitCanvas} style={smallButton} aria-label="Fit sequence canvas">Fit</button>
          </div>
        </div>
        <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: -2, lineHeight: 1.5 }}>
          When this is on, every Execute agent or team block waits for human review. When it is off, each block follows
          its own <strong>Human approval</strong> setting; gate blocks always require review. The stricter setting wins
          (publish checks warn about Execute blocks without an approval gate).
        </div>
        {templateMsg && <div style={{ fontSize: 10.5, color: "#4ade80", lineHeight: 1.45 }}>{templateMsg}</div>}
        {!editable && (
          <div style={{ fontSize: 10.5, color: "var(--text-muted)", lineHeight: 1.45 }}>
            Read-only: inspect blocks and pan the canvas, but saving, dragging, templates and library changes require Agent Operations on an active workflow.
          </div>
        )}

        <div
          ref={viewportRef}
          className="sequence-viewport"
          data-sequence-viewport
          style={{
            overflow: "auto", overscrollBehavior: "contain", border: "1px solid var(--border)", borderRadius: 0, background: "var(--bg-primary)",
          }}
        >
          <div
            onPointerDown={startPan}
            onDragOver={event => event.preventDefault()}
            onDrop={dropBlock}
            data-sequence-plane
            style={{
              position: "relative", width: bounds.width, height: bounds.height,
              cursor: panning ? "grabbing" : "grab", touchAction: "none", userSelect: "none",
              backgroundImage: "radial-gradient(var(--border) 1px, transparent 1px)",
              backgroundSize: "20px 20px", backgroundPosition: `${ORIGIN_X}px ${ORIGIN_Y}px`,
            }}
          >
            <svg width={bounds.width} height={bounds.height} style={{ position: "absolute", inset: 0, pointerEvents: "none" }}>
              <defs>
                <marker id="wf-seq-arrow" markerWidth="8" markerHeight="8" refX="7" refY="3" orient="auto">
                  <path d="M0,0 L0,6 L7,3 z" fill="var(--text-muted)" />
                </marker>
              </defs>
              {blocks.slice(0, -1).map((fromBlock, index) => {
                const toBlock = blocks[index + 1];
                const fromPos = positions[index];
                const toPos = positions[index + 1];
                if (!fromPos || !toPos) return null;
                const x1 = fromPos.x + ORIGIN_X + NODE_W / 2;
                const y1 = fromPos.y + ORIGIN_Y + NODE_H;
                const x2 = toPos.x + ORIGIN_X + NODE_W / 2;
                const y2 = toPos.y + ORIGIN_Y;
                const mx = (x1 + x2) / 2;
                const my = (y1 + y2) / 2;
                const label = fromBlock.type === "gate"
                  ? "approved"
                  : (fromBlock.type === "agent" || fromBlock.type === "team") && fromBlock.stage === "execute" && fromBlock.approval_gate
                    ? "reviewed"
                    : "";
                return (
                  <g key={`${fromBlock.id}-${toBlock.id}`}>
                    <path
                      d={`M ${x1} ${y1} C ${x1} ${y1 + 30}, ${x2} ${y2 - 30}, ${x2} ${y2}`}
                      fill="none" stroke="var(--border)" strokeWidth={1.4} markerEnd="url(#wf-seq-arrow)"
                    />
                    {label && (
                      <text x={mx} y={my} textAnchor="middle" fontSize={9} fill="var(--text-muted)" style={{ paintOrder: "stroke", stroke: "var(--bg-primary)", strokeWidth: 4 }}>
                        {label}
                      </text>
                    )}
                  </g>
                );
              })}
            </svg>

            {blocks.length === 0 && (
              <div style={{
                position: "absolute", left: ORIGIN_X - 140, top: ORIGIN_Y - 24, width: 280, textAlign: "center",
                fontSize: 11, color: "var(--text-muted)", lineHeight: 1.5, pointerEvents: "none",
              }}>
                No blocks yet — apply a template or drag a block from the library.
              </div>
            )}

            {blocks.map((block, index) => {
              const pos = positions[index];
              const active = block.id === selectedID;
              const tone = typeStyle(block.type);
              const stage = stageByKey.get(block.stage || "");
              const agent = block.agent_id ? agentByID.get(block.agent_id) : undefined;
              const team = block.team_id ? teamByID.get(block.team_id) : undefined;
              const approval = block.type === "gate"
                ? "review"
                : (block.type === "agent" || block.type === "team")
                  ? (block.approval_gate ? "review" : "may skip")
                  : null;
              return (
                <button
                  key={block.id}
                  type="button"
                  title={nodeTitle(block)}
                  data-sequence-node
                  data-node-id={block.id}
                  data-node-type={block.type}
                  data-node-x={pos.x}
                  data-node-y={pos.y}
                  onClick={() => { setSelectedID(block.id); setAsideTab("inspect"); }}
                  onPointerDown={event => startNodeDrag(event, block, pos)}
                  style={{
                    position: "absolute", left: pos.x + ORIGIN_X, top: pos.y + ORIGIN_Y,
                    width: NODE_W, minHeight: NODE_H, padding: "6px 7px", textAlign: "left",
                    borderRadius: 0, cursor: editable ? (draggingID === block.id ? "grabbing" : "grab") : "pointer",
                    touchAction: "none", userSelect: "none",
                    border: `1px solid ${active ? "var(--accent)" : tone.border}`,
                    boxShadow: active ? "0 0 0 1px var(--accent)" : "none",
                    background: tone.bg,
                    color: "var(--text-primary)",
                  }}
                >
                  <div style={{ display: "flex", gap: 4, alignItems: "center", justifyContent: "space-between" }}>
                    <strong style={{ fontSize: 11, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{block.label || block.type}</strong>
                    <span style={{ fontSize: 8, textTransform: "uppercase", letterSpacing: 0.5, color: tone.text, flexShrink: 0 }}>{block.type}</span>
                  </div>
                  <div style={{ display: "flex", gap: 3, marginTop: 4, flexWrap: "wrap" }}>
                    {stage && <NodeBadge tone={stage.key === "execute" ? "#fbbf24" : stageTone(stage.index - 1)}>{stage.label}</NodeBadge>}
                    {block.type === "stage" && <NodeBadge tone="#93c5fd">pipeline</NodeBadge>}
                    {block.type === "agent" && (
                      <NodeBadge tone={agent ? (agent.status === "active" ? "#4ade80" : "#fbbf24") : "#f87171"}>
                        {agent ? agent.name : "missing agent"}
                      </NodeBadge>
                    )}
                    {block.type === "team" && (
                      <NodeBadge tone={team ? (team.status === "active" ? "#4ade80" : "#fbbf24") : "#f87171"}>
                        {team ? team.name : "missing team"}
                      </NodeBadge>
                    )}
                    {block.type === "gate" && <NodeBadge tone="#fbbf24">human approval</NodeBadge>}
                    {approval && <NodeBadge tone={approval === "review" ? "#fbbf24" : "#94a3b8"}>{approval}</NodeBadge>}
                  </div>
                </button>
              );
            })}
          </div>
        </div>
        <div style={{ fontSize: 10, color: "var(--text-muted)" }}>
          Drag blocks to move · drag empty grid to pan · drag a block from the library to place it. The canvas expands as nodes move.
        </div>
      </div>

      <aside className="sequence-aside" style={{ display: "grid", gap: 6, alignSelf: "start" }}>
        <div style={sidebarTabsStyle} role="tablist" aria-label="Sequence composer panels">
          <button type="button" role="tab" aria-selected={asideTab === "blocks"} onClick={() => setAsideTab("blocks")} style={sidebarTabStyle(asideTab === "blocks")}>
            Blocks
          </button>
          <button type="button" role="tab" aria-selected={asideTab === "inspect"} onClick={() => setAsideTab("inspect")} style={sidebarTabStyle(asideTab === "inspect")}>
            Inspect
          </button>
        </div>

        {asideTab === "blocks" && (
          <div className="sequence-library" style={{ border: "1px solid var(--border)", borderRadius: 0, background: "var(--bg-primary)", padding: 8 }}>
            <div style={{ display: "flex", justifyContent: "space-between", gap: 6, alignItems: "center", flexShrink: 0 }}>
              <strong style={{ fontSize: 12 }}>Block library</strong>
              <button
                type="button"
                onClick={() => { setShowUnavailable(v => !v); blockListRef.current?.scrollTo({ top: 0 }); }}
                title="Planned blocks are catalogued for reference and cannot be placed yet. This only changes the library."
                style={smallButton}
              >
                {showUnavailable ? "Hide planned blocks" : "Show planned blocks"}
              </button>
            </div>
            <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 2, marginBottom: 6, flexShrink: 0 }}>
              Drag a block onto the grid, or click it to place it. Planned blocks are previews only.
            </div>
            {libraryError && (
              <div style={{ fontSize: 10, color: "#fca5a5", marginBottom: 5, lineHeight: 1.4 }}>{libraryError}</div>
            )}
            <div className="sequence-block-list" ref={blockListRef}>
              {categories.map(category => {
                const items = LIBRARY.filter(item => item.category === category && (item.status === "available" || showUnavailable));
                if (items.length === 0) return null;
                return (
                  <div key={category} style={{ display: "grid", gap: 3 }}>
                    <div style={{ fontSize: 9, color: "var(--text-muted)", textTransform: "uppercase", letterSpacing: 0.5 }}>{category}</div>
                    <div style={{ display: "grid", gridTemplateColumns: "repeat(2, minmax(0, 1fr))", gap: 3 }}>
                      {items.map(item => {
                        const draggable = item.status === "available" && editable;
                        return (
                          <div
                            key={item.key}
                            data-block-type={item.key}
                            data-block-status={item.status}
                            draggable={draggable}
                            onDragStart={event => {
                              if (!draggable) { event.preventDefault(); return; }
                              event.dataTransfer.setData("application/x-moorctl-block", item.key);
                              event.dataTransfer.effectAllowed = "copy";
                            }}
                            onClick={() => { if (item.status === "available") addFromLibrary(item); }}
                            title={item.status === "unavailable" ? `Not available yet — ${item.description}` : `${item.description}${editable ? "" : " (read-only)"}`}
                            style={{ ...paletteStyle, opacity: item.status === "available" ? (editable ? 1 : 0.7) : 0.62, cursor: draggable ? "grab" : item.status === "unavailable" ? "not-allowed" : "default" }}
                          >
                            <strong style={{ fontSize: 11, lineHeight: 1.3 }}>{item.label}</strong>
                            {item.status === "unavailable" && <span style={{ fontSize: 8, color: "var(--warning, #fbbf24)" }}>Not available yet</span>}
                            <span style={{ fontSize: 9, color: "var(--text-muted)", lineHeight: 1.35 }}>{item.description}</span>
                          </div>
                        );
                      })}
                    </div>
                  </div>
                );
              })}
            </div>
            <div style={{ fontSize: 9, color: "var(--text-muted)", marginTop: 6, lineHeight: 1.45, flexShrink: 0 }}>
              {showUnavailable
                ? "Planned block types are shown for preview only. They cannot be added until the runtime supports them; this does not change the canvas."
                : "Planned block types are hidden. Use “Show planned blocks” to preview them."}
            </div>
          </div>
        )}

        {asideTab === "inspect" && (selected ? (
          <div style={{ border: "1px solid var(--border)", borderRadius: 0, background: "var(--bg-primary)", padding: 8 }}>
            <div style={{ display: "flex", justifyContent: "space-between", gap: 6, alignItems: "center", marginBottom: 6 }}>
              <strong style={{ fontSize: 13, minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{selected.label || selected.type}</strong>
              <button
                type="button"
                aria-label="Close inspector"
                onClick={() => setSelectedID("")}
                style={{ border: "none", background: "transparent", color: "var(--text-muted)", cursor: "pointer", fontSize: 16, lineHeight: 1 }}
              >×</button>
            </div>
            <div style={{ display: "grid", gap: 7 }}>
              <div style={{ display: "flex", gap: 4, alignItems: "center", flexWrap: "wrap" }}>
                <NodeBadge tone={selectedTypeTone?.text || "#94a3b8"}>{selected.type} block</NodeBadge>
                <span style={{ fontFamily: "var(--font-mono)", fontSize: 8.5, color: "var(--text-muted)" }}>{selected.id}</span>
              </div>

              <InspectorLabel label="Block label">
                <input
                  value={selected.label}
                  disabled={!editable}
                  maxLength={120}
                  onChange={e => updateBlock(selected.id, { label: e.target.value })}
                  style={inputStyle}
                  aria-label="Block label"
                />
              </InspectorLabel>

              {selected.type !== "gate" ? (
                <InspectorLabel label="Stage">
                  <select value={selected.stage || ""} disabled={!editable} onChange={e => changeStage(e.target.value)} style={inputStyle} aria-label="Block stage">
                    {!selected.stage && <option value="">Select stage…</option>}
                    {catalog.stages.map(st => <option key={st.key} value={st.key}>{st.label} · {st.name}</option>)}
                  </select>
                </InspectorLabel>
              ) : (
                <InspectorLabel label="Stage">
                  <select value={selected.stage || ""} disabled={!editable} onChange={e => updateBlock(selected.id, { stage: e.target.value })} style={inputStyle} aria-label="Block stage">
                    <option value="">(any stage)</option>
                    {catalog.stages.map(st => <option key={st.key} value={st.key}>{st.label} · {st.name}</option>)}
                  </select>
                </InspectorLabel>
              )}

              {selected.type === "agent" && (
                <InspectorLabel label="AI agent">
                  <select value={selected.agent_id || ""} disabled={!editable} onChange={e => changeAgent(e.target.value)} style={inputStyle} aria-label="Block agent">
                    {!selectedAgent && <option value="">Select agent…</option>}
                    {agents.filter(a => a.status !== "archived" || a.id === selected.agent_id).map(a => (
                      <option key={a.id} value={a.id}>{a.name} · {a.status} · {a.autonomy}</option>
                    ))}
                  </select>
                </InspectorLabel>
              )}

              {selected.type === "team" && (
                <InspectorLabel label="AI team">
                  <select value={selected.team_id || ""} disabled={!editable} onChange={e => changeTeam(e.target.value)} style={inputStyle} aria-label="Block team">
                    {!selectedTeam && <option value="">Select team…</option>}
                    {teams.filter(t => t.status !== "archived" || t.id === selected.team_id).map(t => (
                      <option key={t.id} value={t.id}>{t.name} · {t.status} · {t.orchestration_mode}</option>
                    ))}
                  </select>
                </InspectorLabel>
              )}

              {selected.type === "gate" ? (
                <div style={{ fontSize: 10, color: "var(--text-muted)", lineHeight: 1.45 }}>
                  Approval gates always require human review. Remove this block or use an agent/team block with a custom Human approval setting instead.
                </div>
              ) : (
                <>
                  <InspectorLabel label="Human approval">
                    <select
                      value={selected.approval_gate ? "require" : "auto"}
                      disabled={!editable}
                      onChange={e => updateBlock(selected.id, { approval_gate: e.target.value === "require" })}
                      style={inputStyle}
                      aria-label="Human approval"
                    >
                      <option value="require">Require review</option>
                      <option value="auto">May skip review</option>
                    </select>
                  </InspectorLabel>
                  <div style={{ fontSize: 9, color: "var(--text-muted)", lineHeight: 1.45 }}>
                    Effective now: <strong style={{ color: effectiveReview ? "var(--text-primary)" : "var(--accent)" }}>
                      {effectiveReview ? "Review required" : "May skip review"}
                    </strong>. {effectiveReason}
                  </div>
                </>
              )}

              <InspectorLabel label="On failure">
                <select value={selected.on_failure || "stop"} disabled={!editable} onChange={e => updateBlock(selected.id, { on_failure: e.target.value })} style={inputStyle} aria-label="On failure">
                  {catalog.on_failure_modes.map(mode => <option key={mode} value={mode}>{mode}</option>)}
                </select>
              </InspectorLabel>

              <InspectorLabel label="Note">
                <textarea
                  value={selected.note || ""}
                  disabled={!editable}
                  rows={3}
                  maxLength={300}
                  onChange={e => updateBlock(selected.id, { note: e.target.value })}
                  placeholder="Why this block exists (optional)."
                  style={{ ...inputStyle, resize: "vertical", minHeight: 50, lineHeight: 1.45 }}
                  aria-label="Block note"
                />
              </InspectorLabel>

              <InspectorLabel label="Next block in sequence">
                <select
                  value={nextBlock?.id || ""}
                  disabled={!editable || blocks.length < 2}
                  onChange={e => connectToNext(selected.id, e.target.value)}
                  style={inputStyle}
                  aria-label="Next block in sequence"
                >
                  <option value="">End of workflow</option>
                  {blocks.filter(b => b.id !== selected.id).map(b => (
                    <option key={b.id} value={b.id}>#{blocks.findIndex(x => x.id === b.id) + 1} {b.label || b.type}</option>
                  ))}
                </select>
              </InspectorLabel>
              <div style={{ fontSize: 9, color: "var(--text-muted)", lineHeight: 1.45 }}>
                {selectedIndex >= 0 ? `Position ${selectedIndex + 1} of ${blocks.length}` : "Position —"} in the linear sequence.
                Changing the next block reorders the workflow; save a new version to persist it.
              </div>

              {nextBlock && (
                <div style={{ display: "grid", gap: 4 }}>
                  <div style={{ fontSize: 9, color: "var(--text-muted)", textTransform: "uppercase", letterSpacing: 0.5 }}>Outgoing connection</div>
                  <div style={{ display: "flex", gap: 4, alignItems: "center", fontSize: 10 }}>
                    <span style={{ flex: 1, color: "var(--text-muted)", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                      next → {nextBlock.label || nextBlock.type}
                    </span>
                    <button type="button" onClick={() => connectToNext(selected.id, "")} disabled={!editable} style={miniButton}>Unlink</button>
                  </div>
                </div>
              )}

              {editable && (
                <button
                  type="button"
                  onClick={() => removeBlock(selected.id)}
                  style={{
                    padding: "4px 6px", borderRadius: 0, border: "1px solid #7f1d1d", background: "rgba(127, 29, 29, 0.25)",
                    color: "#fca5a5", cursor: "pointer", fontSize: 11, fontFamily: "inherit",
                  }}
                >
                  Delete block
                </button>
              )}
            </div>
          </div>
        ) : (
          <div style={{ border: "1px dashed var(--border)", borderRadius: 0, padding: 8, fontSize: 10, color: "var(--text-muted)", lineHeight: 1.5 }}>
            Select a block on the canvas (or add one from the library) to edit its label, stage, owner, approval gate,
            note and place in the sequence.
          </div>
        ))}
      </aside>
    </div>
  );
}

function NodeBadge({ children, tone }: { children: React.ReactNode; tone?: string }) {
  const color = tone || "var(--text-muted)";
  return (
    <span style={{
      fontSize: 8, padding: "2px 4px", borderRadius: 0, background: "var(--bg-tertiary)",
      color, border: "1px solid var(--border)", textTransform: "uppercase", letterSpacing: "0.03em",
      fontFamily: "var(--font-mono)", whiteSpace: "nowrap", maxWidth: "100%", overflow: "hidden", textOverflow: "ellipsis",
    }}>{children}</span>
  );
}

function InspectorLabel({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label style={{ display: "grid", gap: 3, fontSize: 10, color: "var(--text-muted)", textTransform: "uppercase", letterSpacing: 0.5 }}>
      {label}
      {children}
    </label>
  );
}

const toolbarStyle: CSSProperties = {
  display: "flex", gap: 8, flexWrap: "wrap", alignItems: "center",
  padding: "6px 7px", border: "1px solid var(--border)", borderRadius: 0, background: "var(--bg-primary)",
};
const toolbarGroup: CSSProperties = { display: "flex", gap: 4, alignItems: "center" };
const toolbarLabel: CSSProperties = { fontSize: 9, color: "var(--text-muted)", textTransform: "uppercase", letterSpacing: 0.5 };
const toolbarSelect: CSSProperties = {
  padding: "4px 6px", borderRadius: 0, border: "1px solid var(--border)", background: "var(--bg-secondary)",
  color: "var(--text-primary)", fontSize: 11, maxWidth: 230,
};
const sidebarTabsStyle: CSSProperties = {
  display: "flex", gap: 3, padding: 3, border: "1px solid var(--border)", borderRadius: 0, background: "var(--bg-primary)",
};
const sidebarTabStyle = (active: boolean): CSSProperties => ({
  flex: 1, padding: "4px 6px", borderRadius: 0, border: "none", cursor: "pointer", fontSize: 11,
  background: active ? "var(--accent)" : "transparent", color: active ? "#0f1117" : "var(--text-muted)",
  fontWeight: active ? 700 : 500,
});
const inputStyle: CSSProperties = {
  padding: "5px 6px", borderRadius: 0, border: "1px solid var(--border)", background: "var(--bg-secondary)",
  color: "var(--text-primary)", fontSize: 11, fontFamily: "inherit",
};
const smallButton: CSSProperties = {
  padding: "4px 6px", borderRadius: 0, border: "1px solid var(--border)", background: "var(--bg-secondary)",
  color: "var(--text-primary)", cursor: "pointer", fontSize: 10, fontFamily: "inherit",
};
const miniButton: CSSProperties = {
  padding: "2px 4px", borderRadius: 0, border: "1px solid var(--border)", background: "var(--bg-secondary)",
  color: "var(--text-muted)", cursor: "pointer", fontSize: 9, fontFamily: "inherit",
};
const paletteStyle: CSSProperties = {
  display: "flex", flexDirection: "column", gap: 2, padding: "4px 5px", borderRadius: 0,
  border: "1px solid var(--border)", background: "var(--bg-secondary)", cursor: "grab", minHeight: 48,
};
