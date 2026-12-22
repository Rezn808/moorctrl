"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import { adminAPI, ChannelConnection, ChannelInput } from "@/lib/api";
import { extractErr, fmtDate } from "@/components/ui";
import { Badge, Btn, CheckChip, Field, FormGrid, InlineNote, Notice, TextInput } from "./shared";
import { Copy, MessageSquare, Power, Star, Trash2, X } from "lucide-react";

type Props = {
  open: boolean;
  canMutate: boolean;
  initialChannels: ChannelConnection[];
  onClose: () => void;
  onChanged: () => Promise<void> | void;
  notify: (msg: string) => void;
};

const CAPABILITIES: Array<{ key: string; label: string }> = [
  { key: "imessage", label: "iMessage" },
  { key: "sms", label: "SMS / RCS" },
  { key: "whatsapp", label: "WhatsApp" },
  { key: "telegram", label: "Telegram" },
  { key: "email", label: "Email" },
];

function capabilityLabel(key: string): string {
  return CAPABILITIES.find(c => c.key === key)?.label || key;
}

function statusTone(status: string): string {
  return status === "configured" ? "#4ade80" : "#94a3b8";
}

function timeAgo(iso: string | null | undefined): string {
  if (!iso) return "never";
  const t = new Date(iso).getTime();
  if (isNaN(t)) return "never";
  const sec = Math.max(0, Math.round((Date.now() - t) / 1000));
  if (sec < 60) return `${sec}s ago`;
  if (sec < 3600) return `${Math.round(sec / 60)}m ago`;
  if (sec < 86400) return `${Math.round(sec / 3600)}h ago`;
  return `${Math.round(sec / 86400)}d ago`;
}

