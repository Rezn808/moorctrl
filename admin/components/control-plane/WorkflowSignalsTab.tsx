"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import { adminAPI, WorkflowSignal, WorkflowSignalsConfig } from "@/lib/api";
import { Empty, Status, extractErr } from "@/components/ui";
import { Badge, Btn } from "./shared";
import { Plus, RefreshCw, Save, X } from "lucide-react";

// Signals with recorded telemetry (last 7 days). Planned signals are stored in
// the configuration but shown as "Not instrumented" with a "—" metric.
const INSTRUMENTED_SIGNALS = new Set([
  "inbound_message", "contact_added", "playbook_run", "manual_run", "agent_run", "connected_tool", "web_research",
]);

type Props = {
  workflowId: string;
  config: WorkflowSignalsConfig;
  saved: WorkflowSignalsConfig;
  editable: boolean;
  saving: boolean;
  onChange: (next: WorkflowSignalsConfig) => void;
  onSave: () => void;
};

function signalNote(signal: WorkflowSignal, telemetry: Record<string, number> | null): string {
  if (!INSTRUMENTED_SIGNALS.has(signal.key)) {
    return "Signal-level checks and attribution are not recorded for this source yet. Enabling it saves a planned rule for this workflow instead of silently ignoring the trigger.";
  }
  if (!telemetry) return "Recorded telemetry checks run over the last 7 days for this organization.";
  switch (signal.key) {
    case "inbound_message":
      return "Inbound messages recorded in this organization's conversations during the last 7 days.";
    case "contact_added":
      return "Contacts created in the last 7 days, whether added manually, imported or from a first inbound message.";
    case "playbook_run":
      return "Playbook runs queued in the last 7 days across all triggers.";
    case "manual_run":
      return "Playbook runs started manually in the last 7 days.";
    case "agent_run":
      return "Agent runs recorded in traces during the last 7 days.";
    case "connected_tool":
      return "Trace spans for currently connected custom HTTP and MCP tools in the last 7 days.";
    case "web_research":
      return "Trace spans for search_web and fetch_url in the last 7 days.";
    default:
      return "Signal checks are counted from recorded events in the last 7 days.";
  }
}

function Mini({ label, value }: { label: string; value: string }) {
  return (
    <div style={{ border: "1px solid var(--border)", padding: 6, background: "var(--bg-secondary)" }}>
      <div style={{ fontSize: 10, color: "var(--text-muted)", textTransform: "uppercase", letterSpacing: 0.5 }}>{label}</div>
      <div style={{ fontSize: 15, fontWeight: 600, marginTop: 2 }}>{value}</div>
    </div>
  );
}

function TagInput({ label, values, onChange, placeholder, disabled }: {
  label: string;
  values: string[];
  onChange: (next: string[]) => void;
  placeholder: string;
  disabled: boolean;
}) {
  const [text, setText] = useState("");
  const add = () => {
    const value = text.trim().replace(/,$/, "").trim();
    if (!value || disabled) { setText(""); return; }
    if (value.length > 80 || values.length >= 20) return;
    if (!values.some(v => v.toLowerCase() === value.toLowerCase())) onChange([...values, value]);
    setText("");
  };
  return (
    <div style={{ display: "grid", gap: 5 }}>
      <div style={{ fontSize: 10, color: "var(--text-muted)", textTransform: "uppercase", letterSpacing: 0.5 }}>{label}</div>
      {values.length > 0 && (
        <div style={{ display: "flex", gap: 4, flexWrap: "wrap" }}>
          {values.map(value => (
            <span key={value} style={{
              display: "inline-flex", alignItems: "center", gap: 4, padding: "2px 5px",
              border: "1px solid var(--border)", background: "var(--bg-secondary)", fontSize: 10.5,
            }}>
              {value}
              {!disabled && (
                <button type="button" aria-label={`Remove ${value}`} onClick={() => onChange(values.filter(v => v !== value))}
                  style={{ border: "none", background: "transparent", color: "var(--text-muted)", cursor: "pointer", padding: 0, lineHeight: 1 }}>
                  <X size={10} />
                </button>
              )}
            </span>
          ))}
        </div>
      )}
      {!disabled && (
        <div style={{ display: "flex", gap: 4 }}>
          <input
            value={text}
            onChange={e => setText(e.target.value)}
            onKeyDown={e => { if (e.key === "Enter" || e.key === ",") { e.preventDefault(); add(); } }}
            placeholder={placeholder}
            maxLength={80}
            aria-label="Add tracked source"
            style={{
              flex: 1, padding: "4px 6px", border: "1px solid var(--border)",
              background: "var(--bg-secondary)", color: "var(--text-primary)", fontSize: 11,
            }}
          />
          <button type="button" onClick={add} disabled={!text.trim()} style={smallButton} aria-label="Add tracked source button">
            <Plus size={11} /> Add
          </button>
        </div>
      )}
      <div style={{ fontSize: 9.5, color: "var(--text-muted)", lineHeight: 1.45 }}>
        Up to 20 tracked sources per signal (Enter or comma to add). Sources are labels or filters only and grant no consent or permissions.
      </div>
    </div>
  );
}

