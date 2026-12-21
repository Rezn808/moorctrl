"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import {
  adminAPI, ControlPlaneOverview, EnvFallbackInfo, ProviderConnection,
  ProviderConnectionInput, ProviderKind,
} from "@/lib/api";
import { Empty, Panel, extractErr, fmtDate } from "@/components/ui";
import {
  Badge, Btn, CheckChip, Field, FormGrid, InlineNote, Notice, Select, TextInput, Toolbar,
} from "./shared";
import { Cloud, KeyRound, Pencil, Plus, RefreshCw, Star, Trash2, X } from "lucide-react";

type Props = { overview: ControlPlaneOverview; reload: () => Promise<void>; notify: (msg: string) => void };

const PRESETS: Array<{ id: string; label: string; kind: ProviderKind; base_url: string }> = [
  { id: "openai", label: "OpenAI", kind: "openai-compatible", base_url: "https://api.openai.com/v1" },
  { id: "anthropic", label: "Anthropic (Claude)", kind: "anthropic", base_url: "https://api.anthropic.com" },
  { id: "gemini", label: "Google Gemini (OpenAI-compatible)", kind: "openai-compatible", base_url: "https://generativelanguage.googleapis.com/v1beta/openai" },
  { id: "openrouter", label: "OpenRouter", kind: "openai-compatible", base_url: "https://openrouter.ai/api/v1" },
  { id: "groq", label: "Groq", kind: "openai-compatible", base_url: "https://api.groq.com/openai/v1" },
  { id: "together", label: "Together AI", kind: "openai-compatible", base_url: "https://api.together.xyz/v1" },
  { id: "mistral", label: "Mistral", kind: "openai-compatible", base_url: "https://api.mistral.ai/v1" },
  { id: "deepseek", label: "DeepSeek", kind: "openai-compatible", base_url: "https://api.deepseek.com/v1" },
  { id: "xai", label: "xAI (Grok)", kind: "openai-compatible", base_url: "https://api.x.ai/v1" },
  { id: "ollama", label: "Ollama (local)", kind: "openai-compatible", base_url: "http://localhost:11434/v1" },
  { id: "vllm", label: "vLLM (local)", kind: "openai-compatible", base_url: "http://localhost:8000/v1" },
  { id: "lmstudio", label: "LM Studio (local)", kind: "openai-compatible", base_url: "http://localhost:1234/v1" },
  { id: "custom", label: "Custom OpenAI-compatible endpoint", kind: "openai-compatible", base_url: "" },
];

const MODEL_ID_RE = /^[A-Za-z0-9][A-Za-z0-9._:/-]{0,119}$/;

function kindLabel(kind: string): string {
  return kind === "anthropic" ? "Anthropic Messages API" : "OpenAI-compatible";
}

