package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// ===========================================================================
// SERVER SIDE: test GreetHandler with NewRequest + NewRecorder.
//
// httptest.NewRequest builds an *http.Request entirely in memory — no socket.
// httptest.NewRecorder is a fake ResponseWriter that RECORDS what the handler
// wrote (status, headers, body) so we can assert on it afterwards.
//
// ANALOGY: a flight simulator. The handler "flies" exactly as in production,
// but the runway (network) is fake and every instrument reading is recorded.
//
// JS: this is supertest's request(app).get(...) — drive the app without a
//
//	listening port and inspect the response.
//
// ===========================================================================
func TestGreetHandler(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantStatus int
		wantBody   string // exact greeting we expect in the JSON (empty = don't check)
	}{
		{name: "happy path", query: "?name=Ada", wantStatus: http.StatusOK, wantBody: "Hello, Ada!"},
		{name: "missing name", query: "", wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Build a request in memory. The first arg ("") uses GET by default.
			req := httptest.NewRequest(http.MethodGet, "/greet"+tt.query, nil)
			rec := httptest.NewRecorder()

			// Call the handler DIRECTLY — it's just a function.
			GreetHandler(rec, req)

			res := rec.Result()
			defer res.Body.Close()

			if res.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.wantStatus)
			}
			if tt.wantBody != "" {
				var out struct {
					Greeting string `json:"greeting"`
				}
				if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
					t.Fatalf("decoding response: %v", err)
				}
				if out.Greeting != tt.wantBody {
					t.Errorf("greeting = %q, want %q", out.Greeting, tt.wantBody)
				}
			}
		})
	}
}

// ===========================================================================
// CLIENT SIDE: test the Client against a REAL (but local & fake) server.
//
// httptest.NewServer starts an actual HTTP server on a random localhost port
// backed by a handler you supply. server.URL is its address. You point your
// client at it, so the client exercises its real networking code path.
//
// WHY a real server here instead of a recorder? Because we're testing the
// CLIENT — we want it to actually perform a GET, parse JSON, handle status
// codes. The fake server lets us script exactly what the "API" returns.
//
// JS: equivalent to msw / nock intercepting your fetch() calls — except this is
//
//	a genuine loopback server, not a monkey-patched fetch.
//
// ===========================================================================
func TestClient_FetchGreeting(t *testing.T) {
	// Stand up a fake API. Here we just reuse our real handler, but you could
	// return canned errors, slow responses, etc., to test edge cases.
	srv := httptest.NewServer(http.HandlerFunc(GreetHandler))
	defer srv.Close() // ALWAYS close — frees the port and goroutines.

	c := NewClient(srv.URL) // inject the fake server's URL

	got, err := c.FetchGreeting("Grace")
	if err != nil {
		t.Fatalf("FetchGreeting returned error: %v", err)
	}
	if want := "Hello, Grace!"; got != want {
		t.Errorf("greeting = %q, want %q", got, want)
	}
}

// Demonstrating the value of a SCRIPTABLE fake: test how the client handles a
// 500 from the upstream API, without needing the real API to misbehave.
func TestClient_FetchGreeting_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := NewClient(srv.URL)
	if _, err := c.FetchGreeting("Grace"); err == nil {
		t.Fatal("expected an error on HTTP 500, got nil")
	}
}
