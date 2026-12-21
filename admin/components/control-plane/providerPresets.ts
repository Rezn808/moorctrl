import type { ProviderKind } from "@/lib/api";

export const PRESETS: Array<{ id: string; label: string; kind: ProviderKind; base_url: string }> = [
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
  { id: "llamacpp", label: "llama.cpp (local)", kind: "openai-compatible", base_url: "http://localhost:8081/v1" },
  { id: "custom", label: "Custom OpenAI-compatible endpoint", kind: "openai-compatible", base_url: "" },
];

export const MODEL_ID_RE = /^[A-Za-z0-9][A-Za-z0-9._:/-]{0,119}$/;

export function kindLabel(kind: string): string {
  return kind === "anthropic" ? "Anthropic Messages API" : "OpenAI-compatible";
}

export function healthTone(status: string): string {
  return status === "healthy" ? "#4ade80" : status === "unhealthy" ? "#f87171" : "#94a3b8";
}
