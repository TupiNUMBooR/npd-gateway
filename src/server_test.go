package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const issueBody = `{"name":"Кредиты","amount":"19.00","operation_time":"2026-11-20T12:30:00Z"}`

func TestReceiptRoutes(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/auth/lkfl" {
			w.Write([]byte(`{"token":"test-token"}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing upstream token")
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /income":
			var body map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || string(body["totalAmount"]) != "19.00" || string(body["paymentType"]) != `"WIRE"` {
				t.Errorf("unexpected income request: %v (%v)", body, err)
			}
			w.Write([]byte(`{"approvedReceiptUuid":"receipt-1"}`))
		case "GET /incomes":
			if r.URL.Query().Get("limit") != "10" {
				t.Error("missing default list limit")
			}
			w.Write([]byte(`{"content":[]}`))
		case "GET /receipt/123456789012/receipt-1/json":
			w.Write([]byte(`{"totalAmount":19}`))
		case "POST /cancel":
			var body map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || string(body["comment"]) != `"Чек сформирован ошибочно"` {
				t.Errorf("unexpected cancel request: %v (%v)", body, err)
			}
			w.Write([]byte(`{"incomeInfo":{"approvedReceiptUuid":"receipt-1"}}`))
		default:
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	g := gateway{base: upstream.URL, client: upstream.Client(), inn: "123456789012", paymentType: "WIRE"}
	handler := g.routes()
	for _, tc := range []struct {
		method, path, body, response string
		status, calls                int
	}{
		{"GET", "/health", "", `"status":"ok"`, 200, 0},
		{"POST", "/v1/receipts", `{}`, "invalid_receipt", 400, 0},
		{"POST", "/v1/receipts", issueBody, `"id":"receipt-1"`, 201, 2},
		{"GET", "/v1/receipts", "", `"content":[]`, 200, 4},
		{"GET", "/v1/receipts/receipt-1", "", `"totalAmount":19`, 200, 6},
		{"POST", "/v1/receipts/receipt-1/cancel", `{"reason":"mistake"}`, "incomeInfo", 200, 8},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.response) || int(calls.Load()) != tc.calls {
			t.Fatalf("%s %s: status=%d body=%s upstream calls=%d", tc.method, tc.path, response.Code, response.Body, calls.Load())
		}
	}
}

func TestIssueWithLostResponse(t *testing.T) {
	var issues atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/lkfl" {
			w.Write([]byte(`{"token":"test-token"}`))
			return
		}
		issues.Add(1)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	}))
	defer upstream.Close()
	g := gateway{base: upstream.URL, client: upstream.Client(), paymentType: "WIRE"}
	response := httptest.NewRecorder()
	g.routes().ServeHTTP(response, httptest.NewRequest("POST", "/v1/receipts", strings.NewReader(issueBody)))
	if response.Code != 502 || !strings.Contains(response.Body.String(), "outcome_unknown") || issues.Load() != 1 {
		t.Fatalf("status=%d body=%s issue calls=%d", response.Code, response.Body, issues.Load())
	}
}
