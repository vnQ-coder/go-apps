"use client";

import { useTransition } from "react";
import { useRouter } from "next/navigation";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
  DialogClose,
} from "@/components/ui/dialog";
import { cancelOrderAction } from "@/app/actions";

// CancelOrderButton confirms intent (destructive action), then calls the cancel
// Server Action, which also releases reserved inventory on the backend.
export function CancelOrderButton({ id }: { id: string }) {
  const router = useRouter();
  const [pending, startTransition] = useTransition();

  function onConfirm() {
    startTransition(async () => {
      const result = await cancelOrderAction(id);
      if (result.ok) {
        toast.success("Order cancelled");
        router.refresh(); // re-fetch the server component to show new status
      } else {
        toast.error("Could not cancel", { description: result.error });
      }
    });
  }

  return (
    <Dialog>
      <DialogTrigger render={<Button variant="destructive">Cancel order</Button>} />
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Cancel this order?</DialogTitle>
          <DialogDescription>
            This transitions the order to <strong>cancelled</strong> and releases
            any reserved stock. This cannot be undone.
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <DialogClose render={<Button variant="outline">Keep order</Button>} />
          <Button
            variant="destructive"
            onClick={onConfirm}
            disabled={pending}
          >
            {pending ? "Cancelling…" : "Yes, cancel"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
