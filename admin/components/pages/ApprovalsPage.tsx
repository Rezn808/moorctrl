"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import { adminAPI, MessageApproval } from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Empty, Panel, extractErr, fmtDate } from "@/components/ui";
import { Badge, Btn, Select, TextInput, Toolbar } from "@/components/control-plane/shared";
import { Check, ClipboardCheck, RefreshCw, X } from "lucide-react";

function statusTone(status: string): string {
  switch (status) {
    case "pending": return "#fbbf24";
    case "approved": return "#60a5fa";
    case "sent": return "#4ade80";
    case "rejected": case "failed": case "cancelled": return "#f87171";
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

export function ApprovalsPage() {
  const { overview, notify } = useConsole();
  const canMutate = overview.operator.can_mutate;

  const [approvals, setApprovals] = useState<MessageApproval[]>([]);
  const [statusFilter, setStatusFilter] = useState("pending");
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");
  const [edits, setEdits] = useState<Record<string, string>>({});
  const [reasons, setReasons] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState("");

  const load = useCallback(async (spin = false) => {
    if (spin) setRefreshing(true);
    try {
      const r = await adminAPI.listApprovals(statusFilter === "all" ? "" : statusFilter, 150);
      setApprovals(r.data.approvals || []);
      setError("");
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, [statusFilter]);

  useEffect(() => {
    void load();
    const id = setInterval(() => void load(), 8000);
    return () => clearInterval(id);
  }, [load]);

  const pendingCount = approvals.filter(a => a.status === "pending").length;

  const approve = async (a: MessageApproval) => {
    const edited = (edits[a.id] ?? a.body).trim();
    if (!edited) { setError("Message body cannot be empty."); return; }
    setBusy(`${a.id}:approve`); setError("");
    try {
      await adminAPI.approveMessage(a.id, edited !== a.body ? edited : undefined);
      notify(`Message to ${a.contact_name || a.to_handle} approved and queued for sending.`);
      setEdits(cur => { const next = { ...cur }; delete next[a.id]; return next; });
      await load();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const reject = async (a: MessageApproval) => {
    setBusy(`${a.id}:reject`); setError("");
    try {
      await adminAPI.rejectMessage(a.id, (reasons[a.id] || "").trim());
      notify(`Message to ${a.contact_name || a.to_handle} rejected.`);
      setReasons(cur => { const next = { ...cur }; delete next[a.id]; return next; });
      await load();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  return (
    <div>
      <PageHeader
        icon={<ClipboardCheck size={19} />}
        title="Approvals"
        subtitle="Human approval queue for agent-drafted messages. When an agent with guardrails requiring human approval (or autonomy other than execute_auto) uses send_message, the draft waits here. Review, edit the text if needed, approve to queue it for the worker, or reject with a reason."
        badge={<Badge tone={pendingCount > 0 ? "#fbbf24" : "#4ade80"}>{pendingCount} pending in this view</Badge>}
        onRefresh={() => load(true)}
        refreshing={refreshing}
        actions={
          <Toolbar>
            <Select value={statusFilter} onChange={e => setStatusFilter(e.target.value)} style={{ width: 150 }} aria-label="Filter approvals by status">
              <option value="pending">Pending</option>
              <option value="all">All statuses</option>
              <option value="approved">Approved</option>
              <option value="sent">Sent</option>
              <option value="rejected">Rejected</option>
              <option value="failed">Failed</option>
            </Select>
          </Toolbar>
        }
      />
      {error && <div style={{ color: "#fca5a5", fontSize: 11.5, marginBottom: 8 }}>{error}</div>}
      {!canMutate && (
        <div style={{ marginBottom: 8 }}>
          <div className="cell-box" style={{ fontSize: 11, color: "var(--text-muted)" }}>
            Read-only: approving or rejecting drafts requires the Agent Operations console permission.
          </div>
        </div>
      )}

      <Panel
        title="Message approvals"
        subtitle="Approving sends the edited body through the message.send worker job; the result (sent, provider id or failure) appears in the conversation thread. Rejected messages are never sent."
        right={
          <Toolbar>
            <button type="button" className="pill-button" onClick={() => void load(true)} disabled={refreshing}>
              <RefreshCw size={12} /> Refresh
            </button>
          </Toolbar>
        }
      >
        {loading && approvals.length === 0 ? <Empty>Loading approvals…</Empty> : approvals.length === 0 ? (
          <Empty>
            {statusFilter === "pending"
              ? "No messages are waiting for approval. When an agent with approval guardrails drafts a message with send_message it appears here."
              : "No approvals match this filter."}
          </Empty>
        ) : (
          <div style={{ display: "grid", gap: 8 }}>
            {approvals.map(a => {
              const pending = a.status === "pending";
              const edited = edits[a.id] ?? a.body;
              return (
                <div key={a.id} className="cell-box" style={{ borderLeft: `2px solid ${statusTone(a.status)}`, padding: "8px 10px" }}>
                  <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginBottom: 5 }}>
                    <strong style={{ fontSize: 12.5 }}>{a.contact_name || a.to_handle || a.contact_phone || "Unknown recipient"}</strong>
                    <span style={{ fontFamily: "var(--font-mono)", fontSize: 10.5, color: "var(--text-muted)" }}>{a.to_handle || a.contact_phone}</span>
                    <Badge tone={a.platform === "imessage" ? "#60a5fa" : "#94a3b8"}>{platformLabel(a.platform)}</Badge>
                    <Badge tone={statusTone(a.status)}>{a.status}</Badge>
                    {a.agent_name && <Badge tone="#a78bfa">agent · {a.agent_name}</Badge>}
                    <span style={{ fontSize: 10, color: "var(--text-muted)" }}>requested {fmtDate(a.created_at)}</span>
                    <span style={{ flex: 1 }} />
                    {a.trace_id && <Link href={`/traces?trace=${encodeURIComponent(a.trace_id)}`} className="soft-link">trace →</Link>}
                    {a.conversation_id && <Link href="/inbox" className="soft-link">inbox →</Link>}
                  </div>

                  {pending ? (
                    <>
                      <textarea
                        value={edited}
                        onChange={e => setEdits(cur => ({ ...cur, [a.id]: e.target.value }))}
                        rows={3}
                        maxLength={8000}
                        aria-label="Draft message body"
                        style={{
                          width: "100%", padding: "6px 8px", fontSize: 12, lineHeight: 1.45, resize: "vertical",
                          background: "var(--bg-primary)", color: "var(--text-primary)", border: "1px solid var(--border)",
                          fontFamily: "inherit", boxSizing: "border-box",
                        }}
                      />
                      {edited !== a.body && <div style={{ fontSize: 10, color: "#93c5fd", marginTop: 3 }}>Edited — the approved text will replace the agent draft.</div>}
                      {canMutate && (
                        <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginTop: 6 }}>
                          <Btn variant="primary" onClick={() => void approve(a)} disabled={busy !== ""} title="Approve and queue the message for sending">
                            <Check size={12} /> {busy === `${a.id}:approve` ? "Approving…" : "Approve & send"}
                          </Btn>
                          <div style={{ display: "flex", gap: 4, alignItems: "center", flex: "1 1 240px" }}>
                            <TextInput
                              value={reasons[a.id] || ""}
                              onChange={e => setReasons(cur => ({ ...cur, [a.id]: e.target.value }))}
                              placeholder="Optional rejection reason…"
                              maxLength={300}
                              aria-label="Rejection reason"
                            />
                            <Btn variant="danger" onClick={() => void reject(a)} disabled={busy !== ""} title="Reject the draft; nothing is sent">
                              <X size={12} /> {busy === `${a.id}:reject` ? "Rejecting…" : "Reject"}
                            </Btn>
                          </div>
                        </div>
                      )}
                    </>
                  ) : (
                    <>
                      <div style={{ borderLeft: "1px solid var(--border)", padding: "4px 8px", fontSize: 12, lineHeight: 1.5, whiteSpace: "pre-wrap", background: "var(--tint-neutral)", marginBottom: 4 }}>
                        {a.body}
                      </div>
                      <div style={{ display: "flex", gap: 8, flexWrap: "wrap", fontSize: 10, color: "var(--text-muted)" }}>
                        {a.reason && <span>{a.status === "rejected" ? "Reason" : "Why approval was required"}: {a.reason}</span>}
                        {a.decided_at && <span>{a.status === "rejected" ? "Rejected" : "Approved"} {fmtDate(a.decided_at)}</span>}
                      </div>
                    </>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </Panel>
    </div>
  );
}
