"use client";

import { useRouter } from "next/navigation";

import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { ORDER_STATUSES } from "@/lib/format";

const ALL = "__all__";

// StatusFilter is a Client Component: changing the select pushes a new URL,
// which re-runs the server-rendered orders page with the new filter. The list
// data itself still comes from the server — the client only drives navigation.
export function StatusFilter({ value }: { value: string }) {
  const router = useRouter();

  return (
    <Select
      value={value || ALL}
      onValueChange={(v) => {
        const status = v === ALL ? "" : v;
        const q = new URLSearchParams();
        if (status) q.set("status", status);
        const qs = q.toString();
        router.push(`/orders${qs ? `?${qs}` : ""}`);
      }}
    >
      <SelectTrigger className="w-40">
        {/* Base UI's Select.Value renders the raw value by default; a function
            child maps it to a readable label (and shows "All statuses" for the
            sentinel). */}
        <SelectValue>
          {(val: string) => (!val || val === ALL ? "All statuses" : val)}
        </SelectValue>
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={ALL}>All statuses</SelectItem>
        {ORDER_STATUSES.map((s) => (
          <SelectItem key={s} value={s}>
            {s}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
