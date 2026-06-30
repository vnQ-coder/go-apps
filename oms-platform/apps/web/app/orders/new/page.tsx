import Link from "next/link";
import { ChevronLeft } from "lucide-react";

import { PageHeader } from "@/components/page-header";
import { NewOrderForm } from "@/app/orders/new/new-order-form";

export default function NewOrderPage() {
  return (
    <div className="mx-auto max-w-2xl">
      <Link
        href="/orders"
        className="mb-4 inline-flex items-center gap-1 text-sm font-medium text-muted-foreground hover:text-foreground"
      >
        <ChevronLeft className="size-4" />
        Orders
      </Link>
      <PageHeader
        title="Create order"
        subtitle="Stock is reserved on success; insufficient stock is rejected."
      />
      <NewOrderForm />
    </div>
  );
}
