"use client";

import type { ButtonHTMLAttributes, CSSProperties, InputHTMLAttributes, ReactNode, SelectHTMLAttributes, TextareaHTMLAttributes } from "react";
import type { ControlPlaneAIPermission } from "@/lib/api";

export const inputStyle: CSSProperties = {
  width: "100%", padding: "7px 9px", borderRadius: 7, border: "1px solid var(--border)",
  background: "var(--bg-primary)", color: "var(--text-primary)", fontSize: 12, fontFamily: "inherit",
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
      display: "inline-flex", alignItems: "center", gap: 4, padding: "2px 7px", borderRadius: 999,
      fontSize: 10, fontWeight: 600, lineHeight: 1.4, color, whiteSpace: "nowrap",
      border: `1px solid ${outline ? color : "transparent"}`,
      background: color.startsWith("#") ? `${color}1f` : "var(--bg-tertiary, var(--bg-primary))",
    }}>{children}</span>
  );
}

export function Field({ label, hint, children, required }: {
  label?: string; hint?: ReactNode; children: ReactNode; required?: boolean;
}) {
  return (
    <label style={{ display: "grid", gap: 4, fontSize: 11 }}>
      {label && (
        <span style={{ color: "var(--text-secondary)", fontWeight: 600 }}>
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
    primary: { background: "var(--accent)", color: "#fff", border: "1px solid var(--accent)" },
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
        display: "inline-flex", alignItems: "center", gap: 5, padding: "6px 10px", borderRadius: 7,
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
      color, border: `1px solid ${border}`, background: "var(--bg-primary)", borderRadius: 8,
      padding: "8px 10px", fontSize: 12, marginBottom: 10, whiteSpace: "pre-wrap", lineHeight: 1.5,
    }}>{children}</div>
  );
}

export function InlineNote({ children }: { children: ReactNode }) {
  return <p style={{ fontSize: 11, color: "var(--text-muted)", lineHeight: 1.5, margin: 0 }}>{children}</p>;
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
    <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(250px, 1fr))", gap: 8 }}>
      {groups.map(group => (
        <div key={group} style={{ border: "1px solid var(--border)", borderRadius: 8, padding: 9, background: "var(--bg-primary)" }}>
          <div style={{ fontSize: 10, textTransform: "uppercase", letterSpacing: 0.5, color: "var(--text-muted)", marginBottom: 6 }}>{group}</div>
          <div style={{ display: "grid", gap: 6 }}>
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
      display: "inline-flex", alignItems: "center", gap: 5, padding: "4px 8px", borderRadius: 999,
      border: `1px solid ${checked ? "var(--accent)" : "var(--border)"}`,
      background: checked ? "var(--bg-tertiary, var(--bg-primary))" : "transparent",
      fontSize: 11, cursor: disabled ? "not-allowed" : "pointer", opacity: disabled ? 0.6 : 1,
    }}>
      <input type="checkbox" checked={checked} disabled={disabled} onChange={onChange} style={{ accentColor: "var(--accent)", margin: 0 }} />
      {children}
    </label>
  );
}

export function Toolbar({ children }: { children: ReactNode }) {
  return <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center" }}>{children}</div>;
}

export function FormGrid({ children, cols = 2 }: { children: ReactNode; cols?: number }) {
  return <div style={{ display: "grid", gridTemplateColumns: `repeat(auto-fit, minmax(${cols === 1 ? 320 : 220}px, 1fr))`, gap: 10 }}>{children}</div>;
}
