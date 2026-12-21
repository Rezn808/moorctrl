"use client";

import type { ButtonHTMLAttributes, CSSProperties, InputHTMLAttributes, ReactNode, SelectHTMLAttributes, TextareaHTMLAttributes } from "react";
import type { ControlPlaneAIPermission } from "@/lib/api";

export const inputStyle: CSSProperties = {
  width: "100%", padding: "5px 7px", borderRadius: 0, border: "1px solid var(--border)",
  background: "var(--bg-primary)", color: "var(--text-primary)", fontSize: 11.5, fontFamily: "inherit",
};

export function riskTone(risk: string): string {
  switch (risk) {
    case "critical": return "#f87171";
    case "high": return "#fb923c";
    case "medium": return "#fbbf24";
    case "low": return "#4ade80";
    default: return "var(--text-muted)";
  }
}

export function statusTone(status: string): string {
  switch (status) {
    case "active": case "published": case "allow": case "satisfied":
      return "#4ade80";
    case "draft": case "running":
      return "#60a5fa";
    case "paused": case "warning":
      return "#fbbf24";
    case "archived": case "disabled": case "deny": case "error":
      return "#f87171";
    default:
      return "var(--text-muted)";
  }
}

export function autonomyLabel(key: string): string {
  switch (key) {
    case "suggest": return "Suggest only";
    case "draft_only": return "Draft only";
    case "execute_with_approval": return "Execute with approval";
    case "execute_auto": return "Execute automatically";
    default: return key || "—";
  }
}

export function autonomyTone(key: string): string {
  switch (key) {
    case "execute_auto": return "#f87171";
    case "execute_with_approval": return "#fb923c";
    case "draft_only": return "#60a5fa";
    default: return "var(--text-muted)";
  }
}

export function Badge({ children, tone, title, outline }: {
  children: ReactNode; tone?: string; title?: string; outline?: boolean;
}) {
  const color = tone || "var(--text-muted)";
  return (
    <span title={title} style={{
      display: "inline-flex", alignItems: "center", gap: 3, padding: "1px 5px", borderRadius: 0,
      fontSize: 9.5, fontWeight: 600, lineHeight: 1.5, color, whiteSpace: "nowrap",
      fontFamily: "var(--font-mono)", letterSpacing: "0.03em",
      border: `1px solid ${outline ? color : color.startsWith("#") ? `${color}59` : "var(--border)"}`,
      background: color.startsWith("#") ? `${color}14` : "var(--bg-secondary)",
    }}>{children}</span>
  );
}

export function Field({ label, hint, children, required }: {
  label?: string; hint?: ReactNode; children: ReactNode; required?: boolean;
}) {
  return (
    <label style={{ display: "grid", gap: 3, fontSize: 11 }}>
      {label && (
        <span style={{ color: "var(--text-muted)", fontFamily: "var(--font-mono)", fontSize: 9.5, letterSpacing: "0.1em", textTransform: "uppercase" }}>
          {label}{required && <span style={{ color: "#fb923c" }}> *</span>}
        </span>
      )}
      {children}
      {hint && <span style={{ color: "var(--text-muted)", fontSize: 10, lineHeight: 1.45 }}>{hint}</span>}
    </label>
  );
}

export function TextInput({ style, ...rest }: InputHTMLAttributes<HTMLInputElement>) {
  return <input {...rest} style={{ ...inputStyle, ...style }} />;
}

export function TextArea({ style, ...rest }: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <textarea {...rest} style={{ ...inputStyle, resize: "vertical", minHeight: 64, lineHeight: 1.5, ...style }} />;
}

export function Select({ style, children, ...rest }: SelectHTMLAttributes<HTMLSelectElement>) {
  return <select {...rest} style={{ ...inputStyle, ...style }}>{children}</select>;
}

