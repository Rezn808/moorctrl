"use client";

import Link from "next/link";
import { useCallback, useEffect, useMemo, useState } from "react";
import { adminAPI, LocalProviderCandidate, ProviderConnection, ProviderConnectionInput, ProviderKind } from "@/lib/api";
import { extractErr } from "@/components/ui";
import { Badge, Btn, CheckChip, Field, FormGrid, InlineNote, Notice, Select, TextInput } from "./shared";
import { PRESETS, MODEL_ID_RE, kindLabel, healthTone } from "./providerPresets";
import { Cloud, LogIn, Plus, RefreshCw, Star, X, Zap } from "lucide-react";

type Props = {
  open: boolean;
  canMutate: boolean;
  initialProviders: ProviderConnection[];
  onClose: () => void;
  onChanged: () => Promise<void> | void;
  notify: (msg: string) => void;
};

const DEFAULT_PRESET = PRESETS[0];
const OPENROUTER_VERIFIER_KEY = "moorctl.openrouter.verifier";
const OPENROUTER_STATE_KEY = "moorctl.openrouter.state";

function base64Url(bytes: Uint8Array): string {
  let s = "";
  for (const b of bytes) s += String.fromCharCode(b);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function uniqueName(base: string, existing: ProviderConnection[]): string {
  const taken = new Set(existing.map(p => p.name.trim().toLowerCase()));
  if (!taken.has(base.trim().toLowerCase())) return base;
  for (let i = 2; i < 1000; i++) {
    const candidate = `${base} ${i}`;
    if (!taken.has(candidate.toLowerCase())) return candidate;
  }
  return `${base} ${Date.now() % 10000}`;
}

export function ConnectModelModal({ open, canMutate, initialProviders, onClose, onChanged, notify }: Props) {
  const [providers, setProviders] = useState<ProviderConnection[]>(initialProviders);
  const [rowBusy, setRowBusy] = useState("");
  const [rowNotice, setRowNotice] = useState("");
  const [rowError, setRowError] = useState("");

  const [localCandidates, setLocalCandidates] = useState<LocalProviderCandidate[]>([]);
  const [scanningLocal, setScanningLocal] = useState(false);
  const [localBusy, setLocalBusy] = useState("");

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

  const scanLocal = useCallback(async () => {
    setScanningLocal(true);
    try {
      const r = await adminAPI.discoverLocalProviders();
      setLocalCandidates(r.data.candidates || []);
    } catch {
      setLocalCandidates([]);
    } finally {
      setScanningLocal(false);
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
    setLocalBusy("");
    setLocalCandidates([]);
    resetForm();
    void refresh();
    if (canMutate) void scanLocal();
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
  }, [open, refresh, resetForm, scanLocal, canMutate, onClose]);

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

  const afterConnected = async (created: ProviderConnection) => {
    notify(`Model connected: ${created.name}${created.default_model ? ` · ${created.default_model}` : ""}${created.is_default ? " (default)" : ""}. The worker is probing health now.`);
    await onChanged();
    onClose();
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
      // When no models were picked or fetched, let the server fetch them so
      // "paste key and connect" works in a single step.
      if (finalModels.length === 0 && !defaultModel) payload.auto_discover = true;
      const r = await adminAPI.createProvider(payload);
      await afterConnected(r.data.provider);
    } catch (e: unknown) {
      setFormError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const connectLocal = async (c: LocalProviderCandidate) => {
    setLocalBusy(c.base_url); setRowError(""); setRowNotice("");
    try {
      const payload: ProviderConnectionInput = {
        name: uniqueName(c.name, providers), kind: c.kind, base_url: c.base_url, api_key: "",
        models: c.models, default_model: c.default_model || c.models[0] || "", is_default: providers.length === 0,
      };
      const r = await adminAPI.createProvider(payload);
      await afterConnected(r.data.provider);
    } catch (e: unknown) {
      setRowError(extractErr(e));
    } finally {
      setLocalBusy("");
    }
  };

  const prefillLocal = (c: LocalProviderCandidate) => {
    const preset = PRESETS.find(p => p.id === c.preset);
    setPresetID(preset ? preset.id : "custom");
    setKind((c.kind as ProviderKind) || "openai-compatible");
    setBaseURL(c.base_url);
    setName(uniqueName(c.name, providers));
    setModels(c.models);
    setDefaultModel(c.default_model || "");
    setApiKey("");
    setFormError("");
    setDiscoverNote("");
    setRowNotice(`${c.name} prefilled below — add a model id once one is available.`);
  };

  const startOpenRouterOAuth = async () => {
    setRowError("");
    try {
      if (!window.crypto?.subtle) throw new Error("This browser context cannot generate PKCE challenges (Web Crypto is unavailable). Use the API key form below instead.");
      const verifier = base64Url(crypto.getRandomValues(new Uint8Array(32)));
      const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier));
      const challenge = base64Url(new Uint8Array(digest));
      const state = base64Url(crypto.getRandomValues(new Uint8Array(12)));
      sessionStorage.setItem(OPENROUTER_VERIFIER_KEY, verifier);
      sessionStorage.setItem(OPENROUTER_STATE_KEY, state);
      const url = new URL("https://openrouter.ai/auth");
      url.searchParams.set("callback_url", `${window.location.origin}/oauth/openrouter`);
      url.searchParams.set("code_challenge", challenge);
      url.searchParams.set("code_challenge_method", "S256");
      url.searchParams.set("state", state);
      url.searchParams.set("key_label", "moorCtlr");
      window.location.href = url.toString();
    } catch (e: unknown) {
      setRowError(extractErr(e));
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
        padding: "32px 16px", overflowY: "auto",
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Connect a model"
        style={{
          width: "100%", maxWidth: 740, background: "var(--bg-primary)",
          border: "1px solid var(--border)", borderLeft: "2px solid var(--accent)",
          maxHeight: "calc(100vh - 64px)", overflowY: "auto",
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
              One-click OpenRouter sign-in, auto-detected local servers, or any OpenAI-compatible / Anthropic endpoint. API keys are encrypted at rest and never returned.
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
              <div className="cell-box" style={{ marginBottom: 8 }}>
                <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 6, marginBottom: 4 }}>
                  <span className="panel-title">Quick connect</span>
                  <button type="button" className="pill-button" onClick={() => void scanLocal()} disabled={scanningLocal} title="Look for local Ollama, LM Studio, vLLM and llama.cpp servers again">
                    <RefreshCw size={11} /> {scanningLocal ? "Scanning…" : "Rescan local"}
                  </button>
                </div>

                <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center", padding: "4px 0", fontSize: 11 }}>
                  <LogIn size={14} style={{ color: "var(--accent)", flexShrink: 0 }} />
                  <span style={{ flex: 1, minWidth: 220 }}>
                    <strong style={{ fontSize: 12 }}>Sign in with OpenRouter</strong>
                    <span style={{ display: "block", fontSize: 10.5, color: "var(--text-muted)", lineHeight: 1.45 }}>
                      OAuth PKCE in your browser — the returned key is stored encrypted and its models are fetched automatically. Your OpenRouter password is never shared with moorCtlr.
                    </span>
                  </span>
                  <Btn variant="primary" onClick={() => void startOpenRouterOAuth()}>
                    <LogIn size={12} /> Sign in with OpenRouter
                  </Btn>
                </div>

                {localCandidates.map(c => (
                  <div key={c.base_url} style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", padding: "4px 0", borderTop: "1px solid var(--border)", fontSize: 11 }}>
                    <strong style={{ fontSize: 12 }}>{c.name}</strong>
                    <span style={{ fontFamily: "var(--font-mono)", fontSize: 10, color: "var(--text-muted)" }}>{c.base_url}</span>
                    {c.already_connected
                      ? <Badge tone="#60a5fa">connected</Badge>
                      : c.models.length > 0
                        ? <Badge tone="#4ade80">{c.models.length} model{c.models.length === 1 ? "" : "s"}</Badge>
                        : <Badge tone="#fbbf24">no models loaded</Badge>}
                    <span style={{ flex: 1 }} />
                    {c.already_connected ? null : c.models.length > 0 ? (
                      <Btn variant="primary" onClick={() => void connectLocal(c)} disabled={localBusy !== "" || rowBusy !== ""}>
                        <Zap size={12} /> {localBusy === c.base_url ? "Connecting…" : "Connect"}
                      </Btn>
                    ) : (
                      <span style={{ display: "inline-flex", alignItems: "center", gap: 6, flexWrap: "wrap" }}>
                        <span style={{ fontSize: 10, color: "var(--text-muted)" }}>
                          {c.preset === "ollama" ? "Run `ollama pull qwen2.5:7b` first" : "Start the server with a model loaded, then rescan"}
                        </span>
                        <Btn onClick={() => prefillLocal(c)}>Prefill</Btn>
                      </span>
                    )}
                  </div>
                ))}
                {scanningLocal && localCandidates.length === 0 && (
                  <div style={{ padding: "4px 0", borderTop: "1px solid var(--border)", fontSize: 10.5, color: "var(--text-muted)" }}>
                    Looking for local Ollama, LM Studio, vLLM and llama.cpp servers on this machine…
                  </div>
                )}
                {!scanningLocal && localCandidates.length === 0 && (
                  <div style={{ paddingTop: 4, borderTop: "1px solid var(--border)", fontSize: 10.5, color: "var(--text-muted)" }}>
                    No local model server detected on this machine (checked Ollama :11434, LM Studio :1234, vLLM :8000, llama.cpp :8081).
                  </div>
                )}
              </div>

              <div className="panel-title" style={{ marginBottom: 5 }}>
                {providers.length > 0 ? "Or connect another manually" : "Or connect manually"}
              </div>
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
                    Optional — leave empty and the model list is fetched automatically on save. Or fetch now to pick a specific default model.
                  </div>
                  <Btn onClick={() => void fetchModels()} disabled={busy !== "" || !baseURL.trim()}>
                    <RefreshCw size={12} /> {busy === "discover" ? "Fetching…" : "Fetch models"}
                  </Btn>
                </div>
                {discoverNote && <div style={{ color: "#4ade80", fontSize: 11, marginBottom: 6 }}>{discoverNote}</div>}
                <div style={{ display: "flex", gap: 4, flexWrap: "wrap", marginBottom: 6 }}>
                  {modelOptions.length === 0
                    ? <span style={{ fontSize: 11, color: "var(--text-muted)" }}>No models yet — fetched automatically on save, or add one below.</span>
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
