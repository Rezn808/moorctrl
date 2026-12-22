"use client";

import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { adminAPI, PlaybookSetupStatus, PlaybookTemplate } from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Empty, Panel, extractErr } from "@/components/ui";
import { Badge, Btn, CheckChip, Toolbar } from "@/components/control-plane/shared";
import { ArrowRight, Check, Cloud, Contact as ContactIcon, MessageSquare, Play, RefreshCw, Rocket, Zap } from "lucide-react";

function verticalTone(vertical: string): string {
  switch (vertical) {
    case "hotel": return "#fb923c";
    case "airbnb": return "#f472b6";
    case "shopify": return "#4ade80";
    default: return "#94a3b8";
  }
}

function StepCard({ n, title, done, description, children, links }: {
  n: number;
  title: string;
  done: boolean;
  description: string;
  children?: React.ReactNode;
  links?: Array<{ href: string; label: string }>;
}) {
  return (
    <section className="hairline-panel" style={{ borderLeft: `2px solid ${done ? "#4ade80" : "var(--border)"}`, padding: "10px 12px", marginBottom: 10 }}>
      <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap", marginBottom: 5 }}>
        <span style={{
          width: 22, height: 22, display: "inline-flex", alignItems: "center", justifyContent: "center",
          border: "1px solid var(--border)", background: done ? "rgba(74,222,128,0.12)" : "var(--tint-neutral-strong)",
          color: done ? "#4ade80" : "var(--accent)", fontFamily: "var(--font-mono)", fontSize: 10.5, fontWeight: 700, flexShrink: 0,
        }}>
          {done ? <Check size={12} /> : n}
        </span>
        <strong style={{ fontSize: 13 }}>{title}</strong>
        <Badge tone={done ? "#4ade80" : "#fbbf24"}>{done ? "done" : "to do"}</Badge>
      </div>
      <p style={{ fontSize: 11.5, color: "var(--text-secondary)", lineHeight: 1.55, margin: "0 0 8px", maxWidth: 860 }}>{description}</p>
      {children}
      {links && links.length > 0 && (
        <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center", marginTop: children ? 8 : 0 }}>
          {links.map(l => (
            <Link key={l.href + l.label} href={l.href} className="card-link" style={{ border: "1px solid var(--border)", background: "var(--tint-neutral-strong)", padding: "5px 8px", fontSize: 11, display: "inline-flex", alignItems: "center", gap: 5 }}>
              {l.label} <ArrowRight size={11} />
            </Link>
          ))}
        </div>
      )}
    </section>
  );
}

