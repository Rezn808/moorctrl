import type { Metadata } from "next";
import "./globals.css";
import { AuthProvider } from "@/contexts/AuthContext";
import { AppFrame } from "@/components/AppFrame";

export const metadata: Metadata = {
  title: "moorCtlr · Agent Console",
  description: "Open-source control plane for AI agents: providers, agents, skills, teams, workflows, AI permissions, traces, jobs and events.",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      <body>
        <AuthProvider>
          <AppFrame>{children}</AppFrame>
        </AuthProvider>
      </body>
    </html>
  );
}
