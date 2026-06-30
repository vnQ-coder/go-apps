import type { OrderStatus } from "@/lib/types";

// formatMoney renders integer CENTS as a currency string. Centralizing this
// guarantees we never accidentally treat cents as dollars anywhere in the UI.
export function formatMoney(cents: number, currency = "USD"): string {
  return new Intl.NumberFormat("en-US", {
    style: "currency",
    currency,
  }).format(cents / 100);
}

// formatDate renders an ISO timestamp from the API as a readable local string.
export function formatDate(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString("en-US", {
    dateStyle: "medium",
    timeStyle: "short",
  });
}

// Polaris "tone" styling for each order status: a soft tinted pill with a
// status dot, matching how Shopify admin signals order state. Tones map to
// meaning, not decoration: pending=needs attention, paid=informational,
// fulfilled=success, cancelled=neutral, failed=critical.
export interface StatusTone {
  label: string;
  pill: string; // bg + text classes
  dot: string; // dot color class
}

export const statusTone: Record<OrderStatus, StatusTone> = {
  pending: {
    label: "Pending",
    pill: "bg-[#fff1e3] text-[#5e4200]",
    dot: "bg-[#b15c00]",
  },
  paid: {
    label: "Paid",
    pill: "bg-[#ebf5ff] text-[#00527c]",
    dot: "bg-[#0094d5]",
  },
  fulfilled: {
    label: "Fulfilled",
    pill: "bg-[#e3f9ee] text-[#0c5132]",
    dot: "bg-[#008060]",
  },
  cancelled: {
    label: "Cancelled",
    pill: "bg-[#ebebeb] text-[#4a4a4a]",
    dot: "bg-[#8c8c8c]",
  },
  failed: {
    label: "Failed",
    pill: "bg-[#fee3e0] text-[#8a1c00]",
    dot: "bg-[#d72c0d]",
  },
};

export const ORDER_STATUSES: OrderStatus[] = [
  "pending",
  "paid",
  "fulfilled",
  "cancelled",
  "failed",
];
