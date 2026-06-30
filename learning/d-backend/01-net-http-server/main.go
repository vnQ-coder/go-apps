// Topic 01: A minimal net/http server.
//
// WHAT: net/http is Go's standard library HTTP toolkit. It contains BOTH the
//
//	client and the server. Here we build a tiny server with a ServeMux (router)
//	that uses the Go 1.22+ method+path patterns like "GET /hello".
//
// WHY: In Go you almost never need a third-party web framework for basic work.
//
//	The stdlib router is enough for many real services (the OMS api uses it).
//
// ANALOGY: ServeMux is the receptionist. A request walks in the door, the
//
//	receptionist looks at the method + path on the request's "badge"
//	("GET /hello"), and routes the visitor to the right office (handler).
//
// JS: In Node/Express you'd write `const app = express(); app.get('/hello', fn)`.
//
//	Here `http.NewServeMux()` is your `app`, and `mux.HandleFunc("GET /hello", fn)`
//	is your `app.get(...)`. No npm install — it's all in the standard library.
//
// SELF-TERMINATION: A normal server blocks forever on ListenAndServe. For a
//
//	learning program that must EXIT, we use net/http/httptest.NewServer, which
//	starts a real server on a random localhost port, hands us its URL, and lets
//	us shut it down with Close(). We make a real request to it, print, and exit.
package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
)

func main() {
	// 1) Build a router. ServeMux maps patterns -> handlers.
	mux := http.NewServeMux()

	// 2) Register routes using Go 1.22 method patterns.
	//    The pattern "GET /hello" only matches GET requests to /hello.
	//    A POST to /hello would NOT match and yields 405 Method Not Allowed.
	//
	// JS: app.get('/hello', (req, res) => res.send('Hi'))
	mux.HandleFunc("GET /hello", func(w http.ResponseWriter, r *http.Request) {
		// w is the ResponseWriter (the response you build).
		// r is the *http.Request (everything about the incoming request).
		fmt.Fprintln(w, "Hello from Go's net/http!")
	})

	// A second route demonstrating that method matters.
	mux.HandleFunc("POST /echo", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) // read the request body bytes
		// WriteHeader sets the status code. Call it BEFORE writing the body.
		w.WriteHeader(http.StatusCreated) // 201
		fmt.Fprintf(w, "you sent: %s", body)
	})

	// 3) Start a REAL server backed by httptest so the program self-terminates.
	//    Under the hood this is the same http.Server you'd run in production,
	//    just on a throwaway localhost port we control.
	srv := httptest.NewServer(mux)
	defer srv.Close() // ALWAYS shut it down; defer runs at function end.

	log.Printf("server listening at %s", srv.URL)

	// --- Exercise the GET route ---
	resp, err := http.Get(srv.URL + "/hello")
	if err != nil {
		log.Fatalf("GET failed: %v", err) // Fatalf prints then os.Exit(1)
	}
	greeting, _ := io.ReadAll(resp.Body)
	resp.Body.Close() // CORRECT: always close response bodies to free the socket.
	fmt.Printf("GET /hello -> %d %q\n", resp.StatusCode, string(greeting))

	// --- Exercise the POST route ---
	post, err := http.Post(srv.URL+"/echo", "text/plain", strings.NewReader("ping"))
	if err != nil {
		log.Fatalf("POST failed: %v", err)
	}
	echoed, _ := io.ReadAll(post.Body)
	post.Body.Close()
	fmt.Printf("POST /echo -> %d %q\n", post.StatusCode, string(echoed))

	// --- Show that a wrong method gives 405 automatically ---
	// COMMON MISTAKE: assuming any method hits your handler. With method
	// patterns, the mux rejects mismatched methods for you (no manual check).
	wrong, _ := http.Get(srv.URL + "/echo") // GET on a POST-only route
	wrong.Body.Close()
	fmt.Printf("GET /echo  -> %d (method not allowed, handled by the mux)\n", wrong.StatusCode)

	fmt.Println("done; server will close via defer and the program exits 0")
}
