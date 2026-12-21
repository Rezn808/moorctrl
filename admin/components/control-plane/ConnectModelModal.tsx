"use client";

import Link from "next/link";
import { useCallback, useEffect, useMemo, useState } from "react";
import { adminAPI, ProviderConnection, ProviderConnectionInput, ProviderKind } from "@/lib/api";
import { extractErr } from "@/components/ui";
import { Badge, Btn, CheckChip, Field, FormGrid, InlineNote, Notice, Select, TextInput } from "./shared";
import { PRESETS, MODEL_ID_RE, kindLabel, healthTone } from "./providerPresets";
import { Cloud, Plus, RefreshCw, Star, X } from "lucide-react";

type Props = {
  open: boolean;
  canMutate: boolean;
  initialProviders: ProviderConnection[];
  onClose: () => void;
  onChanged: () => Promise<void> | void;
  notify: (msg: string) => void;
};

const DEFAULT_PRESET = PRESETS[0];

export function ConnectModelModal({ open, canMutate, initialProviders, onClose, onChanged, notify }: Props) {
  const [providers, setProviders] = useState<ProviderConnection[]>(initialProviders);
  const [rowBusy, setRowBusy] = useState("");
  const [rowNotice, setRowNotice] = useState("");
  const [rowError, setRowError] = useState("");

  const [presetID, setPresetID] = useState(DEFAULT_PRESET.id);
  const [name, setName] = useState(DEFAULT_PRESET.label);
  const [kind, setKind] = useState<ProviderKind>(DEFAULT_PRESET.kind);
  const [baseURL, setBaseURL] = useState(DEFAULT_PRESET.base_url);
  const [apiKey, setApiKey] = useState("");
  const [models, setModels] = useState<string[]>([]);
  const [defaultModel, setDefaultModel] = useState("");
  const [modelInput, setModelInput] = useState("");
  const [isDefault, setIsDefault] = useState(false);
  const [busy, setBusy] = useState("");
  const [formError, setFormError] = useState("");
  const [discoverNote, setDiscoverNote] = useState("");

  const refresh = useCallback(async () => {
    try {
      const r = await adminAPI.listProviders();
      setProviders(r.data.providers || []);
    } catch {
      // Keep the last known list; the form still works.
    }
  }, []);

  const resetForm = useCallback(() => {
    setPresetID(DEFAULT_PRESET.id);
    setName(DEFAULT_PRESET.label);
    setKind(DEFAULT_PRESET.kind);
    setBaseURL(DEFAULT_PRESET.base_url);
    setApiKey("");
    setModels([]);
    setDefaultModel("");
    setModelInput("");
    setIsDefault(false);
    setFormError("");
    setDiscoverNote("");
  }, []);

  useEffect(() => {
    if (!open) return;
    setProviders(initialProviders);
    setRowNotice("");
    setRowError("");
    setRowBusy("");
    resetForm();
    void refresh();
    const poll = setInterval(() => void refresh(), 5000);
    const onKey = (e: KeyboardEvent) => { if (e.key === "Escape") onClose(); };
    window.addEventListener("keydown", onKey);
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      clearInterval(poll);
      window.removeEventListener("keydown", onKey);
      document.body.style.overflow = prevOverflow;
    };
    // initialProviders is intentionally read only when the modal opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, refresh, resetForm, onClose]);

  const selectedPreset = PRESETS.find(p => p.id === presetID);

  const applyPreset = (id: string) => {
    const preset = PRESETS.find(p => p.id === id) || DEFAULT_PRESET;
    setPresetID(preset.id);
    setKind(preset.kind);
    setBaseURL(preset.base_url);
    setName(preset.id === "custom" ? "" : preset.label);
    setFormError("");
    setDiscoverNote("");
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
        kind, base_url: baseURL.trim(),
        api_key: apiKey.trim() ? apiKey.trim() : undefined,
      });
      const fetched = (r.data.models || []).slice(0, 100);
      setModels(fetched);
      setDefaultModel(cur => (cur && fetched.includes(cur) ? cur : (fetched[0] || "")));
      setDiscoverNote(fetched.length > 0
        ? `Fetched ${fetched.length} model${fetched.length === 1 ? "" : "s"} from the provider.`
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
      if (isDefault) payload.is_default = true;
      const r = await adminAPI.createProvider(payload);
      const created = r.data.provider;
      notify(`Model connected: ${created.name}${created.default_model ? ` · ${created.default_model}` : ""}${created.is_default ? " (default)" : ""}. The worker is probing health now.`);
      await onChanged();
      onClose();
    } catch (e: unknown) {
      setFormError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const makeDefault = async (p: ProviderConnection) => {
    setRowBusy(`${p.id}:default`); setRowError(""); setRowNotice("");
    try {
      await adminAPI.updateProvider(p.id, { is_default: true });
      setRowNotice(`${p.name} is now the default provider connection.`);
      await refresh();
      await onChanged();
    } catch (e: unknown) {
      setRowError(extractErr(e));
    } finally {
      setRowBusy("");
    }
  };

  const probeNow = async (p: ProviderConnection) => {
    setRowBusy(`${p.id}:probe`); setRowError(""); setRowNotice("");
    try {
      const r = await adminAPI.probeProvider(p.id);
      setRowNotice(r.data.deduplicated
        ? `A probe for ${p.name} is already queued.`
        : `Probe queued for ${p.name}. Health updates when the worker finishes.`);
      await refresh();
    } catch (e: unknown) {
      setRowError(extractErr(e));
    } finally {
      setRowBusy("");
    }
  };

  const modelOptions = useMemo(() => {
    const list = [...models];
    if (defaultModel && !list.includes(defaultModel)) list.push(defaultModel);
    return list;
  }, [models, defaultModel]);

  if (!open) return null;

  return (
    <div
      onMouseDown={e => { if (e.target === e.currentTarget) onClose(); }}
      style={{
        position: "fixed", inset: 0, zIndex: 100, background: "rgba(0, 0, 0, 0.62)",
        display: "flex", alignItems: "flex-start", justifyContent: "center",
        padding: "40px 16px", overflowY: "auto",
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Connect a model"
        style={{
          width: "100%", maxWidth: 720, background: "var(--bg-primary)",
          border: "1px solid var(--border)", borderLeft: "2px solid var(--accent)",
        }}
      >
        <div style={{
          display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 8,
          padding: "8px 10px", borderBottom: "1px solid var(--border)", background: "var(--tint-neutral)",
        }}>
          <div style={{ minWidth: 0 }}>
            <div className="panel-title" style={{ color: "var(--text-primary)", display: "flex", alignItems: "center", gap: 5 }}>
              <Cloud size={12} /> Connect a model
            </div>
            <p style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 2, lineHeight: 1.45 }}>
              Any OpenAI-compatible endpoint (OpenAI, Gemini, OpenRouter, Groq, vLLM, Ollama, LM Studio…) or native Anthropic. API keys are encrypted at rest and never returned.
            </p>
          </div>
          <button type="button" className="pill-button" onClick={onClose} aria-label="Close connect model dialog">
            <X size={12} /> Close
          </button>
        </div>

        <div style={{ padding: "8px 10px" }}>
          {rowError && <div style={{ marginBottom: 6 }}><Notice tone="error">{rowError}</Notice></div>}
          {rowNotice && <div style={{ marginBottom: 6 }}><Notice tone="success">{rowNotice}</Notice></div>}

          {providers.length > 0 && (
            <div className="cell-box" style={{ marginBottom: 8 }}>
              <div className="panel-title" style={{ marginBottom: 4 }}>Connected models</div>
              {providers.map((p, i) => (
                <div key={p.id} style={{
                  display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap",
                  padding: "4px 0", borderTop: i === 0 ? "none" : "1px solid var(--border)", fontSize: 11,
                }}>
                  <strong style={{ fontSize: 12 }}>{p.name}</strong>
                  {p.is_default
                    ? <Badge tone="#60a5fa"><Star size={9} /> default</Badge>
                    : <Badge tone="#fbbf24">not default</Badge>}
                  <Badge tone={healthTone(p.health_status)}>{p.health_status}</Badge>
                  <span style={{ fontFamily: "var(--font-mono)", fontSize: 10, color: "var(--text-muted)" }}>
                    {p.default_model || p.models[0] || "no default model"} · {kindLabel(p.kind)}
                  </span>
                  <span style={{ flex: 1 }} />
                  {canMutate && !p.is_default && (
                    <Btn onClick={() => void makeDefault(p)} disabled={rowBusy !== ""} title="Use this connection for runs that do not choose one">
                      <Star size={12} /> {rowBusy === `${p.id}:default` ? "Saving…" : "Make default"}
                    </Btn>
                  )}
                  {canMutate && (
                    <Btn onClick={() => void probeNow(p)} disabled={rowBusy !== ""} title="Queue a health probe now">
                      <RefreshCw size={12} /> {rowBusy === `${p.id}:probe` ? "Queueing…" : "Probe"}
                    </Btn>
                  )}
                </div>
              ))}
              <div style={{ marginTop: 5, fontSize: 10, color: "var(--text-muted)" }}>
                Edit keys, base URLs or remove a connection in <Link href="/providers" onClick={onClose} className="soft-link">Model Providers →</Link>
              </div>
            </div>
          )}

          {!canMutate ? (
            <Notice tone="info">Read-only: connecting or changing models requires the Agent Operations console permission.</Notice>
          ) : (
            <>
              <div className="panel-title" style={{ marginBottom: 5 }}>{providers.length > 0 ? "Connect another model" : "Connect a model"}</div>
              {formError && <div style={{ color: "#fca5a5", fontSize: 11.5, marginBottom: 6, whiteSpace: "pre-wrap" }}>{formError}</div>}

              <FormGrid cols={3}>
                <Field label="Provider preset" hint={selectedPreset && selectedPreset.id !== "custom" ? "Fills the protocol and base URL. Adjust anything below." : "Point at any OpenAI-compatible or Anthropic-compatible endpoint."}>
                  <Select value={presetID} onChange={e => applyPreset(e.target.value)} aria-label="Provider preset">
                    {PRESETS.map(p => <option key={p.id} value={p.id}>{p.label}</option>)}
                  </Select>
                </Field>
                <Field label="Connection name" required hint="Shown when choosing a provider to run an agent.">
                  <TextInput value={name} maxLength={80} onChange={e => setName(e.target.value)} placeholder="e.g. Local vLLM, OpenAI production" />
                </Field>
                <Field label="Base URL" required hint="Include the version prefix if your provider expects it (for example …/v1).">
                  <TextInput value={baseURL} maxLength={500} onChange={e => setBaseURL(e.target.value)} placeholder={kind === "anthropic" ? "https://api.anthropic.com" : "https://api.openai.com/v1"} />
                </Field>
                <Field label="API key" hint="Optional for keyless local servers. Stored encrypted and never returned.">
                  <TextInput
                    value={apiKey} type="password" maxLength={500} autoComplete="new-password"
                    onChange={e => setApiKey(e.target.value)} placeholder="sk-… (optional)"
                  />
                </Field>
                <Field label="API protocol" hint="OpenAI-compatible covers OpenAI and most hosted or local servers.">
                  <Select value={kind} onChange={e => setKind(e.target.value as ProviderKind)}>
                    <option value="openai-compatible">OpenAI-compatible</option>
                    <option value="anthropic">Anthropic Messages API</option>
                  </Select>
                </Field>
                <Field label="Default connection" hint={providers.length === 0 ? "The first connection always becomes the default." : "The default connection is used when a run does not choose one."}>
                  <CheckChip checked={isDefault} onChange={() => setIsDefault(v => !v)}>
                    {providers.length === 0 ? "First connection becomes default" : "Use as default connection"}
                  </CheckChip>
                </Field>
              </FormGrid>

              <div style={{ marginTop: 8, border: "1px solid var(--border)", borderRadius: 0, padding: "6px 8px", background: "var(--tint-neutral)" }}>
                <div style={{ display: "flex", justifyContent: "space-between", gap: 8, alignItems: "center", flexWrap: "wrap", marginBottom: 6 }}>
                  <div style={{ fontSize: 10.5, color: "var(--text-muted)", lineHeight: 1.45 }}>
                    Fetch models from the provider (uses the base URL and key above) or add ids manually, then pick a default model.
                  </div>
                  <Btn onClick={() => void fetchModels()} disabled={busy !== "" || !baseURL.trim()}>
                    <RefreshCw size={12} /> {busy === "discover" ? "Fetching…" : "Fetch models"}
                  </Btn>
                </div>
                {discoverNote && <div style={{ color: "#4ade80", fontSize: 11, marginBottom: 6 }}>{discoverNote}</div>}
                <div style={{ display: "flex", gap: 4, flexWrap: "wrap", marginBottom: 6 }}>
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
                  <div style={{ flex: "1 1 220px" }}>
                    <Field label="Add model id" hint="Press Enter or click Add. Comma-separated values are split automatically.">
                      <TextInput
                        value={modelInput} maxLength={500}
                        onChange={e => setModelInput(e.target.value)}
                        onKeyDown={e => { if (e.key === "Enter") { e.preventDefault(); addModel(modelInput); } }}
                        placeholder="e.g. gpt-4o-mini, qwen2.5:14b"
                      />
                    </Field>
                  </div>
                  <Btn onClick={() => addModel(modelInput)} disabled={!modelInput.trim()}><Plus size={12} /> Add</Btn>
                  <div style={{ flex: "1 1 220px" }}>
                    <Field label="Default model" hint="Used when a run does not pick a model and the agent has no model override.">
                      <Select value={defaultModel} onChange={e => setDefaultModel(e.target.value)} disabled={modelOptions.length === 0} aria-label="Default model">
                        <option value="">— none (choose at run time) —</option>
                        {modelOptions.map(model => <option key={model} value={model}>{model}</option>)}
                      </Select>
                    </Field>
                  </div>
                </div>
              </div>

              <div style={{ display: "flex", gap: 6, marginTop: 8, alignItems: "center", flexWrap: "wrap" }}>
                <Btn variant="primary" onClick={() => void submit()} disabled={busy !== ""}>
                  <Cloud size={12} /> {busy === "submit" ? "Connecting…" : "Connect model"}
                </Btn>
                <Btn onClick={onClose}>Cancel</Btn>
                <InlineNote>
                  {providers.length === 0 ? "The first connection automatically becomes the default." : "The embedded worker probes the connection after saving."}
                </InlineNote>
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
}