export function ProvidersPanel({ overview, reload, notify }: Props) {
  const canMutate = overview.operator.can_mutate;

  const [providers, setProviders] = useState<ProviderConnection[]>([]);
  const [envFallback, setEnvFallback] = useState<EnvFallbackInfo | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<ProviderConnection | null>(null);
  const [busy, setBusy] = useState("");
  const [formError, setFormError] = useState("");
  const [discoverNote, setDiscoverNote] = useState("");

  const [presetID, setPresetID] = useState("openai");
  const [name, setName] = useState("");
  const [kind, setKind] = useState<ProviderKind>("openai-compatible");
  const [baseURL, setBaseURL] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [clearKey, setClearKey] = useState(false);
  const [models, setModels] = useState<string[]>([]);
  const [defaultModel, setDefaultModel] = useState("");
  const [modelInput, setModelInput] = useState("");
  const [isDefault, setIsDefault] = useState(false);

  const load = useCallback(async () => {
    setLoading(true); setError("");
    try {
      const r = await adminAPI.listProviders();
      setProviders(r.data.providers || []);
      setEnvFallback(r.data.env_fallback);
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { void load(); }, [load]);

  // Health probes run in the background worker; poll the list so the health
  // column updates without a manual refresh.
  useEffect(() => {
    const id = setInterval(() => { void load(); }, 8000);
    return () => clearInterval(id);
  }, [load]);

  const envSummary = useMemo(() => {
    if (!envFallback?.configured) return "";
    return `${kindLabel(envFallback.kind)} · ${envFallback.model || "no model"}${envFallback.has_api_key ? " · API key from environment" : " · keyless"}`;
  }, [envFallback]);

  const resetForm = (presetId = "openai") => {
    const preset = PRESETS.find(p => p.id === presetId) || PRESETS[0];
    setPresetID(preset.id);
    setName(preset.id === "custom" ? "" : preset.label);
    setKind(preset.kind);
    setBaseURL(preset.base_url);
    setApiKey(""); setClearKey(false); setModels([]); setDefaultModel(""); setModelInput(""); setIsDefault(false);
    setFormError(""); setDiscoverNote("");
  };

  const openCreate = () => { setEditing(null); resetForm("openai"); setFormOpen(true); setNotice(""); };
  const openEdit = (p: ProviderConnection) => {
    setEditing(p);
    setPresetID("custom");
    setName(p.name); setKind(p.kind); setBaseURL(p.base_url);
    setApiKey(""); setClearKey(false); setModels([...p.models]); setDefaultModel(p.default_model); setModelInput(""); setIsDefault(p.is_default);
    setFormError(""); setDiscoverNote(""); setNotice(""); setFormOpen(true);
  };
  const closeForm = () => { setFormOpen(false); setEditing(null); setFormError(""); setDiscoverNote(""); };

  const applyPreset = (id: string) => {
    const preset = PRESETS.find(p => p.id === id) || PRESETS[0];
    setPresetID(preset.id);
    setKind(preset.kind);
    setBaseURL(preset.base_url);
    if (!editing) setName(preset.id === "custom" ? "" : preset.label);
    setFormError(""); setDiscoverNote("");
  };

  const addModel = (raw: string) => {
    const candidates = raw.split(/[,\n]/).map(s => s.trim()).filter(Boolean);
    if (candidates.length === 0) return;
    for (const candidate of candidates) {
      if (!MODEL_ID_RE.test(candidate)) {
        setFormError(`"${candidate}" is not a valid model id (letters, digits, dot, dash, colon, slash or underscore; max 120 characters).`);
        return;
      }
    }
    setFormError("");
    setModels(cur => {
      const next = [...cur];
      for (const candidate of candidates) if (!next.includes(candidate)) next.push(candidate);
      return next.slice(0, 100);
    });
    setModelInput("");
  };

  const removeModel = (model: string) => {
    setModels(cur => cur.filter(m => m !== model));
    if (defaultModel === model) setDefaultModel("");
  };

  const fetchModels = async () => {
    if (!baseURL.trim()) { setFormError("Enter a base URL before fetching models."); return; }
    setBusy("discover"); setFormError(""); setDiscoverNote("");
    try {
      const r = await adminAPI.discoverProviderModels({
        provider_id: editing?.id,
        kind, base_url: baseURL.trim(),
        api_key: apiKey.trim() ? apiKey.trim() : undefined,
      });
      const fetched = (r.data.models || []).slice(0, 100);
      setModels(fetched);
      setDefaultModel(cur => (cur && fetched.includes(cur) ? cur : (fetched[0] || "")));
      setDiscoverNote(fetched.length > 0
        ? `Fetched ${fetched.length} model${fetched.length === 1 ? "" : "s"} from the provider. Pick a default model below.`
        : "The provider returned an empty model list. Add model ids manually.");
    } catch (e: unknown) {
      setFormError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const submit = async () => {
    setBusy("submit"); setFormError("");
    try {
      if (!name.trim()) throw new Error("Name is required.");
      if (!baseURL.trim()) throw new Error("Base URL is required.");
      if (clearKey && apiKey.trim()) throw new Error("Enter a new API key or tick 'Remove saved API key', not both.");
      if (modelInput.trim()) {
        const pending = modelInput.split(/[,\n]/).map(s => s.trim()).filter(Boolean);
        for (const m of pending) if (!MODEL_ID_RE.test(m)) throw new Error(`"${m}" is not a valid model id.`);
      }
      const pendingModels = modelInput.split(/[,\n]/).map(s => s.trim()).filter(Boolean);
      const finalModels = [...models];
      for (const m of pendingModels) if (!finalModels.includes(m)) finalModels.push(m);
      const payload: ProviderConnectionInput = {
        name: name.trim(), kind, base_url: baseURL.trim(), models: finalModels, default_model: defaultModel,
      };
      if (apiKey.trim()) payload.api_key = apiKey.trim();
      if (editing) {
        if (isDefault && !editing.is_default) payload.is_default = true;
        if (clearKey) payload.clear_api_key = true;
        await adminAPI.updateProvider(editing.id, payload);
        notify(`Provider connection ${name.trim()} saved.`);
      } else {
        if (isDefault) payload.is_default = true;
        await adminAPI.createProvider(payload);
        notify(`Provider connection ${name.trim()} created.`);
      }
      await load();
      await reload();
      closeForm();
    } catch (e: unknown) {
      setFormError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const probeNow = async (p: ProviderConnection) => {
    setBusy(`${p.id}:probe`); setError(""); setNotice("");
    try {
      const r = await adminAPI.probeProvider(p.id);
      setNotice(r.data.deduplicated
        ? `A probe for ${p.name} is already queued.`
        : `Probe queued for ${p.name}. Health updates when the worker finishes.`);
      await load();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const makeDefault = async (p: ProviderConnection) => {
    setBusy(`${p.id}:default`); setError(""); setNotice("");
    try {
      await adminAPI.updateProvider(p.id, { is_default: true });
      setNotice(`${p.name} is now the default provider connection.`);
      await load();
      await reload();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const remove = async (p: ProviderConnection) => {
    if (!window.confirm(`Delete provider connection "${p.name}"? Agents that do not request a specific connection will fall back to the next default or the environment provider.`)) return;
    setBusy(`${p.id}:delete`); setError(""); setNotice("");
    try {
      await adminAPI.deleteProvider(p.id);
      setNotice(`Provider connection ${p.name} deleted.`);
      await load();
      await reload();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const selectedPreset = PRESETS.find(p => p.id === presetID);
  const modelOptions = useMemo(() => {
    const list = [...models];
    if (defaultModel && !list.includes(defaultModel)) list.push(defaultModel);
    return list;
  }, [models, defaultModel]);

  return (
    <div>
      <Panel
        title="Model providers"
        subtitle="Connect any model provider — OpenAI, Anthropic, Google Gemini, OpenRouter, Groq, Mistral, DeepSeek, xAI, vLLM, Ollama, LM Studio or any custom OpenAI-compatible endpoint. Pick the connection and model per run from Runs & telemetry."
        right={
          <Toolbar>
            <Badge><Cloud size={11} /> {providers.length} connection{providers.length === 1 ? "" : "s"}</Badge>
            <Btn variant="primary" onClick={openCreate} disabled={!canMutate}><Plus size={13} /> New connection</Btn>
          </Toolbar>
        }
      >
        {!canMutate && (
          <div style={{ marginBottom: 10 }}>
            <Notice tone="info">Read-only: adding, changing or deleting provider connections requires the Agent Operations console permission.</Notice>
          </div>
        )}
        {envFallback && (
          <div style={{ marginBottom: 10 }}>
            {envFallback.configured ? (
              <Notice tone="info">
                <strong>Environment fallback is available:</strong> {envSummary}. Connections saved here take precedence; the fallback is used only when no connection exists.
              </Notice>
            ) : (
              <Notice tone="warning">
                No environment fallback is configured. Add a provider connection so agents can run.
              </Notice>
            )}
          </div>
        )}
        <InlineNote>
          Provider API keys are encrypted at rest with AES-256-GCM and never returned by the API — only a masked suffix is shown. Leave the key blank for keyless local servers such as Ollama or vLLM. Running the server in Docker? Use <code>http://host.docker.internal:11434/v1</code> (or your host IP) instead of <code>localhost</code> to reach a provider on the host machine.
        </InlineNote>

        {notice && <div style={{ color: "#4ade80", fontSize: 12, marginTop: 10 }}>{notice}</div>}
        {error && <div style={{ color: "#fca5a5", fontSize: 12, marginTop: 10, whiteSpace: "pre-wrap" }}>{error}</div>}

        {formOpen && (
          <div style={{ border: "1px solid var(--border)", borderLeft: "2px solid var(--accent)", borderRadius: 0, padding: "8px 10px", marginTop: 8, background: "var(--tint-neutral)" }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
              <strong style={{ fontSize: 13 }}>{editing ? `Edit connection · ${editing.name}` : "New provider connection"}</strong>
              <Btn variant="ghost" onClick={closeForm}><X size={13} /> Close</Btn>
            </div>
            {formError && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8, whiteSpace: "pre-wrap" }}>{formError}</div>}

            <FormGrid cols={3}>
              {!editing && (
                <Field label="Provider preset" hint={selectedPreset && selectedPreset.id !== "custom" ? "Fills the protocol and base URL. You can adjust anything below." : "Point at any OpenAI-compatible or Anthropic-compatible endpoint."}>
                  <Select value={presetID} onChange={e => applyPreset(e.target.value)}>
                    {PRESETS.map(p => <option key={p.id} value={p.id}>{p.label}</option>)}
                  </Select>
                </Field>
              )}
              <Field label="Connection name" required hint="Shown when choosing a provider to run an agent.">
                <TextInput value={name} maxLength={80} onChange={e => setName(e.target.value)} placeholder="e.g. Local vLLM, OpenAI production" />
              </Field>
              <Field label="API protocol" required hint="OpenAI-compatible covers OpenAI and most hosted or local servers. Anthropic uses the native Messages API.">
                <Select value={kind} onChange={e => setKind(e.target.value as ProviderKind)}>
                  <option value="openai-compatible">OpenAI-compatible</option>
                  <option value="anthropic">Anthropic Messages API</option>
                </Select>
              </Field>
              <Field label="Base URL" required hint="Include the version prefix if your provider expects it (for example …/v1).">
                <TextInput value={baseURL} maxLength={500} onChange={e => setBaseURL(e.target.value)} placeholder={kind === "anthropic" ? "https://api.anthropic.com" : "https://api.openai.com/v1"} />
              </Field>
              <Field
                label="API key"
                hint={editing?.has_api_key
                  ? `A key is saved (${editing.api_key_hint}). Leave blank to keep it, or enter a new value to replace it.`
                  : "Optional for keyless local servers. Stored encrypted and never returned by the API."}
              >
                <TextInput
                  value={apiKey} type="password" maxLength={500} autoComplete="new-password"
                  disabled={clearKey}
                  onChange={e => setApiKey(e.target.value)}
                  placeholder={editing?.has_api_key ? `Saved ${editing.api_key_hint} — leave blank to keep` : "sk-… (optional)"}
                />
              </Field>
              {editing?.has_api_key ? (
                <Field label="Saved key" hint="Tick to remove the stored key (for example before switching to a keyless local server).">
                  <CheckChip checked={clearKey} onChange={() => { setClearKey(v => !v); setApiKey(""); }}>
                    Remove saved API key
                  </CheckChip>
                </Field>
              ) : (
                <Field label="Default connection" hint="The default connection is used when a run does not choose one; its default model is used when a run does not specify a model.">
                  <CheckChip checked={isDefault || Boolean(editing?.is_default)} disabled={!editing || editing.is_default} onChange={() => setIsDefault(v => !v)}>
                    {editing?.is_default ? "Currently the default" : "Use as default connection"}
                  </CheckChip>
                </Field>
              )}
            </FormGrid>

            <div style={{ marginTop: 8, border: "1px solid var(--border)", borderRadius: 0, padding: "6px 8px", background: "var(--tint-neutral)" }}>
              <div style={{ display: "flex", justifyContent: "space-between", gap: 8, alignItems: "center", flexWrap: "wrap", marginBottom: 6 }}>
                <div>
                  <div style={{ fontSize: 11, fontWeight: 700 }}>Models</div>
                  <div style={{ fontSize: 10, color: "var(--text-muted)", lineHeight: 1.5 }}>
                    Fetch the list from the provider (uses the base URL and API key above) or add model ids manually. You can still type any model id when running an agent.
                  </div>
                </div>
                <Btn onClick={() => void fetchModels()} disabled={busy !== "" || !baseURL.trim()}>
                  <RefreshCw size={12} /> {busy === "discover" ? "Fetching…" : "Fetch models"}
                </Btn>
              </div>
              {discoverNote && <div style={{ color: "#4ade80", fontSize: 11, marginBottom: 6 }}>{discoverNote}</div>}
              <div style={{ display: "flex", gap: 6, flexWrap: "wrap", marginBottom: 8 }}>
                {modelOptions.length === 0
                  ? <span style={{ fontSize: 11, color: "var(--text-muted)" }}>No models yet — fetch them from the provider or add one below.</span>
                  : modelOptions.map(model => (
                    <span key={model} style={{
                      display: "inline-flex", alignItems: "center", gap: 4, padding: "2px 6px", borderRadius: 0,
                      border: "1px solid var(--border)", background: "var(--bg-secondary)", fontSize: 11,
                    }}>
                      <span style={{ fontFamily: "var(--font-mono)", fontSize: 10 }}>{model}</span>
                      <button type="button" onClick={() => removeModel(model)} title={`Remove ${model}`} style={{ background: "none", border: "none", color: "var(--text-muted)", cursor: "pointer", padding: 0, display: "inline-flex" }}>
                        <X size={11} />
                      </button>
                    </span>
                  ))}
              </div>
              <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "flex-end" }}>
                <div style={{ flex: "1 1 240px" }}>
                  <Field label="Add model id" hint="Press Enter or click Add. Comma-separated values are split automatically.">
                    <TextInput
                      value={modelInput} maxLength={500}
                      onChange={e => setModelInput(e.target.value)}
                      onKeyDown={e => { if (e.key === "Enter") { e.preventDefault(); addModel(modelInput); } }}
                      placeholder="e.g. gpt-4o-mini, meta-llama/Llama-3.1-70B-Instruct, qwen2.5:14b"
                    />
                  </Field>
                </div>
                <Btn onClick={() => addModel(modelInput)} disabled={!modelInput.trim()}><Plus size={12} /> Add</Btn>
                <div style={{ flex: "1 1 240px" }}>
                  <Field label="Default model" hint="Used when a run does not pick a model and the agent has no model override.">
                    <Select value={defaultModel} onChange={e => setDefaultModel(e.target.value)} disabled={modelOptions.length === 0}>
                      <option value="">— none (choose at run time) —</option>
                      {modelOptions.map(model => <option key={model} value={model}>{model}</option>)}
                    </Select>
                  </Field>
                </div>
              </div>
            </div>

            <div style={{ display: "flex", gap: 8, marginTop: 8 }}>
              <Btn variant="primary" onClick={() => void submit()} disabled={busy !== "" || !canMutate}>
                {busy === "submit" ? "Saving…" : editing ? "Save connection" : "Create connection"}
              </Btn>
              <Btn onClick={closeForm}>Cancel</Btn>
              <InlineNote>
                {editing ? "Changes apply to the next run." : "The first connection automatically becomes the default."}
              </InlineNote>
            </div>
          </div>
        )}
      </Panel>

      <Panel title="Connections" subtitle="Ordered with the default connection first. API keys are write-only. The embedded worker probes each connection (listing models) after changes and periodically; failed runs also schedule a probe.">
        {loading && providers.length === 0 ? <Empty>Loading provider connections…</Empty> : providers.length === 0 ? (
          <Empty>No provider connections yet. Create one above to choose models and providers for agent runs.</Empty>
        ) : (
          <div style={{ overflowX: "auto" }}>
            <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
              <thead>
                <tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                  <th style={th}>Connection</th><th style={th}>Health</th><th style={th}>Base URL</th><th style={th}>Models</th><th style={th}>API key</th><th style={th}>Actions</th>
                </tr>
              </thead>
              <tbody>
                {providers.map(p => (
                  <tr key={p.id} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                    <td style={td}>
                      <div style={{ display: "flex", gap: 5, alignItems: "center", flexWrap: "wrap" }}>
                        <strong style={{ fontSize: 12 }}>{p.name}</strong>
                        {p.is_default && <Badge tone="#60a5fa"><Star size={10} /> default</Badge>}
                      </div>
                      <div style={{ marginTop: 3 }}>
                        <Badge tone={p.kind === "anthropic" ? "#c084fc" : "#94a3b8"}>{kindLabel(p.kind)}</Badge>
                      </div>
                    </td>
                    <td style={td}>
                      <Badge tone={p.health_status === "healthy" ? "#4ade80" : p.health_status === "unhealthy" ? "#f87171" : "#94a3b8"}>
                        {p.health_status}
                      </Badge>
                      <div style={{ fontSize: 9.5, color: "var(--text-muted)", marginTop: 3 }}>
                        {p.last_checked_at ? `checked ${fmtDate(p.last_checked_at)}` : "not probed yet"}
                      </div>
                      {p.health_error && (
                        <div title={p.health_error} style={{ fontSize: 9.5, color: "#fca5a5", marginTop: 3, maxWidth: 190, overflow: "hidden", textOverflow: "ellipsis", display: "-webkit-box", WebkitLineClamp: 2, WebkitBoxOrient: "vertical" }}>
                          {p.health_error}
                        </div>
                      )}
                    </td>
                    <td style={{ ...td, maxWidth: 240, wordBreak: "break-all", fontFamily: "var(--font-mono)", fontSize: 10, color: "var(--text-secondary)" }}>{p.base_url}</td>
                    <td style={td}>
                      {p.models.length === 0 ? <span style={{ color: "var(--text-muted)" }}>none listed</span> : (
                        <span style={{ display: "inline-flex", flexWrap: "wrap", gap: 4 }}>
                          {p.models.slice(0, 4).map(m => (
                            <Badge key={m} tone={m === p.default_model ? "#4ade80" : "#94a3b8"}>
                              {m}{m === p.default_model ? " · default" : ""}
                            </Badge>
                          ))}
                          {p.models.length > 4 && <Badge>+{p.models.length - 4} more</Badge>}
                        </span>
                      )}
                    </td>
                    <td style={td}>
                      {p.has_api_key
                        ? <Badge tone="#4ade80"><KeyRound size={10} /> saved {p.api_key_hint}</Badge>
                        : <Badge tone="#fbbf24">no key</Badge>}
                    </td>
                    <td style={td}>
                      <div style={{ display: "flex", gap: 5, flexWrap: "wrap" }}>
                        {!p.is_default && (
                          <Btn onClick={() => void makeDefault(p)} disabled={!canMutate || busy !== ""} title="Use this connection for runs that do not choose one"><Star size={12} /> Make default</Btn>
                        )}
                        <Btn onClick={() => void probeNow(p)} disabled={!canMutate || busy !== ""} title="Queue a health probe now"><RefreshCw size={12} /> {busy === `${p.id}:probe` ? "Queueing…" : "Probe"}</Btn>
                        <Btn onClick={() => openEdit(p)} disabled={!canMutate || busy !== ""}><Pencil size={12} /> Edit</Btn>
                        <Btn variant="danger" onClick={() => void remove(p)} disabled={!canMutate || busy !== ""}><Trash2 size={12} /></Btn>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>
    </div>
  );
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
