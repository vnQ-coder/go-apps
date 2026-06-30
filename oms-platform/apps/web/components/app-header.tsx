"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";
import { Search } from "lucide-react";

import { Separator } from "@/components/ui/separator";
import { SidebarTrigger } from "@/components/ui/sidebar";

// AppHeader is the inset header: the sidebar toggle, a global "go to order by
// ID" finder (jumps straight to that order — the OMS API can fetch by id), and
// the environment + account on the right. Sticky so it stays while content
// scrolls.
export function AppHeader() {
  const router = useRouter();
  const [q, setQ] = useState("");

  function onSubmit(e: React.FormEvent) {
    e.preventDefault();
    const id = q.trim();
    router.push(id ? `/orders/${encodeURIComponent(id)}` : "/orders");
  }

  return (
    <header className="sticky top-0 z-20 flex h-14 shrink-0 items-center gap-3 border-b bg-card/80 px-4 backdrop-blur-sm">
      <SidebarTrigger className="-ml-1" />
      <Separator
        orientation="vertical"
        className="mr-1 data-[orientation=vertical]:h-5"
      />

      <form onSubmit={onSubmit} className="mx-auto w-full max-w-md">
        <div className="flex items-center gap-2 rounded-lg border bg-background px-3 py-1.5 transition focus-within:border-ring focus-within:ring-2 focus-within:ring-ring/30">
          <Search className="size-4 text-muted-foreground" />
          <input
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="Go to order by ID…"
            aria-label="Go to order by ID"
            className="w-full bg-transparent text-sm placeholder:text-muted-foreground focus:outline-none"
          />
        </div>
      </form>

      <div className="flex items-center gap-3">
        <span className="hidden rounded-full border bg-background px-2.5 py-1 text-xs font-medium text-muted-foreground sm:inline">
          development
        </span>
        <span className="grid size-7 place-items-center rounded-full bg-brand text-xs font-semibold text-brand-foreground">
          OP
        </span>
      </div>
    </header>
  );
}
