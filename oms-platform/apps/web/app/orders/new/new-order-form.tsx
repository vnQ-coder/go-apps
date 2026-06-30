"use client";

import { useState, useTransition } from "react";
import { useRouter } from "next/navigation";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { placeOrderAction } from "@/app/actions";

interface ItemRow {
  sku: string;
  quantity: string;
  unitPriceDollars: string;
}

const emptyRow: ItemRow = { sku: "", quantity: "1", unitPriceDollars: "" };

// Client Component form. It manages local state, converts dollars -> cents at
// the boundary, and calls the Server Action (which re-validates with zod and
// hits the Go API). useTransition keeps the UI responsive during submission.
export function NewOrderForm() {
  const router = useRouter();
  const [customerId, setCustomerId] = useState("");
  const [rows, setRows] = useState<ItemRow[]>([{ ...emptyRow }]);
  const [pending, startTransition] = useTransition();

  const updateRow = (i: number, patch: Partial<ItemRow>) =>
    setRows((r) => r.map((row, idx) => (idx === i ? { ...row, ...patch } : row)));

  const addRow = () => setRows((r) => [...r, { ...emptyRow }]);
  const removeRow = (i: number) =>
    setRows((r) => (r.length === 1 ? r : r.filter((_, idx) => idx !== i)));

  function onSubmit(e: React.FormEvent) {
    e.preventDefault();

    // Build the API payload: dollars -> integer cents (money is never a float).
    const items = rows.map((r) => ({
      sku: r.sku.trim(),
      quantity: Number(r.quantity),
      unit_price_cents: Math.round(Number(r.unitPriceDollars) * 100),
    }));

    startTransition(async () => {
      const result = await placeOrderAction({
        customer_id: customerId.trim(),
        items,
      });
      if (result.ok && result.orderId) {
        toast.success("Order placed", { description: result.orderId });
        router.push(`/orders/${result.orderId}`);
      } else {
        toast.error("Could not place order", { description: result.error });
      }
    });
  }

  const estTotal = rows.reduce(
    (sum, r) => sum + (Number(r.quantity) || 0) * (Number(r.unitPriceDollars) || 0),
    0,
  );

  return (
    <form onSubmit={onSubmit}>
      <Card>
        <CardHeader>
          <CardTitle>Order details</CardTitle>
        </CardHeader>
        <CardContent className="space-y-6">
          <div className="space-y-2">
            <Label htmlFor="customer">Customer ID</Label>
            <Input
              id="customer"
              value={customerId}
              onChange={(e) => setCustomerId(e.target.value)}
              placeholder="cust-123"
              required
            />
          </div>

          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <Label>Items</Label>
              <Button type="button" variant="outline" size="sm" onClick={addRow}>
                + Add item
              </Button>
            </div>

            {rows.map((row, i) => (
              <div
                key={i}
                className="grid grid-cols-[1fr_5rem_7rem_auto] items-end gap-2"
              >
                <div className="space-y-1">
                  {i === 0 && <Label className="text-xs">SKU</Label>}
                  <Input
                    value={row.sku}
                    onChange={(e) => updateRow(i, { sku: e.target.value })}
                    placeholder="BOOK-1"
                    required
                  />
                </div>
                <div className="space-y-1">
                  {i === 0 && <Label className="text-xs">Qty</Label>}
                  <Input
                    type="number"
                    min={1}
                    value={row.quantity}
                    onChange={(e) => updateRow(i, { quantity: e.target.value })}
                    required
                  />
                </div>
                <div className="space-y-1">
                  {i === 0 && <Label className="text-xs">Unit $</Label>}
                  <Input
                    type="number"
                    min={0}
                    step="0.01"
                    value={row.unitPriceDollars}
                    onChange={(e) =>
                      updateRow(i, { unitPriceDollars: e.target.value })
                    }
                    placeholder="15.00"
                    required
                  />
                </div>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  onClick={() => removeRow(i)}
                  aria-label="Remove item"
                  disabled={rows.length === 1}
                >
                  ✕
                </Button>
              </div>
            ))}
          </div>
        </CardContent>
        <CardFooter className="justify-between">
          <span className="text-sm text-muted-foreground">
            Estimated total:{" "}
            <span className="font-medium text-foreground">
              ${estTotal.toFixed(2)}
            </span>
          </span>
          <Button type="submit" disabled={pending}>
            {pending ? "Placing…" : "Place order"}
          </Button>
        </CardFooter>
      </Card>
    </form>
  );
}
