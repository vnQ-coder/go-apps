// Package web demonstrates testing HTTP code with the net/http/httptest package.
//
// There are TWO directions to test:
//  1. SERVER side — you have an http.Handler and want to check it produces the
//     right response. Tool: httptest.NewRequest + httptest.NewRecorder.
//  2. CLIENT side — you have code that calls an external HTTP API and want to
//     check it behaves against a fake server. Tool: httptest.NewServer.
//
// JS: this mirrors supertest (drive your handler in-memory) and nock / msw
//
//	(stand up a fake server your client talks to). Go ships both in stdlib.
package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// ---- SERVER SIDE: a plain http.Handler we want to test --------------------

// GreetHandler responds with JSON {"greeting":"Hello, NAME!"} where NAME comes
// from the ?name= query param. Missing name -> 400.
//
// It's a normal handler — nothing test-specific. That's the point: httptest
// lets you exercise REAL handlers without binding a socket.
func GreetHandler(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name == "" {
		http.Error(w, "missing name", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"greeting": fmt.Sprintf("Hello, %s!", name),
	})
}

// ---- CLIENT SIDE: code that CALLS an HTTP API -----------------------------

// Client talks to some base URL. In tests we point baseURL at a fake server
// stood up by httptest.NewServer. This is dependency injection via a field.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

func NewClient(baseURL string) *Client {
	return &Client{baseURL: baseURL, httpClient: http.DefaultClient}
}

// FetchGreeting calls GET {baseURL}/greet?name=... and returns the greeting
// string parsed out of the JSON. This is the consumer code we want to test
// without hitting a real network.
func (c *Client) FetchGreeting(name string) (string, error) {
	resp, err := c.httpClient.Get(c.baseURL + "/greet?name=" + name)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("unexpected status %d: %s", resp.StatusCode, body)
	}
	var out struct {
		Greeting string `json:"greeting"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	return out.Greeting, nil
}
