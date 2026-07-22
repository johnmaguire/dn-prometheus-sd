package dnapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestClient(handler http.Handler) (*Client, *httptest.Server) {
	srv := httptest.NewServer(handler)
	c := NewClient("test-token")
	c.BaseURL = srv.URL
	return c, srv
}

func TestListHostsPagination(t *testing.T) {
	pages := map[string]string{
		"": `{"data": [
			{"id": "host-1", "name": "alpha", "ipAddresses": ["192.0.2.1"],
			 "tags": ["svc:node-exporter"], "isBlocked": false}
		], "metadata": {"hasNextPage": true, "nextCursor": "c2"}}`,
		"c2": `{"data": [
			{"id": "host-2", "name": "beta",
			 "ipAddresses": ["fdef:c0::1"],
			 "tags": ["svc:node-exporter", "svc:cadvisor"], "isBlocked": true}
		], "metadata": {"hasNextPage": false}}`,
	}

	var requests []string
	c, srv := newTestClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/hosts" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.URL.Query().Get("pageSize"); got != "100" {
			t.Errorf("pageSize = %q", got)
		}
		cursor := r.URL.Query().Get("cursor")
		requests = append(requests, cursor)
		body, ok := pages[cursor]
		if !ok {
			t.Fatalf("unexpected cursor %q", cursor)
		}
		fmt.Fprint(w, body)
	}))
	defer srv.Close()

	hosts, err := c.ListHosts(context.Background())
	if err != nil {
		t.Fatalf("ListHosts: %v", err)
	}
	if len(requests) != 2 || requests[0] != "" || requests[1] != "c2" {
		t.Errorf("cursors requested = %v", requests)
	}
	if len(hosts) != 2 {
		t.Fatalf("got %d hosts, want 2", len(hosts))
	}
	if hosts[0].Name != "alpha" || hosts[0].IPAddresses[0] != "192.0.2.1" {
		t.Errorf("hosts[0] = %+v", hosts[0])
	}
	// IPv6-only host with multiple tags and blocked flag.
	if hosts[1].Name != "beta" || hosts[1].IPAddresses[0] != "fdef:c0::1" ||
		len(hosts[1].Tags) != 2 || !hosts[1].IsBlocked {
		t.Errorf("hosts[1] = %+v", hosts[1])
	}
}

func TestListHostsErrors(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{
			name: "non-200",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, `{"errors":[{"code":"unauthorized"}]}`, http.StatusUnauthorized)
			},
		},
		{
			name: "bad json",
			handler: func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, `{"data": [`)
			},
		},
		{
			name: "hasNextPage without cursor",
			handler: func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, `{"data": [], "metadata": {"hasNextPage": true}}`)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, srv := newTestClient(tt.handler)
			defer srv.Close()
			if _, err := c.ListHosts(context.Background()); err == nil {
				t.Fatal("expected error, got nil")
			}
		})
	}
}

func TestListHostsNetworkError(t *testing.T) {
	c, srv := newTestClient(http.NotFoundHandler())
	srv.Close() // connection refused
	if _, err := c.ListHosts(context.Background()); err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestListHostsRunawayPagination(t *testing.T) {
	c, srv := newTestClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data": [], "metadata": {"hasNextPage": true, "nextCursor": "again"}}`)
	}))
	defer srv.Close()
	if _, err := c.ListHosts(context.Background()); err == nil {
		t.Fatal("expected error, got nil")
	}
}
