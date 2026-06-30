// Topic 08: context.Context in HTTP requests.
//
// WHAT: Every *http.Request carries a context via r.Context(). It is cancelled
//
//	when the client disconnects or the server shuts down. You PASS that context
//	into downstream calls (DB, other services) so they can be cancelled too,
//	and you can derive deadlines/timeouts from it.
//
// WHY: A request is a tree of work. If the caller hangs up, you want every
//
//	branch (DB query, RPC, slow loop) to stop wasting resources. Context is the
//	wire that carries "stop now" through the whole tree.
//
// ANALOGY: Context is a fire-alarm cable running through a building. Pull it at
//
//	the top (client disconnects) and every room wired to it (downstream calls)
//	hears the alarm and evacuates. ctx.Done() is the alarm bell you listen for.
//
// JS: Closest analog is an AbortController/AbortSignal: you pass `signal` into
//
//	fetch and abort() to cancel. Go threads ctx explicitly as the FIRST arg of
//	functions by convention — there's no implicit global.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"time"
)

// fetchInventory simulates a slow downstream dependency (DB / microservice).
// CONVENTION: ctx is always the FIRST parameter. The function respects
// cancellation by selecting on ctx.Done().
func fetchInventory(ctx context.Context, sku string) (int, error) {
	select {
	case <-time.After(200 * time.Millisecond): // pretend the query takes 200ms
		return 7, nil
	case <-ctx.Done():
		// ctx.Err() tells you WHY: context.Canceled or context.DeadlineExceeded.
		return 0, fmt.Errorf("fetchInventory(%s) aborted: %w", sku, ctx.Err())
	}
}

func main() {
	mux := http.NewServeMux()

	// Handler A: derives a SHORT deadline from the request context, so a slow
	// downstream call is abandoned and we return 504 instead of hanging.
	mux.HandleFunc("GET /inventory/{sku}", func(w http.ResponseWriter, r *http.Request) {
		// WithTimeout returns a child ctx that cancels after the duration OR when
		// the parent (r.Context()) cancels — whichever comes first.
		ctx, cancel := context.WithTimeout(r.Context(), 50*time.Millisecond)
		defer cancel() // ALWAYS cancel to release the timer; vet warns if you don't.

		stock, err := fetchInventory(ctx, r.PathValue("sku"))
		if err != nil {
			// Distinguish a timeout (504) from other errors.
			if errors.Is(err, context.DeadlineExceeded) {
				http.Error(w, "downstream timed out", http.StatusGatewayTimeout)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		fmt.Fprintf(w, "sku=%s stock=%d", r.PathValue("sku"), stock)
	})

	// Handler B: a generous deadline so the same downstream call SUCCEEDS,
	// proving the timeout in A is what caused the failure, not the call itself.
	mux.HandleFunc("GET /inventory-ok/{sku}", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		stock, err := fetchInventory(ctx, r.PathValue("sku"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		fmt.Fprintf(w, "sku=%s stock=%d", r.PathValue("sku"), stock)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Demo 1: 50ms deadline vs a 200ms downstream -> 504 Gateway Timeout.
	fmt.Println("too-short deadline:", get(srv.URL+"/inventory/ABC"))

	// Demo 2: 1s deadline vs the same 200ms call -> success.
	fmt.Println("ample deadline   :", get(srv.URL+"/inventory-ok/ABC"))

	// Demo 3: CLIENT cancels mid-flight. We give the client a 30ms timeout while
	// the server-side work needs 200ms; the request's context is cancelled and
	// the in-progress fetchInventory aborts on the SERVER side too.
	clientCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(clientCtx, http.MethodGet, srv.URL+"/inventory-ok/XYZ", nil)
	if _, err := http.DefaultClient.Do(req); err != nil {
		// The client-side error is the cancellation propagating back to us.
		fmt.Println("client cancelled :", err)
	}

	fmt.Println("done")
}

func get(url string) string {
	resp, err := http.Get(url)
	if err != nil {
		return "error: " + err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return fmt.Sprintf("status=%d body=%q", resp.StatusCode, string(b))
}