type BtnVariant = "primary" | "secondary" | "danger" | "success" | "ghost";
export function Btn({ variant = "secondary", style, ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { variant?: BtnVariant }) {
  const palette: Record<BtnVariant, CSSProperties> = {
    primary: { background: "var(--accent)", color: "#0f1117", border: "1px solid var(--accent)" },
    secondary: { background: "var(--bg-secondary)", color: "var(--text-primary)", border: "1px solid var(--border)" },
    danger: { background: "transparent", color: "var(--danger, #f87171)", border: "1px solid var(--border)" },
    success: { background: "transparent", color: "#4ade80", border: "1px solid var(--border)" },
    ghost: { background: "transparent", color: "var(--text-muted)", border: "1px solid transparent" },
  };
  return (
    <button
      type="button"
      {...rest}
      style={{
        display: "inline-flex", alignItems: "center", gap: 4, padding: "5px 8px", borderRadius: 0,
        fontSize: 11, fontWeight: 600, cursor: rest.disabled ? "not-allowed" : "pointer",
        opacity: rest.disabled ? 0.55 : 1, fontFamily: "inherit", whiteSpace: "nowrap",
        ...palette[variant], ...style,
      }}
    />
  );
}

export function Notice({ tone = "error", children }: { tone?: "error" | "success" | "warning" | "info"; children: ReactNode }) {
  const color = tone === "error" ? "#fca5a5" : tone === "success" ? "#4ade80" : tone === "warning" ? "#fbbf24" : "var(--text-secondary)";
  const border = tone === "error" ? "#f8717155" : tone === "success" ? "#4ade8055" : tone === "warning" ? "#fbbf2455" : "var(--border)";
  return (
    <div style={{
      color, border: `1px solid ${border}`, background: "var(--tint-neutral)", borderRadius: 0,
      borderLeft: `2px solid ${border}`, padding: "6px 8px", fontSize: 11.5, marginBottom: 8, whiteSpace: "pre-wrap", lineHeight: 1.45,
    }}>{children}</div>
  );
}

export function InlineNote({ children }: { children: ReactNode }) {
  return <p style={{ fontSize: 11, color: "var(--text-muted)", lineHeight: 1.45, margin: 0 }}>{children}</p>;
}

export function permissionTitle(perm?: ControlPlaneAIPermission): string {
  if (!perm) return "Unknown AI permission";
  return `${perm.key} · ${perm.description}${perm.requires.length ? ` · requires operator tab: ${perm.requires.join(" or ")}` : ""}`;
}

export function PermissionChips({ keys, catalog, max }: {
  keys: string[]; catalog: ControlPlaneAIPermission[]; max?: number;
}) {
  if (!keys || keys.length === 0) return <span style={{ fontSize: 10, color: "var(--text-muted)" }}>none</span>;
  const byKey = new Map(catalog.map(p => [p.key, p]));
  const shown = max ? keys.slice(0, max) : keys;
  return (
    <span style={{ display: "inline-flex", flexWrap: "wrap", gap: 4 }}>
      {shown.map(key => {
        const perm = byKey.get(key);
        return (
          <Badge key={key} tone={perm ? riskTone(perm.risk) : "#f87171"} title={permissionTitle(perm)}>
            {perm ? perm.label : key}{perm?.external ? " · external" : ""}
          </Badge>
        );
      })}
      {max && keys.length > max && <Badge>+{keys.length - max} more</Badge>}
    </span>
  );
}

export function PermissionPicker({ permissions, selected, onToggle, grantable, disabled }: {
  permissions: ControlPlaneAIPermission[];
  selected: string[];
  onToggle: (key: string) => void;
  grantable?: string[]; // undefined = everything grantable
  disabled?: boolean;
}) {
  const groups: string[] = [];
  for (const perm of permissions) if (!groups.includes(perm.group)) groups.push(perm.group);
  const allowed = grantable ? new Set(grantable) : null;
  const chosen = new Set(selected);
  return (
    <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(250px, 1fr))", gap: 6 }}>
      {groups.map(group => (
        <div key={group} style={{ border: "1px solid var(--border)", borderRadius: 0, padding: "6px 8px", background: "var(--tint-neutral)" }}>
          <div className="kv-label" style={{ marginBottom: 5 }}>{group}</div>
          <div style={{ display: "grid", gap: 4 }}>
            {permissions.filter(p => p.group === group).map(perm => {
              const canGrant = !allowed || allowed.has(perm.key);
              const locked = disabled || !canGrant;
              return (
                <label key={perm.key} title={permissionTitle(perm)} style={{
                  display: "flex", alignItems: "flex-start", gap: 6, fontSize: 11, cursor: locked ? "not-allowed" : "pointer",
                  opacity: locked ? 0.6 : 1, lineHeight: 1.35,
                }}>
                  <input
                    type="checkbox" checked={chosen.has(perm.key)} disabled={locked}
                    onChange={() => onToggle(perm.key)} style={{ marginTop: 2, accentColor: "var(--accent)" }}
                  />
                  <span style={{ flex: 1 }}>
                    <span style={{ fontWeight: 600 }}>{perm.label}</span>{" "}
                    <Badge tone={riskTone(perm.risk)}>{perm.risk}</Badge>
                    {perm.external && <Badge tone="#c084fc">external</Badge>}
                    <span style={{ display: "block", fontSize: 10, color: "var(--text-muted)" }}>
                      {perm.description}
                      {!canGrant && ` · requires operator tab: ${perm.requires.join(" or ")}`}
                    </span>
                  </span>
                </label>
              );
            })}
          </div>
        </div>
      ))}
    </div>
  );
}

export function CheckChip({ checked, onChange, children, title, disabled }: {
  checked: boolean; onChange: () => void; children: ReactNode; title?: string; disabled?: boolean;
}) {
  return (
    <label title={title} style={{
      display: "inline-flex", alignItems: "center", gap: 4, padding: "3px 6px", borderRadius: 0,
      border: `1px solid ${checked ? "var(--accent)" : "var(--border)"}`,
      background: checked ? "var(--tint-neutral-strong)" : "transparent",
      fontSize: 10.5, cursor: disabled ? "not-allowed" : "pointer", opacity: disabled ? 0.6 : 1,
    }}>
      <input type="checkbox" checked={checked} disabled={disabled} onChange={onChange} style={{ accentColor: "var(--accent)", margin: 0 }} />
      {children}
    </label>
  );
}

export function Toolbar({ children }: { children: ReactNode }) {
  return <div style={{ display: "flex", gap: 5, flexWrap: "wrap", alignItems: "center" }}>{children}</div>;
}

export function FormGrid({ children, cols = 2 }: { children: ReactNode; cols?: number }) {
  return <div style={{ display: "grid", gridTemplateColumns: `repeat(auto-fit, minmax(${cols === 1 ? 320 : 200}px, 1fr))`, gap: 8 }}>{children}</div>;
}
