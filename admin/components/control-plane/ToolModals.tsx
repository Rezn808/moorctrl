"use client";

import { useEffect, useState, type ReactNode } from "react";
import {
  adminAPI, ControlPlaneAIPermission, CustomTool, CustomToolInput, CustomToolTestResult, MCPServer, MCPServerInput,
} from "@/lib/api";
import { extractErr } from "@/components/ui";
import {
  Btn, Field, FormGrid, InlineNote, Notice, PermissionPicker, Select, TextArea, TextInput,
} from "./shared";
import { Pencil, Play, Plug, X } from "lucide-react";

const DEFAULT_SCHEMA = { type: "object", properties: {} };

function parseHeaders(text: string): Record<string, string> {
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    throw new Error("Headers must be valid JSON, for example {\"Authorization\": \"Bearer …\"}.");
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    throw new Error("Headers must be a JSON object mapping header names to values.");
  }
  const out: Record<string, string> = {};
  for (const [key, value] of Object.entries(parsed as Record<string, unknown>)) {
    if (typeof value !== "string") throw new Error(`Header ${key} must have a string value.`);
    out[key] = value;
  }
  return out;
}

function parseObjectJSON(text: string, label: string): Record<string, unknown> {
  let parsed: unknown;
  try {
    parsed = JSON.parse(text || "{}");
  } catch {
    throw new Error(`${label} must be valid JSON.`);
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    throw new Error(`${label} must be a JSON object.`);
  }
  return parsed as Record<string, unknown>;
}

function defaultToolPermissions(catalog: ControlPlaneAIPermission[], grantable: string[]): string[] {
  const preferred = "ai:tool.invoke";
  if (catalog.some(p => p.key === preferred) && grantable.includes(preferred)) return [preferred];
  return [];
}

function ModalShell({ label, title, icon, subtitle, accent = "#60a5fa", onClose, children, width = 760 }: {
  label: string;
  title: string;
  icon: ReactNode;
  subtitle?: ReactNode;
  accent?: string;
  onClose: () => void;
  children: ReactNode;
  width?: number;
}) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === "Escape") onClose(); };
    window.addEventListener("keydown", onKey);
    const prev = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      window.removeEventListener("keydown", onKey);
      document.body.style.overflow = prev;
    };
  }, [onClose]);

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
        aria-label={label}
        style={{
          width: "100%", maxWidth: width, background: "var(--bg-primary)",
          border: "1px solid var(--border)", borderLeft: `2px solid ${accent}`,
          maxHeight: "calc(100vh - 64px)", overflowY: "auto",
        }}
      >
        <div style={{
          display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 8,
          padding: "8px 10px", borderBottom: "1px solid var(--border)", background: "var(--tint-neutral)",
        }}>
          <div style={{ minWidth: 0 }}>
            <div className="panel-title" style={{ color: "var(--text-primary)", display: "flex", alignItems: "center", gap: 5 }}>
              {icon} {title}
            </div>
            {subtitle && (
              <p style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 2, lineHeight: 1.45 }}>{subtitle}</p>
            )}
          </div>
          <button type="button" className="pill-button" onClick={onClose} aria-label="Close dialog">
            <X size={12} /> Close
          </button>
        </div>
        <div style={{ padding: "8px 10px" }}>{children}</div>
      </div>
    </div>
  );
}

// ── Custom HTTP tool modal (create / edit) ──────────────────────────────────

