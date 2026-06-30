// Topic 03: Middleware as func(http.Handler) http.Handler.
//
// WHAT: Middleware wraps a handler to run code BEFORE and/or AFTER it: logging,
//
//	auth, panic recovery, timing. The idiomatic Go signature is
//	`func(next http.Handler) http.Handler` — take a handler, return a new
//	handler that calls the original somewhere inside.
//
// WHY: Cross-cutting concerns shouldn't be copy-pasted into every handler.
//
//	Middleware lets you compose them once and apply them as a chain.
//
// ANALOGY: Middleware is a set of nested security checkpoints at an airport.
//
//	The request passes through each checkpoint (log, recover) on the way IN,
//	reaches the gate (your handler), and the checkpoints can also act on the
//	way OUT (log the status/duration). They wrap each other like Russian dolls.
//
// JS: Express middleware is `(req, res, next) => { ...; next() }`. Go has no
//
//	implicit `next()` — YOU decide where to call `next.ServeHTTP(w, r)`. Code
//	before that call runs on the way in; code after runs on the way out.
package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"time"
)

// Middleware is a named type for readability. It's just the wrapper signature.
type Middleware func(http.Handler) http.Handler

// logging records method, path, status, and duration. To capture the STATUS
// code (which the handler writes later), we wrap the ResponseWriter so we can
// observe what WriteHeader was called with.
func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK} // default 200
		next.ServeHTTP(sw, r)                                         // <-- run the rest of the chain
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, sw.status, time.Since(start))
	})
}

// recoverMW turns a panic in any downstream handler into a clean 500 instead of
// crashing the whole server. This is a Go-specific must-have: an unrecovered
// panic in a handler goroutine would otherwise take the process down.
//
// JS: similar to an Express error-handling middleware `(err, req, res, next)`,
//
//	but here we use defer+recover, Go's structured panic catcher.
func recoverMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("recovered from panic: %v", rec)
				http.Error(w, "internal server error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// chain applies middleware so the FIRST listed runs OUTERMOST (first in, last
// out). chain(h, a, b) == a(b(h)). We build it by wrapping from the inside out.
func chain(h http.Handler, mws ...Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// statusWriter wraps http.ResponseWriter to remember the status code.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ok", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "all good")
	})
	// This handler deliberately panics to prove recoverMW catches it.
	mux.HandleFunc("GET /boom", func(w http.ResponseWriter, r *http.Request) {
		panic("something exploded")
	})

	// Wrap the WHOLE mux: recover OUTERMOST so it can catch panics from logging
	// too, then logging, then the routes.
	handler := chain(mux, recoverMW, logging)

	srv := httptest.NewServer(handler)
	defer srv.Close()

	fmt.Println("--- request to /ok (happy path) ---")
	fmt.Println(get(srv.URL + "/ok"))

	fmt.Println("--- request to /boom (handler panics, server survives) ---")
	fmt.Println(get(srv.URL + "/boom"))

	// If the program reaches here, the panic did NOT crash the process — proof
	// the recover middleware worked.
	fmt.Println("done; server still alive after the panic")
}

func get(url string) string {
	resp, err := http.Get(url)
	if err != nil {
		log.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return fmt.Sprintf("status=%d body=%q", resp.StatusCode, string(b))
}
