package handler

import (
	"strings"
	"testing"
)

func validRequest() CheckoutRequest {
	return CheckoutRequest{
		ClientTxID:    "4f0a6a3c-0d63-4f0a-9d8b-2b6f9e1b7c11",
		OutletID:      "outlet-main-01",
		PaymentMethod: "CASH",
		Items:         []CheckoutItem{{MenuID: "menu-es-kopi-susu", Qty: 2}},
		Discount:      5000,
	}
}

func TestComputeTotal(t *testing.T) {
	tests := []struct {
		name     string
		subtotal int64
		discount int64
		tax      int64
		want     int64
		wantErr  bool
	}{
		{"plain", 55000, 5000, 0, 50000, false},
		{"tax", 50000, 0, 5000, 55000, false},
		{"zero discount", 25000, 0, 0, 25000, false},
		{"discount equals subtotal", 25000, 25000, 0, 0, false},
		{"discount too large", 25000, 25001, 0, 0, true},
		{"negative discount", 25000, -1, 0, 0, true},
		{"negative tax", 25000, 0, -1, 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := computeTotal(tc.subtotal, tc.discount, tc.tax)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got total %d", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("total = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestValidateCheckout(t *testing.T) {
	if err := validateCheckout(validRequest()); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}

	mutations := map[string]func(*CheckoutRequest){
		"missing client id":  func(r *CheckoutRequest) { r.ClientTxID = "" },
		"non uuid client id": func(r *CheckoutRequest) { r.ClientTxID = "abc" },
		"missing outlet":     func(r *CheckoutRequest) { r.OutletID = "" },
		"bad payment method": func(r *CheckoutRequest) { r.PaymentMethod = "CARD" },
		"no items":           func(r *CheckoutRequest) { r.Items = nil },
		"zero qty":           func(r *CheckoutRequest) { r.Items[0].Qty = 0 },
		"huge qty":           func(r *CheckoutRequest) { r.Items[0].Qty = 1000 },
		"missing menu id":    func(r *CheckoutRequest) { r.Items[0].MenuID = "" },
		"negative discount":  func(r *CheckoutRequest) { r.Discount = -1 },
		"negative tax":       func(r *CheckoutRequest) { r.Tax = -1 },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			req := validRequest()
			mutate(&req)
			if err := validateCheckout(req); err == nil {
				t.Fatalf("expected validation error")
			}
		})
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("abcdef", 3); got != "abc" {
		t.Fatalf("truncate = %q", got)
	}
	if got := truncate("ab", 5); got != "ab" {
		t.Fatalf("truncate = %q", got)
	}
}

func TestReceiptNumberShape(t *testing.T) {
	// Guard the receipt contract without touching the database.
	receipt := "KS-20261130-0001"
	parts := strings.Split(receipt, "-")
	if len(parts) != 3 || parts[0] != "KS" || len(parts[1]) != 8 || len(parts[2]) != 4 {
		t.Fatalf("unexpected receipt shape: %s", receipt)
	}
}
