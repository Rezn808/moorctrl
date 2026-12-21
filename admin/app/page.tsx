"use client";

import { useAuth } from "@/contexts/AuthContext";
import { LoginForm } from "@/components/LoginForm";
import { Console } from "@/components/Console";

export default function HomePage() {
  const { user, loading } = useAuth();

  if (loading) {
    return (
      <div style={{ minHeight: "100vh", display: "flex", alignItems: "center", justifyContent: "center", color: "var(--text-muted)", fontSize: 13 }}>
        Loading moorCtlr…
      </div>
    );
  }
  if (!user) return <LoginForm />;
  return <Console />;
}
