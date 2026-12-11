package main

import "regexp"

const (
	maxTransactionBytes = 4_096
	highAmountCents     = 100_000
	blockScore          = 60
	outcomeApprove      = "APPROVE"
	outcomeBlock        = "BLOCK"
)

var (
	transactionIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	countryCodePattern   = regexp.MustCompile(`^[A-Z]{2}$`)
)

type transaction struct {
	ID              string `json:"transactionId"`
	AmountCents     int64  `json:"amountCents"`
	BillingCountry  string `json:"billingCountry"`
	PurchaseCountry string `json:"purchaseCountry"`
	NewDevice       *bool  `json:"newDevice"`
}

func (tx transaction) valid() bool {
	return transactionIDPattern.MatchString(tx.ID) &&
		tx.AmountCents > 0 &&
		countryCodePattern.MatchString(tx.BillingCountry) &&
		countryCodePattern.MatchString(tx.PurchaseCountry) &&
		tx.NewDevice != nil
}

type decision struct {
	TransactionID string   `json:"transactionId"`
	Outcome       string   `json:"outcome"`
	RiskScore     int      `json:"riskScore"`
	Reasons       []string `json:"reasons"`
	modelScore    *modelScore
}

func assess(tx transaction) decision {
	result := decision{TransactionID: tx.ID, Outcome: outcomeApprove, Reasons: []string{}}

	if tx.AmountCents >= highAmountCents {
		result.RiskScore += 40
		result.Reasons = append(result.Reasons, "HIGH_AMOUNT")
	}
	if tx.BillingCountry != tx.PurchaseCountry {
		result.RiskScore += 35
		result.Reasons = append(result.Reasons, "COUNTRY_MISMATCH")
	}
	if *tx.NewDevice {
		result.RiskScore += 25
		result.Reasons = append(result.Reasons, "NEW_DEVICE")
	}
	if result.RiskScore >= blockScore {
		result.Outcome = outcomeBlock
	}
	return result
}
