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
	issuedResponse := `{"id":"receipt-1","url":"` + upstream.URL + `/receipt/123456789012/receipt-1/print"}`
	for _, tc := range []struct {
		method, path, body, response string
		status, calls                int
	}{
		{"GET", "/health", "", `"status":"ok"`, 200, 0},
		{"POST", "/v1/receipts", `{}`, "invalid_receipt", 400, 0},
		{"POST", "/v1/receipts", issueBody, issuedResponse, 201, 2},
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

func TestReceiptRequestValidation(t *testing.T) {
	// Invalid input must be rejected before authentication.
	handler := (&gateway{}).routes()
	for _, tc := range []struct {
		name, method, path, body, code string
	}{
		{"unknown field", "POST", "/v1/receipts", `{"extra":1}`, "invalid_json"},
		{"multiple objects", "POST", "/v1/receipts", issueBody + `{}`, "invalid_json"},
		{"oversized body", "POST", "/v1/receipts", strings.Repeat(" ", 16<<10) + issueBody, "invalid_json"},
		{"blank name", "POST", "/v1/receipts", strings.Replace(issueBody, "Кредиты", " ", 1), "invalid_receipt"},
		{"invalid amount", "POST", "/v1/receipts", strings.Replace(issueBody, "19.00", "19.001", 1), "invalid_receipt"},
		{"zero amount", "POST", "/v1/receipts", strings.Replace(issueBody, "19.00", "0.00", 1), "invalid_receipt"},
		{"missing operation time", "POST", "/v1/receipts", `{"name":"Test","amount":"1"}`, "invalid_receipt"},
		{"malformed query", "GET", "/v1/receipts?limit=%ZZ", "", "invalid_pagination"},
		{"zero limit", "GET", "/v1/receipts?limit=0", "", "invalid_pagination"},
		{"large limit", "GET", "/v1/receipts?limit=101", "", "invalid_pagination"},
		{"nonnumeric offset", "GET", "/v1/receipts?offset=no", "", "invalid_pagination"},
		{"negative offset", "GET", "/v1/receipts?offset=-1", "", "invalid_pagination"},
		{"invalid get ID", "GET", "/v1/receipts/a%2Fb", "", "invalid_receipt_id"},
		{"invalid cancel ID", "POST", "/v1/receipts/a%2Fb/cancel", `{"reason":"refund"}`, "invalid_receipt_id"},
		{"malformed cancellation", "POST", "/v1/receipts/receipt-1/cancel", `{"reason":`, "invalid_json"},
		{"unknown cancel reason", "POST", "/v1/receipts/receipt-1/cancel", `{"reason":"other"}`, "invalid_cancel_reason"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
			assertReceiptResponse(t, response, http.StatusBadRequest, `{"error":"`+tc.code+`"}`)
		})
	}
}

