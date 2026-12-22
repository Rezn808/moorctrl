"use client";

import Link from "next/link";
import { useCallback, useEffect, useMemo, useState } from "react";
import {
  adminAPI, Contact, Playbook, PlaybookRun, PlaybookSetupStatus, PlaybookStep, PlaybookTemplate,
} from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Empty, Panel, extractErr, fmtDate } from "@/components/ui";
import { Badge, Btn, Select, Toolbar } from "@/components/control-plane/shared";
import { Bot, Clock, MessageSquare, Play, Plus, Power, RefreshCw, Trash2, Zap } from "lucide-react";

function triggerLabel(pb: Playbook): string {
  const kw = pb.trigger_config?.keyword;
  switch (pb.trigger_type) {
    case "inbound_message": return `Inbound message${kw ? ` · contains “${kw}”` : " · any message"}`;
    case "contact_added": return "Contact added";
    default: return "Manual run";
  }
}

function formatWait(seconds: number): string {
  if (seconds < 60) return `${seconds}s`;
  if (seconds < 3600) return `${Math.round(seconds / 60)}m`;
  if (seconds < 86400) return `${Math.round(seconds / 3600)}h`;
  return `${Math.round(seconds / 86400)}d`;
}

function stepChip(step: PlaybookStep, agentNames: Map<string, string>): string {
  switch (step.type) {
    case "agent": return `Agent · ${agentNames.get(step.agent_id || "") || "unknown agent"}`;
    case "send_message": {
      const preview = (step.body || "").replace(/\s+/g, " ").slice(0, 46) + ((step.body || "").length > 46 ? "…" : "");
      return `Message · ${preview}${step.approval_required === false ? " (auto-send)" : " (approval)"}`;
    }
    case "wait": return `Wait · ${formatWait(step.seconds || 0)}`;
    default: return step.type;
  }
}

function runTone(status: string): string {
  switch (status) {
    case "succeeded": return "#4ade80";
    case "waiting": case "queued": return "#fbbf24";
    case "running": return "#60a5fa";
    case "failed": case "cancelled": return "#f87171";
    default: return "#94a3b8";
  }
}

function verticalTone(vertical: string): string {
  switch (vertical) {
    case "hotel": return "#fb923c";
    case "airbnb": return "#f472b6";
    case "shopify": return "#4ade80";
    default: return "#94a3b8";
  }
}

