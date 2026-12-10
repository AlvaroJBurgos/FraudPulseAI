package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSubmitTransactionRejectsIncompleteModelScore(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"probability":0.01}`)
	}))
	defer model.Close()

	action := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("action processor received a decision after an invalid model response")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer action.Close()

	body := `{"transactionId":"tx-test","amountCents":2500,"billingCountry":"ES","purchaseCountry":"ES","newDevice":false}`
	request := httptest.NewRequest(http.MethodPost, "/transactions", strings.NewReader(body))
	response := httptest.NewRecorder()
	score := scoreWithGradientBoosting(model.Client(), model.URL)
	submitTransaction(action.Client(), action.URL, score)(response, request)

	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("submitTransaction returned HTTP %d, want HTTP 503", response.Code)
	}
}
