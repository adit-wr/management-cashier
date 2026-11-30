"use client";

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";
import {
  clearSession,
  getOutlet,
  getToken,
  NAME_KEY,
  ROLE_KEY,
  setOutlet as persistOutlet,
  setSession,
} from "./api";
import type { Role, Session } from "./types";

interface AuthState {
  ready: boolean;
  session: Session | null;
  outlet: string;
  switching: boolean;
  error: string | null;
  switchRole: (role: Role) => Promise<void>;
  setOutlet: (id: string) => void;
  signOut: () => void;
}

const AuthContext = createContext<AuthState | null>(null);

const ROLE_NAMES: Record<Role, string> = {
  OWNER: "Adit Wicaksana",
  CASHIER: "Rina Pratama",
  INVENTORY: "Bayu Santoso",
  FINANCE: "Sari Utami",
};

async function requestToken(role: Role, name?: string): Promise<Session> {
  const response = await fetch(
    `${(process.env.NEXT_PUBLIC_POS_URL ?? "http://localhost:8081").replace(/\/$/, "")}/api/v1/auth/demo-token`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ role, name: name ?? ROLE_NAMES[role] }),
    },
  );
  if (!response.ok) {
    let message = "Cannot start a demo session. Is pos-service running?";
    try {
      const data = (await response.json()) as { error?: string };
      if (data.error) message = data.error;
    } catch {
      // keep default message
    }
    throw new Error(message);
  }
  const data = (await response.json()) as {
    token: string;
    role: Role;
    name: string;
    expires_in: number;
  };
  return {
    token: data.token,
    role: data.role,
    name: data.name,
    expiresIn: data.expires_in,
  };
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [ready, setReady] = useState(false);
  const [session, setSessionState] = useState<Session | null>(null);
  const [outlet, setOutletState] = useState("outlet-main-01");
  const [switching, setSwitching] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    async function boot() {
      const token = getToken();
      const role = (window.localStorage.getItem(ROLE_KEY) as Role | null) ?? "OWNER";
      const name = window.localStorage.getItem(NAME_KEY) ?? ROLE_NAMES[role];
      setOutletState(getOutlet());
      if (token) {
        if (!cancelled) {
          setSessionState({ token, role, name, expiresIn: 0 });
          setReady(true);
        }
        return;
      }
      try {
        const next = await requestToken(role, name);
        if (cancelled) return;
        setSession(next.token, next.role, next.name);
        setSessionState(next);
      } catch (bootError) {
        if (cancelled) return;
        setError(bootError instanceof Error ? bootError.message : "Cannot start session");
      } finally {
        if (!cancelled) setReady(true);
      }
    }
    void boot();
    return () => {
      cancelled = true;
    };
  }, []);

  const switchRole = useCallback(async (role: Role) => {
    setSwitching(true);
    setError(null);
    try {
      const next = await requestToken(role);
      setSession(next.token, next.role, next.name);
      setSessionState(next);
    } catch (switchError) {
      setError(
        switchError instanceof Error ? switchError.message : "Cannot switch role",
      );
    } finally {
      setSwitching(false);
    }
  }, []);

  const setOutlet = useCallback((id: string) => {
    persistOutlet(id);
    setOutletState(id);
  }, []);

  const signOut = useCallback(() => {
    clearSession();
    setSessionState(null);
  }, []);

  const value = useMemo<AuthState>(
    () => ({ ready, session, outlet, switching, error, switchRole, setOutlet, signOut }),
    [ready, session, outlet, switching, error, switchRole, setOutlet, signOut],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthState {
  const context = useContext(AuthContext);
  if (!context) throw new Error("useAuth must be used inside AuthProvider");
  return context;
}