export function OnboardingPage() {
  const { overview, notify, reload } = useConsole();
  const canMutate = overview.operator.can_mutate;

  const [templates, setTemplates] = useState<PlaybookTemplate[]>([]);
  const [setup, setSetup] = useState<PlaybookSetupStatus | null>(null);
  const [selected, setSelected] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const initialized = useRef(false);

  const load = useCallback(async (spin = false) => {
    if (spin) setRefreshing(true);
    try {
      const r = await adminAPI.listPlaybookTemplates();
      const tpls = r.data.templates || [];
      setTemplates(tpls);
      setSetup(r.data.setup);
      if (!initialized.current) {
        initialized.current = true;
        setSelected(tpls.filter(t => !t.installed).map(t => t.key));
      } else {
        setSelected(cur => cur.filter(k => tpls.some(t => t.key === k && !t.installed)));
      }
      setError("");
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => { void load(); }, [load]);
  useEffect(() => {
    const id = setInterval(() => void load(), 9000);
    return () => clearInterval(id);
  }, [load]);

  const installSelected = async (keys?: string[]) => {
    const toInstall = keys ?? selected;
    if (toInstall.length === 0) return;
    setBusy(true); setError("");
    try {
      const r = await adminAPI.installPlaybookTemplates(toInstall);
      const n = (r.data.installed || []).length;
      notify(n > 0 ? `Installed ${n} starter playbook${n === 1 ? "" : "s"} and their agents.` : "Those templates are already installed.");
      await reload();
      initialized.current = false;
      await load();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy(false);
    }
  };

  const toggle = (key: string) => {
    setSelected(cur => (cur.includes(key) ? cur.filter(k => k !== key) : [...cur, key]));
  };

  const missing = templates.filter(t => !t.installed);
  const steps = [
    { done: Boolean(setup && setup.playbooks > 0) },
    { done: Boolean(setup && setup.providers > 0) },
    { done: Boolean(setup && setup.channels > 0) },
    { done: Boolean(setup && setup.contacts > 0) },
    { done: Boolean(setup && setup.playbooks > 0) },
  ];
  const completed = steps.filter(s => s.done).length;
  // Step 5 (run a playbook) is "ready" once playbooks exist; count 4 real setup
  // checks plus playbooks installed for the progress indicator.
  const progressDone = [steps[0].done, steps[1].done, steps[2].done, steps[3].done].filter(Boolean).length;

  return (
    <div>
      <PageHeader
        icon={<Rocket size={19} />}
        title="Get started"
        subtitle="Set up your organization in a few steps: install starter playbooks, connect a model, connect SMS / iMessage, add contacts, then run a playbook. Each check below updates automatically as you finish a step."
        badge={<Badge tone={progressDone === 4 ? "#4ade80" : "#fbbf24"}>{progressDone} of 4 setup steps complete</Badge>}
        onRefresh={() => load(true)}
        refreshing={refreshing}
      />
      {error && <div style={{ color: "#fca5a5", fontSize: 11.5, marginBottom: 8 }}>{error}</div>}
      {loading && !setup ? <Empty>Loading setup…</Empty> : (
        <>
          <StepCard
            n={1}
            title="Pick your starter playbooks"
            done={steps[0].done}
            description="Starter templates install ready-made playbooks and agents: a Hotel guest concierge and an Airbnb stay assistant reply to inbound SMS / iMessage with send_message (each reply waits for your approval), and Shopify fulfilment updates send a shipped update, wait 3 days and follow up. You can install more later from Playbooks."
          >
            {missing.length > 0 ? (
              <>
                <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(250px, 1fr))", gap: 6, marginBottom: 8 }}>
                  {templates.map(tpl => {
                    const isInstalled = tpl.installed;
                    return (
                      <div key={tpl.key} className="cell-box" style={{ borderLeft: `2px solid ${verticalTone(tpl.vertical)}`, opacity: isInstalled ? 0.65 : 1 }}>
                        <div style={{ display: "flex", gap: 5, alignItems: "center", flexWrap: "wrap", marginBottom: 3 }}>
                          <strong style={{ fontSize: 12 }}>{tpl.name}</strong>
                          <Badge tone={verticalTone(tpl.vertical)}>{tpl.vertical}</Badge>
                          {isInstalled && <Badge tone="#4ade80">installed</Badge>}
                        </div>
                        <p style={{ fontSize: 10.5, color: "var(--text-muted)", lineHeight: 1.5, margin: "0 0 6px" }}>{tpl.description}</p>
                        {!isInstalled && canMutate && (
                          <CheckChip checked={selected.includes(tpl.key)} onChange={() => toggle(tpl.key)}>
                            Install this template
                          </CheckChip>
                        )}
                      </div>
                    );
                  })}
                </div>
                {canMutate && (
                  <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap" }}>
                    <Btn variant="primary" onClick={() => void installSelected()} disabled={busy || selected.length === 0}>
                      <Zap size={12} /> {busy ? "Installing…" : `Install selected (${selected.length})`}
                    </Btn>
                    <Btn onClick={() => void installSelected(templates.filter(t => !t.installed).map(t => t.key))} disabled={busy || missing.length === 0}>
                      Install all {missing.length}
                    </Btn>
                    <span style={{ fontSize: 10, color: "var(--text-muted)" }}>Agents are created active with human-approval guardrails; playbooks are active on their triggers.</span>
                  </div>
                )}
              </>
            ) : (
              <div style={{ fontSize: 11, color: "var(--text-muted)" }}>
                All {templates.length} starter templates are installed. Add or customise playbooks in <Link href="/playbooks" className="soft-link">Playbooks →</Link>
              </div>
            )}
            {!canMutate && <div style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 6 }}>Installing templates requires the Agent Operations console permission.</div>}
          </StepCard>

          <StepCard
            n={2}
            title="Connect a model"
            done={steps[1].done}
            description="Connect any OpenAI-compatible endpoint or Anthropic from the Command Centre's leading Connect a model card, or sign in with OpenRouter. The playbook reply agents need a model to draft messages. " 
            links={[{ href: "/", label: steps[1].done ? "Command Centre" : "Command Centre → Connect a model" }, { href: "/providers", label: "Model Providers" }]}
          >
            <div style={{ fontSize: 11, color: "var(--text-muted)" }}>
              {steps[1].done
                ? `${setup?.providers} stored provider connection${setup?.providers === 1 ? "" : "s"} · default ${overview.runtime.connection_name || "Environment"} · ${overview.runtime.model || "no default model"}`
                : "No model connected yet. You can also use the MOORCTL_LLM_* environment fallback."}
            </div>
          </StepCard>

          <StepCard
            n={3}
            title="Connect SMS / iMessage"
            done={steps[2].done}
            description="On the Command Centre, click Connect SMS / iMessage next to the model card, paste your Photon project ID and project API key (plus the webhook signing secret if you have one) and connect. Copy the generated webhook URL into your Photon project so inbound messages arrive and trigger your playbooks."
            links={[{ href: "/", label: steps[2].done ? "Command Centre → manage channel" : "Command Centre → Connect SMS / iMessage" }]}
          >
            <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", fontSize: 11, color: "var(--text-muted)" }}>
              {steps[2].done ? <Badge tone="#4ade80"><MessageSquare size={10} /> {setup?.channels} configured channel{setup?.channels === 1 ? "" : "s"}</Badge> : <span>No messaging channel configured yet.</span>}
            </div>
          </StepCard>

          <StepCard
            n={4}
            title="Add contacts (and import existing customers)"
            done={steps[3].done}
            description="Add the people your agents may message — customers, guests or leads. Only subscribed contacts can be messaged; inbound senders are added automatically when they text you, and STOP / START keywords update consent."
            links={[{ href: "/contacts", label: steps[3].done ? "Contacts" : "Contacts → New contact" }]}
          >
            <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", fontSize: 11, color: "var(--text-muted)" }}>
              {steps[3].done ? <Badge tone="#4ade80"><ContactIcon size={10} /> {setup?.contacts} contact{setup?.contacts === 1 ? "" : "s"}</Badge> : <span>No contacts yet.</span>}
            </div>
          </StepCard>

          <StepCard
            n={5}
            title="Run a playbook and approve the reply"
            done={steps[4].done}
            description="Manual playbooks (like Shopify fulfilment updates) run from Playbooks by choosing a contact. Inbound playbooks (Hotel concierge, Airbnb stay assistant) start automatically when a subscribed contact messages your number. Agent drafts and approval-gated sends wait in Approvals — edit if needed, then Approve & send. Threads and provider message ids appear in Conversations."
            links={[{ href: "/playbooks", label: "Playbooks" }, { href: "/approvals", label: "Approvals" }, { href: "/inbox", label: "Conversations" }]}
          >
            <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap" }}>
              {(overview.agents.filter(a => ["hotel-concierge", "stay-assistant"].includes(a.key))).map(a => (
                <Badge key={a.id} tone="#a78bfa"><Bot2 /> Agent · {a.name} ({a.status})</Badge>
              ))}
              {setup && setup.playbooks > 0 && <Badge tone="#4ade80">{setup.active_playbooks} active playbook{setup.active_playbooks === 1 ? "" : "s"}</Badge>}
              {setup && setup.playbooks === 0 && <span style={{ fontSize: 11, color: "var(--text-muted)" }}>Install a starter playbook in step 1 first.</span>}
            </div>
          </StepCard>

          <Panel
            title="Setup checklist"
            subtitle="Live status from your organization"
            right={<Toolbar><button type="button" className="pill-button" onClick={() => void load(true)} disabled={refreshing}><RefreshCw size={12} /> Refresh</button></Toolbar>}
          >
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(150px, 1fr))", gap: 6 }}>
              {[
                { label: "Model providers", value: setup?.providers ?? 0, ok: (setup?.providers ?? 0) > 0, icon: Cloud },
                { label: "Messaging channels", value: setup?.channels ?? 0, ok: (setup?.channels ?? 0) > 0, icon: MessageSquare },
                { label: "Contacts", value: setup?.contacts ?? 0, ok: (setup?.contacts ?? 0) > 0, icon: ContactIcon },
                { label: "Agents", value: setup?.agents ?? 0, ok: (setup?.agents ?? 0) > 0, icon: Play },
                { label: "Playbooks", value: setup?.playbooks ?? 0, ok: (setup?.playbooks ?? 0) > 0, icon: Zap },
              ].map(item => (
                <div key={item.label} className="stat-cell">
                  <div className="kv-label" style={{ display: "flex", alignItems: "center", gap: 4, marginBottom: 2 }}><item.icon size={10} /> {item.label}</div>
                  <div className="stat-value" style={{ fontSize: 18, color: item.ok ? "#4ade80" : "var(--text-primary)" }}>{item.value}</div>
                </div>
              ))}
            </div>
          </Panel>

          <div style={{ fontSize: 10.5, color: "var(--text-muted)", marginTop: 8 }}>
            Tip: you can reopen this page any time under Guides → Get started. Completed {completed}/5 checklist steps · {progressDone}/4 setup steps.
          </div>
        </>
      )}
    </div>
  );
}

function Bot2() {
  return <Zap size={10} />;
}
