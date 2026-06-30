"use server";

// Server Actions: the ONLY write paths. They run on the server, call the Go API
// via the server-only client, then revalidate affected pages so the UI reflects
// the new state. The browser never calls the Go API directly.

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { ApiError, cancelOrder, placeOrder } from "@/lib/oms";

// Validate at the server boundary with zod. Even though the client form also
// validates, never trust the client — re-validate here.
const itemSchema = z.object({
  sku: z.string().trim().min(1, "SKU is required"),
  quantity: z.coerce.number().int().positive("Quantity must be > 0"),
  unit_price_cents: z.coerce
    .number()
    .int()
    .positive("Unit price (cents) must be > 0"),
});

const placeOrderSchema = z.object({
  customer_id: z.string().trim().min(1, "Customer is required"),
  items: z.array(itemSchema).min(1, "At least one item is required"),
});

export interface ActionResult {
  ok: boolean;
  error?: string;
  orderId?: string;
}

// placeOrderAction is called from the new-order form. It returns a typed result
// (not throwing) so the client can show inline errors.
export async function placeOrderAction(
  input: unknown,
): Promise<ActionResult> {
  const parsed = placeOrderSchema.safeParse(input);
  if (!parsed.success) {
    return { ok: false, error: parsed.error.issues[0]?.message ?? "Invalid input" };
  }

  try {
    const order = await placeOrder(parsed.data);
    revalidatePath("/orders");
    revalidatePath("/inventory");
    revalidatePath("/");
    return { ok: true, orderId: order.id };
  } catch (e) {
    return { ok: false, error: messageFor(e) };
  }
}

export async function cancelOrderAction(id: string): Promise<ActionResult> {
  try {
    await cancelOrder(id);
    revalidatePath(`/orders/${id}`);
    revalidatePath("/orders");
    revalidatePath("/inventory");
    return { ok: true, orderId: id };
  } catch (e) {
    return { ok: false, error: messageFor(e) };
  }
}

function messageFor(e: unknown): string {
  if (e instanceof ApiError) return e.message;
  return "Something went wrong";
}
