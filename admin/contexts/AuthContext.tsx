"use client";

import { createContext, useCallback, useContext, useEffect, useState, ReactNode } from "react";
import { adminAPI, api, clearToken, getToken, setToken, User } from "@/lib/api";

interface AuthCtx {
  user: User | null;
  loading: boolean;
  login: (email: string, password: string) => Promise<void>;
  logout: () => void;
}

const Ctx = createContext<AuthCtx>({
  user: null,
  loading: true,
  login: async () => {},
  logout: () => {},
});

export const useAuth = () => useContext(Ctx);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    const onExpired = () => setUser(null);
    window.addEventListener("moorctl:session-expired", onExpired);
    return () => window.removeEventListener("moorctl:session-expired", onExpired);
  }, []);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      const token = getToken();
      if (!token) {
        setLoading(false);
        return;
      }
      try {
        const res = await adminAPI.me();
        if (!cancelled) setUser(res.data.user);
      } catch {
        // Only a definitive auth failure clears the stored token (the axios
        // interceptor handles 401); network blips keep the session for retry.
        if (!cancelled && !getToken()) setUser(null);
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  const login = useCallback(async (email: string, password: string) => {
    const res = await adminAPI.login(email, password);
    const { token, user: loggedIn } = res.data;
    setToken(token);
    api.defaults.headers.common.Authorization = `Bearer ${token}`;
    setUser(loggedIn);
  }, []);

  const logout = useCallback(() => {
    clearToken();
    delete api.defaults.headers.common.Authorization;
    setUser(null);
  }, []);

  return <Ctx.Provider value={{ user, loading, login, logout }}>{children}</Ctx.Provider>;
}
