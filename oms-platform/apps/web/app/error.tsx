"use client";

import { Button } from "@/components/ui/button";

// Route-segment error boundary. Catches render/fetch errors (e.g. the Go API is
// down) and offers a retry instead of a white screen.
export default function Error({
  error,
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  return (
    <div className="mx-auto max-w-md space-y-4 py-16 text-center">
      <h2 className="text-xl font-semibold">Something went wrong</h2>
      <p className="text-sm text-muted-foreground">
        {error.message || "An unexpected error occurred."}
      </p>
      <p className="text-xs text-muted-foreground">
        Is the OMS API running on <code>:8090</code>?
      </p>
      <Button onClick={reset}>Try again</Button>
    </div>
  );
}
