// This page reads live data per-request; never statically prerender it.
export const dynamic = "force-dynamic";

import Link from "next/link";

import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { PageHeader } from "@/components/page-header";
import { StatusBadge } from "@/components/status-badge";
import { StatusFilter } from "@/app/orders/status-filter";
import { listOrders } from "@/lib/oms";
import { formatDate, formatMoney } from "@/lib/format";
import type { OrderStatus } from "@/lib/types";

const PAGE_SIZE = 10;

export default async function OrdersPage({
  searchParams,
}: {
  searchParams: Promise<{ status?: string; page?: string }>;
}) {
  const sp = await searchParams;
  const status = sp.status ?? "";
  const page = Math.max(1, Number(sp.page) || 1);
  const offset = (page - 1) * PAGE_SIZE;

  const data = await listOrders({ limit: PAGE_SIZE, offset, status });
  const orders = data.orders ?? [];
  const totalPages = Math.max(1, Math.ceil(data.total / PAGE_SIZE));

  const pageHref = (p: number) => {
    const q = new URLSearchParams();
    if (status) q.set("status", status);
    if (p > 1) q.set("page", String(p));
    const qs = q.toString();
    return `/orders${qs ? `?${qs}` : ""}`;
  };

  return (
    <div>
      <PageHeader
        title="Orders"
        subtitle={`${data.total} order${data.total === 1 ? "" : "s"}${
          status ? ` · ${status}` : ""
        }`}
      >
        <StatusFilter value={status} />
        <Button nativeButton={false} render={<Link href="/orders/new" />}>
          Create order
        </Button>
      </PageHeader>

      <Card className="overflow-hidden p-0 shadow-sm">
        <Table>
          <TableHeader>
            <TableRow className="bg-muted/60 hover:bg-muted/60">
              <TableHead className="pl-5">Order</TableHead>
              <TableHead>Customer</TableHead>
              <TableHead className="text-right">Total</TableHead>
              <TableHead>Status</TableHead>
              <TableHead className="pr-5 text-right">Date</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {orders.length === 0 ? (
              <TableRow>
                <TableCell
                  colSpan={5}
                  className="h-28 text-center text-muted-foreground"
                >
                  No orders found.
                </TableCell>
              </TableRow>
            ) : (
              orders.map((o) => (
                <TableRow key={o.id} className="group">
                  <TableCell className="pl-5 font-mono text-xs">
                    <Link
                      href={`/orders/${o.id}`}
                      className="text-foreground group-hover:text-brand group-hover:underline"
                    >
                      {o.id.slice(0, 8)}
                    </Link>
                  </TableCell>
                  <TableCell className="font-medium">{o.customer_id}</TableCell>
                  <TableCell className="text-right font-medium tabular-nums">
                    {formatMoney(o.total_cents)}
                  </TableCell>
                  <TableCell>
                    <StatusBadge status={o.status as OrderStatus} />
                  </TableCell>
                  <TableCell className="pr-5 text-right text-xs text-muted-foreground">
                    {formatDate(o.created_at)}
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </Card>

      <div className="mt-4 flex items-center justify-between">
        <span className="text-sm text-muted-foreground">
          Page {page} of {totalPages}
        </span>
        <div className="flex gap-2">
          {page > 1 ? (
            <Button
              variant="outline"
              size="sm"
              nativeButton={false}
              render={<Link href={pageHref(page - 1)} />}
            >
              Previous
            </Button>
          ) : (
            <Button variant="outline" size="sm" disabled>
              Previous
            </Button>
          )}
          {page < totalPages ? (
            <Button
              variant="outline"
              size="sm"
              nativeButton={false}
              render={<Link href={pageHref(page + 1)} />}
            >
              Next
            </Button>
          ) : (
            <Button variant="outline" size="sm" disabled>
              Next
            </Button>
          )}
        </div>
      </div>
    </div>
  );
}
