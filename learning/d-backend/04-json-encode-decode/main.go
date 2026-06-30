// Topic 04: Encoding and decoding JSON with encoding/json.
//
// WHAT: Marshal (struct -> JSON bytes), Unmarshal (JSON bytes -> struct),
//
//	struct tags to control field names, json.Decoder with
//	DisallowUnknownFields for strict input, and streaming encode directly to
//	an http.ResponseWriter.
//
// WHY: JSON is the lingua franca of HTTP APIs. Go maps it to STATICALLY typed
//
//	structs, so you get compile-time safety the moment data enters your code.
//
// ANALOGY: A struct tag (`json:"order_id"`) is a translation dictionary between
//
//	your Go field names (Go-idiomatic, exported/PascalCase) and the wire format
//	(often snake_case). Marshal/Unmarshal are the translators reading it.
//
// JS: In JS, JSON.parse gives you an untyped object — any typo is a runtime
//
//	surprise. In Go you decode INTO a typed struct, and with
//	DisallowUnknownFields you can even reject typos in the INPUT (Express's
//	express.json() happily accepts extra fields; Go can refuse).
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
)

// Order shows the common struct-tag options.
type Order struct {
	ID       string  `json:"order_id"`        // rename to snake_case on the wire
	Customer string  `json:"customer"`        // same name, made explicit
	Total    float64 `json:"total"`           //
	Notes    string  `json:"notes,omitempty"` // omit from output when empty
	// Internal is exported but tagged "-", so it is NEVER serialized either way.
	// (An UNEXPORTED field would also be skipped automatically — but giving an
	// unexported field a json tag is a mistake that `go vet` flags, so we use an
	// exported field with "-" to make the intent explicit and vet-clean.)
	Internal string `json:"-"`
}

func main() {
	// ---------- 1) Marshal: struct -> JSON ----------
	o := Order{ID: "A-100", Customer: "Ada", Total: 49.99}
	raw, _ := json.Marshal(o)
	// MarshalIndent pretty-prints; handy for logs and humans.
	pretty, _ := json.MarshalIndent(o, "", "  ")
	fmt.Println("Marshal     :", string(raw))
	fmt.Println("MarshalIndent:\n" + string(pretty))
	// Note: Notes is absent (omitempty) and Internal never appears.

	// ---------- 2) Unmarshal: JSON -> struct ----------
	input := []byte(`{"order_id":"B-200","customer":"Lin","total":12.5,"notes":"rush"}`)
	var decoded Order
	if err := json.Unmarshal(input, &decoded); err != nil { // pass a POINTER
		fmt.Println("unmarshal error:", err)
	}
	fmt.Printf("Unmarshal   : %+v\n", decoded)

	// ---------- 3) Strict decoding with DisallowUnknownFields ----------
	// A normal decode silently ignores unknown keys. Strict mode rejects them —
	// great for catching client typos like "totl" instead of "total".
	bad := `{"order_id":"C-1","customer":"Zed","totl":99}` // typo: "totl"
	dec := json.NewDecoder(strings.NewReader(bad))
	dec.DisallowUnknownFields()
	var strict Order
	if err := dec.Decode(&strict); err != nil {
		fmt.Println("strict decode correctly rejected typo:", err)
	} else {
		fmt.Println("strict decode unexpectedly passed (should not happen)")
	}

	// ---------- 4) Streaming encode straight to an http.ResponseWriter ----------
	// json.NewEncoder(w).Encode(v) writes JSON directly to the response stream
	// without building an intermediate []byte. Lower memory for big payloads.
	mux := http.NewServeMux()
	mux.HandleFunc("GET /order", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json") // set BEFORE WriteHeader/body
		// COMMON MISTAKE: forgetting Content-Type. Clients may then mis-parse it.
		_ = json.NewEncoder(w).Encode(Order{ID: "STREAM-1", Customer: "Mia", Total: 5})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/order")
	if err != nil {
		fmt.Println("request error:", err)
		return
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	fmt.Printf("streamed    : Content-Type=%q body=%s",
		resp.Header.Get("Content-Type"), buf.String()) // Encode adds a trailing newline

	fmt.Println("done")
}
