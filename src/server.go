package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tupinumboor/go-logger"
)

var receiptID = regexp.MustCompile(`^[a-zA-Z0-9-]+$`)
var amountPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,15})(\.[0-9]{1,2})?$`)

func (g *gateway) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /v1/receipts", g.createReceipt)
	mux.HandleFunc("GET /v1/receipts", g.listReceipts)
	mux.HandleFunc("GET /v1/receipts/{id}", g.getReceipt)
	mux.HandleFunc("POST /v1/receipts/{id}/cancel", g.cancelReceipt)
	return logIncoming(mux)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func fail(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func readJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(out) != nil || dec.Decode(new(any)) != io.EOF {
		fail(w, http.StatusBadRequest, "invalid_json")
		return false
	}
	return true
}

func (g *gateway) createReceipt(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name          string    `json:"name"`
		Amount        string    `json:"amount"`
		OperationTime time.Time `json:"operation_time"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || !amountPattern.MatchString(input.Amount) ||
		!strings.ContainsAny(input.Amount, "123456789") || input.OperationTime.IsZero() {
		fail(w, http.StatusBadRequest, "invalid_receipt")
		return
	}
	amount := json.Number(input.Amount)
	payload := map[string]any{
		"paymentType": g.paymentType, "ignoreMaxTotalIncomeRestriction": false,
		"client":        map[string]any{"incomeType": "FROM_INDIVIDUAL", "contactPhone": nil, "displayName": nil, "inn": nil},
		"requestTime":   time.Now().UTC().Format(time.RFC3339),
		"operationTime": input.OperationTime.UTC().Format(time.RFC3339Nano),
		"services":      []map[string]any{{"name": input.Name, "quantity": 1, "amount": amount}},
		"totalAmount":   amount,
	}
	result, ok := g.call(w, r, "/income", "/income", payload)
	if !ok {
		return
	}
	var receipt struct {
		ID string `json:"approvedReceiptUuid"`
	}
	if err := json.Unmarshal(result.body, &receipt); err != nil || !receiptID.MatchString(receipt.ID) {
		logger.Error("GATEWAY -> NPD | POST /income returned no valid receipt ID")
		fail(w, http.StatusBadGateway, "outcome_unknown")
		return
	}
	logger.Debug("Receipt created: id=%s amount=%s", receipt.ID, input.Amount)
	writeJSON(w, http.StatusCreated, map[string]string{
		"id":  receipt.ID,
		"url": g.base + "/receipt/" + g.inn + "/" + receipt.ID + "/print",
	})
}

func (g *gateway) listReceipts(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		fail(w, http.StatusBadRequest, "invalid_pagination")
		return
	}
	limit, offset := 10, 0
	if query.Has("limit") {
		limit, err = strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			fail(w, http.StatusBadRequest, "invalid_pagination")
			return
		}
	}
	if query.Has("offset") {
		offset, err = strconv.Atoi(query.Get("offset"))
		if err != nil || offset < 0 {
			fail(w, http.StatusBadRequest, "invalid_pagination")
			return
		}
	}
	params := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}, "sortBy": {"operation_time:desc"}}
	g.readReceiptData(w, r, "/incomes?"+params.Encode(), "/incomes")
}

func (g *gateway) getReceipt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !receiptID.MatchString(id) {
		fail(w, http.StatusBadRequest, "invalid_receipt_id")
		return
	}
	g.readReceiptData(w, r, "/receipt/"+g.inn+"/"+id+"/json", "/receipt/{inn}/{id}/json")
}

func (g *gateway) readReceiptData(w http.ResponseWriter, r *http.Request, path, logPath string) {
	result, ok := g.call(w, r, path, logPath, nil)
	if !ok {
		return
	}
	if !json.Valid(result.body) {
		logger.Error("GATEWAY -> NPD | %s %s returned invalid JSON", r.Method, logPath)
		fail(w, http.StatusBadGateway, "invalid_upstream_response")
		return
	}
	writeJSON(w, http.StatusOK, json.RawMessage(result.body))
}

func (g *gateway) cancelReceipt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !receiptID.MatchString(id) {
		fail(w, http.StatusBadRequest, "invalid_receipt_id")
		return
	}
	var input struct {
		Reason string `json:"reason"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	var comment string
	switch input.Reason {
	case "mistake":
		comment = "Чек сформирован ошибочно"
	case "refund":
		comment = "Возврат средств"
	default:
		fail(w, http.StatusBadRequest, "invalid_cancel_reason")
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	result, ok := g.call(w, r, "/cancel", "/cancel", map[string]any{
		"receiptUuid": id, "comment": comment, "operationTime": now, "requestTime": now, "partnerCode": nil,
	})
	if !ok {
		return
	}
	if len(result.body) == 0 {
		logger.Debug("Receipt canceled: id=%s", id)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !json.Valid(result.body) {
		logger.Error("GATEWAY -> NPD | POST /cancel returned invalid JSON")
		fail(w, http.StatusBadGateway, "outcome_unknown")
		return
	}
	logger.Debug("Receipt canceled: id=%s", id)
	writeJSON(w, http.StatusOK, json.RawMessage(result.body))
}

func (g *gateway) call(w http.ResponseWriter, r *http.Request, path, logPath string, payload any) (upstreamResult, bool) {
	token, ok := g.authenticate(r.Context())
	if !ok {
		fail(w, http.StatusBadGateway, "npd_auth_failed")
		return upstreamResult{}, false
	}
	// ServeMux accepts HEAD on GET routes. Keep the upstream operation a GET.
	method := r.Method
	if method == http.MethodHead {
		method = http.MethodGet
	}
	result := g.request(r.Context(), method, path, logPath, token, payload)
	if result.ok() {
		return result, true
	}
	switch {
	case result.err == nil && result.status == http.StatusNotFound && method == http.MethodGet:
		fail(w, http.StatusNotFound, "not_found")
	case result.err == nil && (result.status == http.StatusBadRequest || result.status == http.StatusUnprocessableEntity) && method == http.MethodPost:
		fail(w, http.StatusUnprocessableEntity, "npd_rejected")
	case method == http.MethodPost && (result.err != nil || result.status >= 500 || result.status == http.StatusRequestTimeout):
		fail(w, http.StatusBadGateway, "outcome_unknown")
	default:
		fail(w, http.StatusBadGateway, "npd_request_failed")
	}
	return result, false
}