export function CustomToolModal({ open, tool, catalog, grantable, onClose, onSaved, notify }: {
  open: boolean;
  tool: CustomTool | null;
  catalog: ControlPlaneAIPermission[];
  grantable: string[];
  onClose: () => void;
  onSaved: () => Promise<void> | void;
  notify: (msg: string) => void;
}) {
  const editing = Boolean(tool);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [method, setMethod] = useState<"GET" | "POST">("POST");
  const [url, setURL] = useState("");
  const [timeoutSec, setTimeoutSec] = useState("15");
  const [headersText, setHeadersText] = useState("");
  const [clearHeaders, setClearHeaders] = useState(false);
  const [paramsText, setParamsText] = useState(JSON.stringify(DEFAULT_SCHEMA, null, 2));
  const [permissions, setPermissions] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!open) return;
    setName(tool?.name || "");
    setDescription(tool?.description || "");
    setMethod(tool?.method || "POST");
    setURL(tool?.url || "");
    setTimeoutSec(String(tool ? Math.max(1, Math.round(tool.timeout_ms / 1000)) : 15));
    setHeadersText("");
    setClearHeaders(false);
    setParamsText(JSON.stringify(tool?.parameters || DEFAULT_SCHEMA, null, 2));
    setPermissions(tool ? [...tool.required_permissions] : defaultToolPermissions(catalog, grantable));
    setError("");
    setBusy(false);
    // catalog/grantable are read only when the dialog opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, tool]);

  if (!open) return null;

  const togglePermission = (key: string) => {
    setPermissions(cur => (cur.includes(key) ? cur.filter(k => k !== key) : [...cur, key]));
  };

  const submit = async () => {
    setBusy(true); setError("");
    try {
      const desc = description.trim();
      if (!desc) throw new Error("Description is required — the model reads it to decide when to call the tool.");
      const target = url.trim();
      if (!/^https?:\/\//i.test(target)) throw new Error("URL must start with http:// or https://.");
      const parameters = parseObjectJSON(paramsText, "Parameters schema");
      if (permissions.length === 0) throw new Error("Select at least one AI permission.");
      const secs = Math.min(30, Math.max(1, Math.round(Number(timeoutSec) || 15)));
      const payload: CustomToolInput = {
        description: desc, method, url: target, parameters,
        required_permissions: permissions, timeout_ms: secs * 1000,
      };
      if (!tool) {
        const n = name.trim();
        if (!/^[a-z][a-z0-9_]{1,47}$/.test(n)) {
          throw new Error("Tool name must start with a lowercase letter and use 2-48 lowercase letters, digits or underscores.");
        }
        payload.name = n;
      }
      if (!tool || clearHeaders || headersText.trim() !== "") {
        if (clearHeaders && headersText.trim() === "") {
          payload.headers = {};
        } else {
          payload.headers = parseHeaders(headersText);
        }
      }
      const r = tool
        ? await adminAPI.updateCustomTool(tool.id, payload)
        : await adminAPI.createCustomTool(payload);
      notify(tool ? `Tool ${r.data.tool.name} updated.` : `Tool ${r.data.tool.name} added to the Tool Registry.`);
      await onSaved();
      onClose();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <ModalShell
      label={editing ? `Edit custom tool ${tool?.name}` : "Add custom tool"}
      title={editing ? `Edit custom tool · ${tool?.name}` : "Add custom tool"}
      icon={<Pencil size={12} />}
      subtitle={
        <>
          A custom HTTP tool lets an agent call one of your own endpoints. The runtime sends the model&apos;s
          arguments as JSON (POST body, or query string for GET) and returns the response text to the model.
          Stored headers are encrypted at rest and never shown again.
        </>
      }
      onClose={onClose}
    >
      {error && <div style={{ marginBottom: 6 }}><Notice tone="error">{error}</Notice></div>}
      <FormGrid cols={2}>
        <Field label="Tool name" required hint={editing ? "Tool names are immutable so prompts and skills keep working." : "Lowercase letters, digits and underscores. This is the function name the model sees."}>
          <TextInput
            value={editing ? tool?.name || "" : name}
            disabled={editing}
            maxLength={48}
            onChange={e => setName(e.target.value)}
            placeholder="e.g. lookup_order"
            aria-label="Tool name"
            autoComplete="off"
          />
        </Field>
        <Field label="Method">
          <Select value={method} onChange={e => setMethod(e.target.value as "GET" | "POST")} aria-label="HTTP method">
            <option value="POST">POST · JSON body</option>
            <option value="GET">GET · query parameters</option>
          </Select>
        </Field>
        <Field label="Endpoint URL" required hint="http or https. Loopback and internal hosts are allowed.">
          <TextInput value={url} maxLength={1000} onChange={e => setURL(e.target.value)} placeholder="https://api.example.com/orders/lookup" aria-label="Endpoint URL" />
        </Field>
        <Field label="Timeout (seconds)" hint="1–30 seconds per call.">
          <TextInput type="number" min={1} max={30} value={timeoutSec} onChange={e => setTimeoutSec(e.target.value)} aria-label="Timeout seconds" />
        </Field>
      </FormGrid>

      <div style={{ marginTop: 8 }}>
        <Field label="Description" required hint="Tell the model what the tool does and when to call it.">
          <TextArea value={description} maxLength={800} onChange={e => setDescription(e.target.value)} placeholder="Look up an order's fulfilment status by order id." aria-label="Tool description" style={{ minHeight: 54 }} />
        </Field>
      </div>

      <div style={{ marginTop: 8 }}>
        <Field
          label={editing ? "Replace outbound headers (optional)" : "Outbound headers (optional)"}
          hint={
            editing
              ? tool?.has_headers
                ? `Saved headers: ${tool.header_names.join(", ") || "none"}. Leave blank to keep them, or paste a JSON object to replace them.`
                : "No headers saved. Paste a JSON object such as {\"Authorization\": \"Bearer …\"} to add some."
              : "JSON object of header names to values, e.g. {\"Authorization\": \"Bearer …\"}. Values are write-only."
          }
        >
          <TextArea
            value={headersText}
            onChange={e => setHeadersText(e.target.value)}
            disabled={clearHeaders}
            placeholder='{"Authorization": "Bearer …"}'
            aria-label="Outbound headers JSON"
            style={{ fontFamily: "var(--font-mono)", fontSize: 10.5, minHeight: 50 }}
          />
        </Field>
        {editing && (tool?.has_headers || (tool?.header_names.length || 0) > 0) && (
          <label style={{ display: "inline-flex", alignItems: "center", gap: 5, fontSize: 10.5, marginTop: 4, cursor: "pointer" }}>
            <input type="checkbox" checked={clearHeaders} onChange={e => { setClearHeaders(e.target.checked); if (e.target.checked) setHeadersText(""); }} style={{ accentColor: "var(--accent)" }} />
            Remove saved headers
          </label>
        )}
      </div>

      <div style={{ marginTop: 8 }}>
        <Field label="Parameters schema (JSON Schema object)" hint="Passed to the model as the tool's parameter schema.">
          <TextArea
            value={paramsText}
            onChange={e => setParamsText(e.target.value)}
            aria-label="Parameters JSON schema"
            style={{ fontFamily: "var(--font-mono)", fontSize: 10.5, minHeight: 110 }}
          />
        </Field>
      </div>

      <div style={{ marginTop: 8 }}>
        <div className="kv-label" style={{ marginBottom: 4 }}>Required AI permissions</div>
        <InlineNote>
          The tool is offered to an agent only when its effective permissions include every permission selected here.
          Grant them to agents under AI Agents (or Policies &amp; Permissions to simulate first).
        </InlineNote>
        <div style={{ marginTop: 6 }}>
          <PermissionPicker permissions={catalog} selected={permissions} onToggle={togglePermission} grantable={grantable} disabled={busy} />
        </div>
      </div>

      <div style={{ display: "flex", gap: 6, marginTop: 10, alignItems: "center", flexWrap: "wrap" }}>
        <Btn variant="primary" onClick={() => void submit()} disabled={busy}>
          <Pencil size={12} /> {busy ? "Saving…" : editing ? "Save tool" : "Add tool"}
        </Btn>
        <Btn onClick={onClose} disabled={busy}>Cancel</Btn>
        <InlineNote>Changes take effect on the next agent run.</InlineNote>
      </div>
    </ModalShell>
  );
}

// ── MCP server modal (connect / edit) ───────────────────────────────────────

export function MCPModal({ open, server, catalog, grantable, onClose, onSaved, notify }: {
  open: boolean;
  server: MCPServer | null;
  catalog: ControlPlaneAIPermission[];
  grantable: string[];
  onClose: () => void;
  onSaved: () => Promise<void> | void;
  notify: (msg: string) => void;
}) {
  const editing = Boolean(server);
  const [name, setName] = useState("");
  const [url, setURL] = useState("");
  const [headersText, setHeadersText] = useState("");
  const [clearHeaders, setClearHeaders] = useState(false);
  const [permissions, setPermissions] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!open) return;
    setName(server?.name || "");
    setURL(server?.url || "");
    setHeadersText("");
    setClearHeaders(false);
    setPermissions(server ? [...server.required_permissions] : defaultToolPermissions(catalog, grantable));
    setError("");
    setBusy(false);
    // catalog/grantable are read only when the dialog opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, server]);

  if (!open) return null;

  const togglePermission = (key: string) => {
    setPermissions(cur => (cur.includes(key) ? cur.filter(k => k !== key) : [...cur, key]));
  };

  const submit = async () => {
    setBusy(true); setError("");
    try {
      const n = name.trim();
      if (!n) throw new Error("Server name is required.");
      const target = url.trim();
      if (!/^https?:\/\//i.test(target)) throw new Error("URL must start with http:// or https://.");
      if (permissions.length === 0) throw new Error("Select at least one AI permission.");
      const payload: MCPServerInput = { name: n, url: target, required_permissions: permissions };
      if (!server) {
        if (headersText.trim() !== "") payload.headers = parseHeaders(headersText);
      } else if (clearHeaders && headersText.trim() === "") {
        payload.headers = {};
      } else if (headersText.trim() !== "") {
        payload.headers = parseHeaders(headersText);
      }
      const r = server
        ? await adminAPI.updateMCPServer(server.id, payload)
        : await adminAPI.createMCPServer(payload);
      const srv = r.data.server;
      const enabled = srv.tools.filter(t => t.enabled).length;
      notify(server
        ? `MCP server ${srv.name} updated.`
        : `Connected “${srv.name}” · ${srv.tools.length} tool${srv.tools.length === 1 ? "" : "s"} discovered (${enabled} enabled).`);
      await onSaved();
      onClose();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <ModalShell
      label={editing ? `Edit MCP server ${server?.name}` : "Connect MCP server"}
      title={editing ? `Edit MCP server · ${server?.name}` : "Connect MCP server"}
      icon={<Plug size={12} />}
      accent="#f472b6"
      subtitle={
        <>
          Connect a remote <strong style={{ color: "var(--text-secondary)" }}>MCP server</strong> over the Streamable HTTP transport
          (Streamable HTTP, JSON or SSE responses). moorCtlr calls <code>initialize</code> and <code>tools/list</code> to discover
          tools, prefixes them with <code>mcp_&lt;slug&gt;_</code>, and exposes the enabled ones to agents whose permissions
          include every selected AI permission. Outbound headers are encrypted at rest and never returned.
        </>
      }
      onClose={onClose}
    >
      {error && <div style={{ marginBottom: 6 }}><Notice tone="error">{error}</Notice></div>}
      <FormGrid cols={2}>
        <Field label="Server name" required hint={editing ? "Display name in the Tool Registry." : "Used to derive the tool prefix (for example “Guest Desk” → mcp_guest_desk_*)."}>
          <TextInput value={name} maxLength={80} onChange={e => setName(e.target.value)} placeholder="e.g. Guest Desk" aria-label="MCP server name" />
        </Field>
        <Field label="Server URL" required hint="Streamable HTTP endpoint (usually ends in /mcp).">
          <TextInput value={url} maxLength={1000} onChange={e => setURL(e.target.value)} placeholder="https://mcp.example.com/mcp" aria-label="MCP server URL" />
        </Field>
      </FormGrid>
      {editing && server && (
        <div style={{ fontSize: 10.5, color: "var(--text-muted)", marginTop: 5 }}>
          Server slug <code>{server.slug}</code> is fixed; discovered tools are named <code>mcp_{server.slug}_…</code>.
          {" "}Changing the URL or headers re-discovers tools when you save.
        </div>
      )}

      <div style={{ marginTop: 8 }}>
        <Field
          label={editing ? "Replace outbound headers (optional)" : "Outbound headers (optional)"}
          hint={
            editing
              ? server?.has_headers
                ? `Saved headers: ${server.header_names.join(", ") || "none"}. Leave blank to keep them, or paste a JSON object to replace them.`
                : "No headers saved. Paste a JSON object such as {\"Authorization\": \"Bearer …\"} to add some."
              : "Sent with every MCP request, e.g. {\"Authorization\": \"Bearer …\"} for a token-protected server. Values are write-only."
          }
        >
          <TextArea
            value={headersText}
            onChange={e => setHeadersText(e.target.value)}
            disabled={clearHeaders}
            placeholder='{"Authorization": "Bearer …"}'
            aria-label="MCP outbound headers JSON"
            style={{ fontFamily: "var(--font-mono)", fontSize: 10.5, minHeight: 50 }}
          />
        </Field>
        {editing && (server?.has_headers || (server?.header_names.length || 0) > 0) && (
          <label style={{ display: "inline-flex", alignItems: "center", gap: 5, fontSize: 10.5, marginTop: 4, cursor: "pointer" }}>
            <input type="checkbox" checked={clearHeaders} onChange={e => { setClearHeaders(e.target.checked); if (e.target.checked) setHeadersText(""); }} style={{ accentColor: "var(--accent)" }} />
            Remove saved headers
          </label>
        )}
      </div>

      <div style={{ marginTop: 8 }}>
        <div className="kv-label" style={{ marginBottom: 4 }}>Required AI permissions for this server&apos;s tools</div>
        <InlineNote>
          Every enabled tool from this server uses the same required permissions. You can disable individual tools on the server card.
        </InlineNote>
        <div style={{ marginTop: 6 }}>
          <PermissionPicker permissions={catalog} selected={permissions} onToggle={togglePermission} grantable={grantable} disabled={busy} />
        </div>
      </div>

      <div style={{ display: "flex", gap: 6, marginTop: 10, alignItems: "center", flexWrap: "wrap" }}>
        <Btn variant="primary" onClick={() => void submit()} disabled={busy}>
          <Plug size={12} /> {busy ? (editing ? "Saving…" : "Discovering tools…") : editing ? "Save server" : "Connect & discover tools"}
        </Btn>
        <Btn onClick={onClose} disabled={busy}>Cancel</Btn>
        <InlineNote>Uses the remote MCP Streamable HTTP transport; stdio servers are not launched by the API.</InlineNote>
      </div>
    </ModalShell>
  );
}

// ── Test-call modal for custom HTTP tools ───────────────────────────────────

export function ToolTestModal({ open, tool, onClose, onTested }: {
  open: boolean;
  tool: CustomTool | null;
  onClose: () => void;
  onTested: () => Promise<void> | void;
}) {
  const [argsText, setArgsText] = useState("{}");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<CustomToolTestResult | null>(null);

  useEffect(() => {
    if (!open) return;
    setArgsText("{}");
    setError("");
    setResult(null);
    setBusy(false);
  }, [open, tool]);

  if (!open || !tool) return null;

  const run = async () => {
    setBusy(true); setError(""); setResult(null);
    try {
      const args = parseObjectJSON(argsText, "Arguments");
      const r = await adminAPI.testCustomTool(tool.id, args);
      setResult(r.data);
      await onTested();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy(false);
    }
  };

  const schema = tool.parameters || {};
  const props = (schema.properties && typeof schema.properties === "object" && !Array.isArray(schema.properties))
    ? Object.keys(schema.properties as Record<string, unknown>)
    : [];
  const required = Array.isArray(schema.required) ? (schema.required as unknown[]).map(String) : [];

  return (
    <ModalShell
      label={`Test call ${tool.name}`}
      title={`Test call · ${tool.name}`}
      icon={<Play size={12} />}
      accent="#4ade80"
      width={680}
      subtitle={
        <>
          Sends a real <code>{tool.method}</code> request to <code>{tool.url}</code> with this tool&apos;s saved headers
          (values hidden). Parameters schema is shown below; arguments must be a JSON object.
        </>
      }
      onClose={onClose}
    >
      {error && <div style={{ marginBottom: 6 }}><Notice tone="error">{error}</Notice></div>}
      <div className="cell-box" style={{ marginBottom: 6, fontSize: 10.5, color: "var(--text-muted)", lineHeight: 1.5 }}>
        {props.length > 0
          ? <>Properties: <code>{props.join(", ")}</code>{required.length > 0 ? <> · required: <code>{required.join(", ")}</code></> : null}</>
          : "No parameters are declared on this tool."}
      </div>
      <Field label="Arguments (JSON object)">
        <TextArea
          value={argsText}
          onChange={e => setArgsText(e.target.value)}
          aria-label="Test arguments JSON"
          style={{ fontFamily: "var(--font-mono)", fontSize: 11, minHeight: 70 }}
        />
      </Field>
      <div style={{ display: "flex", gap: 6, marginTop: 8, alignItems: "center", flexWrap: "wrap" }}>
        <Btn variant="primary" onClick={() => void run()} disabled={busy}>
          <Play size={12} /> {busy ? "Calling…" : "Run test"}
        </Btn>
        <Btn onClick={onClose} disabled={busy}>Close</Btn>
      </div>
      {result && (
        <div style={{ marginTop: 8 }}>
          {result.ok ? (
            <>
              <div className="kv-label" style={{ marginBottom: 4 }}>Result · {result.duration_ms} ms</div>
              <pre style={{
                margin: 0, padding: "6px 8px", background: "var(--tint-neutral)", border: "1px solid var(--border)",
                fontSize: 11, lineHeight: 1.5, whiteSpace: "pre-wrap", wordBreak: "break-word", maxHeight: 240, overflowY: "auto",
              }}>{result.result}</pre>
            </>
          ) : (
            <Notice tone="error">Tool call failed after {result.duration_ms} ms: {result.error}</Notice>
          )}
        </div>
      )}
    </ModalShell>
  );
}
