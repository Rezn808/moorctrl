"use client";

export function Panel({ title, subtitle, right, children }: {
  title: string;
  subtitle?: string;
  right?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <section style={{
      border: "1px solid var(--border)", borderRadius: 10,
      background: "var(--bg-secondary)", padding: 14, marginBottom: 16,
    }}>
      <div style={{ display: "flex", justifyContent: "space-between", gap: 12, marginBottom: 10, alignItems: "flex-start", flexWrap: "wrap" }}>
        <div style={{ minWidth: 0 }}>
          <h3 style={{ fontSize: 14, fontWeight: 700, margin: 0 }}>{title}</h3>
          {subtitle && <p style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 3, marginBottom: 0, lineHeight: 1.5 }}>{subtitle}</p>}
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
  return (
    <div style={{
      border: "1px solid var(--border)", borderRadius: 8, padding: 10,
      background: "var(--bg-tertiary, var(--bg-primary))",
    }}>
      <div style={{ fontSize: 11, color: "var(--text-muted)" }}>{label}</div>
      <div style={{ fontSize: 22, fontWeight: 700, color: tone }}>{value}</div>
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
  return <span style={{ color: statusTone(value), fontWeight: 600 }}>{value}</span>;
}

export function Empty({ children }: { children: React.ReactNode }) {
  return <p style={{ color: "var(--text-muted)", fontSize: 12, margin: "8px 0" }}>{children}</p>;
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
      margin: 0, padding: 8, borderRadius: 6, background: "var(--bg-primary)",
      border: "1px solid var(--border)", fontSize: 11, overflowX: "auto",
      whiteSpace: "pre-wrap", wordBreak: "break-word", maxHeight: 260,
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
