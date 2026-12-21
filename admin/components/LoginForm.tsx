"use client";

import { useState } from "react";
import { Anchor } from "lucide-react";
import { useAuth } from "@/contexts/AuthContext";

const inputStyle: React.CSSProperties = {
  width: "100%",
  padding: "10px 12px",
  background: "var(--bg-tertiary)",
  border: "1px solid var(--border)",
  borderRadius: 7,
  color: "var(--text-primary)",
  fontSize: 14,
  outline: "none",
  boxSizing: "border-box",
};

export function LoginForm() {
  const { login } = useAuth();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    setLoading(true);
    try {
      await login(email.trim(), password);
    } catch (err: unknown) {
      const message = (err as { response?: { data?: { error?: string } } })?.response?.data?.error;
      setError(message || (err instanceof Error ? err.message : "Login failed"));
    } finally {
      setLoading(false);
    }
  };

  return (
    <div style={{ display: "flex", alignItems: "center", justifyContent: "center", minHeight: "100vh", padding: 24 }}>
      <div style={{ width: "100%", maxWidth: 400 }}>
        <div style={{ display: "flex", alignItems: "center", gap: 10, marginBottom: 18, justifyContent: "center" }}>
          <span style={{
            width: 36, height: 36, borderRadius: 10, display: "inline-flex", alignItems: "center", justifyContent: "center",
            background: "rgba(138,180,248,0.14)", color: "var(--accent)", border: "1px solid var(--border)",
          }}>
            <Anchor size={19} />
          </span>
          <div>
            <div style={{ fontSize: 21, fontWeight: 800, letterSpacing: -0.3 }}>
              moor<span style={{ color: "var(--accent)" }}>Ctlr</span>
            </div>
            <div style={{ fontSize: 11, color: "var(--text-muted)" }}>Open-source agent control plane</div>
          </div>
        </div>
        <form onSubmit={handleSubmit} style={{
          padding: 28, background: "var(--bg-secondary)", borderRadius: 14,
          border: "1px solid var(--border)", boxShadow: "0 20px 60px rgba(0,0,0,0.35)",
        }}>
          <h1 style={{ fontSize: 16, fontWeight: 700, marginBottom: 4 }}>Sign in to the console</h1>
          <p style={{ fontSize: 12, color: "var(--text-muted)", marginBottom: 20, lineHeight: 1.5 }}>
            Use the super-admin credentials from your server environment, or an operator account created by a super admin.
          </p>
          {error && (
            <div style={{
              padding: "8px 12px", background: "rgba(242,139,130,0.14)", color: "var(--danger)",
              borderRadius: 7, fontSize: 12, marginBottom: 14, border: "1px solid rgba(242,139,130,0.3)",
            }}>{error}</div>
          )}
          <label style={{ fontSize: 12, color: "var(--text-secondary)", display: "block", marginBottom: 5 }}>Email</label>
          <input value={email} onChange={e => setEmail(e.target.value)} type="email" required autoComplete="username"
            placeholder="admin@moorctl.local" style={{ ...inputStyle, marginBottom: 14 }} />
          <label style={{ fontSize: 12, color: "var(--text-secondary)", display: "block", marginBottom: 5 }}>Password</label>
          <input value={password} onChange={e => setPassword(e.target.value)} type="password" required autoComplete="current-password"
            placeholder="••••••••" style={{ ...inputStyle, marginBottom: 20 }} />
          <button type="submit" disabled={loading} style={{
            width: "100%", padding: "10px 0", background: "var(--accent)", color: "#0f1117",
            border: "none", borderRadius: 7, fontSize: 14, fontWeight: 700,
            cursor: loading ? "wait" : "pointer", opacity: loading ? 0.7 : 1,
          }}>
            {loading ? "Signing in…" : "Sign in"}
          </button>
        </form>
      </div>
    </div>
  );
}
