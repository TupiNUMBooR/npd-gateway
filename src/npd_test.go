package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"syscall"
	"testing"
)

func TestUpstreamRequestRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		name, base string
		payload    any
		wantError  string
	}{
		{"invalid JSON payload", "http://example.test", make(chan int), "unsupported type"},
		{"malformed upstream URL", "http://%", nil, "invalid URL escape"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := gateway{base: tc.base}
			result := g.request(context.Background(), http.MethodPost, "/income", "/income", "", tc.payload)
			if result.ok() || result.status != 0 || result.err == nil || !strings.Contains(result.err.Error(), tc.wantError) {
				t.Fatalf("unexpected result: %+v", result)
			}
		})
	}
}

func TestUpstreamResponseSizeLimit(t *testing.T) {
	const maxSize = 2 << 20
	for _, tc := range []struct {
		name    string
		size    int
		wantErr error
	}{
		{"at limit", maxSize, nil},
		{"over limit", maxSize + 1, errLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(strings.Repeat("x", tc.size)))
			}))
			defer upstream.Close()

			g := gateway{base: upstream.URL, client: upstream.Client()}
			result := g.request(context.Background(), http.MethodGet, "/incomes", "/incomes", "", nil)
			if result.status != http.StatusOK || !errors.Is(result.err, tc.wantErr) {
				t.Fatalf("status=%d error=%v, want status=200 error=%v", result.status, result.err, tc.wantErr)
			}
			wantSize := tc.size
			if tc.wantErr != nil {
				wantSize = 0
			}
			if len(result.body) != wantSize {
				t.Errorf("body length = %d, want %d", len(result.body), wantSize)
			}
		})
	}
}

func TestHTTPOutcomeSanitizesErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		err    error
		want   string
	}{
		{"status", 404, nil, "HTTP 404"},
		{"status with oversized body", 200, errLimit, "HTTP 200 (response too large)"},
		{"canceled", 0, context.Canceled, "request canceled"},
		{"deadline", 0, context.DeadlineExceeded, "timeout"},
		{"network timeout", 0, &net.DNSError{IsTimeout: true}, "timeout"},
		{"DNS failure", 0, &net.DNSError{Name: "private.example.test"}, "DNS lookup failed"},
		{"refused", 0, syscall.ECONNREFUSED, "connection refused"},
		{"reset", 0, syscall.ECONNRESET, "connection reset"},
		{"wrapped error", 0, &url.Error{Op: "Get", URL: "https://private.example.test", Err: errors.New("private detail")}, "network or protocol error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := httpOutcome(tc.status, tc.err); got != tc.want {
				t.Errorf("httpOutcome = %q, want %q", got, tc.want)
			}
		})
	}
}
