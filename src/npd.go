package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"syscall"
	"time"

	"github.com/tupinumboor/go-logger"
)

var errLimit = errors.New("response too large")

type gateway struct {
	base, inn, device, password, paymentType string
	client                                   *http.Client
}

type upstreamResult struct {
	status int
	body   []byte
	err    error
}

func (g *gateway) request(ctx context.Context, method, path, logPath, token string, payload any) (result upstreamResult) {
	start := time.Now()
	defer func() {
		if !result.ok() {
			outcome := httpOutcome(result.status, result.err)
			elapsed := time.Since(start).Round(time.Millisecond)
			logger.Error("GATEWAY -> NPD | %s %s -> %s (%s)", method, logPath, outcome, elapsed)
		}
	}()
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return upstreamResult{err: err}
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.base+path, body)
	if err != nil {
		return upstreamResult{err: err}
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return upstreamResult{err: err}
	}
	defer resp.Body.Close()
	const maxResponse = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if len(data) > maxResponse {
		return upstreamResult{status: resp.StatusCode, err: errLimit}
	}
	return upstreamResult{status: resp.StatusCode, body: data, err: err}
}

func (r upstreamResult) ok() bool {
	return r.err == nil && r.status >= 200 && r.status < 300
}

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

func (g *gateway) authenticate(ctx context.Context) (string, bool) {
	result := g.request(ctx, http.MethodPost, "/auth/lkfl", "/auth/lkfl", "", map[string]any{
		"username": g.inn, "password": g.password,
		"deviceInfo": map[string]any{
			"sourceDeviceId": g.device, "sourceType": "WEB", "appVersion": "1.0.0", "metaDetails": map[string]any{},
		},
	})
	if !result.ok() {
		return "", false
	}
	var auth struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(result.body, &auth); err != nil || auth.Token == "" {
		logger.Error("GATEWAY -> NPD | POST /auth/lkfl returned an invalid token response")
		return "", false
	}
	return auth.Token, true
}
