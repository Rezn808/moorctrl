"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { adminAPI } from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { extractErr } from "@/components/ui";
import { LogIn } from "lucide-react";

const VERIFIER_KEY = "moorctl.openrouter.verifier";
const STATE_KEY = "moorctl.openrouter.state";

export function OpenRouterCallback() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const { reload } = useConsole();
  const [status, setStatus] = useState<"working" | "done" | "error">("working");
  const [message, setMessage] = useState("Finishing OpenRouter sign-in…");
  const started = useRef(false);

  useEffect(() => {
    if (started.current) return;
    started.current = true;

    const code = searchParams.get("code") || "";
    const returnedState = searchParams.get("state") || "";
    const oauthError = searchParams.get("error") || "";
    const verifier = sessionStorage.getItem(VERIFIER_KEY) || "";
    const expectedState = sessionStorage.getItem(STATE_KEY) || "";
    sessionStorage.removeItem(VERIFIER_KEY);
    sessionStorage.removeItem(STATE_KEY);

    if (oauthError) {
      setStatus("error");
      setMessage(`OpenRouter authorization was cancelled or denied (${oauthError}).`);
      return;
    }
    if (!code) {
      setStatus("error");
      setMessage("OpenRouter did not return an authorization code. Start the sign-in again from Connect a model.");
      return;
    }
    if (!verifier) {
      setStatus("error");
      setMessage("The PKCE verifier for this sign-in is missing (it is kept in this tab's session storage). Start the sign-in again from Connect a model.");
      return;
    }
    if (expectedState && returnedState && expectedState !== returnedState) {
      setStatus("error");
      setMessage("The OAuth state did not match this sign-in attempt. Start the sign-in again from Connect a model.");
      return;
    }

    let redirectTimer: ReturnType<typeof setTimeout> | undefined;
    let cancelled = false;
    (async () => {
      try {
        const r = await adminAPI.exchangeOpenRouterCode({ code, code_verifier: verifier });
        if (cancelled) return;
        const p = r.data.provider;
        setStatus("done");
        setMessage(`${p.name} connected${p.default_model ? ` · ${p.default_model}` : ""}${p.is_default ? " (default)" : ""}. The worker is probing health now.`);
        await reload();
        redirectTimer = setTimeout(() => router.replace("/"), 1600);
      } catch (e: unknown) {
        if (cancelled) return;
        setStatus("error");
        setMessage(extractErr(e));
      }
    })();
    return () => {
      cancelled = true;
      if (redirectTimer) clearTimeout(redirectTimer);
    };
  }, [searchParams, router, reload]);

  const tone = status === "error" ? "#f87171" : status === "done" ? "#4ade80" : "var(--accent)";

  return (
    <div style={{ maxWidth: 640, margin: "32px auto" }}>
      <section className="hairline-panel" style={{ borderLeft: `2px solid ${tone}`, padding: "10px 12px" }}>
        <div className="panel-title" style={{ display: "flex", alignItems: "center", gap: 5, color: "var(--text-primary)", marginBottom: 6 }}>
          <LogIn size={12} /> OpenRouter sign-in
        </div>
        <p style={{ fontSize: 12.5, color: "var(--text-secondary)", lineHeight: 1.5, marginBottom: 8 }}>{message}</p>
        {status === "done" && (
          <p style={{ fontSize: 11, color: "var(--text-muted)", marginBottom: 8 }}>Redirecting to the Command Centre…</p>
        )}
        {status === "working" && (
          <p style={{ fontSize: 11, color: "var(--text-muted)", marginBottom: 0 }}>Exchanging the authorization code for an API key (encrypted on the server) and fetching models…</p>
        )}
        {status !== "working" && (
          <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
            <Link href="/" className="pill-button">Open Command Centre</Link>
          </div>
        )}
      </section>
    </div>
  );
}
