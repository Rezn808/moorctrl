"use client";

import { useState } from "react";
import { Anchor } from "lucide-react";
import { useAuth } from "@/contexts/AuthContext";

const inputStyle: React.CSSProperties = {
  width: "100%",
  padding: "7px 9px",
  background: "var(--bg-primary)",
  border: "1px solid var(--border)",
  borderRadius: 0,
  color: "var(--text-primary)",
  fontSize: 12.5,
  outline: "none",
  boxSizing: "border-box",
};

const labelStyle: React.CSSProperties = {
  fontFamily: "var(--font-mono)",
  fontSize: 9.5,
  letterSpacing: "0.1em",
  textTransform: "uppercase",
  color: "var(--text-muted)",
  display: "block",
  marginBottom: 4,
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
    <div className="console-shell" style={{ display: "flex", alignItems: "center", justifyContent: "center", minHeight: "100vh", padding: 24 }}>
      <div style={{ width: "100%", maxWidth: 380 }}>
        <div style={{ display: "flex", alignItems: "center", gap: 9, marginBottom: 12 }}>
          <span style={{
            width: 30, height: 30, borderRadius: 0, display: "inline-flex", alignItems: "center", justifyContent: "center",
            background: "rgba(138,180,248,0.14)", color: "var(--accent)", border: "1px solid var(--border)",
          }}>
            <Anchor size={16} />
          </span>
          <div>
            <div style={{ fontFamily: "var(--font-mono)", fontSize: 15, fontWeight: 700, letterSpacing: "0.14em", textTransform: "uppercase", lineHeight: 1.2 }}>
              moor<span style={{ color: "var(--accent)" }}>Ctlr</span>
            </div>
            <div style={{ fontSize: 9.5, fontFamily: "var(--font-mono)", letterSpacing: "0.1em", textTransform: "uppercase", color: "var(--text-muted)", marginTop: 2 }}>
              Open-source agent control plane
            </div>
          </div>
        </div>
        <form onSubmit={handleSubmit} style={{
          padding: "14px 16px", background: "var(--tint-neutral)",
          borderTop: "none", borderRight: "none", borderBottom: "1px solid var(--border)", borderLeft: "2px solid var(--accent)",
        }}>
          <h1 style={{ fontSize: 13, fontWeight: 700, marginBottom: 4, fontFamily: "var(--font-mono)", letterSpacing: "0.12em", textTransform: "uppercase" }}>
            Sign in to the console
          </h1>
          <p style={{ fontSize: 11.5, color: "var(--text-muted)", marginBottom: 12, lineHeight: 1.45 }}>
            Use the super-admin credentials from your server environment, or an operator account created by a super admin.
          </p>
          {error && (
            <div style={{
              padding: "6px 8px", background: "rgba(242,139,130,0.10)", color: "var(--danger)",
              borderLeft: "2px solid var(--danger)", fontSize: 11.5, marginBottom: 10,
            }}>{error}</div>
          )}
          <label style={labelStyle}>Email</label>
          <input value={email} onChange={e => setEmail(e.target.value)} type="email" required autoComplete="username"
            placeholder="admin@moorctl.local" style={{ ...inputStyle, marginBottom: 10 }} />
          <label style={labelStyle}>Password</label>
          <input value={password} onChange={e => setPassword(e.target.value)} type="password" required autoComplete="current-password"
            placeholder="••••••••" style={{ ...inputStyle, marginBottom: 14 }} />
          <button type="submit" disabled={loading} style={{
            width: "100%", padding: "7px 0", background: "var(--accent)", color: "#0f1117",
            border: "none", borderRadius: 0, fontSize: 12, fontWeight: 700, letterSpacing: "0.04em",
            cursor: loading ? "wait" : "pointer", opacity: loading ? 0.7 : 1,
          }}>
            {loading ? "Signing in…" : "Sign in"}
          </button>
        </form>
      </div>
    </div>
  );
}
