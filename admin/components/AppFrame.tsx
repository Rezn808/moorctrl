"use client";

import { Suspense, useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { usePathname } from "next/navigation";
import { useAuth } from "@/contexts/AuthContext";
import { ConsoleContext } from "@/contexts/ConsoleContext";
import { Sidebar } from "@/components/Sidebar";
import { LoginForm } from "@/components/LoginForm";
import { adminAPI, ControlPlaneOverview } from "@/lib/api";
import { extractErr } from "@/components/ui";
import { Notice } from "@/components/control-plane/shared";

export function AppFrame({ children }: { children: ReactNode }) {
  const { user, org, loading, logout } = useAuth();
  const pathname = usePathname();
  const [overview, setOverview] = useState<ControlPlaneOverview | null>(null);
  const [loadingOverview, setLoadingOverview] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const loadedFor = useRef<string | null>(null);
  const scopeKey = user && org ? `${user.id}:${org.id}` : null;

  const load = useCallback(async () => {
    setLoadingOverview(true);
    try {
      const r = await adminAPI.getAgentControlPlane();
      setOverview(r.data);
      setError("");
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoadingOverview(false);
    }
  }, []);

  useEffect(() => {
    if (!scopeKey) {
      setOverview(null);
      loadedFor.current = null;
      return;
    }
    if (loadedFor.current === scopeKey) return;
    loadedFor.current = scopeKey;
    // Clear the previous organization's read model before loading the new one.
    setOverview(null);
    setError("");
    void load();
  }, [scopeKey, load]);

  useEffect(() => {
    setNotice("");
  }, [pathname]);

  const reload = useCallback(async () => {
    await load();
  }, [load]);

  const notify = useCallback((msg: string) => setNotice(msg), []);

  if (loading) {
    return (
      <div style={{ minHeight: "100vh", display: "flex", alignItems: "center", justifyContent: "center", color: "var(--text-muted)", fontSize: 13 }}>
        Loading moorCtlr…
      </div>
    );
  }
  if (!user) return <LoginForm />;

  if (!overview) {
    return (
      <div style={{ minHeight: "100vh", display: "flex", flexDirection: "column", alignItems: "center", justifyContent: "center", gap: 12, padding: 24 }}>
        {error ? (
          <>
            <div style={{ maxWidth: 520 }}><Notice tone="error">{error}</Notice></div>
            <div style={{ display: "flex", gap: 8 }}>
              <button type="button" className="pill-button" onClick={() => void load()} disabled={loadingOverview}>
                {loadingOverview ? "Retrying…" : "Retry"}
              </button>
              <button type="button" className="pill-button" onClick={logout}>Sign out</button>
            </div>
          </>
        ) : (
          <div style={{ color: "var(--text-muted)", fontSize: 13 }}>Loading console…</div>
        )}
      </div>
    );
  }

  const hasTabs = overview.operator.is_super_admin || overview.operator.console_permissions.length > 0;

  return (
    <ConsoleContext.Provider value={{ overview, reload, notify }}>
      <div className="console-shell" style={{ display: "flex", minHeight: "100vh", alignItems: "flex-start" }}>
        <Suspense fallback={null}>
          <Sidebar />
        </Suspense>
        <main style={{ flex: 1, minWidth: 0, padding: "12px 16px 20px" }}>
          {notice && (
            <div style={{ maxWidth: 1100 }}>
              <Notice tone="success">{notice}</Notice>
            </div>
          )}
          {!hasTabs ? (
            <Notice tone="warning">
              Your operator account has no console tabs assigned. Ask a super admin to grant at least one console permission.
            </Notice>
          ) : (
            children
          )}
          <div style={{ marginTop: 12, borderTop: "1px solid var(--border)", paddingTop: 8 }}>
            <div style={{ fontSize: 10, color: "var(--text-muted)", lineHeight: 1.5 }}>
              <strong style={{ color: "var(--text-secondary)" }}>Binding boundary:</strong> {overview.binding_note}
            </div>
          </div>
        </main>
      </div>
    </ConsoleContext.Provider>
  );
}