export function PlaybooksPage() {
  const { overview, notify, reload } = useConsole();
  const canMutate = overview.operator.can_mutate;

  const [templates, setTemplates] = useState<PlaybookTemplate[]>([]);
  const [setup, setSetup] = useState<PlaybookSetupStatus | null>(null);
  const [playbooks, setPlaybooks] = useState<Playbook[]>([]);
  const [runs, setRuns] = useState<PlaybookRun[]>([]);
  const [contacts, setContacts] = useState<Contact[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");
  const [contactPick, setContactPick] = useState<Record<string, string>>({});

  const agentNames = useMemo(() => {
    const m = new Map<string, string>();
    for (const a of overview.agents) m.set(a.id, a.name);
    return m;
  }, [overview.agents]);

  const load = useCallback(async (spin = false) => {
    if (spin) setRefreshing(true);
    try {
      const [tplRes, pbRes, runRes, contactRes] = await Promise.all([
        adminAPI.listPlaybookTemplates(),
        adminAPI.listPlaybooks(),
        adminAPI.listPlaybookRuns("", 40),
        adminAPI.listContacts("", 500),
      ]);
      setTemplates(tplRes.data.templates || []);
      setSetup(tplRes.data.setup);
      setPlaybooks(pbRes.data.playbooks || []);
      setRuns(runRes.data.runs || []);
      setContacts((contactRes.data.contacts || []).filter(c => c.consent_status === "subscribed" && c.is_active));
      setError("");
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  const loadRuns = useCallback(async () => {
    try {
      const r = await adminAPI.listPlaybookRuns("", 40);
      setRuns(r.data.runs || []);
    } catch { /* keep last known */ }
  }, []);

  useEffect(() => { void load(); }, [load]);
  useEffect(() => {
    const id = setInterval(() => void loadRuns(), 5000);
    return () => clearInterval(id);
  }, [loadRuns]);

  const install = async (keys: string[], label: string) => {
    setBusy(`install:${label}`); setError("");
    try {
      const r = await adminAPI.installPlaybookTemplates(keys);
      const n = (r.data.installed || []).length;
      notify(n > 0 ? `Installed ${n} starter playbook${n === 1 ? "" : "s"}.` : "Those templates are already installed.");
      await load();
      // Template installs create agents; refresh the control-plane overview so
      // agent names and counts update without a page reload.
      await reload();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const toggleStatus = async (pb: Playbook) => {
    setBusy(`${pb.id}:status`); setError("");
    try {
      const next = pb.status === "active" ? "paused" : "active";
      await adminAPI.updatePlaybook(pb.id, { status: next });
      notify(`${pb.name} is now ${next}.`);
      await load();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const runNow = async (pb: Playbook) => {
    const contactID = contactPick[pb.id] || "";
    if (!contactID) { setError("Choose a contact before running the playbook."); return; }
    setBusy(`${pb.id}:run`); setError("");
    try {
      await adminAPI.runPlaybook(pb.id, contactID);
      const c = contacts.find(x => x.id === contactID);
      notify(`Playbook “${pb.name}” queued for ${c?.name || c?.phone || "contact"}. Watch the run below; sends that need approval appear in Approvals.`);
      await load();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const remove = async (pb: Playbook) => {
    if (!window.confirm(`Delete playbook “${pb.name}”? Its run history is kept.`)) return;
    setBusy(`${pb.id}:delete`); setError("");
    try {
      await adminAPI.deletePlaybook(pb.id);
      notify(`Playbook “${pb.name}” deleted.`);
      await load();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const missingTemplates = templates.filter(t => !t.installed);
  const latestRunByPlaybook = useMemo(() => {
    const m = new Map<string, PlaybookRun>();
    for (const r of runs) if (r.playbook_id && !m.has(r.playbook_id)) m.set(r.playbook_id, r);
    return m;
  }, [runs]);
  const activeCount = playbooks.filter(p => p.status === "active").length;

  return (
    <div>
      <PageHeader
        icon={<Zap size={19} />}
        title="Playbooks"
        subtitle="Executable messaging sequences. Triggers start a run (an inbound SMS / iMessage, a new contact or a manual run), then steps run in order: ask an agent to draft a reply, send a templated message, or wait before the next step. Every message still passes consent, channel and approval guardrails."
        badge={<Badge tone="#60a5fa">{playbooks.length} playbook{playbooks.length === 1 ? "" : "s"} · {activeCount} active</Badge>}
        onRefresh={() => load(true)}
        refreshing={refreshing}
      />
      {error && <div style={{ color: "#fca5a5", fontSize: 11.5, marginBottom: 8 }}>{error}</div>}
      {!canMutate && (
        <div style={{ marginBottom: 8 }}>
          <div className="cell-box" style={{ fontSize: 11, color: "var(--text-muted)" }}>
            Read-only: installing, changing or running playbooks requires the Agent Operations console permission.
          </div>
        </div>
      )}

      {missingTemplates.length > 0 && (
        <Panel
          title="Starter templates"
          subtitle="Install ready-made playbooks and their agents for hotels, Airbnb hosts and Shopify-style fulfilment. Templates are idempotent — installing again skips what already exists."
          right={canMutate ? (
            <Toolbar>
              <Btn variant="primary" onClick={() => void install([], "all")} disabled={busy !== ""}>
                <Plus size={12} /> {busy === "install:all" ? "Installing…" : "Install all templates"}
              </Btn>
            </Toolbar>
          ) : undefined}
        >
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(280px, 1fr))", gap: 8 }}>
            {templates.map(tpl => (
              <div key={tpl.key} className="cell-box" style={{ borderLeft: `2px solid ${verticalTone(tpl.vertical)}` }}>
                <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginBottom: 4 }}>
                  <strong style={{ fontSize: 12.5 }}>{tpl.name}</strong>
                  <Badge tone={verticalTone(tpl.vertical)}>{tpl.vertical || "general"}</Badge>
                  {tpl.installed && <Badge tone="#4ade80">installed</Badge>}
                </div>
                <p style={{ fontSize: 10.5, color: "var(--text-muted)", lineHeight: 1.5, margin: "0 0 6px" }}>{tpl.description}</p>
                <div style={{ fontSize: 10, color: "var(--text-muted)", lineHeight: 1.55 }}>
                  <div><strong style={{ color: "var(--text-secondary)" }}>Trigger</strong> · {tpl.trigger_type === "inbound_message" ? "Inbound SMS / iMessage" : tpl.trigger_type === "contact_added" ? "Contact added" : "Manual run"}</div>
                  {tpl.agents.length > 0 && <div><strong style={{ color: "var(--text-secondary)" }}>Agents</strong> · {tpl.agents.join(", ")}</div>}
                  <div><strong style={{ color: "var(--text-secondary)" }}>Steps</strong> · {tpl.steps.map((s, i) => `${i + 1}. ${s}`).join(" → ")}</div>
                </div>
                {canMutate && !tpl.installed && (
                  <div style={{ marginTop: 7 }}>
                    <Btn variant="primary" onClick={() => void install([tpl.key], tpl.key)} disabled={busy !== ""}>
                      <Plus size={12} /> {busy === `install:${tpl.key}` ? "Installing…" : "Install template"}
                    </Btn>
                  </div>
                )}
              </div>
            ))}
          </div>
        </Panel>
      )}

      <Panel
        title="Playbooks"
        subtitle="Active playbooks start automatically on their trigger (inbound messages only when the contact is subscribed and the conversation's automation is not paused). Manual playbooks run when you choose a contact here or from the API."
        right={<Badge tone={activeCount > 0 ? "#4ade80" : "#94a3b8"}>{activeCount} active</Badge>}
      >
        {loading && playbooks.length === 0 ? <Empty>Loading playbooks…</Empty> : playbooks.length === 0 ? (
          <Empty>
            No playbooks yet. Install a starter template above, or create one through the API. You can also connect your channel and add contacts from <Link href="/onboarding" className="soft-link">Get started</Link>.
          </Empty>
        ) : (
          <div style={{ display: "grid", gap: 8 }}>
            {playbooks.map(pb => {
              const latest = latestRunByPlaybook.get(pb.id);
              const steps = pb.steps || [];
              const pick = contactPick[pb.id] || "";
              return (
                <div key={pb.id} className="cell-box" style={{ borderLeft: `2px solid ${pb.status === "active" ? "#4ade80" : "#94a3b8"}`, padding: "8px 10px" }}>
                  <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginBottom: 4 }}>
                    <strong style={{ fontSize: 12.5 }}>{pb.name}</strong>
                    <Badge tone={pb.status === "active" ? "#4ade80" : "#94a3b8"}>{pb.status}</Badge>
                    {pb.vertical && <Badge tone={verticalTone(pb.vertical)}>{pb.vertical}</Badge>}
                    <Badge tone="#a78bfa">{triggerLabel(pb)}</Badge>
                    <span style={{ fontSize: 10, color: "var(--text-muted)", fontFamily: "var(--font-mono)" }}>{pb.key}</span>
                    <span style={{ flex: 1 }} />
                    {latest && (
                      <span style={{ fontSize: 10, color: "var(--text-muted)" }}>
                        last run: <Badge tone={runTone(latest.status)}>{latest.status}</Badge>
                      </span>
                    )}
                    {canMutate && (
                      <Btn onClick={() => void toggleStatus(pb)} disabled={busy !== ""} title={pb.status === "active" ? "Pause this playbook" : "Activate this playbook"}>
                        <Power size={12} /> {busy === `${pb.id}:status` ? "Saving…" : pb.status === "active" ? "Pause" : "Activate"}
                      </Btn>
                    )}
                    {canMutate && (
                      <Btn variant="danger" onClick={() => void remove(pb)} disabled={busy !== ""} title="Delete playbook">
                        <Trash2 size={12} />
                      </Btn>
                    )}
                  </div>
                  {pb.description && <p style={{ fontSize: 10.5, color: "var(--text-muted)", lineHeight: 1.5, margin: "0 0 6px" }}>{pb.description}</p>}
                  <div style={{ display: "grid", gap: 3, marginBottom: 7 }}>
                    {steps.map((step, i) => (
                      <div key={step.id || i} style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", fontSize: 10.5, borderTop: i === 0 ? "none" : "1px solid var(--border)", paddingTop: i === 0 ? 0 : 3 }}>
                        <span style={{ fontFamily: "var(--font-mono)", fontSize: 9, color: "var(--text-muted)", width: 14 }}>{i + 1}</span>
                        {step.type === "agent" && <Bot size={11} style={{ color: "#a78bfa" }} />}
                        {step.type === "send_message" && <MessageSquare size={11} style={{ color: "#60a5fa" }} />}
                        {step.type === "wait" && <Clock size={11} style={{ color: "#fbbf24" }} />}
                        <span style={{ color: "var(--text-secondary)" }}>{stepChip(step, agentNames)}</span>
                        {step.label && <span style={{ color: "var(--text-muted)", fontSize: 9.5 }}>· {step.label}</span>}
                      </div>
                    ))}
                  </div>
                  {canMutate && (
                    <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap" }}>
                      <Select
                        value={pick}
                        onChange={e => setContactPick(cur => ({ ...cur, [pb.id]: e.target.value }))}
                        style={{ width: 240 }}
                        aria-label={`Contact for ${pb.name}`}
                      >
                        <option value="">Choose a subscribed contact…</option>
                        {contacts.map(c => <option key={c.id} value={c.id}>{c.name || c.phone} · {c.phone}</option>)}
                      </Select>
                      <Btn variant="primary" onClick={() => void runNow(pb)} disabled={busy !== "" || !pick}>
                        <Play size={12} /> {busy === `${pb.id}:run` ? "Queueing…" : "Run now"}
                      </Btn>
                      {pb.trigger_type !== "manual" && (
                        <span style={{ fontSize: 10, color: "var(--text-muted)" }}>
                          Starts automatically on: {triggerLabel(pb).toLowerCase()}
                        </span>
                      )}
                      {contacts.length === 0 && (
                        <span style={{ fontSize: 10, color: "var(--text-muted)" }}>
                          Add a subscribed contact in <Link href="/contacts" className="soft-link">Contacts</Link> to run manually.
                        </span>
                      )}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </Panel>

      <Panel
        title="Recent runs"
        subtitle="Durable run history executed by the embedded worker. A run waits during delays and while a message is waiting for human approval; approve or reject the draft in Approvals to continue."
        right={
          <Toolbar>
            <Link href="/approvals" className="soft-link">Approvals →</Link>
            <button type="button" className="pill-button" onClick={() => void loadRuns()} title="Refresh runs"><RefreshCw size={12} /> Refresh</button>
          </Toolbar>
        }
      >
        {runs.length === 0 ? <Empty>No playbook runs yet. Run a playbook manually or send an inbound message to trigger an inbound-message playbook.</Empty> : (
          <div style={{ overflowX: "auto" }}>
            <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11.5 }}>
              <thead>
                <tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                  <th style={th}>Started</th><th style={th}>Playbook</th><th style={th}>Trigger</th><th style={th}>Contact</th>
                  <th style={th}>Status</th><th style={th}>Step</th><th style={th}>Next check / finished</th><th style={th}>Detail</th>
                </tr>
              </thead>
              <tbody>
                {runs.map(run => (
                  <tr key={run.id} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                    <td style={{ ...td, whiteSpace: "nowrap", color: "var(--text-muted)" }}>{fmtDate(run.created_at)}</td>
                    <td style={td}><strong>{run.playbook_name || "—"}</strong></td>
                    <td style={td}><Badge tone={run.trigger_type === "inbound_message" ? "#a78bfa" : "#94a3b8"}>{run.trigger_type}</Badge></td>
                    <td style={td}>
                      {run.contact_name || run.contact_phone || "—"}
                      {run.conversation_id && <> · <Link href="/inbox" className="soft-link">inbox</Link></>}
                    </td>
                    <td style={td}><Badge tone={runTone(run.status)}>{run.status}</Badge></td>
                    <td style={{ ...td, fontFamily: "var(--font-mono)", fontSize: 10.5 }}>{Math.min(run.current_step, run.step_count)} / {run.step_count}</td>
                    <td style={{ ...td, whiteSpace: "nowrap", color: "var(--text-muted)" }}>
                      {run.status === "waiting" && run.next_run_at ? `next check ${fmtDate(run.next_run_at)}` : run.finished_at ? fmtDate(run.finished_at) : "—"}
                    </td>
                    <td style={{ ...td, maxWidth: 320 }}>
                      {run.error ? <span style={{ color: "#fca5a5" }}>{run.error}</span> : (
                        <span style={{ fontSize: 10, color: "var(--text-muted)" }}>
                          {run.step_count > 0 && run.steps[Math.min(run.current_step, run.step_count - 1)]
                            ? stepChip(run.steps[Math.min(run.current_step, run.step_count - 1)], agentNames)
                            : "—"}
                        </span>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>

      {setup && (
        <div style={{ fontSize: 10.5, color: "var(--text-muted)", lineHeight: 1.5 }}>
          Workspace: {setup.providers} model provider{setup.providers === 1 ? "" : "s"} · {setup.channels} messaging channel{setup.channels === 1 ? "" : "s"} · {setup.contacts} contact{setup.contacts === 1 ? "" : "s"} · {setup.agents} agent{setup.agents === 1 ? "" : "s"} · {setup.playbooks} playbook{setup.playbooks === 1 ? "" : "s"}.{" "}
          <Link href="/onboarding" className="soft-link">Open Get started →</Link>
        </div>
      )}
    </div>
  );
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
