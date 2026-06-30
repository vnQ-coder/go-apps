// Topic 07: Graceful shutdown of an http.Server.
//
// WHAT: Run a real http.Server, listen for an OS signal (SIGINT/SIGTERM) via
//
//	signal.NotifyContext, and on signal call srv.Shutdown(ctx) to STOP
//	accepting new connections while DRAINING in-flight requests. New requests
//	are refused; existing ones get to finish (up to a timeout).
//
// WHY: Killing a server mid-request corrupts responses, drops orders, leaves
//
//	transactions half-done. Graceful shutdown lets running work complete — the
//	difference between a clean deploy and angry customers.
//
// ANALOGY: Closing a shop. Shutdown() locks the front door (no new customers)
//
//	but lets the people already inside finish checking out. After the timeout,
//	security politely asks any stragglers to leave (context deadline).
//
// JS: Node's `server.close(cb)` stops accepting connections and fires the
//
//	callback once existing ones drain — same idea. Go ties it to a context so
//	you also get a drain TIMEOUT for free.
//
// SELF-TERMINATION: A real app waits for a real SIGINT. To make this demo exit
//
//	on its own, we cancel the shutdown context ourselves after a moment
//	(simulating the signal) instead of blocking forever.
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	mux := http.NewServeMux()
	// A deliberately SLOW handler so we can prove in-flight requests are drained
	// rather than chopped off mid-flight.
	mux.HandleFunc("GET /slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(300 * time.Millisecond): // pretend work
			fmt.Fprintln(w, "slow work finished cleanly")
		case <-r.Context().Done(): // client/server went away
			return
		}
	})

	srv := &http.Server{Addr: "127.0.0.1:0", Handler: mux}

	// signal.NotifyContext gives a ctx that is cancelled when one of these
	// signals arrives. This is the modern, clean way (no manual signal channel).
	// We keep `stop` so we can also trigger cancellation ourselves in the demo.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// We bind the listener manually so we can learn the OS-assigned port (:0).
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		panic(err)
	}
	baseURL := "http://" + ln.Addr().String()

	// Run the server in a goroutine; Serve blocks until the server is shut down.
	serveErr := make(chan error, 1)
	go func() {
		// Serve returns http.ErrServerClosed on a clean Shutdown — that's NORMAL.
		serveErr <- srv.Serve(ln)
	}()
	fmt.Println("server listening on", baseURL)

	// Fire an in-flight slow request, then "press Ctrl+C" while it's running.
	inflight := make(chan string, 1)
	go func() {
		resp, err := http.Get(baseURL + "/slow")
		if err != nil {
			inflight <- "in-flight request error: " + err.Error()
			return
		}
		defer resp.Body.Close()
		buf := make([]byte, 64)
		n, _ := resp.Body.Read(buf)
		inflight <- "in-flight result: " + string(buf[:n])
	}()

	// Simulate a SIGINT: in a real app `ctx` is cancelled by the OS signal.
	// Here we cancel it ourselves after 100ms — WHILE /slow (300ms) is running.
	go func() {
		time.Sleep(100 * time.Millisecond)
		fmt.Println("simulating SIGINT now (cancelling shutdown context)")
		stop() // cancels ctx exactly as a real signal would
	}()

	// Block until the (simulated) signal cancels ctx.
	<-ctx.Done()
	fmt.Println("shutdown signal received; draining in-flight requests...")

	// Give in-flight work up to 5s to finish; then force-close.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		fmt.Println("graceful shutdown failed, forced close:", err)
	} else {
		fmt.Println("server shut down gracefully")
	}

	// Confirm the in-flight request completed despite the shutdown.
	fmt.Println(<-inflight)

	// Serve should have returned ErrServerClosed (the clean-exit sentinel).
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Println("unexpected serve error:", err)
	}
	fmt.Println("done")
}
