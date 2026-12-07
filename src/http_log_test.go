package main

import (
	"context"
	"errors"
	"net"
	"net/url"
	"syscall"
	"testing"
)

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
