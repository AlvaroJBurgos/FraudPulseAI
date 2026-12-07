package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"
)

var errTransactionConflict = errors.New("transaction ID already used with different details")

type decisionProposal struct {
	Transaction transaction `json:"transaction"`
	Decision    decision    `json:"decision"`
}

func main() {
	addr := os.Getenv("FRAUD_LISTEN_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	decisionsURL := os.Getenv("ACTION_DECISIONS_URL")
	if decisionsURL == "" {
		decisionsURL = "http://127.0.0.1:8081/decisions"
	}

	client := &http.Client{Timeout: 2 * time.Second}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /transactions", submitTransaction(client, decisionsURL))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       30 * time.Second,
	}

	log.Printf("fraud detection API listening on %s", addr)
	log.Fatal(server.ListenAndServe())
}

func submitTransaction(client *http.Client, decisionsURL string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4_096))
		decoder.DisallowUnknownFields()

		var tx transaction
		if err := decoder.Decode(&tx); err != nil || !tx.valid() {
			http.Error(w, "invalid transaction", http.StatusBadRequest)
			return
		}
		if decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "expected one transaction", http.StatusBadRequest)
			return
		}

		result, err := recordDecision(r.Context(), client, decisionsURL, tx)
		if errors.Is(err, errTransactionConflict) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		if err != nil {
			log.Printf("record decision: %v", err)
			http.Error(w, "action processor unavailable", http.StatusServiceUnavailable)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(result); err != nil {
			log.Printf("send decision: %v", err)
		}
	}
}

func recordDecision(ctx context.Context, client *http.Client, url string, tx transaction) (decision, error) {
	body, err := json.Marshal(decisionProposal{Transaction: tx, Decision: assess(tx)})
	if err != nil {
		return decision{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return decision{}, err
	}
	request.Header.Set("Content-Type", "application/json")

	response, err := client.Do(request)
	if err != nil {
		return decision{}, err
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusConflict:
		return decision{}, errTransactionConflict
	case http.StatusOK:
		var result decision
		if err := json.NewDecoder(io.LimitReader(response.Body, 4_096)).Decode(&result); err != nil {
			return decision{}, err
		}
		if result.TransactionID != tx.ID || (result.Outcome != outcomeApprove && result.Outcome != outcomeBlock) {
			return decision{}, errors.New("invalid action processor response")
		}
		return result, nil
	default:
		return decision{}, fmt.Errorf("action processor returned HTTP %d", response.StatusCode)
	}
}
