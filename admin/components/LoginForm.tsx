"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";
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
  const router = useRouter();
  const { login, signup } = useAuth();
  const [mode, setMode] = useState<"login" | "signup">("login");
  const [orgName, setOrgName] = useState("");
  const [firstName, setFirstName] = useState("");
  const [lastName, setLastName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    setLoading(true);
    try {
      if (mode === "signup") {
        await signup({
          email: email.trim(), password, first_name: firstName.trim(), last_name: lastName.trim(), org_name: orgName.trim(),
        });
        // New organizations land on the Get started wizard.
        router.push("/onboarding");
      } else {
        await login(email.trim(), password);
      }
    } catch (err: unknown) {
      const message = (err as { response?: { data?: { error?: string } } })?.response?.data?.error;
      setError(message || (err instanceof Error ? err.message : mode === "signup" ? "Sign up failed" : "Login failed"));
    } finally {
      setLoading(false);
    }
  };

  const switchMode = () => {
    setMode(m => (m === "login" ? "signup" : "login"));
    setError("");
  };

  return (
    <div className="console-shell" style={{ display: "flex", alignItems: "center", justifyContent: "center", minHeight: "100vh", padding: 24 }}>
      <div style={{ width: "100%", maxWidth: 400 }}>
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
            {mode === "signup" ? "Create your organization" : "Sign in to the console"}
          </h1>
          <p style={{ fontSize: 11.5, color: "var(--text-muted)", marginBottom: 12, lineHeight: 1.45 }}>
            {mode === "signup"
              ? "Pick an organization name and an owner account. Your organization gets the built-in skills, the canonical workflow and its own isolated data."
              : "Use your account email and password. If you belong to several organizations you can switch between them in the sidebar."}
          </p>
          {error && (
            <div style={{
              padding: "6px 8px", background: "rgba(242,139,130,0.10)", color: "var(--danger)",
              borderLeft: "2px solid var(--danger)", fontSize: 11.5, marginBottom: 10, whiteSpace: "pre-wrap",
            }}>{error}</div>
          )}
          {mode === "signup" && (
            <>
              <label htmlFor="auth-org" style={labelStyle}>Organization name</label>
              <input id="auth-org" value={orgName} onChange={e => setOrgName(e.target.value)} type="text" required maxLength={80}
                placeholder="e.g. Harbour Hotel, Acme Rentals" style={{ ...inputStyle, marginBottom: 10 }} />
              <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8, marginBottom: 10 }}>
                <div>
                  <label htmlFor="auth-first" style={labelStyle}>First name</label>
                  <input id="auth-first" value={firstName} onChange={e => setFirstName(e.target.value)} type="text" maxLength={80}
                    placeholder="Optional" style={inputStyle} />
                </div>
                <div>
                  <label htmlFor="auth-last" style={labelStyle}>Last name</label>
                  <input id="auth-last" value={lastName} onChange={e => setLastName(e.target.value)} type="text" maxLength={80}
                    placeholder="Optional" style={inputStyle} />
                </div>
              </div>
            </>
          )}
          <label htmlFor="auth-email" style={labelStyle}>Email</label>
          <input id="auth-email" value={email} onChange={e => setEmail(e.target.value)} type="email" required autoComplete="username"
            placeholder="admin@moorctl.local" style={{ ...inputStyle, marginBottom: 10 }} />
          <label htmlFor="auth-password" style={labelStyle}>Password</label>
          <input id="auth-password" value={password} onChange={e => setPassword(e.target.value)} type="password" required
            minLength={mode === "signup" ? 8 : undefined}
            autoComplete={mode === "signup" ? "new-password" : "current-password"}
            placeholder={mode === "signup" ? "At least 8 characters" : "••••••••"} style={{ ...inputStyle, marginBottom: 14 }} />
          <button type="submit" disabled={loading} style={{
            width: "100%", padding: "7px 0", background: "var(--accent)", color: "#0f1117",
            border: "none", borderRadius: 0, fontSize: 12, fontWeight: 700, letterSpacing: "0.04em",
            cursor: loading ? "wait" : "pointer", opacity: loading ? 0.7 : 1,
          }}>
            {loading ? (mode === "signup" ? "Creating organization…" : "Signing in…") : (mode === "signup" ? "Create organization" : "Sign in")}
          </button>
          <div style={{ marginTop: 10, paddingTop: 8, borderTop: "1px solid var(--border)", fontSize: 11, color: "var(--text-muted)" }}>
            {mode === "login" ? (
              <>New here?{" "}
                <button type="button" onClick={switchMode} className="soft-link" style={{ background: "none", border: "none", padding: 0, cursor: "pointer" }}>
                  Create an organization →
                </button>
              </>
            ) : (
              <>Already have an account?{" "}
                <button type="button" onClick={switchMode} className="soft-link" style={{ background: "none", border: "none", padding: 0, cursor: "pointer" }}>
                  Sign in →
                </button>
              </>
            )}
          </div>
        </form>
      </div>
    </div>
  );
}
