// This page reads live data per-request; never statically prerender it.
export const dynamic = "force-dynamic";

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
import { listInventory } from "@/lib/oms";

export default async function InventoryPage() {
  const { inventory } = await listInventory();
  const stock = inventory ?? [];

  return (
    <div>
      <PageHeader
        title="Inventory"
        subtitle="Stock per SKU. Reserved units are held by pending or paid orders."
      />

      <Card className="overflow-hidden p-0 shadow-sm">
        <Table>
          <TableHeader>
            <TableRow className="bg-muted/60 hover:bg-muted/60">
              <TableHead className="pl-5">SKU</TableHead>
              <TableHead className="text-right">Available</TableHead>
              <TableHead className="text-right">Reserved</TableHead>
              <TableHead className="pr-5 text-right">On hand</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {stock.length === 0 ? (
              <TableRow>
                <TableCell
                  colSpan={4}
                  className="h-28 text-center text-muted-foreground"
                >
                  No inventory yet. Seed SKUs in the backend.
                </TableCell>
              </TableRow>
            ) : (
              stock.map((s) => (
                <TableRow key={s.sku}>
                  <TableCell className="pl-5 font-mono font-medium">
                    {s.sku}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {s.available === 0 ? (
                      <span className="inline-flex items-center gap-1.5 rounded-full bg-[#fee3e0] px-2.5 py-0.5 text-xs font-medium text-[#8a1c00]">
                        <span className="size-1.5 rounded-full bg-[#d72c0d]" />
                        Out of stock
                      </span>
                    ) : (
                      s.available
                    )}
                  </TableCell>
                  <TableCell className="text-right tabular-nums text-muted-foreground">
                    {s.reserved}
                  </TableCell>
                  <TableCell className="pr-5 text-right font-medium tabular-nums">
                    {s.available + s.reserved}
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </Card>
    </div>
  );
}
