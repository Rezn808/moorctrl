"use client";

import Link from "next/link";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/ui";
import { Badge, riskTone } from "@/components/control-plane/shared";
import { BookOpen } from "lucide-react";

export function GuidePage() {
  const { overview } = useConsole();
  const { catalog, runtime } = overview;

  return (
    <div>
      <PageHeader
        icon={<BookOpen size={19} />}
        title="Framework Guide"
        subtitle="How moorCtlr composes providers, agents, permissions, workflow sequences, the runtime, memory, traces and background queues. Everything here is implemented in the open-source server in this repository."
        badge={<Badge tone="#60a5fa">{overview.policy_version}</Badge>}
      />

      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(360px, 1fr))", gap: 16 }}>
        <Panel title="1 · Two independent authorization layers" subtitle="Human console access and AI capability grants bound each other">
          <div style={{ display: "grid", gap: 8, fontSize: 11.5, color: "var(--text-secondary)", lineHeight: 1.6 }}>
            <div><strong style={{ color: "var(--text-primary)" }}>Console tabs</strong> gate what a person can do: <code>agent:/operations</code>, <code>agent:/policies</code>, <code>agent:/runs</code>, <code>agent:/audit</code>. Super admins implicitly hold every tab. Tabs are re-resolved from the database on every request.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>AI permissions</strong> gate what an agent may do. They are explicit catalog-validated grants; a skill only runs when it is attached, active and every required permission is granted.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>Anti-escalation.</strong> A delegated operator cannot grant an AI permission that requires console tabs they do not hold. <code>execute_auto</code>, waiving human approval and operator management are super-admin only.</div>
            <div>Open <Link href="/policies" className="soft-link">Policies &amp; Permissions</Link> to run the simulator and inspect the permission catalog.</div>
          </div>
        </Panel>

        <Panel title="2 · Authorization decision pipeline" subtitle="Every simulator call and runtime run returns explainable checks">
          <ol style={{ margin: 0, paddingLeft: 18, display: "grid", gap: 5, fontSize: 11.5, color: "var(--text-secondary)", lineHeight: 1.55 }}>
            <li><strong>target</strong> — agent and/or team exist; unknown permissions denied.</li>
            <li><strong>team_membership</strong> — agent must belong to the team when both are supplied.</li>
            <li><strong>team_member</strong> — a team-only request picks the first active member that satisfies the request.</li>
            <li><strong>agent_status / team_status</strong> — only <code>active</code> targets pass; drafts, paused and archived fail closed.</li>
            <li><strong>permission</strong> — requested capability must be in the team-scoped effective set (ceiling = intersection).</li>
            <li><strong>skill / skill_stage</strong> — skill must be registered, active, attached, permitted and in the requested stage.</li>
            <li><strong>stage_coverage</strong> — at least one effective skill must cover the requested stage.</li>
            <li><strong>autonomy</strong> — <code>suggest</code> cannot draft; external execution requires <code>execute_with_approval</code> or <code>execute_auto</code>.</li>
            <li><strong>channel_guardrail</strong> — external actions require the channel in the combined allowlist; empty allows nothing.</li>
          </ol>
        </Panel>

        <Panel title="3 · Model providers & protocols" subtitle="One runtime, any provider connection">
          <div style={{ display: "grid", gap: 8, fontSize: 11.5, color: "var(--text-secondary)", lineHeight: 1.6 }}>
            <div><strong style={{ color: "var(--text-primary)" }}>OpenAI-compatible</strong> (<code>/chat/completions</code> + function calling): OpenAI, OpenRouter, Groq, Together, Mistral, DeepSeek, xAI, Google Gemini&apos;s OpenAI-compatible layer, vLLM, Ollama, LM Studio, llama.cpp, LiteLLM.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>Anthropic Messages API</strong> (<code>/v1/messages</code>): messages are translated to alternating user/assistant content blocks with <code>tool_use</code> / <code>tool_result</code> translation and <code>input_schema</code> tools.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>Resolution.</strong> Provider: request <code>connection_id</code> → default stored connection → environment fallback. Model: request <code>model</code> → agent override → connection default model → environment default model.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>Secrets.</strong> API keys are encrypted at rest with AES-256-GCM (<code>MOORCTL_SECRET_KEY</code>), write-only, and never written to traces, events or audit snapshots. Manage them in <Link href="/providers" className="soft-link">Model Providers</Link>.</div>
          </div>
        </Panel>

        <Panel title="4 · Agent &amp; team lifecycle" subtitle="Fail-closed statuses and guardrails">
          <div style={{ display: "grid", gap: 8, fontSize: 11.5, color: "var(--text-secondary)", lineHeight: 1.6 }}>
            <div><code>draft → active ⇄ paused → archived</code>. New agents and teams start as drafts with no permissions, <code>suggest</code> autonomy and default guardrails (human approval required, no outbound channels, 10 actions/day).</div>
            <div><strong style={{ color: "var(--text-primary)" }}>Team ceilings</strong> only restrict: effective permissions are <code>union(member permissions) ∩ ceiling</code>; each member&apos;s skills are re-evaluated under the ceiling.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>Guardrails combine stricter</strong>: approval required if either requires it, channels intersected, lower daily cap.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>Activation re-validates everything</strong>; disabling or tightening a skill attached to an active agent is rejected.</div>
            <div>Manage agents in <Link href="/operations?tab=agents" className="soft-link">AI Agents</Link> and teams in <Link href="/operations?tab=teams" className="soft-link">AI Teams</Link>.</div>
          </div>
        </Panel>

        <Panel title="5 · Signals → Sequences → Execution" subtitle="How work is triggered, composed and observed">
          <div style={{ display: "grid", gap: 8, fontSize: 11.5, color: "var(--text-secondary)", lineHeight: 1.6 }}>
            <div><strong style={{ color: "var(--text-primary)" }}>Signals (events).</strong> Runtime and control-plane actions emit durable signals: <code>agent.run.completed</code>, <code>agent.run.failed</code>, <code>provider.created</code>, <code>provider.updated</code>, <code>provider.deleted</code>. See <Link href="/jobs" className="soft-link">Jobs &amp; Events</Link>.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>Jobs.</strong> The embedded worker turns signals into work — for example a failed run or a changed provider schedules a <code>provider.probe</code> job with bounded retries (failed → dead) and health written back to the connection.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>Sequences (workflows).</strong> Compose the canonical 11-stage pipeline from stage, AI agent, AI team and approval-gate blocks. Every save creates a version; publishing requires every block to resolve to active, satisfied agents or teams. See <Link href="/operations?tab=workflows" className="soft-link">Workflows &amp; Sequences</Link>.</div>
            <div><strong style={{ color: "var(--text-primary)" }}>Execution.</strong> Invoke agents from the <Link href="/run" className="soft-link">Run Console</Link>; inspect stages and spans in <Link href="/traces" className="soft-link">Execution Traces</Link>.</div>
          </div>
        </Panel>

        <Panel title="6 · Runtime loop &amp; tools" subtitle="What happens during one run">
          <div style={{ display: "grid", gap: 8, fontSize: 11.5, color: "var(--text-secondary)", lineHeight: 1.6 }}>
            <div>Request validated → control plane re-authorized → provider connection resolved → tools filtered by effective permissions → context assembled (agent definition, effective skills, guardrails, available tools, relevant facts, last 12 session turns) → bounded model/tool loop → assistant turn stored → trace finished with tokens and estimated cost.</div>
            <div>A tool the agent is not permitted to use is never offered to the model; if the model asks anyway, the call is refused and recorded as a failed span.</div>
            <div>External capabilities (<code>message.send</code>, <code>content.publish</code>, <code>workflow.execute</code>) are governance definitions: moorCtlr stores, evaluates and simulates them, but connect your own executor and approval gate to act on them.</div>
            <div>Tool access is summarized in <Link href="/tools" className="soft-link">Tool Registry</Link>.</div>
          </div>
        </Panel>
      </div>

      <Panel title="Canonical 11-stage workflow" subtitle="Stages, descriptions and the recorded span stages each one aggregates in traces" right={<Badge tone="#60a5fa">{catalog.stages.length} stages</Badge>}>
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(240px, 1fr))", gap: 8 }}>
          {catalog.stages.map(stage => (
            <div key={stage.key} style={{ border: "1px solid var(--border)", borderRadius: 8, padding: 9, background: "var(--bg-primary)" }}>
              <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginBottom: 4 }}>
                <strong style={{ fontSize: 12 }}>{stage.label}</strong>
                <span style={{ fontSize: 10, color: "var(--text-muted)", fontFamily: "monospace" }}>{stage.key}</span>
              </div>
              <div style={{ fontSize: 11, color: "var(--text-muted)", lineHeight: 1.5, marginBottom: 6 }}>{stage.description}</div>
              <div style={{ display: "flex", gap: 4, flexWrap: "wrap" }}>
                {stage.span_match.map(s => <Badge key={s} tone="#94a3b8">{s}</Badge>)}
              </div>
            </div>
          ))}
        </div>
      </Panel>

      <Panel title="AI permission catalog" subtitle="Capability grants, risk and the console tabs required to grant them" right={<Badge tone="#60a5fa">{catalog.ai_permissions.length} permissions</Badge>}>
        <div style={{ overflowX: "auto" }}>
          <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
            <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
              <th style={th}>Capability</th><th style={th}>Key</th><th style={th}>Group</th><th style={th}>Risk</th><th style={th}>Side effect</th><th style={th}>Console access required to grant</th>
            </tr></thead>
            <tbody>{catalog.ai_permissions.map(perm => (
              <tr key={perm.key} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                <td style={td}><strong>{perm.label}</strong><div style={{ fontSize: 10, color: "var(--text-muted)", lineHeight: 1.45, maxWidth: 300 }}>{perm.description}</div></td>
                <td style={{ ...td, fontFamily: "monospace", fontSize: 10 }}>{perm.key}</td>
                <td style={td}>{perm.group}</td>
                <td style={td}><Badge tone={riskTone(perm.risk)}>{perm.risk}</Badge></td>
                <td style={td}>{perm.external ? <Badge tone="#c084fc">external</Badge> : <span style={{ color: "var(--text-muted)" }}>none</span>}</td>
                <td style={td}>{perm.requires.length === 0 ? <span style={{ color: "var(--text-muted)" }}>any control-plane operator</span> : perm.requires.map(r => <Badge key={r} tone="#94a3b8">{r}</Badge>)} <span style={{ fontSize: 10, color: "var(--text-muted)" }}>or super admin</span></td>
              </tr>
            ))}</tbody>
          </table>
        </div>
      </Panel>

      <Panel title="Runtime tools & memory" subtitle="Built-in tools and the permission each requires" right={<Badge tone="#60a5fa">{runtime.tools.length} tools</Badge>}>
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(260px, 1fr))", gap: 8 }}>
          {runtime.tools.map(tool => (
            <div key={tool.name} style={{ border: "1px solid var(--border)", borderRadius: 8, padding: 9, background: "var(--bg-primary)" }}>
              <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginBottom: 4 }}>
                <strong style={{ fontSize: 12, fontFamily: "monospace" }}>{tool.name}</strong>
                {tool.required_permissions.length === 0
                  ? <Badge tone="#4ade80">no permission needed</Badge>
                  : tool.required_permissions.map(p => <Badge key={p} tone="#60a5fa">{p}</Badge>)}
              </div>
              <div style={{ fontSize: 11, color: "var(--text-muted)", lineHeight: 1.5 }}>{tool.description}</div>
            </div>
          ))}
        </div>
        <p style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 10, marginBottom: 0, lineHeight: 1.55 }}>
          Conversation turns are stored per agent + session and the last 12 are replayed as chat history. Durable facts are upserted by normalized key through <code>store_memory</code>, searched by <code>search_memory</code>, listed by <code>recall_memory</code>, and injected into the prompt when they match the request. Explore them in <Link href="/memory" className="soft-link">Memory Explorer</Link>.
        </p>
      </Panel>
    </div>
  );
}

const th: React.CSSProperties = { padding: "6px 8px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap" };
const td: React.CSSProperties = { padding: "7px 8px", verticalAlign: "top" };
