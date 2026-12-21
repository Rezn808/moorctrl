"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import {
  adminAPI, EventCounts, EventRecord, Job, JobCounts, ProviderConnection,
} from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Empty, JsonBlock, Panel, extractErr, fmtDate, fmtDuration } from "@/components/ui";
import { Badge, Btn, Select, Toolbar } from "@/components/control-plane/shared";
import { Database, Play, RefreshCw, RotateCcw } from "lucide-react";

function stateTone(status: string): string {
  switch (status) {
    case "succeeded": case "processed": case "healthy": return "#4ade80";
    case "running": case "processing": return "#60a5fa";
    case "queued": case "pending": case "failed": return "#fbbf24";
    case "dead": case "unhealthy": return "#f87171";
    default: return "var(--text-muted)";
  }
}

function jobDuration(job: Job): string {
  if (!job.started_at || !job.finished_at) return "—";
  const ms = new Date(job.finished_at).getTime() - new Date(job.started_at).getTime();
  return Number.isFinite(ms) && ms >= 0 ? fmtDuration(ms) : "—";
}

function MiniStat({ label, value, tone }: { label: string; value: number; tone?: string }) {
  return (
    <div style={{ minWidth: 82, border: "1px solid var(--border)", background: "var(--tint-neutral-strong)", padding: "5px 7px" }}>
      <div className="kv-label" style={{ fontSize: 8.5, letterSpacing: "0.1em", marginBottom: 1 }}>{label}</div>
      <div style={{ fontSize: 17, fontWeight: 700, color: tone, fontVariantNumeric: "tabular-nums", lineHeight: 1.25 }}>{value}</div>
    </div>
  );
}

