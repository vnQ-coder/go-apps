import "server-only";

import type {
  Order,
  OrdersPage,
  OrderItem,
  Stock,
  ApiErrorBody,
} from "@/lib/types";

// Server-side client for the Go OMS API. The `server-only` import above makes
// the build FAIL if this module is ever imported into a Client Component — a
// guardrail so the API base URL and server-to-server calls never leak to the
// browser. All reads (Server Components) and writes (Server Actions) go through
// here.

const BASE_URL = process.env.OMS_API_URL ?? "http://localhost:8090";

// ApiError carries the backend's structured error so the UI can show a useful
// message (and the request_id for support/correlation).
export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public requestId?: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

interface RequestOptions {
  method?: string;
  body?: unknown;
  // Next.js fetch caching control. Reads default to no-store (always fresh for
  // an ops dashboard); callers can opt into revalidation tags if desired.
  cache?: RequestCache;
  tags?: string[];
}

async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const { method = "GET", body, cache = "no-store", tags } = opts;

  let res: Response;
  try {
    res = await fetch(`${BASE_URL}${path}`, {
      method,
      headers: body ? { "Content-Type": "application/json" } : undefined,
      body: body ? JSON.stringify(body) : undefined,
      cache,
      next: tags ? { tags } : undefined,
    });
  } catch {
    // Network-level failure (API down, DNS, refused connection).
    throw new ApiError(0, "network", `cannot reach OMS API at ${BASE_URL}`);
  }

  // 204 / empty body: return undefined as T.
  const text = await res.text();
  const data = text ? JSON.parse(text) : undefined;

  if (!res.ok) {
    const err = (data as ApiErrorBody | undefined)?.error;
    throw new ApiError(
      res.status,
      err?.code ?? "http_error",
      err?.message ?? `request failed with ${res.status}`,
      err?.request_id,
    );
  }
  return data as T;
}

// --- API surface used by the dashboard ---

export interface ListOrdersParams {
  limit?: number;
  offset?: number;
  status?: string;
}

export function listOrders(params: ListOrdersParams = {}): Promise<OrdersPage> {
  const q = new URLSearchParams();
  if (params.limit) q.set("limit", String(params.limit));
  if (params.offset) q.set("offset", String(params.offset));
  if (params.status) q.set("status", params.status);
  const qs = q.toString();
  return request<OrdersPage>(`/orders${qs ? `?${qs}` : ""}`);
}

export function getOrder(id: string): Promise<Order> {
  return request<Order>(`/orders/${encodeURIComponent(id)}`);
}

export interface PlaceOrderBody {
  customer_id: string;
  items: OrderItem[];
}

export function placeOrder(body: PlaceOrderBody): Promise<Order> {
  return request<Order>("/orders", { method: "POST", body });
}

export function cancelOrder(id: string): Promise<Order> {
  return request<Order>(`/orders/${encodeURIComponent(id)}/cancel`, {
    method: "POST",
  });
}

export function listInventory(): Promise<{ inventory: Stock[] | null }> {
  return request<{ inventory: Stock[] | null }>("/inventory");
}

export interface Health {
  version?: string;
  ready: boolean;
}

// health probes the API: version + readiness. Never throws — the dashboard
// renders a "down" state instead of crashing when the API is unreachable.
export async function health(): Promise<Health> {
  try {
    const [v, r] = await Promise.all([
      request<{ version: string }>("/version"),
      fetch(`${BASE_URL}/readyz`, { cache: "no-store" }).then((res) => res.ok),
    ]);
    return { version: v.version, ready: r };
  } catch {
    return { ready: false };
  }
}
