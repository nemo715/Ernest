package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchRegistryNestedShape(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "search=postgres") {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"servers":[{"server":{"name":"io.example/postgres","description":"Postgres tools","url":"https://x"}}]}`))
	}))
	defer ts.Close()

	hits, err := SearchRegistry(context.Background(), "postgres", 10, ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Name != "io.example/postgres" || hits[0].Description != "Postgres tools" || hits[0].URL != "https://x" {
		t.Fatalf("hits = %+v", hits)
	}
}

func TestSearchRegistryFlatArray(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"name":"a","description":"first"},{"name":"b","description":"second"}]`))
	}))
	defer ts.Close()

	hits, err := SearchRegistry(context.Background(), "any", 10, ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 || hits[1].Name != "b" {
		t.Fatalf("hits = %+v", hits)
	}
}

func TestSearchRegistryLimitAndHTTPError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(500)
	}))
	defer ts.Close()
	if _, err := SearchRegistry(context.Background(), "q", 1, ts.URL); err == nil {
		t.Fatal("HTTP 500 must surface as error")
	}

	arr := `[{"name":"n1","description":"d"}, {"name":"n2","description":"d"}, {"name":"n3","description":"d"}]`
	ts2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(arr))
	}))
	defer ts2.Close()
	hits, err := SearchRegistry(context.Background(), "q", 2, ts2.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("limit ignored: %d hits", len(hits))
	}
}
