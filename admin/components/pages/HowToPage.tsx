"use client";

import Link from "next/link";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/ui";
import { Badge } from "@/components/control-plane/shared";
import { GraduationCap } from "lucide-react";

export function HowToPage() {
  const { overview } = useConsole();
  const activeAgents = overview.agents.filter(a => a.status === "active");

  const steps: Array<{ title: string; body: string; links: Array<{ href: string; label: string }> }> = [
    {
      title: "Connect a model provider",
      body: "Open Model Providers → New connection. Pick a preset (OpenAI, Anthropic, Google Gemini, OpenRouter, Groq, Together, Mistral, DeepSeek, xAI, Ollama, vLLM, LM Studio or a custom OpenAI-compatible endpoint), adjust the base URL, add an API key (optional for keyless local servers), click Fetch models or add model ids manually, choose a default model and save. The first connection becomes the default; the background worker probes it for health.",
      links: [{ href: "/providers", label: "Model Providers" }, { href: "/jobs", label: "Jobs & Events" }],
    },
    {
      title: "Create and activate an agent",
      body: "Open AI Agents → New agent. Give it a name, role and operating instructions. Select the skills it should own — required AI permissions are added automatically (you can only grant what your console tabs allow). New agents start as drafts with human approval required; activate once at least one attached skill is satisfied. Draft, paused and archived agents fail closed.",
      links: [{ href: "/operations?tab=agents", label: "AI Agents" }, { href: "/operations?tab=skills", label: "Skills Registry" }],
    },
    {
      title: "Run an agent and inspect traces",
      body: "Open the Run Console, pick an active agent, a provider connection and a model (choose a saved model or type any id the provider supports), optionally add a team context, then send a prompt. Every run is re-authorized, only permitted tools are offered to the model, and the result shows connection, model, tokens, cost, tool calls and a trace link. Open Execution Traces to walk the 11-stage workflow path and inspect spans.",
      links: [{ href: "/run", label: "Run Console" }, { href: "/traces", label: "Execution Traces" }],
    },
    {
      title: "Compose an AI team",
      body: "Open AI Teams → New team. Add active agents as members with a role, stage and handoff rule. The team permission ceiling can only restrict member permissions (intersection) and guardrails combine by taking the stricter bound. Activation requires every member to be active with a satisfied skill inside the ceiling. Selecting a team in the Run Console applies the ceiling and stricter guardrails at run time.",
      links: [{ href: "/operations?tab=teams", label: "AI Teams" }],
    },
    {
      title: "Build and publish a workflow sequence",
      body: "Open Workflows & Sequences. Start from the canonical 11 stages or blank, then add stage, AI agent, AI team and approval-gate blocks. Reorder, save a new version and add a change note. Publish checks explain blocking issues (inactive agents, uncovered stages, duplicate block ids). Editing a published workflow moves it to draft until you publish again. Events from runs and providers are the signals that drive follow-up jobs.",
      links: [{ href: "/operations?tab=workflows", label: "Workflows & Sequences" }, { href: "/jobs", label: "Jobs & Events" }],
    },
    {
      title: "Simulate decisions before you act",
      body: "Open Policies & Permissions → AI permission simulator. Choose an agent or team plus a skill, permission, stage, channel and action type and evaluate. Every check is listed with its reason; external actions report whether human approval is required. The simulator is pure: nothing is recorded or executed.",
      links: [{ href: "/policies", label: "Policies & Permissions" }],
    },
    {
      title: "Delegate with console tabs",
      body: "As a super admin, create an operator under Policies & Permissions → Operators and grant only the console tabs they need. Agent Operations can mutate the control plane and run agents; Policies & Permissions can read and simulate; Runs & Telemetry can inspect traces, memory and queues; Audit Log can read the audit trail. Delegated operators cannot grant AI permissions beyond their own tabs.",
      links: [{ href: "/policies", label: "Operators" }, { href: "/audit", label: "Audit & Debug" }],
    },
    {
      title: "Monitor queues, health and audit",
      body: "Command Centre summarizes runs, failures, queue depth, provider health and uptime. Jobs & Events shows durable events and jobs with attempts, retries, replay and payload/result details. Execution Traces and Analytics & Outcomes cover telemetry; Memory Explorer shows facts and turns; Audit & Debug shows every mutation with before/after snapshots; Configuration shows non-secret runtime settings.",
      links: [{ href: "/", label: "Command Centre" }, { href: "/analytics", label: "Analytics & Outcomes" }, { href: "/memory", label: "Memory Explorer" }, { href: "/config", label: "Configuration" }],
    },
  ];

  return (
    <div>
      <PageHeader
        icon={<GraduationCap size={19} />}
        title="How to Use"
        subtitle="A practical walkthrough from first sign-in to delegated production governance. Each step links to the page where it happens."
        badge={<Badge tone="#60a5fa">{activeAgents.length} active agent{activeAgents.length === 1 ? "" : "s"} · {overview.runtime.providers_count} provider{overview.runtime.providers_count === 1 ? "" : "s"}</Badge>}
      />

      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(340px, 1fr))", gap: 14 }}>
        {steps.map((step, i) => (
          <section key={step.title} style={{ border: "1px solid var(--border)", borderRadius: 10, background: "var(--bg-secondary)", padding: 14 }}>
            <div style={{ display: "flex", gap: 9, alignItems: "center", marginBottom: 7 }}>
              <span style={{
                width: 24, height: 24, borderRadius: 7, display: "inline-flex", alignItems: "center", justifyContent: "center",
                background: "rgba(138,180,248,0.14)", color: "var(--accent)", fontSize: 11, fontWeight: 700, flexShrink: 0,
              }}>{i + 1}</span>
              <strong style={{ fontSize: 13 }}>{step.title}</strong>
            </div>
            <p style={{ fontSize: 11.5, color: "var(--text-secondary)", lineHeight: 1.6, margin: "0 0 10px" }}>{step.body}</p>
            <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
              {step.links.map(l => <Link key={l.href + l.label} href={l.href} className="soft-link">{l.label} →</Link>)}
            </div>
          </section>
        ))}
      </div>

      <Panel title="Demo prompts to try" subtitle="Works with any tool-capable model. The first two require an agent with memory.recall (ai:memory.read) and memory.capture (ai:memory.write) — for example the seeded Analyst.">
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(260px, 1fr))", gap: 8 }}>
          {[
            { label: "Store a fact", prompt: "Remember that my preferred currency is EUR." },
            { label: "Recall it in the same session", prompt: "What is my preferred currency?" },
            { label: "Use a free tool", prompt: "Calculate (2 + 3) * 4 and tell me the result." },
            { label: "Try a refused tool", prompt: "Store that the sky is green.", hint: "Run this with an agent that lacks ai:memory.write — the refused call is recorded as a failed span." },
            { label: "Draft for review", prompt: "Write a three-bullet brief about launching a weekly research digest." },
            { label: "Check the time", prompt: "What time is it in Europe/London right now?" },
          ].map(item => (
            <div key={item.label} style={{ border: "1px solid var(--border)", borderRadius: 8, padding: 10, background: "var(--bg-primary)" }}>
              <div className="kv-label" style={{ marginBottom: 5 }}>{item.label}</div>
              <div style={{ fontSize: 12, color: "var(--text-primary)", lineHeight: 1.5 }}>“{item.prompt}”</div>
              {item.hint && <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 5, lineHeight: 1.5 }}>{item.hint}</div>}
            </div>
          ))}
        </div>
        <p style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 10, marginBottom: 0 }}>
          Open the <Link href="/run" className="soft-link">Run Console</Link> to try these, then inspect the trace in <Link href="/traces" className="soft-link">Execution Traces</Link> and the stored fact in <Link href="/memory" className="soft-link">Memory Explorer</Link>.
        </p>
      </Panel>

      <Panel title="Where to read more" subtitle="Documentation in the repository">
        <div style={{ display: "grid", gap: 6, fontSize: 11.5, color: "var(--text-secondary)", lineHeight: 1.6 }}>
          <div><code>README.md</code> — overview, quick start, configuration and screenshots.</div>
          <div><code>docs/architecture.md</code> — components, data model, evaluation, runtime loop, providers and queues.</div>
          <div><code>docs/security-model.md</code> — threat model, invariants, route matrix and deployment checklist.</div>
          <div><code>docs/api.md</code> — every HTTP endpoint with request/response shapes and error codes.</div>
        </div>
      </Panel>
    </div>
  );
}
