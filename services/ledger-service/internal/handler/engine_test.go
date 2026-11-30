package handler

import (
	"testing"
)

func TestValidateLines(t *testing.T) {
	valid := []Line{
		{AccountCode: AccountCash, Debit: 50000},
		{AccountCode: AccountSalesRevenue, Credit: 50000},
	}
	if err := ValidateLines(valid); err != nil {
		t.Fatalf("valid journal rejected: %v", err)
	}

	cases := map[string][]Line{
		"empty": {},
		"single line": {
			{AccountCode: AccountCash, Debit: 1},
		},
		"unbalanced": {
			{AccountCode: AccountCash, Debit: 50000},
			{AccountCode: AccountSalesRevenue, Credit: 49999},
		},
		"negative debit": {
			{AccountCode: AccountCash, Debit: -1},
			{AccountCode: AccountSalesRevenue, Credit: -1},
		},
		"both sides": {
			{AccountCode: AccountCash, Debit: 1, Credit: 1},
			{AccountCode: AccountSalesRevenue, Credit: 1},
		},
		"zero lines": {
			{AccountCode: AccountCash},
			{AccountCode: AccountSalesRevenue},
		},
		"missing account": {
			{Debit: 100},
			{AccountCode: AccountSalesRevenue, Credit: 100},
		},
	}
	for name, lines := range cases {
		t.Run(name, func(t *testing.T) {
			if err := ValidateLines(lines); err == nil {
				t.Fatalf("expected validation error for %s", name)
			}
		})
	}
}

func TestBuildSaleLinesBalanced(t *testing.T) {
	cases := []salePayload{
		{PaymentMethod: "CASH", Subtotal: 55000, Discount: 5000, Tax: 0, TotalAmount: 50000, EstimatedCOGS: 18500},
		{PaymentMethod: "QRIS", Subtotal: 30000, Discount: 0, Tax: 0, TotalAmount: 30000, EstimatedCOGS: 6900},
		{PaymentMethod: "CASH", Subtotal: 25000, Discount: 0, Tax: 2500, TotalAmount: 27500, EstimatedCOGS: 7300},
		{PaymentMethod: "QRIS", Subtotal: 25000, Discount: 25000, Tax: 0, TotalAmount: 0, EstimatedCOGS: 0},
	}
	for _, p := range cases {
		lines := buildSaleLines(p)
		if err := ValidateLines(lines); err != nil {
			t.Fatalf("%+v produced invalid journal: %v", p, err)
		}
	}
}

func TestBuildSaleLinesAccounts(t *testing.T) {
	lines := buildSaleLines(salePayload{
		PaymentMethod: "QRIS", Subtotal: 55000, Discount: 5000, Tax: 0, TotalAmount: 50000, EstimatedCOGS: 18500,
	})
	byCode := map[string]Line{}
	for _, l := range lines {
		byCode[l.AccountCode] = l
	}
	if byCode[AccountDigitalClearing].Debit != 50000 {
		t.Fatalf("QRIS clearing debit = %d", byCode[AccountDigitalClearing].Debit)
	}
	if byCode[AccountSalesDiscounts].Debit != 5000 {
		t.Fatalf("discount debit = %d", byCode[AccountSalesDiscounts].Debit)
	}
	if byCode[AccountSalesRevenue].Credit != 55000 {
		t.Fatalf("revenue credit = %d", byCode[AccountSalesRevenue].Credit)
	}
	if byCode[AccountCOGS].Debit != 18500 || byCode[AccountInventory].Credit != 18500 {
		t.Fatalf("cogs/inventory mismatch: %+v", byCode)
	}
	if _, ok := byCode[AccountCash]; ok {
		t.Fatal("QRIS sale must not touch cash")
	}
}

func TestReverseLines(t *testing.T) {
	original := []Line{
		{AccountCode: AccountCash, Debit: 50000},
		{AccountCode: AccountSalesRevenue, Credit: 50000},
	}
	reversed := reverseLines(original)
	if err := ValidateLines(reversed); err != nil {
		t.Fatalf("reversal invalid: %v", err)
	}
	if reversed[0].Credit != 50000 || reversed[1].Debit != 50000 {
		t.Fatalf("reversal did not swap sides: %+v", reversed)
	}
}
