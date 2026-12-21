"use client";

import type { AgentTraceSpan, ControlPlaneStage } from "@/lib/api";
import { Empty, Status, fmtCost, fmtDuration } from "@/components/ui";
import { Badge } from "@/components/control-plane/shared";

export function JsonMini({ value, max = 600 }: { value: unknown; max?: number }) {
  let text = "";
  try { text = typeof value === "string" ? value : JSON.stringify(value); } catch { text = String(value); }
  if (text.length > max) text = text.slice(0, max) + "…";
  return <pre style={{ margin: 0, padding: "5px 6px", borderRadius: 0, background: "var(--tint-neutral)", border: "none", borderLeft: "1px solid var(--border)", fontSize: 10, overflowX: "auto", maxHeight: 140, whiteSpace: "pre-wrap", wordBreak: "break-word" }}>{text || "—"}</pre>;
}

export function TraceStageStrip({ stages, spans, selectedStage, onSelectStage }: {
  stages: ControlPlaneStage[];
  spans: AgentTraceSpan[];
  selectedStage: string;
  onSelectStage: (key: string) => void;
}) {
  return (
    <div style={{ display: "flex", gap: 4, overflowX: "auto", paddingBottom: 3 }}>
      {stages.map(stage => {
        const matched = spans.filter(s => stage.span_match.includes(s.stage));
        const failed = matched.some(s => s.status === "failed");
        const running = matched.some(s => s.status === "running");
        const status = failed ? "failed" : running ? "running" : matched.length ? "succeeded" : "skipped";
        const duration = matched.reduce((sum, s) => sum + s.duration_ms, 0);
        const tokens = matched.reduce((sum, s) => sum + s.tokens_in + s.tokens_out, 0);
        const cost = matched.reduce((sum, s) => sum + Number(s.cost_usd || 0), 0);
        return (
          <button key={stage.key} type="button" onClick={() => onSelectStage(stage.key)} style={{
            minWidth: 122, padding: "6px 7px", borderRadius: 0, textAlign: "left", cursor: "pointer",
            border: `1px solid ${selectedStage === stage.key ? "var(--accent)" : "var(--border)"}`,
            background: selectedStage === stage.key ? "rgba(138,180,248,0.10)" : "var(--tint-neutral)",
            color: "var(--text-primary)",
          }}>
            <div style={{ fontFamily: "var(--font-mono)", fontSize: 8.5, letterSpacing: "0.08em", textTransform: "uppercase", color: "var(--text-muted)" }}>{stage.label}</div>
            <div style={{ marginTop: 4 }}><Status value={status} /></div>
            <div style={{ fontSize: 9, color: "var(--text-muted)", marginTop: 4 }}>
              {matched.length ? `${fmtDuration(duration)} · ${tokens} tok` : "no spans"}
            </div>
            <div style={{ fontSize: 9, color: "var(--text-muted)" }}>{cost ? fmtCost(cost) : "no cost"}</div>
          </button>
        );
      })}
    </div>
  );
}

export function StageDetail({ stage, spans }: { stage?: ControlPlaneStage; spans: AgentTraceSpan[] }) {
  if (!stage) return null;
  const matched = spans.filter(s => stage.span_match.includes(s.stage));
  return (
    <div className="cell-box">
      <div style={{ display: "flex", gap: 8, alignItems: "center", marginBottom: 4, flexWrap: "wrap" }}>
        <strong style={{ fontSize: 12 }}>{stage.label} · {stage.name}</strong>
        <span style={{ fontSize: 10, color: "var(--text-muted)" }}>{matched.length} span{matched.length === 1 ? "" : "s"}</span>
        <span style={{ fontSize: 10, color: "var(--text-muted)" }}>recorded stages: {stage.span_match.join(", ")}</span>
      </div>
      <div style={{ fontSize: 11, color: "var(--text-muted)", marginBottom: 8, lineHeight: 1.5 }}>{stage.description}</div>
      {matched.length === 0 ? <Empty>No recorded span for this stage in the selected trace. It was skipped or not reached.</Empty> : (
        <div style={{ display: "grid", gap: 8 }}>
          {matched.map(span => (
            <div key={span.id} style={{ borderTop: "1px solid var(--border)", paddingTop: 6 }}>
              <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", fontSize: 11 }}>
                <strong>{span.name}</strong>
                <Status value={span.status} />
                <span style={{ color: "var(--text-muted)" }}>{fmtDuration(span.duration_ms)}</span>
                {span.tool_name && <Badge tone="#94a3b8">tool · {span.tool_name}</Badge>}
                {span.model && <span style={{ color: "var(--text-muted)" }}>{span.model} · {span.prompt_version}</span>}
                {(span.tokens_in > 0 || span.tokens_out > 0) && <span style={{ color: "var(--text-muted)" }}>{span.tokens_in} in / {span.tokens_out} out · {fmtCost(span.cost_usd)}</span>}
              </div>
              {span.error && <div style={{ fontSize: 10, color: "#fca5a5", marginTop: 3 }}>{span.error}</div>}
              <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))", gap: 8, marginTop: 6 }}>
                <div><div style={{ fontSize: 9, color: "var(--text-muted)", marginBottom: 3 }}>Input</div><JsonMini value={span.input} /></div>
                <div><div style={{ fontSize: 9, color: "var(--text-muted)", marginBottom: 3 }}>Output</div><JsonMini value={span.output} /></div>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
