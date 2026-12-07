// http_log.go
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"syscall"
)

func httpOutcome(status int, err error) string {
	if status != 0 {
		if err != nil {
			return fmt.Sprintf("HTTP %d (%s)", status, httpOutcome(0, err))
		}
		return fmt.Sprintf("HTTP %d", status)
	}
	var dns *net.DNSError
	var failure net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return "request canceled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &failure) && failure.Timeout():
		return "timeout"
	case errors.As(err, &dns):
		return "DNS lookup failed"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection reset"
	case errors.Is(err, errLimit):
		return "response too large"
	default:
		return "network or protocol error"
	}
}
