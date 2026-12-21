"use client";

import { createContext, useContext } from "react";
import type { ControlPlaneOverview } from "@/lib/api";

export interface ConsoleContextValue {
  overview: ControlPlaneOverview;
  reload: () => Promise<void>;
  notify: (msg: string) => void;
}

export const ConsoleContext = createContext<ConsoleContextValue | null>(null);

export function useConsole(): ConsoleContextValue {
  const ctx = useContext(ConsoleContext);
  if (!ctx) throw new Error("useConsole must be used inside the console layout");
  return ctx;
}