export function JobsPage() {
  const { overview, notify } = useConsole();
  const canMutate = overview.operator.can_mutate;

  const [jobs, setJobs] = useState<Job[]>([]);
  const [jobCounts, setJobCounts] = useState<JobCounts | null>(null);
  const [events, setEvents] = useState<EventRecord[]>([]);
  const [eventCounts, setEventCounts] = useState<EventCounts | null>(null);
  const [providers, setProviders] = useState<ProviderConnection[]>([]);
  const [jobFilter, setJobFilter] = useState("");
  const [eventFilter, setEventFilter] = useState("");
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");

  const load = useCallback(async (spin = false) => {
    if (spin) setRefreshing(true);
    try {
      const [jobsRes, evRes, provRes] = await Promise.all([
        adminAPI.listJobs({ limit: 60, status: jobFilter || undefined }),
        adminAPI.listEvents({ limit: 60, status: eventFilter || undefined }),
        adminAPI.listProviders(),
      ]);
      setJobs(jobsRes.data.jobs || []);
      setJobCounts(jobsRes.data.counts);
      setEvents(evRes.data.events || []);
      setEventCounts(evRes.data.counts);
      setProviders(provRes.data.providers || []);
      setError("");
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, [jobFilter, eventFilter]);

  useEffect(() => {
    void load();
    const id = setInterval(() => void load(), 5000);
    return () => clearInterval(id);
  }, [load]);

  const pendingProviders = useMemo(() => providers.filter(p => p.health_status !== "healthy").length, [providers]);

  const retryJob = async (id: string) => {
    setBusy(`${id}:retry`); setError("");
    try {
      await adminAPI.retryJob(id);
      notify("Job queued for another attempt.");
      await load();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const replayEvent = async (id: string) => {
    setBusy(`${id}:replay`); setError("");
    try {
      await adminAPI.replayEvent(id);
      notify("Event queued for replay.");
      await load();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const probeAll = async () => {
    if (providers.length === 0) return;
    setBusy("probe-all"); setError("");
    try {
      let queued = 0;
      for (const p of providers) {
        const r = await adminAPI.probeProvider(p.id);
        if (!r.data.deduplicated) queued++;
      }
      notify(queued > 0 ? `Queued ${queued} provider probe${queued === 1 ? "" : "s"}.` : "Provider probes are already queued.");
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
        icon={<Database size={19} />}
        title="Jobs & Events"
        subtitle="Durable background jobs and domain events. Runtime and control-plane actions emit events (run outcomes, provider changes); the embedded worker turns them into jobs — such as provider health probes — with bounded attempts and retries."
        badge={
          <Badge tone={(jobCounts?.dead || 0) + (eventCounts?.dead || 0) > 0 ? "#f87171" : "#4ade80"}>
            {(jobCounts?.queued || 0) + (jobCounts?.running || 0)} active jobs · {(eventCounts?.pending || 0) + (eventCounts?.processing || 0)} pending events
          </Badge>
        }
        onRefresh={() => load(true)}
        refreshing={refreshing}
        actions={canMutate && providers.length > 0 ? (
          <Btn variant="primary" onClick={() => void probeAll()} disabled={busy !== ""}>
            <Play size={12} /> {busy === "probe-all" ? "Queueing…" : `Probe ${providers.length} provider${providers.length === 1 ? "" : "s"}`}
          </Btn>
        ) : undefined}
      />
      {error && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 10 }}>{error}</div>}
      {!canMutate && (
        <div style={{ fontSize: 11, color: "var(--text-muted)", marginBottom: 10 }}>
          Read-only: retrying jobs, replaying events and queueing provider probes require the Agent Operations console permission.
        </div>
      )}

      <section className="hairline-panel">
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(320px, 1fr))", gap: 8 }}>
          <div>
            <div className="panel-title" style={{ marginBottom: 5 }}>Jobs</div>
            <div style={{ display: "flex", gap: 4, flexWrap: "wrap" }}>
              <MiniStat label="Queued" value={jobCounts?.queued ?? 0} tone={(jobCounts?.queued || 0) > 0 ? "#fbbf24" : undefined} />
              <MiniStat label="Running" value={jobCounts?.running ?? 0} tone={(jobCounts?.running || 0) > 0 ? "#60a5fa" : undefined} />
              <MiniStat label="Succeeded" value={jobCounts?.succeeded ?? 0} tone="#4ade80" />
              <MiniStat label="Failed" value={jobCounts?.failed ?? 0} tone={(jobCounts?.failed || 0) > 0 ? "#fbbf24" : undefined} />
              <MiniStat label="Dead" value={jobCounts?.dead ?? 0} tone={(jobCounts?.dead || 0) > 0 ? "#f87171" : undefined} />
            </div>
          </div>
          <div>
            <div className="panel-title" style={{ marginBottom: 5 }}>Events</div>
            <div style={{ display: "flex", gap: 4, flexWrap: "wrap" }}>
              <MiniStat label="Pending" value={eventCounts?.pending ?? 0} tone={(eventCounts?.pending || 0) > 0 ? "#fbbf24" : undefined} />
              <MiniStat label="Processing" value={eventCounts?.processing ?? 0} tone={(eventCounts?.processing || 0) > 0 ? "#60a5fa" : undefined} />
              <MiniStat label="Processed" value={eventCounts?.processed ?? 0} tone="#4ade80" />
              <MiniStat label="Failed" value={eventCounts?.failed ?? 0} tone={(eventCounts?.failed || 0) > 0 ? "#fbbf24" : undefined} />
              <MiniStat label="Dead" value={eventCounts?.dead ?? 0} tone={(eventCounts?.dead || 0) > 0 ? "#f87171" : undefined} />
            </div>
          </div>
        </div>
        <div style={{ fontSize: 10.5, color: "var(--text-muted)", marginTop: 8, lineHeight: 1.45 }}>
          Worker runs in-process and polls every few seconds. Failed jobs retry with backoff before becoming dead; retrying a dead job resets it. Provider probes mark connections healthy or unhealthy in Model Providers. {providers.length > 0 ? `${pendingProviders} of ${providers.length} connection${providers.length === 1 ? "" : "s"} not currently healthy.` : ""}
        </div>
      </section>

      <Panel
        title="Background jobs"
        subtitle="Job history newest first. The probe job checks a provider's models endpoint and records health on the connection."
        right={
          <Toolbar>
            <Select value={jobFilter} onChange={e => setJobFilter(e.target.value)} style={{ width: 150 }} aria-label="Filter jobs by status">
              <option value="">All statuses</option>
              <option value="queued">queued</option>
              <option value="running">running</option>
              <option value="succeeded">succeeded</option>
              <option value="failed">failed</option>
              <option value="dead">dead</option>
            </Select>
            <button type="button" className="pill-button" onClick={() => void load(true)} disabled={refreshing}><RefreshCw size={12} /> Refresh</button>
          </Toolbar>
        }
      >
        {loading ? <Empty>Loading jobs…</Empty> : jobs.length === 0 ? <Empty>No jobs recorded yet. Create a provider connection to trigger a provider probe.</Empty> : (
          <div style={{ overflowX: "auto" }}>
            <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
              <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                <th style={th}>Created</th><th style={th}>Kind</th><th style={th}>Status</th><th style={th}>Attempts</th>
                <th style={th}>Duration</th><th style={th}>Error</th><th style={th}>Detail</th><th style={th}>Actions</th>
              </tr></thead>
              <tbody>{jobs.map(job => (
                <tr key={job.id} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                  <td style={{ ...td, whiteSpace: "nowrap", color: "var(--text-muted)" }}>{fmtDate(job.created_at)}</td>
                  <td style={{ ...td, fontFamily: "var(--font-mono)", fontSize: 10 }}>{job.kind}</td>
                  <td style={td}><Badge tone={stateTone(job.status)}>{job.status}</Badge></td>
                  <td style={td}>{job.attempts} / {job.max_attempts}</td>
                  <td style={td}>{jobDuration(job)}</td>
                  <td style={{ ...td, maxWidth: 260, color: job.error ? "#fca5a5" : "var(--text-muted)", wordBreak: "break-word" }}>{job.error || "—"}</td>
                  <td style={td}>
                    <details>
                      <summary style={{ cursor: "pointer", color: "var(--accent)", fontSize: 10 }}>payload / result</summary>
                      <div style={{ display: "grid", gap: 5, marginTop: 5, minWidth: 240 }}>
                        <div><div style={{ fontSize: 9, color: "var(--text-muted)", marginBottom: 2 }}>Payload</div><JsonBlock value={job.payload} max={1200} /></div>
                        <div><div style={{ fontSize: 9, color: "var(--text-muted)", marginBottom: 2 }}>Result</div><JsonBlock value={job.result} max={1200} /></div>
                      </div>
                    </details>
                  </td>
                  <td style={td}>
                    {(job.status === "failed" || job.status === "dead") && canMutate && (
                      <Btn onClick={() => void retryJob(job.id)} disabled={busy !== ""}>
                        <RotateCcw size={12} /> {busy === `${job.id}:retry` ? "Retrying…" : "Retry"}
                      </Btn>
                    )}
                  </td>
                </tr>
              ))}</tbody>
            </table>
          </div>
        )}
      </Panel>

      <Panel
        title="Domain events"
        subtitle="Events are recorded before side effects and processed by the worker. Replaying a processed, failed or dead event runs its handlers again (for example re-queueing a provider probe)."
        right={
          <Toolbar>
            <Select value={eventFilter} onChange={e => setEventFilter(e.target.value)} style={{ width: 150 }} aria-label="Filter events by status">
              <option value="">All statuses</option>
              <option value="pending">pending</option>
              <option value="processing">processing</option>
              <option value="processed">processed</option>
              <option value="failed">failed</option>
              <option value="dead">dead</option>
            </Select>
          </Toolbar>
        }
      >
        {loading ? <Empty>Loading events…</Empty> : events.length === 0 ? <Empty>No events recorded yet. Provider changes and agent runs emit events.</Empty> : (
          <div style={{ overflowX: "auto" }}>
            <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
              <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                <th style={th}>Created</th><th style={th}>Topic</th><th style={th}>Status</th><th style={th}>Attempts</th>
                <th style={th}>Processed</th><th style={th}>Error</th><th style={th}>Payload</th><th style={th}>Actions</th>
              </tr></thead>
              <tbody>{events.map(ev => (
                <tr key={ev.id} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                  <td style={{ ...td, whiteSpace: "nowrap", color: "var(--text-muted)" }}>{fmtDate(ev.created_at)}</td>
                  <td style={{ ...td, fontFamily: "var(--font-mono)", fontSize: 10, color: "var(--accent)" }}>{ev.topic}</td>
                  <td style={td}><Badge tone={stateTone(ev.status)}>{ev.status}</Badge></td>
                  <td style={td}>{ev.attempts} / {ev.max_attempts}</td>
                  <td style={{ ...td, whiteSpace: "nowrap", color: "var(--text-muted)" }}>{ev.processed_at ? fmtDate(ev.processed_at) : "—"}</td>
                  <td style={{ ...td, maxWidth: 220, color: ev.error ? "#fca5a5" : "var(--text-muted)", wordBreak: "break-word" }}>{ev.error || "—"}</td>
                  <td style={td}>
                    <details>
                      <summary style={{ cursor: "pointer", color: "var(--accent)", fontSize: 10 }}>payload</summary>
                      <div style={{ marginTop: 5, minWidth: 240 }}><JsonBlock value={ev.payload} max={1200} /></div>
                    </details>
                  </td>
                  <td style={td}>
                    {(ev.status === "processed" || ev.status === "failed" || ev.status === "dead") && canMutate && (
                      <Btn onClick={() => void replayEvent(ev.id)} disabled={busy !== ""}>
                        <RotateCcw size={12} /> {busy === `${ev.id}:replay` ? "Replaying…" : "Replay"}
                      </Btn>
                    )}
                  </td>
                </tr>
              ))}</tbody>
            </table>
          </div>
        )}
      </Panel>
    </div>
  );
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
