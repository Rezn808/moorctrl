"use client";

import type { ReactNode } from "react";

export function Panel({ title, subtitle, right, children, tint }: {
  title: string;
  subtitle?: string;
  right?: ReactNode;
  children: ReactNode;
  tint?: "accent";
}) {
  return (
    <section
      className={`hairline-panel${tint ? " hairline-panel-accent" : ""}`}
    >
      <div style={{ display: "flex", justifyContent: "space-between", gap: 8, marginBottom: 6, alignItems: "flex-start", flexWrap: "wrap" }}>
        <div style={{ minWidth: 0 }}>
          <h3 className="panel-title">{title}</h3>
          {subtitle && <p style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 2, lineHeight: 1.45 }}>{subtitle}</p>}
        </div>
        {right}
      </div>
      {children}
    </section>
  );
}

export function Stat({ label, value, tone, sub }: {
  label: string; value: string | number; tone?: string; sub?: string;
}) {
  const longText = typeof value === "string" && value.length > 9;
  return (
    <div className="stat-cell">
      <div className="kv-label" style={{ marginBottom: 2 }}>{label}</div>
      <div className="stat-value" style={{ color: tone, fontSize: longText ? 14 : undefined, wordBreak: longText ? "break-word" : undefined, lineHeight: longText ? 1.3 : undefined }}>{value}</div>
      {sub && <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 2, lineHeight: 1.4 }}>{sub}</div>}
    </div>
  );
}

export function statusTone(status: string) {
  switch (status) {
    case "succeeded":
    case "active":
    case "published":
      return "var(--success, #4ade80)";
    case "failed":
    case "archived":
    case "disabled":
      return "var(--danger, #f87171)";
    case "running":
    case "paused":
      return "var(--warning, #fbbf24)";
    default:
      return "var(--text-muted)";
  }
}

export function Status({ value }: { value: string }) {
  return (
    <span style={{
      color: statusTone(value), fontWeight: 600,
      fontFamily: "var(--font-mono)", fontSize: 10, textTransform: "uppercase", letterSpacing: "0.08em",
    }}>{value}</span>
  );
}

export function Empty({ children }: { children: ReactNode }) {
  return <p style={{ color: "var(--text-muted)", fontSize: 11, margin: 0, padding: "6px 0", lineHeight: 1.5 }}>{children}</p>;
}

export function JsonBlock({ value, max = 6000 }: { value: unknown; max?: number }) {
  if (value === null || value === undefined || value === "") {
    return <span style={{ color: "var(--text-muted)" }}>—</span>;
  }
  let text = "";
  try {
    text = typeof value === "string" ? value : JSON.stringify(value, null, 2);
  } catch {
    text = String(value);
  }
  if (text.length > max) text = text.slice(0, max) + "\n…";
  return (
    <pre style={{
      margin: 0, padding: "6px 8px", borderRadius: 0, background: "var(--tint-neutral)",
      border: "none", borderLeft: "1px solid var(--border)", fontSize: 10.5,
      overflowX: "auto", whiteSpace: "pre-wrap", wordBreak: "break-word", maxHeight: 260,
    }}>{text}</pre>
  );
}

export function fmtDate(value?: string | null) {
  if (!value) return "—";
  const d = new Date(value);
  return isNaN(d.getTime()) ? "—" : d.toLocaleString();
}

export function fmtDuration(ms?: number) {
  if (!ms) return "0ms";
  if (ms < 1000) return `${ms}ms`;
  return `${(ms / 1000).toFixed(2)}s`;
}

export function fmtCost(value?: string | number) {
  return `$${Number(value || 0).toFixed(6)}`;
}

export function fmtEpoch(value?: string | null) {
  if (!value) return "—";
  const d = new Date(value);
  return d.getTime() < 86400000 ? "—" : d.toLocaleString();
}

export function extractErr(e: unknown): string {
  if (typeof e === "object" && e !== null && "response" in e) {
    const r = (e as { response?: { data?: { error?: string; message?: string } } }).response;
    return r?.data?.error || r?.data?.message || "Request failed";
  }
  return e instanceof Error ? e.message : "Request failed";
}
