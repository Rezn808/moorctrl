"use client";

import { useCallback, useEffect, useState } from "react";
import { adminAPI, Contact, ContactInput } from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Empty, Panel, extractErr, fmtDate } from "@/components/ui";
import { Badge, Btn, Field, FormGrid, InlineNote, Select, TextInput, Toolbar } from "@/components/control-plane/shared";
import { Contact as ContactIcon, Pencil, Plus, RefreshCw, Search, Trash2, X } from "lucide-react";

function consentTone(status: string): string {
  switch (status) {
    case "subscribed": return "#4ade80";
    case "pending": return "#fbbf24";
    case "unsubscribed": return "#f87171";
    default: return "#94a3b8";
  }
}

export function ContactsPage() {
  const { overview, notify } = useConsole();
  const canMutate = overview.operator.can_mutate;

  const [contacts, setContacts] = useState<Contact[]>([]);
  const [query, setQuery] = useState("");
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Contact | null>(null);
  const [name, setName] = useState("");
  const [phone, setPhone] = useState("");
  const [email, setEmail] = useState("");
  const [consentStatus, setConsentStatus] = useState("subscribed");
  const [consentSource, setConsentSource] = useState("");
  const [tagsInput, setTagsInput] = useState("");
  const [notes, setNotes] = useState("");
  const [busy, setBusy] = useState("");
  const [formError, setFormError] = useState("");

  const load = useCallback(async (spin = false) => {
    if (spin) setRefreshing(true);
    try {
      const r = await adminAPI.listContacts(query.trim(), 300);
      setContacts(r.data.contacts || []);
      setError("");
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, [query]);

  useEffect(() => {
    const id = setTimeout(() => void load(), 200);
    return () => clearTimeout(id);
  }, [load]);

  useEffect(() => {
    const id = setInterval(() => void load(), 15000);
    return () => clearInterval(id);
  }, [load]);

  const resetForm = () => {
    setName(""); setPhone(""); setEmail(""); setConsentStatus("subscribed"); setConsentSource("");
    setTagsInput(""); setNotes(""); setFormError("");
  };
  const openCreate = () => { setEditing(null); resetForm(); setFormOpen(true); };
  const openEdit = (c: Contact) => {
    setEditing(c); setName(c.name); setPhone(c.phone); setEmail(c.email || "");
    setConsentStatus(c.consent_status); setConsentSource(c.consent_source || "");
    setTagsInput((c.tags || []).join(", ")); setNotes(c.notes || "");
    setFormError(""); setFormOpen(true);
  };
  const closeForm = () => { setFormOpen(false); setEditing(null); setFormError(""); };

  const submit = async () => {
    setBusy("submit"); setFormError("");
    try {
      if (!phone.trim()) throw new Error("Phone number is required.");
      const tags = tagsInput.split(",").map(t => t.trim()).filter(Boolean);
      const payload: ContactInput = {
        name: name.trim(), phone: phone.trim(), email: email.trim(), tags, notes: notes.trim(),
        consent_status: consentStatus, consent_source: consentSource.trim(),
      };
      if (editing) {
        await adminAPI.updateContact(editing.id, payload);
        notify(`Contact ${name.trim() || phone.trim()} saved.`);
      } else {
        await adminAPI.createContact(payload);
        notify(`Contact ${name.trim() || phone.trim()} added.`);
      }
      closeForm();
      await load();
    } catch (e: unknown) {
      setFormError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const toggleConsent = async (c: Contact) => {
    setBusy(`${c.id}:consent`); setError("");
    const next = c.consent_status === "unsubscribed" ? "subscribed" : "unsubscribed";
    try {
      await adminAPI.updateContact(c.id, { consent_status: next, consent_source: next === "subscribed" ? "updated by operator" : "operator opt-out (STOP)" });
      notify(`${c.name || c.phone} is now ${next}.`);
      await load();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const remove = async (c: Contact) => {
    if (!window.confirm(`Delete contact "${c.name || c.phone}"? Its conversations and messages will also be removed.`)) return;
    setBusy(`${c.id}:delete`); setError("");
    try {
      await adminAPI.deleteContact(c.id);
      notify(`Contact ${c.name || c.phone} deleted.`);
      await load();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const subscribed = contacts.filter(c => c.consent_status === "subscribed").length;
  const unsubscribed = contacts.filter(c => c.consent_status === "unsubscribed").length;

  return (
    <div>
      <PageHeader
        icon={<ContactIcon size={19} />}
        title="Contacts"
        subtitle="People your agents may message. Only contacts with consent status subscribed can receive agent messages; STOP replies switch a contact to unsubscribed automatically and START switches it back."
        badge={<Badge tone="#60a5fa">{contacts.length} contacts · {subscribed} subscribed · {unsubscribed} unsubscribed</Badge>}
        onRefresh={() => load(true)}
        refreshing={refreshing}
      />
      {error && <div style={{ color: "#fca5a5", fontSize: 11.5, marginBottom: 8 }}>{error}</div>}

      <Panel
        title="Contact list"
        subtitle="Phone numbers are normalized (E.164 recommended) and unique per organization. Inbound messages from unknown numbers create a subscribed contact automatically."
        right={
          <Toolbar>
            <div style={{ position: "relative" }}>
              <Search size={12} style={{ position: "absolute", left: 8, top: 8, color: "var(--text-muted)" }} />
              <TextInput value={query} onChange={e => setQuery(e.target.value)} placeholder="Search name, phone, email…" style={{ width: 220, paddingLeft: 26 }} aria-label="Search contacts" />
            </div>
            <button type="button" className="pill-button" onClick={() => void load(true)} disabled={refreshing}>
              <RefreshCw size={12} /> Refresh
            </button>
            {canMutate && (
              <Btn variant="primary" onClick={openCreate}><Plus size={12} /> New contact</Btn>
            )}
          </Toolbar>
        }
      >
        {!canMutate && (
          <div style={{ marginBottom: 8 }}>
            <InlineNote>Read-only: adding or changing contacts requires the Agent Operations console permission.</InlineNote>
          </div>
        )}

        {formOpen && canMutate && (
          <div style={{ border: "1px solid var(--border)", borderLeft: "2px solid var(--accent)", borderRadius: 0, padding: "8px 10px", marginBottom: 8, background: "var(--tint-neutral)" }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
              <strong style={{ fontSize: 12.5 }}>{editing ? `Edit contact · ${editing.phone}` : "New contact"}</strong>
              <Btn variant="ghost" onClick={closeForm}><X size={13} /> Close</Btn>
            </div>
            {formError && <div style={{ color: "#fca5a5", fontSize: 11.5, marginBottom: 6, whiteSpace: "pre-wrap" }}>{formError}</div>}
            <FormGrid cols={3}>
              <Field label="Name" hint="Used in the inbox and by agents.">
                <TextInput value={name} maxLength={120} onChange={e => setName(e.target.value)} placeholder="e.g. Guest One" />
              </Field>
              <Field label="Phone" required hint="E.164 format is recommended, e.g. +15551234567.">
                <TextInput value={phone} maxLength={32} onChange={e => setPhone(e.target.value)} placeholder="+15551234567" />
              </Field>
              <Field label="Email" hint="Optional.">
                <TextInput value={email} type="email" maxLength={254} onChange={e => setEmail(e.target.value)} placeholder="guest@example.com" />
              </Field>
              <Field label="Consent status" hint="Only subscribed contacts can be messaged.">
                <Select value={consentStatus} onChange={e => setConsentStatus(e.target.value)}>
                  <option value="subscribed">subscribed</option>
                  <option value="pending">pending</option>
                  <option value="unsubscribed">unsubscribed (opted out)</option>
                </Select>
              </Field>
              <Field label="Consent source" hint="How consent was collected (optional).">
                <TextInput value={consentSource} maxLength={200} onChange={e => setConsentSource(e.target.value)} placeholder="e.g. booking form, front desk" />
              </Field>
              <Field label="Tags" hint="Comma-separated labels, e.g. vip, hotel, shopify.">
                <TextInput value={tagsInput} maxLength={400} onChange={e => setTagsInput(e.target.value)} placeholder="vip, hotel" />
              </Field>
            </FormGrid>
            <div style={{ marginTop: 8 }}>
              <Field label="Notes">
                <TextInput value={notes} maxLength={1000} onChange={e => setNotes(e.target.value)} placeholder="Optional notes for your team" />
              </Field>
            </div>
            <div style={{ display: "flex", gap: 6, marginTop: 8, alignItems: "center", flexWrap: "wrap" }}>
              <Btn variant="primary" onClick={() => void submit()} disabled={busy !== ""}>
                {busy === "submit" ? "Saving…" : editing ? "Save contact" : "Add contact"}
              </Btn>
              <Btn onClick={closeForm}>Cancel</Btn>
              <InlineNote>External opt-outs should be recorded as unsubscribed before any run.</InlineNote>
            </div>
          </div>
        )}

        {loading ? <Empty>Loading contacts…</Empty> : contacts.length === 0 ? (
          <Empty>
            {query.trim()
              ? "No contacts match this search."
              : "No contacts yet. Add a contact or wait for an inbound SMS / iMessage — inbound senders are added as subscribed contacts automatically."}
          </Empty>
        ) : (
          <div style={{ overflowX: "auto" }}>
            <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11.5 }}>
              <thead>
                <tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                  <th style={th}>Name</th><th style={th}>Phone</th><th style={th}>Email</th><th style={th}>Consent</th>
                  <th style={th}>Source</th><th style={th}>Tags</th><th style={th}>Updated</th><th style={th}>Actions</th>
                </tr>
              </thead>
              <tbody>
                {contacts.map(c => (
                  <tr key={c.id} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                    <td style={td}><strong>{c.name || "—"}</strong>{!c.is_active && <> <Badge tone="#94a3b8">inactive</Badge></>}</td>
                    <td style={{ ...td, fontFamily: "var(--font-mono)", whiteSpace: "nowrap" }}>{c.phone}</td>
                    <td style={{ ...td, color: "var(--text-muted)" }}>{c.email || "—"}</td>
                    <td style={td}><Badge tone={consentTone(c.consent_status)}>{c.consent_status}</Badge></td>
                    <td style={{ ...td, color: "var(--text-muted)", maxWidth: 180 }}>{c.consent_source || "—"}</td>
                    <td style={td}>
                      {c.tags.length === 0 ? <span style={{ color: "var(--text-muted)" }}>—</span> : (
                        <span style={{ display: "inline-flex", gap: 3, flexWrap: "wrap" }}>{c.tags.map(t => <Badge key={t} tone="#94a3b8">{t}</Badge>)}</span>
                      )}
                    </td>
                    <td style={{ ...td, whiteSpace: "nowrap", color: "var(--text-muted)" }}>{fmtDate(c.updated_at)}</td>
                    <td style={td}>
                      {canMutate && (
                        <div style={{ display: "flex", gap: 4, flexWrap: "wrap" }}>
                          <Btn onClick={() => void toggleConsent(c)} disabled={busy !== ""} title={c.consent_status === "unsubscribed" ? "Record consent again" : "Record an opt-out (unsubscribed)"}>
                            {busy === `${c.id}:consent` ? "Saving…" : c.consent_status === "unsubscribed" ? "Resubscribe" : "Unsubscribe"}
                          </Btn>
                          <Btn onClick={() => openEdit(c)} disabled={busy !== ""} title="Edit contact"><Pencil size={12} /> Edit</Btn>
                          <Btn variant="danger" onClick={() => void remove(c)} disabled={busy !== ""} title="Delete contact"><Trash2 size={12} /></Btn>
                        </div>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>

      <Panel title="Consent & compliance" subtitle="How moorCtlr keeps messaging consent-based">
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(280px, 1fr))", gap: 8, fontSize: 11, color: "var(--text-secondary)", lineHeight: 1.55 }}>
          <div><strong style={{ color: "var(--text-primary)" }}>Subscribed only.</strong> Agents and manual replies can only message contacts with consent status <code>subscribed</code>. Pending and unsubscribed contacts are refused by the messaging service.</div>
          <div><strong style={{ color: "var(--text-primary)" }}>STOP / START.</strong> Inbound <code>STOP</code>, <code>UNSUBSCRIBE</code>, <code>CANCEL</code>, <code>END</code> or <code>QUIT</code> marks the contact unsubscribed. <code>START</code>, <code>UNSTOP</code> or <code>YES</code> restores consent.</div>
          <div><strong style={{ color: "var(--text-primary)" }}>Human approval by default.</strong> Agent-drafted messages from agents that are not <code>execute_auto</code> (or whose guardrails require approval) wait in <strong>Approvals</strong> until an operator approves them.</div>
          <div><strong style={{ color: "var(--text-primary)" }}>Caps & channels.</strong> Each send checks the agent&apos;s allowed channels (include <code>sms</code> for SMS/iMessage) and the daily action cap before queuing.</div>
        </div>
      </Panel>
    </div>
  );
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
