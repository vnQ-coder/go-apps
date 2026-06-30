// This page reads live data per-request; never statically prerender it.
export const dynamic = "force-dynamic";

import Link from "next/link";
import { notFound } from "next/navigation";
import { ChevronLeft } from "lucide-react";

import { Card } from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { StatusBadge } from "@/components/status-badge";
import { CancelOrderButton } from "@/app/orders/[id]/cancel-button";
import { ApiError, getOrder } from "@/lib/oms";
import { formatDate, formatMoney } from "@/lib/format";

// Cancel is only allowed from these states (mirrors the Go state machine).
const CANCELABLE = new Set(["pending", "paid"]);

export default async function OrderDetailPage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;

  let order;
  try {
    order = await getOrder(id);
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) notFound();
    throw e;
  }

  return (
    <div>
      <Link
        href="/orders"
        className="mb-4 inline-flex items-center gap-1 text-sm font-medium text-muted-foreground hover:text-foreground"
      >
        <ChevronLeft className="size-4" />
        Orders
      </Link>

      <div className="mb-6 flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-2">
          <div className="flex items-center gap-3">
            <h1 className="font-mono text-lg font-semibold tracking-tight">
              #{order.id.slice(0, 8)}
            </h1>
            <StatusBadge status={order.status} />
          </div>
          <p className="text-sm text-muted-foreground">
            {order.customer_id} · placed {formatDate(order.created_at)}
          </p>
        </div>
        {CANCELABLE.has(order.status) && <CancelOrderButton id={order.id} />}
      </div>

      <div className="grid gap-6 lg:grid-cols-[1fr_18rem]">
        <Card className="gap-0 overflow-hidden p-0 shadow-sm">
          <div className="border-b px-5 py-4">
            <h2 className="text-sm font-semibold">
              Items{" "}
              <span className="font-normal text-muted-foreground">
                ({order.items.length})
              </span>
            </h2>
          </div>
          <Table>
            <TableHeader>
              <TableRow className="hover:bg-transparent">
                <TableHead className="pl-5">SKU</TableHead>
                <TableHead className="text-right">Qty</TableHead>
                <TableHead className="text-right">Unit</TableHead>
                <TableHead className="pr-5 text-right">Total</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {order.items.map((it, i) => (
                <TableRow key={`${it.sku}-${i}`} className="hover:bg-transparent">
                  <TableCell className="pl-5 font-mono">{it.sku}</TableCell>
                  <TableCell className="text-right tabular-nums">
                    {it.quantity}
                  </TableCell>
                  <TableCell className="text-right tabular-nums text-muted-foreground">
                    {formatMoney(it.unit_price_cents)}
                  </TableCell>
                  <TableCell className="pr-5 text-right font-medium tabular-nums">
                    {formatMoney(it.unit_price_cents * it.quantity)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          <div className="flex items-center justify-between border-t bg-muted/40 px-5 py-3">
            <span className="text-sm font-medium">Total</span>
            <span className="text-base font-semibold tabular-nums">
              {formatMoney(order.total_cents)}
            </span>
          </div>
        </Card>

        <Card className="h-fit gap-3 p-5 shadow-sm">
          <h2 className="text-sm font-semibold">Details</h2>
          <Detail label="Customer" value={order.customer_id} />
          <Detail label="Status" value={<StatusBadge status={order.status} />} />
          <Detail label="Created" value={formatDate(order.created_at)} />
          <Detail label="Updated" value={formatDate(order.updated_at)} />
        </Card>
      </div>
    </div>
  );
}

function Detail({
  label,
  value,
}: {
  label: string;
  value: React.ReactNode;
}) {
  return (
    <div className="flex items-center justify-between gap-3 text-sm">
      <span className="text-muted-foreground">{label}</span>
      <span className="text-right font-medium">{value}</span>
    </div>
  );
}
