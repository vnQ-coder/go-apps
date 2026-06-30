// Types mirroring the Go OMS API JSON. Kept in one place so every component
// shares the same contract. Money is always integer CENTS (matches the backend
// — never store money as a float).

export type OrderStatus =
  | "pending"
  | "paid"
  | "fulfilled"
  | "cancelled"
  | "failed";

export interface OrderItem {
  sku: string;
  quantity: number;
  unit_price_cents: number;
}

export interface Order {
  id: string;
  customer_id: string;
  items: OrderItem[];
  status: OrderStatus;
  total_cents: number;
  created_at: string;
  updated_at: string;
}

export interface OrdersPage {
  orders: Order[] | null;
  total: number;
  limit: number;
  offset: number;
}

export interface Stock {
  sku: string;
  available: number;
  reserved: number;
}

// The Go API's consistent error envelope: { error: { code, message, request_id } }
export interface ApiErrorBody {
  error: {
    code: string;
    message: string;
    request_id?: string;
  };
}