func TestReceiptUpstreamResults(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, body string
		authStatus               int
		authBody                 string
		upstreamStatus           int
		upstreamBody             string
		wantStatus               int
		wantBody                 string
	}{
		{name: "auth denied", method: "GET", path: "/v1/receipts", authStatus: 401, wantStatus: 502, wantBody: `{"error":"npd_auth_failed"}`},
		{name: "malformed auth response", method: "GET", path: "/v1/receipts", authStatus: 200, authBody: `{`, wantStatus: 502, wantBody: `{"error":"npd_auth_failed"}`},
		{name: "missing token", method: "GET", path: "/v1/receipts", authStatus: 200, authBody: `{}`, wantStatus: 502, wantBody: `{"error":"npd_auth_failed"}`},
		{name: "receipt missing", method: "GET", path: "/v1/receipts/receipt-1", upstreamStatus: 404, wantStatus: 404, wantBody: `{"error":"not_found"}`},
		{name: "list unavailable", method: "GET", path: "/v1/receipts", upstreamStatus: 503, upstreamBody: "upstream details", wantStatus: 502, wantBody: `{"error":"npd_request_failed"}`},
		{name: "invalid receipt data", method: "GET", path: "/v1/receipts/receipt-1", upstreamStatus: 200, upstreamBody: "not JSON", wantStatus: 502, wantBody: `{"error":"invalid_upstream_response"}`},
		{name: "invalid issued ID", method: "POST", path: "/v1/receipts", body: issueBody, upstreamStatus: 200, upstreamBody: `{"approvedReceiptUuid":"a/b"}`, wantStatus: 502, wantBody: `{"error":"outcome_unknown"}`},
		{name: "issue rejected", method: "POST", path: "/v1/receipts", body: issueBody, upstreamStatus: 400, wantStatus: 422, wantBody: `{"error":"npd_rejected"}`},
		{name: "issue timed out upstream", method: "POST", path: "/v1/receipts", body: issueBody, upstreamStatus: 408, wantStatus: 502, wantBody: `{"error":"outcome_unknown"}`},
		{name: "cancel rejected", method: "POST", path: "/v1/receipts/receipt-1/cancel", body: `{"reason":"refund"}`, upstreamStatus: 422, wantStatus: 422, wantBody: `{"error":"npd_rejected"}`},
		{name: "cancel with empty response", method: "POST", path: "/v1/receipts/receipt-1/cancel", body: `{"reason":"refund"}`, upstreamStatus: 204, wantStatus: 204},
		{name: "cancel with invalid response", method: "POST", path: "/v1/receipts/receipt-1/cancel", body: `{"reason":"refund"}`, upstreamStatus: 200, upstreamBody: "not JSON", wantStatus: 502, wantBody: `{"error":"outcome_unknown"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var operationCalls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/auth/lkfl" {
					if tc.authStatus != 0 {
						w.WriteHeader(tc.authStatus)
						_, _ = w.Write([]byte(tc.authBody))
						return
					}
					_, _ = w.Write([]byte(`{"token":"test-token"}`))
					return
				}
				operationCalls.Add(1)
				if tc.upstreamStatus == 0 {
					t.Errorf("unexpected upstream operation %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				if r.URL.Path == "/cancel" {
					var payload struct {
						ReceiptUUID string `json:"receiptUuid"`
						Comment     string `json:"comment"`
					}
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil ||
						payload.ReceiptUUID != "receipt-1" || payload.Comment != "Возврат средств" {
						t.Errorf("unexpected refund payload: %+v (%v)", payload, err)
					}
				}
				w.WriteHeader(tc.upstreamStatus)
				if tc.upstreamBody != "" {
					_, _ = w.Write([]byte(tc.upstreamBody))
				}
			}))
			defer upstream.Close()

			g := gateway{base: upstream.URL, client: upstream.Client(), inn: "123456789012", paymentType: "WIRE"}
			response := httptest.NewRecorder()
			g.routes().ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
			assertReceiptResponse(t, response, tc.wantStatus, tc.wantBody)
			if tc.upstreamStatus != 0 && operationCalls.Load() != 1 {
				t.Errorf("upstream operation called %d times, want 1", operationCalls.Load())
			}
		})
	}
}

func TestHeadReceiptListUsesUpstreamGetAndPagination(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/lkfl" {
			_, _ = w.Write([]byte(`{"token":"test-token"}`))
			return
		}
		query := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/incomes" ||
			query.Get("limit") != "100" || query.Get("offset") != "5" || query.Get("sortBy") != "operation_time:desc" {
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL)
		}
		_, _ = w.Write([]byte(`{"content":[]}`))
	}))
	defer upstream.Close()

	g := gateway{base: upstream.URL, client: upstream.Client()}
	response := httptest.NewRecorder()
	g.routes().ServeHTTP(response, httptest.NewRequest("HEAD", "/v1/receipts?limit=100&offset=5", nil))
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status=%d headers=%v", response.Code, response.Header())
	}
}

func assertReceiptResponse(t *testing.T, response *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if response.Code != status || strings.TrimSpace(response.Body.String()) != body {
		t.Fatalf("response = %d %q, want %d %q", response.Code, response.Body.String(), status, body)
	}
	if body != "" && response.Header().Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", response.Header().Get("Content-Type"))
	}
}
