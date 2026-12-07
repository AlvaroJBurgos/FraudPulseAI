package main

import (
	"reflect"
	"testing"
)

func TestAssess(t *testing.T) {
	cases := []struct {
		name        string
		amountCents int64
		country     string
		newDevice   bool
		wantScore   int
		wantOutcome string
		wantReasons []string
	}{
		{"routine purchase", 2_500, "ES", false, 0, outcomeApprove, []string{}},
		{"below high amount", 99_999, "ES", false, 0, outcomeApprove, []string{}},
		{"high amount alone", 100_000, "ES", false, 40, outcomeApprove, []string{"HIGH_AMOUNT"}},
		{"at block threshold", 2_500, "US", true, 60, outcomeBlock, []string{"COUNTRY_MISMATCH", "NEW_DEVICE"}},
		{"all signals", 150_000, "US", true, 100, outcomeBlock, []string{"HIGH_AMOUNT", "COUNTRY_MISMATCH", "NEW_DEVICE"}},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			result := assess(transaction{
				ID:              "tx-test",
				AmountCents:     tt.amountCents,
				BillingCountry:  "ES",
				PurchaseCountry: tt.country,
				NewDevice:       &tt.newDevice,
			})
			if result.RiskScore != tt.wantScore || result.Outcome != tt.wantOutcome ||
				!reflect.DeepEqual(result.Reasons, tt.wantReasons) {
				t.Fatalf("assess() = %+v, want score %d, outcome %s, reasons %v",
					result, tt.wantScore, tt.wantOutcome, tt.wantReasons)
			}
		})
	}
}
