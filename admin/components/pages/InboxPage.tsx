"use client";

import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { adminAPI, Conversation, Message } from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Empty, Panel, extractErr, fmtDate } from "@/components/ui";
import { Badge, Btn, InlineNote } from "@/components/control-plane/shared";
import { MessageSquare, Pause, Play, RefreshCw, Send } from "lucide-react";

function msgTone(status: string): string {
  switch (status) {
    case "sent": case "delivered": return "#4ade80";
    case "received": return "#94a3b8";
    case "queued": case "sending": return "#60a5fa";
    case "awaiting_approval": return "#fbbf24";
    case "failed": case "rejected": case "cancelled": return "#f87171";
    default: return "#94a3b8";
  }
}

function platformLabel(platform: string): string {
  switch (platform) {
    case "imessage": return "iMessage";
    case "sms": return "SMS";
    case "whatsapp": return "WhatsApp";
    case "telegram": return "Telegram";
    case "email": return "Email";
    default: return platform;
  }
}

function shortTime(iso: string | null): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (isNaN(d.getTime())) return "";
  const now = new Date();
  const sameDay = d.toDateString() === now.toDateString();
  return sameDay
    ? d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })
    : d.toLocaleDateString([], { month: "short", day: "numeric" });
}

export function InboxPage() {
  const { overview } = useConsole();
  const canMutate = overview.operator.can_mutate;

  const [conversations, setConversations] = useState<Conversation[]>([]);
  const [selectedID, setSelectedID] = useState("");
  const [conversation, setConversation] = useState<Conversation | null>(null);
  const [messages, setMessages] = useState<Message[]>([]);
  const [loading, setLoading] = useState(true);
  const [threadLoading, setThreadLoading] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");
  const [threadError, setThreadError] = useState("");
  const [reply, setReply] = useState("");
  const [sending, setSending] = useState(false);
  const [updating, setUpdating] = useState(false);
  const selectedRef = useRef("");

  useEffect(() => { selectedRef.current = selectedID; }, [selectedID]);

  const loadConversations = useCallback(async (spin = false) => {
    if (spin) setRefreshing(true);
    try {
      const r = await adminAPI.listConversations(100);
      const list = r.data.conversations || [];
      setConversations(list);
      setError("");
      const current = selectedRef.current;
      if (current && list.some(c => c.id === current)) {
        // keep selection
      } else if (list.length > 0) {
        setSelectedID(list[0].id);
      } else {
        setSelectedID("");
        setConversation(null);
        setMessages([]);
      }
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  const loadThread = useCallback(async (id: string, silent = false) => {
    if (!id) { setConversation(null); setMessages([]); return; }
    if (!silent) setThreadLoading(true);
    try {
      const r = await adminAPI.getConversation(id, 250);
      setConversation(r.data.conversation);
      setMessages(r.data.messages || []);
      setThreadError("");
    } catch (e: unknown) {
      if (!silent) {
        setConversation(null);
        setMessages([]);
        setThreadError(extractErr(e));
      }
    } finally {
      if (!silent) setThreadLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadConversations();
    const listPoll = setInterval(() => void loadConversations(), 6000);
    return () => clearInterval(listPoll);
  }, [loadConversations]);

  useEffect(() => {
    if (!selectedID) { setConversation(null); setMessages([]); return; }
    void loadThread(selectedID);
    const threadPoll = setInterval(() => void loadThread(selectedID, true), 4000);
    return () => clearInterval(threadPoll);
  }, [selectedID, loadThread]);

  const refreshAll = async () => {
    setRefreshing(true);
    await loadConversations(true);
    if (selectedRef.current) await loadThread(selectedRef.current, true);
    setRefreshing(false);
  };

  const sendReply = async () => {
    if (!selectedID || !reply.trim() || sending) return;
    setSending(true); setThreadError("");
    try {
      await adminAPI.sendConversationMessage(selectedID, reply.trim());
      setReply("");
      await loadThread(selectedID, true);
      await loadConversations();
    } catch (e: unknown) {
      setThreadError(extractErr(e));
    } finally {
      setSending(false);
    }
  };

  const toggleAutomation = async () => {
    if (!selectedID || !conversation) return;
    setUpdating(true); setThreadError("");
    try {
      await adminAPI.updateConversation(selectedID, { automation_paused: !conversation.automation_paused });
      await loadThread(selectedID, true);
      await loadConversations();
    } catch (e: unknown) {
      setThreadError(extractErr(e));
    } finally {
      setUpdating(false);
    }
  };

  const setStatus = async (status: string) => {
    if (!selectedID) return;
    setUpdating(true); setThreadError("");
    try {
      await adminAPI.updateConversation(selectedID, { status });
      await loadThread(selectedID, true);
      await loadConversations();
    } catch (e: unknown) {
      setThreadError(extractErr(e));
    } finally {
      setUpdating(false);
    }
  };

  const pendingApproval = messages.some(m => m.status === "awaiting_approval");

  return (
    <div>
      <PageHeader
        icon={<MessageSquare size={19} />}
        title="Conversations"
        subtitle="Shared inbox for SMS, iMessage and other Photon channels. Inbound replies, agent drafts and manual replies live in one thread per contact; manual replies bypass the agent approval queue but consent and channel rules still apply."
        badge={<Badge tone="#60a5fa">{conversations.length} conversation{conversations.length === 1 ? "" : "s"}</Badge>}
        onRefresh={refreshAll}
        refreshing={refreshing}
      />
      {error && <div style={{ color: "#fca5a5", fontSize: 11.5, marginBottom: 8 }}>{error}</div>}

      <div style={{ display: "grid", gridTemplateColumns: "minmax(230px, 300px) minmax(0, 1fr)", gap: 8, alignItems: "start" }}>
        <section className="hairline-panel" style={{ marginBottom: 0, padding: "8px 6px" }}>
          <div className="panel-title" style={{ padding: "0 4px 5px" }}>Threads</div>
          {loading ? <Empty>Loading conversations…</Empty> : conversations.length === 0 ? (
            <div style={{ padding: "0 4px" }}>
              <Empty>No conversations yet. Inbound messages from your connected channel appear here automatically once the Photon webhook URL is configured.</Empty>
              <div style={{ fontSize: 10.5, color: "var(--text-muted)", lineHeight: 1.5 }}>
                Add recipients in <Link href="/contacts" className="soft-link">Contacts</Link>, connect a channel in <Link href="/" className="soft-link">Command Centre → Connect SMS / iMessage</Link>, then run an agent with the <code>send_message</code> tool or reply here.
              </div>
            </div>
          ) : (
            <div style={{ display: "grid", gap: 2 }}>
              {conversations.map(c => {
                const active = c.id === selectedID;
                return (
                  <button
                    key={c.id}
                    type="button"
                    onClick={() => setSelectedID(c.id)}
                    style={{
                      textAlign: "left", width: "100%", cursor: "pointer", fontFamily: "inherit",
                      border: "1px solid " + (active ? "var(--accent)" : "transparent"),
                      borderLeft: active ? "2px solid var(--accent)" : "2px solid transparent",
                      background: active ? "rgba(138,180,248,0.10)" : "transparent",
                      color: "inherit", padding: "5px 6px",
                    }}
                  >
                    <div style={{ display: "flex", justifyContent: "space-between", gap: 6, alignItems: "baseline" }}>
                      <strong style={{ fontSize: 11.5, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{c.contact_name || c.contact_phone}</strong>
                      <span style={{ fontSize: 9.5, color: "var(--text-muted)", fontFamily: "var(--font-mono)", whiteSpace: "nowrap" }}>{shortTime(c.last_message_at)}</span>
                    </div>
                    <div style={{ display: "flex", gap: 4, alignItems: "center", marginTop: 2, flexWrap: "wrap" }}>
                      <Badge tone={c.platform === "imessage" ? "#60a5fa" : "#94a3b8"}>{platformLabel(c.platform)}</Badge>
                      <span style={{ fontSize: 10, color: "var(--text-muted)", fontFamily: "var(--font-mono)" }}>{c.contact_phone}</span>
                      {c.automation_paused && <Badge tone="#fbbf24">paused</Badge>}
                      {c.status === "closed" && <Badge tone="#94a3b8">closed</Badge>}
                    </div>
                    <div style={{ fontSize: 10.5, color: "var(--text-muted)", marginTop: 2, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                      {c.last_message_direction === "outbound" ? "You / agent: " : ""}{c.last_message_preview || "No messages yet"}
                    </div>
                  </button>
                );
              })}
            </div>
          )}
        </section>

        <section className="hairline-panel" style={{ marginBottom: 0, minHeight: 420 }}>
          {!selectedID ? (
            <Empty>Select a conversation to read the thread and reply.</Empty>
          ) : !conversation ? (
            <Empty>{threadLoading ? "Loading thread…" : threadError || "Conversation not found."}</Empty>
          ) : (
            <div>
              <div style={{ display: "flex", justifyContent: "space-between", gap: 8, alignItems: "flex-start", flexWrap: "wrap", marginBottom: 8 }}>
                <div style={{ minWidth: 0 }}>
                  <div style={{ display: "flex", gap: 5, alignItems: "center", flexWrap: "wrap" }}>
                    <strong style={{ fontSize: 13 }}>{conversation.contact_name || conversation.contact_phone}</strong>
                    <Badge tone={conversation.platform === "imessage" ? "#60a5fa" : "#94a3b8"}>{platformLabel(conversation.platform)}</Badge>
                    <span style={{ fontFamily: "var(--font-mono)", fontSize: 10.5, color: "var(--text-muted)" }}>{conversation.contact_phone}</span>
                    {conversation.automation_paused && <Badge tone="#fbbf24">automation paused</Badge>}
                    {conversation.status === "closed" && <Badge tone="#94a3b8">closed</Badge>}
                  </div>
                  <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 3 }}>
                    Channel {conversation.channel_name || "not connected"}
                    {conversation.external_space_id ? ` · Photon space ${conversation.external_space_id}` : " · no Photon space yet (waiting for an inbound message)"}
                    {" · "}<Link href="/contacts" className="soft-link">Contact record</Link>
                  </div>
                </div>
                {canMutate && (
                  <div style={{ display: "flex", gap: 5, flexWrap: "wrap" }}>
                    <Btn onClick={() => void toggleAutomation()} disabled={updating} title="Pause or resume agent automation for this thread (human takeover)">
                      {conversation.automation_paused ? <Play size={12} /> : <Pause size={12} />}
                      {updating ? "Saving…" : conversation.automation_paused ? "Resume automation" : "Pause automation"}
                    </Btn>
                    {conversation.status === "closed" ? (
                      <Btn onClick={() => void setStatus("open")} disabled={updating}>Reopen</Btn>
                    ) : (
                      <Btn onClick={() => void setStatus("closed")} disabled={updating}>Close thread</Btn>
                    )}
                    <Btn onClick={() => void refreshAll()} disabled={refreshing} title="Refresh thread"><RefreshCw size={12} /></Btn>
                  </div>
                )}
              </div>

              {pendingApproval && (
                <div style={{ marginBottom: 8, border: "1px solid var(--border)", borderLeft: "2px solid #fbbf24", background: "var(--tint-neutral)", padding: "5px 8px", fontSize: 11, color: "#fcd34d" }}>
                  This thread has a draft waiting for human approval. <Link href="/approvals" className="soft-link">Open Approvals →</Link>
                </div>
              )}
              {threadError && <div style={{ marginBottom: 8, fontSize: 11.5, color: "#fca5a5" }}>{threadError}</div>}

              <div style={{ display: "grid", gap: 8, marginBottom: 10, paddingBottom: 4 }}>
                {messages.length === 0 ? <Empty>No messages in this thread yet.</Empty> : messages.map(m => (
                  <div key={m.id} style={{ display: "flex", flexDirection: "column", alignItems: m.direction === "outbound" ? "flex-end" : "flex-start" }}>
                    <div style={{
                      maxWidth: "82%", border: "1px solid var(--border)",
                      borderLeft: `2px solid ${m.direction === "outbound" ? "var(--accent)" : "#a78bfa"}`,
                      background: m.direction === "outbound" ? "var(--tint-neutral-strong)" : "var(--tint-neutral)",
                      padding: "6px 8px", fontSize: 12, whiteSpace: "pre-wrap", lineHeight: 1.45, wordBreak: "break-word",
                    }}>
                      {m.body}
                    </div>
                    <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center", marginTop: 2, fontSize: 9.5, color: "var(--text-muted)", fontFamily: "var(--font-mono)" }}>
                      <span>{m.direction === "outbound" ? (m.agent_name ? `agent · ${m.agent_name}` : "you") : "contact"}</span>
                      <Badge tone={msgTone(m.status)}>{m.status}</Badge>
                      <span>{fmtDate(m.created_at)}</span>
                      {m.direction === "outbound" && m.provider_message_id && <span>provider {m.provider_message_id}</span>}
                      {m.trace_id && <Link href={`/traces?trace=${encodeURIComponent(m.trace_id)}`} className="soft-link" style={{ fontSize: 9.5 }}>trace</Link>}
                    </div>
                    {m.error && <div style={{ fontSize: 10, color: "#fca5a5", marginTop: 2, maxWidth: "82%" }}>{m.error}</div>}
                  </div>
                ))}
              </div>

              {canMutate ? (
                <div style={{ borderTop: "1px solid var(--border)", paddingTop: 8 }}>
                  <textarea
                    value={reply}
                    onChange={e => setReply(e.target.value)}
                    rows={3}
                    maxLength={4000}
                    placeholder="Write a reply as a human… (queued immediately for the message.send worker)"
                    aria-label="Reply message"
                    style={{
                      width: "100%", padding: "6px 8px", fontSize: 12, lineHeight: 1.45, resize: "vertical",
                      background: "var(--bg-primary)", color: "var(--text-primary)", border: "1px solid var(--border)",
                      fontFamily: "inherit", boxSizing: "border-box",
                    }}
                  />
                  <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginTop: 6 }}>
                    <Btn variant="primary" onClick={() => void sendReply()} disabled={sending || !reply.trim()}>
                      <Send size={12} /> {sending ? "Queueing…" : "Send reply"}
                    </Btn>
                    <InlineNote>
                      Manual replies skip the agent approval queue; opt-out, channel rules and the worker send still apply. {conversation.external_space_id ? "" : "A Photon space is required before a message can be delivered — wait for the contact to message first."}
                    </InlineNote>
                  </div>
                </div>
              ) : (
                <InlineNote>Read-only: replying and changing conversation settings require the Agent Operations console permission.</InlineNote>
              )}
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
