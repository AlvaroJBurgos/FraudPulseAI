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

type transactionScorer func(context.Context, transaction) (decision, error)

type decisionProposal struct {
	Transaction transaction `json:"transaction"`
	Decision    decision    `json:"decision"`
	ModelScore  *modelScore `json:"modelScore,omitempty"`
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "score-jsonl" {
		if err := scoreTransactions(os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}

	addr := os.Getenv("FRAUD_LISTEN_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	decisionsURL := os.Getenv("ACTION_DECISIONS_URL")
	if decisionsURL == "" {
		decisionsURL = "http://127.0.0.1:8081/decisions"
	}

	client := &http.Client{Timeout: 2 * time.Second}
	score := func(_ context.Context, tx transaction) (decision, error) {
		return assess(tx), nil
	}
	if modelURL := os.Getenv("FRAUD_MODEL_URL"); modelURL != "" {
		score = scoreWithGradientBoosting(client, modelURL)
		log.Print("gradient boosting scoring enabled")
	}
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "pubsub-init", "pubsub-publish", "pubsub-worker":
			if err := runPubSub(os.Args[1], client, decisionsURL, score); err != nil {
				log.Fatal(err)
			}
			return
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /transactions", submitTransaction(client, decisionsURL, score))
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

func submitTransaction(client *http.Client, decisionsURL string, score transactionScorer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tx, err := decodeTransaction(http.MaxBytesReader(w, r.Body, maxTransactionBytes))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		proposed, err := score(r.Context(), tx)
		if err != nil {
			log.Printf("score transaction: %v", err)
			http.Error(w, "model scorer unavailable", http.StatusServiceUnavailable)
			return
		}
		result, err := recordDecision(r.Context(), client, decisionsURL, tx, proposed)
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

func decodeTransaction(input io.Reader) (transaction, error) {
	decoder := json.NewDecoder(input)
	decoder.DisallowUnknownFields()

	var tx transaction
	if err := decoder.Decode(&tx); err != nil || !tx.valid() {
		return transaction{}, errors.New("invalid transaction")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return transaction{}, errors.New("expected one transaction")
	}
	return tx, nil
}

func postJSON(ctx context.Context, client *http.Client, url string, value any) (*http.Response, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	return client.Do(request)
}

func recordDecision(ctx context.Context, client *http.Client, url string, tx transaction, proposed decision) (decision, error) {
	response, err := postJSON(ctx, client, url, decisionProposal{
		Transaction: tx,
		Decision:    proposed,
		ModelScore:  proposed.modelScore,
	})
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

func scoreTransactions(input io.Reader, output io.Writer) error {
	decoder := json.NewDecoder(input)
	decoder.DisallowUnknownFields()
	encoder := json.NewEncoder(output)

	for row := 1; ; row++ {
		var tx transaction
		err := decoder.Decode(&tx)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read transaction %d: %w", row, err)
		}
		if !tx.valid() {
			return fmt.Errorf("invalid transaction at row %d", row)
		}
		if err := encoder.Encode(assess(tx)); err != nil {
			return fmt.Errorf("write decision for row %d: %w", row, err)
		}
	}
}
