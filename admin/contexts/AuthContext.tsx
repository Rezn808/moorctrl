"use client";

import { createContext, useCallback, useContext, useEffect, useState, ReactNode } from "react";
import { adminAPI, api, clearToken, getToken, LoginResponse, OrgInfo, OrgMembership, setToken, SignupInput, User } from "@/lib/api";

interface AuthCtx {
  user: User | null;
  org: OrgInfo | null;
  orgs: OrgMembership[];
  loading: boolean;
  login: (email: string, password: string) => Promise<void>;
  signup: (data: SignupInput) => Promise<void>;
  switchOrg: (orgId: string) => Promise<void>;
  createOrg: (name: string) => Promise<void>;
  logout: () => void;
}

const Ctx = createContext<AuthCtx>({
  user: null,
  org: null,
  orgs: [],
  loading: true,
  login: async () => {},
  signup: async () => {},
  switchOrg: async () => {},
  createOrg: async () => {},
  logout: () => {},
});

export const useAuth = () => useContext(Ctx);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [org, setOrg] = useState<OrgInfo | null>(null);
  const [orgs, setOrgs] = useState<OrgMembership[]>([]);
  const [loading, setLoading] = useState(true);

  const applySession = useCallback((session: LoginResponse) => {
    setToken(session.token);
    api.defaults.headers.common.Authorization = `Bearer ${session.token}`;
    setUser(session.user);
    setOrg(session.org);
    setOrgs(session.orgs || []);
  }, []);

  useEffect(() => {
    const onExpired = () => {
      setUser(null);
      setOrg(null);
      setOrgs([]);
    };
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
        if (!cancelled) {
          setUser(res.data.user);
          setOrg(res.data.org);
          setOrgs(res.data.orgs || []);
        }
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
    applySession(res.data);
  }, [applySession]);

  const signup = useCallback(async (data: SignupInput) => {
    const res = await adminAPI.signup(data);
    applySession(res.data);
  }, [applySession]);

  const switchOrg = useCallback(async (orgId: string) => {
    const res = await adminAPI.switchOrg(orgId);
    applySession(res.data);
  }, [applySession]);

  const createOrg = useCallback(async (name: string) => {
    const res = await adminAPI.createOrg(name);
    applySession(res.data);
  }, [applySession]);

  const logout = useCallback(() => {
    clearToken();
    delete api.defaults.headers.common.Authorization;
    setUser(null);
    setOrg(null);
    setOrgs([]);
  }, []);

  return (
    <Ctx.Provider value={{ user, org, orgs, loading, login, signup, switchOrg, createOrg, logout }}>
      {children}
    </Ctx.Provider>
  );
}
