"use client";

import { AccountMcpPanel } from "@/components/account/mcp-access-panel";
import { useReveal } from "@/components/account/use-reveal";

export default function AccountMcpPage() {
  useReveal();

  return (
    <div>
      <div data-enter>
        <p className="font-mono text-xs tracking-[0.3em] text-ink/60">
          <span className="text-accent-text">A-09</span>
          <span className="mx-2">/</span>
          MCP
        </p>
        <h1 className="mt-3 font-display text-4xl font-bold tracking-tight">外部接入</h1>
      </div>
      <AccountMcpPanel />
    </div>
  );
}
