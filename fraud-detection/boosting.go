package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
)

type modelScore struct {
	Probability float64  `json:"probability"`
	Threshold   *float64 `json:"threshold"`
}

func scoreWithGradientBoosting(client *http.Client, url string) transactionScorer {
	return func(ctx context.Context, tx transaction) (decision, error) {
		response, err := postJSON(ctx, client, url, tx)
		if err != nil {
			return decision{}, err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return decision{}, fmt.Errorf("model scorer returned HTTP %d", response.StatusCode)
		}

		var prediction struct {
			Probability *float64 `json:"probability"`
			Block       *bool    `json:"block"`
			Threshold   *float64 `json:"threshold"`
		}
		decoder := json.NewDecoder(io.LimitReader(response.Body, 4_096))
		if err := decoder.Decode(&prediction); err != nil {
			return decision{}, err
		}
		if decoder.Decode(new(any)) != io.EOF || prediction.Block == nil ||
			prediction.Probability == nil || *prediction.Probability < 0 || *prediction.Probability > 1 {
			return decision{}, errors.New("invalid model scorer response")
		}
		if threshold := prediction.Threshold; threshold != nil &&
			(*threshold < 0 || *threshold > 1 || (*prediction.Probability >= *threshold) != *prediction.Block) {
			return decision{}, errors.New("model scorer returned a cutoff inconsistent with the decision")
		}

		result := decision{
			TransactionID: tx.ID,
			Outcome:       outcomeApprove,
			RiskScore:     int(math.Round(*prediction.Probability * 100)),
			Reasons:       []string{"GRADIENT_BOOSTING"},
			modelScore:    &modelScore{Probability: *prediction.Probability, Threshold: prediction.Threshold},
		}
		if *prediction.Block {
			result.Outcome = outcomeBlock
		}
		return result, nil
	}
}
