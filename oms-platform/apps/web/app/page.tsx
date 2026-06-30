// This page reads live data per-request; never statically prerender it.
export const dynamic = "force-dynamic";

import Link from "next/link";
import { ArrowUpRight, CircleCheck, CircleX } from "lucide-react";

import { Card } from "@/components/ui/card";
import { PageHeader } from "@/components/page-header";
import { StatusBadge } from "@/components/status-badge";
import { health, listInventory, listOrders } from "@/lib/oms";
import { formatMoney } from "@/lib/format";
import type { OrderStatus } from "@/lib/types";

export default async function OverviewPage() {
  const [hp, recent, inv] = await Promise.all([
    health(),
    listOrders({ limit: 6 }),
    listInventory().catch(() => ({ inventory: [] })),
  ]);

  const orders = recent.orders ?? [];
  const inventory = inv.inventory ?? [];
  const reserved = inventory.reduce((n, s) => n + s.reserved, 0);
  const lowStock = inventory.filter((s) => s.available === 0).length;

  return (
    <div>
      <PageHeader
        title="Overview"
        subtitle="Operations at a glance for the Order Management System"
      >
        <ApiStatus ready={hp.ready} version={hp.version} />
      </PageHeader>

      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <Metric label="Total orders" value={recent.total} />
        <Metric label="SKUs tracked" value={inventory.length} />
        <Metric label="Units reserved" value={reserved} />
        <Metric
          label="Out of stock"
          value={lowStock}
          tone={lowStock > 0 ? "critical" : "default"}
        />
      </div>

      <Card className="mt-6 gap-0 overflow-hidden p-0 shadow-sm">
        <div className="flex items-center justify-between border-b px-5 py-4">
          <div>
            <h2 className="text-sm font-semibold">Recent orders</h2>
            <p className="text-xs text-muted-foreground">Latest activity</p>
          </div>
          <Link
            href="/orders"
            className="inline-flex items-center gap-1 text-sm font-medium text-brand hover:underline"
          >
            View all
            <ArrowUpRight className="size-3.5" />
          </Link>
        </div>

        {orders.length === 0 ? (
          <EmptyState />
        ) : (
          <ul className="divide-y">
            {orders.map((o) => (
              <li key={o.id}>
                <Link
                  href={`/orders/${o.id}`}
                  className="flex items-center gap-4 px-5 py-3 text-sm transition-colors hover:bg-muted"
                >
                  <span className="w-24 shrink-0 font-mono text-xs text-muted-foreground">
                    {o.id.slice(0, 8)}
                  </span>
                  <span className="min-w-0 flex-1 truncate font-medium">
                    {o.customer_id}
                  </span>
                  <span className="w-24 text-right font-medium tabular-nums">
                    {formatMoney(o.total_cents)}
                  </span>
                  <span className="w-28 text-right">
                    <StatusBadge status={o.status as OrderStatus} />
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </div>
  );
}

function Metric({
  label,
  value,
  tone = "default",
}: {
  label: string;
  value: number;
  tone?: "default" | "critical";
}) {
  return (
    <Card className="gap-1.5 p-5 shadow-sm">
      <span className="text-sm text-muted-foreground">{label}</span>
      <span
        className={`text-3xl font-semibold tabular-nums ${
          tone === "critical" && value > 0 ? "text-[#8a1c00]" : "text-foreground"
        }`}
      >
        {value}
      </span>
    </Card>
  );
}

function ApiStatus({ ready, version }: { ready: boolean; version?: string }) {
  return (
    <div className="flex items-center gap-2 rounded-lg border bg-card px-3 py-1.5 text-sm">
      {ready ? (
        <CircleCheck className="size-4 text-brand" />
      ) : (
        <CircleX className="size-4 text-[#8a1c00]" />
      )}
      <span className="text-muted-foreground">
        API {ready ? "healthy" : "unreachable"}
        {version ? ` · ${version}` : ""}
      </span>
    </div>
  );
}

function EmptyState() {
  return (
    <div className="px-5 py-12 text-center text-sm text-muted-foreground">
      No orders yet.{" "}
      <Link href="/orders/new" className="font-medium text-brand hover:underline">
        Create the first one
      </Link>
      .
    </div>
  );
}