export function WorkflowSignalsTab({ workflowId, config, saved, editable, saving, onChange, onSave }: Props) {
  const [selectedKey, setSelectedKey] = useState(config.signals[0]?.key || "");
  const [telemetry, setTelemetry] = useState<Record<string, number> | null>(null);
  const [telemetryError, setTelemetryError] = useState("");
  const [telemetryBusy, setTelemetryBusy] = useState(false);

  const loadTelemetry = useCallback(async () => {
    setTelemetryBusy(true);
    try {
      const r = await adminAPI.getWorkflowSignalTelemetry(workflowId);
      setTelemetry(r.data.telemetry || {});
      setTelemetryError("");
    } catch (e: unknown) {
      setTelemetryError(extractErr(e));
    } finally {
      setTelemetryBusy(false);
    }
  }, [workflowId]);

  useEffect(() => {
    setTelemetry(null);
    void loadTelemetry();
  }, [loadTelemetry]);

  useEffect(() => {
    if (!config.signals.some(s => s.key === selectedKey)) setSelectedKey(config.signals[0]?.key || "");
  }, [config.signals, selectedKey]);

  const grouped = useMemo(() => {
    const map = new Map<string, WorkflowSignal[]>();
    for (const signal of config.signals) {
      const list = map.get(signal.category) || [];
      list.push(signal);
      map.set(signal.category, list);
    }
    return Array.from(map.entries());
  }, [config.signals]);

  const selected = config.signals.find(s => s.key === selectedKey) || config.signals[0] || null;
  const enabled = config.signals.filter(s => s.enabled).length;
  const dirty = JSON.stringify(config) !== JSON.stringify(saved);

  const setQuota = (value: number) => {
    const quota = Math.max(1, Math.min(2000, Math.round(value) || 1));
    onChange({ ...config, daily_quota: quota });
  };
  const setSignal = (key: string, patch: Partial<WorkflowSignal>) => {
    onChange({ ...config, signals: config.signals.map(s => (s.key === key ? { ...s, ...patch } : s)) });
  };

  return (
    <div style={{ display: "grid", gap: 8 }}>
      <div style={{ display: "flex", justifyContent: "space-between", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
        <span style={{ fontSize: 11, color: "var(--text-muted)", lineHeight: 1.5 }}>
          Signals decide which inbound events this workflow listens for. No signal listens unless its underlying
          integration is connected. Instrumented signals show recorded checks from the last 7 days.
        </span>
        <div style={{ display: "flex", gap: 5, alignItems: "center", flexWrap: "wrap" }}>
          {dirty && <Badge tone="#fbbf24">unsaved signals</Badge>}
          {telemetryError && <span style={{ fontSize: 10, color: "#fca5a5" }}>{telemetryError}</span>}
          <button type="button" onClick={() => void loadTelemetry()} disabled={telemetryBusy} style={smallButton} aria-label="Refresh signal checks">
            <RefreshCw size={11} /> {telemetryBusy ? "Checking…" : "Refresh checks"}
          </button>
          <Btn variant="primary" onClick={onSave} disabled={!editable || saving || !dirty}>
            <Save size={12} /> {saving ? "Saving…" : "Save signals"}
          </Btn>
        </div>
      </div>

      <div style={{ display: "flex", justifyContent: "space-between", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
        <div style={{ fontSize: 15, fontWeight: 700 }}>Signals {enabled} of {config.signals.length} on</div>
        <div style={{ fontSize: 11, color: "var(--text-muted)" }}>Signal-level check share is shown only where recorded telemetry exists.</div>
      </div>

      <section style={{ border: "1px solid var(--border)", background: "var(--bg-primary)", padding: 8 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "baseline", gap: 8, flexWrap: "wrap" }}>
          <div>
            <div style={{ fontSize: 10, letterSpacing: 0.6, color: "var(--text-muted)", textTransform: "uppercase" }}>Signal checks a day</div>
            <div style={{ fontSize: 30, fontWeight: 700, lineHeight: 1.2 }}>{config.daily_quota}</div>
          </div>
          <div style={{ fontSize: 11, color: "var(--text-muted)", maxWidth: 360, lineHeight: 1.5 }}>
            Split by results: signals that surface useful events get more checks. This is a planning allocation, not a promise of volume.
          </div>
        </div>
        <input
          type="range" min={1} max={2000} value={config.daily_quota} disabled={!editable}
          onChange={e => setQuota(Number(e.target.value))}
          aria-label="Daily signal checks slider"
          style={{ width: "100%", marginTop: 6, accentColor: "var(--accent)" }}
        />
        <div style={{ display: "flex", gap: 6, alignItems: "center", marginTop: 4, flexWrap: "wrap" }}>
          <input
            type="number" min={1} max={2000} value={config.daily_quota} disabled={!editable}
            onChange={e => setQuota(Number(e.target.value))}
            aria-label="Daily signal checks number"
            style={{
              width: 90, padding: "4px 6px", border: "1px solid var(--border)",
              background: editable ? "var(--bg-secondary)" : "var(--bg-primary)",
              color: "var(--text-primary)", fontSize: 13,
            }}
          />
          <span style={{ fontSize: 11, color: "var(--text-muted)" }}>checks / day</span>
          {!editable && <span style={{ fontSize: 10, color: "var(--text-muted)" }}>· read-only</span>}
        </div>
      </section>

      <div style={{ display: "grid", gridTemplateColumns: "minmax(min(280px, 100%), 1fr) minmax(min(300px, 100%), 1fr)", gap: 8, alignItems: "start" }}>
        <section style={{ border: "1px solid var(--border)", background: "var(--bg-primary)", overflow: "hidden" }}>
          {grouped.map(([category, signals]) => (
            <div key={category}>
              <div style={{
                padding: "5px 7px", background: "var(--bg-secondary)", borderTop: "1px solid var(--border)",
                borderBottom: "1px solid var(--border)", fontSize: 10, letterSpacing: 0.6,
                color: "var(--text-muted)", textTransform: "uppercase",
              }}>{category}</div>
              {signals.map(signal => (
                <div
                  key={signal.key}
                  data-signal-key={signal.key}
                  onClick={() => setSelectedKey(signal.key)}
                  style={{
                    display: "flex", alignItems: "center", gap: 6, padding: "6px 7px",
                    borderBottom: "1px solid var(--border)", cursor: "pointer",
                    background: selected?.key === signal.key ? "var(--bg-tertiary)" : "transparent",
                    color: "var(--text-primary)",
                  }}
                >
                  <input
                    type="checkbox"
                    checked={signal.enabled}
                    disabled={!editable}
                    aria-label={`Enable ${signal.label}`}
                    onChange={e => { e.stopPropagation(); setSignal(signal.key, { enabled: e.target.checked }); }}
                    onClick={e => e.stopPropagation()}
                    style={{ accentColor: "var(--accent)" }}
                  />
                  <span style={{ flex: 1, fontSize: 12 }}>{signal.label}</span>
                  {!INSTRUMENTED_SIGNALS.has(signal.key) && <span style={{ fontSize: 10, color: "#fbbf24" }}>Not instrumented</span>}
                  <span style={{ fontSize: 10.5, color: "var(--text-muted)", whiteSpace: "nowrap" }}>{signal.tracked.length} tracked</span>
                </div>
              ))}
            </div>
          ))}
          {grouped.length === 0 && <Empty>No signals are available for this workflow.</Empty>}
        </section>

        <section style={{ border: "1px solid var(--border)", background: "var(--bg-primary)", padding: 8 }}>
          {!selected ? <Empty>Select a signal to inspect it.</Empty> : (
            <div style={{ display: "grid", gap: 7 }}>
              <div style={{ display: "flex", justifyContent: "space-between", gap: 6, alignItems: "center", flexWrap: "wrap" }}>
                <strong style={{ fontSize: 13 }}>{selected.label}</strong>
                <Status value={selected.enabled ? "active" : "disabled"} />
              </div>
              <p style={{ fontSize: 11.5, color: "var(--text-muted)", lineHeight: 1.55, margin: 0 }}>{selected.description}</p>
              {!INSTRUMENTED_SIGNALS.has(selected.key) && (
                <div style={{
                  border: "1px solid #7c5a12", background: "rgba(251, 191, 36, 0.08)", padding: "6px 7px",
                  fontSize: 11, lineHeight: 1.5, color: "var(--text-secondary)",
                }}>
                  This signal is not implemented by the workflow runtime yet. Enabling it saves a planned rule for this
                  workflow instead of silently ignoring the trigger.
                </div>
              )}
              <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 6 }}>
                <Mini label="Tracked sources" value={String(selected.tracked.length)} />
                <Mini
                  label="Signal checks (7d)"
                  value={telemetry && telemetry[selected.key] !== undefined ? String(telemetry[selected.key]) : "—"}
                />
              </div>
              <TagInput
                label="Tracked accounts / keywords / phrases"
                values={selected.tracked}
                disabled={!editable}
                placeholder="Add source (Enter or comma)"
                onChange={values => setSignal(selected.key, { tracked: values })}
              />
              <p style={{ fontSize: 10.5, color: "var(--text-muted)", lineHeight: 1.5, margin: 0 }}>
                {signalNote(selected, telemetry)}
              </p>
            </div>
          )}
        </section>
      </div>
    </div>
  );
}

const smallButton: React.CSSProperties = {
  display: "inline-flex", alignItems: "center", gap: 3, padding: "4px 6px",
  border: "1px solid var(--border)", background: "var(--bg-secondary)", color: "var(--text-primary)",
  cursor: "pointer", fontSize: 10, fontFamily: "inherit",
};
