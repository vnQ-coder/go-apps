// Topic 02: Handlers, routing, and path values.
//
// WHAT: Two ways to define handlers:
//  1. http.Handler   — any type with a ServeHTTP(w, r) method.
//  2. http.HandlerFunc — an adapter that turns a plain func into a Handler.
//     Plus: extracting path variables with r.PathValue, available since Go 1.22.
//
// WHY: http.Handler is the core interface everything plugs into (middleware,
//
//	mux, server). HandlerFunc lets you skip writing a struct when a function
//	is enough. Understanding both is the foundation of all routing in Go.
//
// ANALOGY: http.Handler is a job description: "anyone who can do ServeHTTP".
//
//	A struct that implements it is an employee with extra equipment (fields,
//	like a DB handle). HandlerFunc is a freelancer — just a function that
//	happens to do the same job, no baggage.
//
// JS: Express handlers are always `(req, res) => {}` functions. Go gives you a
//
//	choice: a bare function (HandlerFunc) OR an object with state (a struct
//	implementing Handler) — handy when a route needs dependencies.
//	Path params: Express `req.params.id` ⟷ Go `r.PathValue("id")`.
package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
)

// --- Approach 1: a struct that implements http.Handler ---
// greeter carries STATE (a prefix). This is why structs beat bare funcs when a
// handler needs configuration or dependencies (a logger, a DB, a service...).
type greeter struct {
	prefix string
}

// ServeHTTP makes *greeter satisfy the http.Handler interface.
// The interface is literally: type Handler interface { ServeHTTP(ResponseWriter, *Request) }
func (g *greeter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// r.PathValue reads a wildcard segment declared in the route pattern.
	// Route "GET /users/{name}" makes "name" available here.
	name := r.PathValue("name")
	fmt.Fprintf(w, "%s, %s!", g.prefix, name)
}

func main() {
	mux := http.NewServeMux()

	// Register the struct-based handler. Note: Handle (not HandleFunc) takes a
	// value that implements http.Handler.
	mux.Handle("GET /users/{name}", &greeter{prefix: "Hello"})

	// --- Approach 2: HandlerFunc via HandleFunc ---
	// HandleFunc is sugar: it wraps your func in http.HandlerFunc(fn) for you.
	mux.HandleFunc("GET /items/{id}/reviews/{reviewID}", func(w http.ResponseWriter, r *http.Request) {
		// Multiple path values, extracted by name. Order in the URL doesn't
		// matter to your code — you ask for them by key.
		id := r.PathValue("id")
		reviewID := r.PathValue("reviewID")
		fmt.Fprintf(w, "item=%s review=%s", id, reviewID)
	})

	// A "wildcard remainder" pattern: {path...} captures the rest of the URL,
	// slashes included. Useful for file servers or catch-all proxies.
	mux.HandleFunc("GET /files/{path...}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "serving file path: %q", r.PathValue("path"))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Exercise each route and print what came back.
	for _, path := range []string{
		"/users/Ada",
		"/items/42/reviews/7",
		"/files/docs/go/intro.md",
	} {
		body := get(srv.URL + path)
		fmt.Printf("GET %-26s -> %q\n", path, body)
	}

	// COMMON MISTAKE: calling r.PathValue("typo") for a wildcard that does not
	// exist returns "" (empty string), not an error. Always match the names in
	// your route pattern exactly.
	fmt.Println("done")
}

// get is a tiny helper: do a GET, return the body as a string.
func get(url string) string {
	resp, err := http.Get(url)
	if err != nil {
		log.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}