export function ConnectChannelModal({ open, canMutate, initialChannels, onClose, onChanged, notify }: Props) {
  const [channels, setChannels] = useState<ChannelConnection[]>(initialChannels);
  const [rowBusy, setRowBusy] = useState("");
  const [rowNotice, setRowNotice] = useState("");
  const [rowError, setRowError] = useState("");
  const [copiedID, setCopiedID] = useState("");

  const [name, setName] = useState("Photon");
  const [projectID, setProjectID] = useState("");
  const [apiKey, setAPIKey] = useState("");
  const [webhookSecret, setWebhookSecret] = useState("");
  const [senderID, setSenderID] = useState("");
  const [capabilities, setCapabilities] = useState<string[]>(["imessage", "sms"]);
  const [isDefault, setIsDefault] = useState(false);
  const [busy, setBusy] = useState("");
  const [formError, setFormError] = useState("");

  const refresh = useCallback(async () => {
    try {
      const r = await adminAPI.listChannels();
      setChannels(r.data.channels || []);
    } catch {
      // Keep the last known list.
    }
  }, []);

  const resetForm = useCallback(() => {
    setName("Photon");
    setProjectID("");
    setAPIKey("");
    setWebhookSecret("");
    setSenderID("");
    setCapabilities(["imessage", "sms"]);
    setIsDefault(false);
    setFormError("");
  }, []);

  useEffect(() => {
    if (!open) return;
    setChannels(initialChannels);
    setRowNotice("");
    setRowError("");
    setRowBusy("");
    setCopiedID("");
    resetForm();
    void refresh();
    const poll = setInterval(() => void refresh(), 8000);
    const onKey = (e: KeyboardEvent) => { if (e.key === "Escape") onClose(); };
    window.addEventListener("keydown", onKey);
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      clearInterval(poll);
      window.removeEventListener("keydown", onKey);
      document.body.style.overflow = prevOverflow;
    };
    // initialChannels is intentionally read only when the modal opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, refresh, resetForm, onClose]);

  const toggleCapability = (key: string) => {
    setCapabilities(cur => (cur.includes(key) ? cur.filter(k => k !== key) : [...cur, key]));
  };

  const submit = async () => {
    setBusy("submit"); setFormError("");
    try {
      if (!name.trim()) throw new Error("Connection name is required.");
      if (!projectID.trim()) throw new Error("Photon project ID is required.");
      if (!apiKey.trim()) throw new Error("Photon project API key is required.");
      if (capabilities.length === 0) throw new Error("Select at least one capability (for example iMessage and SMS).");
      const payload: ChannelInput = {
        provider: "photon", name: name.trim(), project_id: projectID.trim(), api_key: apiKey.trim(),
        capabilities, is_default: isDefault,
      };
      if (webhookSecret.trim()) payload.webhook_secret = webhookSecret.trim();
      if (senderID.trim()) payload.default_sender_id = senderID.trim();
      const r = await adminAPI.createChannel(payload);
      const created = r.data.channel;
      notify(`Channel connected: ${created.name} · Photon (${created.capabilities.map(capabilityLabel).join(", ")}). Copy its webhook URL into Photon to receive messages.`);
      await onChanged();
      onClose();
    } catch (e: unknown) {
      setFormError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const makeDefault = async (c: ChannelConnection) => {
    setRowBusy(`${c.id}:default`); setRowError(""); setRowNotice("");
    try {
      await adminAPI.updateChannel(c.id, { is_default: true });
      setRowNotice(`${c.name} is now the default channel.`);
      await refresh();
      await onChanged();
    } catch (e: unknown) {
      setRowError(extractErr(e));
    } finally {
      setRowBusy("");
    }
  };

  const toggleStatus = async (c: ChannelConnection) => {
    setRowBusy(`${c.id}:status`); setRowError(""); setRowNotice("");
    try {
      await adminAPI.updateChannel(c.id, { status: c.status === "disabled" ? "configured" : "disabled" });
      setRowNotice(c.status === "disabled" ? `${c.name} is enabled again.` : `${c.name} is disabled; inbound webhooks are acknowledged but ignored.`);
      await refresh();
      await onChanged();
    } catch (e: unknown) {
      setRowError(extractErr(e));
    } finally {
      setRowBusy("");
    }
  };

  const remove = async (c: ChannelConnection) => {
    if (!window.confirm(`Delete channel connection "${c.name}"? Its webhook URL will stop working immediately.`)) return;
    setRowBusy(`${c.id}:delete`); setRowError(""); setRowNotice("");
    try {
      await adminAPI.deleteChannel(c.id);
      setRowNotice(`Channel connection ${c.name} deleted.`);
      await refresh();
      await onChanged();
    } catch (e: unknown) {
      setRowError(extractErr(e));
    } finally {
      setRowBusy("");
    }
  };

  const copyWebhook = async (c: ChannelConnection) => {
    setRowError("");
    try {
      await navigator.clipboard.writeText(c.webhook_url);
      setCopiedID(c.id);
      setTimeout(() => setCopiedID(prev => (prev === c.id ? "" : prev)), 1800);
    } catch {
      setRowError("Could not copy automatically — select the URL and copy it manually.");
    }
  };

  if (!open) return null;

  return (
    <div
      onMouseDown={e => { if (e.target === e.currentTarget) onClose(); }}
      style={{
        position: "fixed", inset: 0, zIndex: 100, background: "rgba(0, 0, 0, 0.62)",
        display: "flex", alignItems: "flex-start", justifyContent: "center",
        padding: "32px 16px", overflowY: "auto",
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Connect SMS / iMessage"
        style={{
          width: "100%", maxWidth: 740, background: "var(--bg-primary)",
          border: "1px solid var(--border)", borderLeft: "2px solid #a78bfa",
          maxHeight: "calc(100vh - 64px)", overflowY: "auto",
        }}
      >
        <div style={{
          display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 8,
          padding: "8px 10px", borderBottom: "1px solid var(--border)", background: "var(--tint-neutral)",
        }}>
          <div style={{ minWidth: 0 }}>
            <div className="panel-title" style={{ color: "var(--text-primary)", display: "flex", alignItems: "center", gap: 5 }}>
              <MessageSquare size={12} /> Connect SMS / iMessage
            </div>
            <p style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 2, lineHeight: 1.45 }}>
              Connect a <strong style={{ color: "var(--text-secondary)" }}>Photon</strong> project and moorCtlr can send and receive iMessage, SMS/RCS, WhatsApp, Telegram and email for your agents. API keys and webhook signing secrets are encrypted at rest and never returned.
            </p>
          </div>
          <button type="button" className="pill-button" onClick={onClose} aria-label="Close channel dialog">
            <X size={12} /> Close
          </button>
        </div>

        <div style={{ padding: "8px 10px" }}>
          {rowError && <div style={{ marginBottom: 6 }}><Notice tone="error">{rowError}</Notice></div>}
          {rowNotice && <div style={{ marginBottom: 6 }}><Notice tone="success">{rowNotice}</Notice></div>}

          {channels.length > 0 && (
            <div style={{ marginBottom: 8 }}>
              <div className="panel-title" style={{ marginBottom: 5 }}>Connected channels</div>
              {channels.map(c => (
                <div key={c.id} className="cell-box" style={{ marginBottom: 6 }}>
                  <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", fontSize: 11 }}>
                    <strong style={{ fontSize: 12 }}>{c.name}</strong>
                    {c.is_default
                      ? <Badge tone="#60a5fa"><Star size={9} /> default</Badge>
                      : <Badge tone="#fbbf24">not default</Badge>}
                    <Badge tone="#a78bfa">Photon</Badge>
                    <Badge tone={statusTone(c.status)}>{c.status === "configured" ? "configured" : "disabled"}</Badge>
                    {c.capabilities.map(cap => <Badge key={cap} tone="#94a3b8">{capabilityLabel(cap)}</Badge>)}
                    <span style={{ flex: 1 }} />
                    {canMutate && !c.is_default && (
                      <Btn onClick={() => void makeDefault(c)} disabled={rowBusy !== ""} title="Use this channel as the default">
                        <Star size={12} /> {rowBusy === `${c.id}:default` ? "Saving…" : "Make default"}
                      </Btn>
                    )}
                    {canMutate && (
                      <Btn onClick={() => void toggleStatus(c)} disabled={rowBusy !== ""} title={c.status === "disabled" ? "Enable this channel" : "Disable this channel without deleting it"}>
                        <Power size={12} /> {rowBusy === `${c.id}:status` ? "Saving…" : c.status === "disabled" ? "Enable" : "Disable"}
                      </Btn>
                    )}
                    {canMutate && (
                      <Btn variant="danger" onClick={() => void remove(c)} disabled={rowBusy !== ""} title="Delete this channel connection">
                        {rowBusy === `${c.id}:delete` ? "Deleting…" : <Trash2 size={12} />}
                      </Btn>
                    )}
                  </div>
                  <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginTop: 6 }}>
                    <div className="kv-label" style={{ minWidth: 96 }}>Webhook URL</div>
                    <input
                      readOnly value={c.webhook_url} onFocus={e => e.currentTarget.select()}
                      aria-label={`Webhook URL for ${c.name}`}
                      style={{
                        flex: "1 1 300px", minWidth: 200, padding: "4px 6px", fontSize: 10.5,
                        fontFamily: "var(--font-mono)", background: "var(--bg-primary)",
                        color: "var(--text-secondary)", border: "1px solid var(--border)",
                      }}
                    />
                    <Btn onClick={() => void copyWebhook(c)} title="Copy webhook URL">
                      <Copy size={12} /> {copiedID === c.id ? "Copied" : "Copy"}
                    </Btn>
                  </div>
                  <div style={{ display: "flex", gap: 8, flexWrap: "wrap", fontSize: 10, color: "var(--text-muted)", marginTop: 5 }}>
                    <span>Project <code>{c.project_id}</code></span>
                    <span>API key saved ({c.api_key_hint})</span>
                    <span>Webhook secret {c.has_webhook_secret ? `saved (${c.webhook_secret_hint})` : "not set (unsigned webhooks accepted)"}</span>
                    <span>Last webhook: {c.last_event_at ? `${fmtDate(c.last_event_at)} (${timeAgo(c.last_event_at)})` : "none yet"}</span>
                  </div>
                  {c.last_error && <div style={{ fontSize: 10, color: "#fca5a5", marginTop: 3 }}>{c.last_error}</div>}
                </div>
              ))}
              <div style={{ fontSize: 10, color: "var(--text-muted)", lineHeight: 1.45 }}>
                In Photon, set the webhook destination to the URL above (events such as <code>message.received</code>). Inbound events appear in <Link href="/jobs" onClick={onClose} className="soft-link">Jobs &amp; Events</Link> and refresh the Last webhook field automatically.
              </div>
            </div>
          )}

          {!canMutate ? (
            <Notice tone="info">Read-only: connecting or changing messaging channels requires the Agent Operations console permission.</Notice>
          ) : (
            <>
              <div className="panel-title" style={{ marginBottom: 5 }}>{channels.length > 0 ? "Connect another Photon project" : "Connect Photon"}</div>
              {formError && <div style={{ color: "#fca5a5", fontSize: 11.5, marginBottom: 6, whiteSpace: "pre-wrap" }}>{formError}</div>}

              <div className="cell-box" style={{ marginBottom: 8, fontSize: 10.5, color: "var(--text-muted)", lineHeight: 1.5 }}>
                <strong style={{ color: "var(--text-secondary)" }}>Three steps:</strong> 1) In Photon create a project and copy its Project ID and project API key. 2) Paste them below and connect. 3) Copy the webhook URL from the connected channel and add it as the webhook destination in that Photon project.
              </div>

              <FormGrid cols={3}>
                <Field label="Connection name" required hint="Shown in the console and when choosing a channel.">
                  <TextInput value={name} maxLength={80} onChange={e => setName(e.target.value)} placeholder="e.g. Photon main" />
                </Field>
                <Field label="Photon project ID" required hint="Starts with pho_prj_.">
                  <TextInput value={projectID} maxLength={120} onChange={e => setProjectID(e.target.value)} placeholder="pho_prj_…" autoComplete="off" />
                </Field>
                <Field label="Project API key" required hint="Starts with pho_sk_. Write-only; stored encrypted.">
                  <TextInput value={apiKey} type="password" maxLength={500} onChange={e => setAPIKey(e.target.value)} placeholder="pho_sk_…" autoComplete="new-password" />
                </Field>
                <Field label="Webhook signing secret" hint="Optional whsec_… secret. When saved, unsigned or tampered webhooks are rejected.">
                  <TextInput value={webhookSecret} type="password" maxLength={500} onChange={e => setWebhookSecret(e.target.value)} placeholder="whsec_… (optional)" autoComplete="new-password" />
                </Field>
                <Field label="Default sender ID" hint="Optional number or sender id (for example +15551234567) used when an agent sends without choosing one.">
                  <TextInput value={senderID} maxLength={120} onChange={e => setSenderID(e.target.value)} placeholder="+1555… or sender id" />
                </Field>
                <Field label="Default channel" hint={channels.length === 0 ? "The first channel always becomes the default." : "The default channel is used when a workflow or agent does not pick one."}>
                  <CheckChip checked={isDefault} onChange={() => setIsDefault(v => !v)}>
                    {channels.length === 0 ? "First channel becomes default" : "Use as default channel"}
                  </CheckChip>
                </Field>
              </FormGrid>

              <div style={{ marginTop: 8 }}>
                <div className="kv-label" style={{ marginBottom: 4 }}>Capabilities</div>
                <div style={{ display: "flex", gap: 5, flexWrap: "wrap" }}>
                  {CAPABILITIES.map(cap => (
                    <CheckChip key={cap.key} checked={capabilities.includes(cap.key)} onChange={() => toggleCapability(cap.key)}>
                      {cap.label}
                    </CheckChip>
                  ))}
                </div>
              </div>

              <div style={{ display: "flex", gap: 6, marginTop: 10, alignItems: "center", flexWrap: "wrap" }}>
                <Btn variant="primary" onClick={() => void submit()} disabled={busy !== ""}>
                  <MessageSquare size={12} /> {busy === "submit" ? "Connecting…" : "Connect channel"}
                </Btn>
                <Btn onClick={onClose}>Cancel</Btn>
                <InlineNote>
                  {channels.length === 0 ? "The first channel automatically becomes the default." : "The webhook URL is generated automatically after connecting."}
                </InlineNote>
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
}
