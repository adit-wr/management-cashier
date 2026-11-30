package handler

import "testing"

func TestWeightedAverage(t *testing.T) {
	tests := []struct {
		name                             string
		oldStock, oldCost, inQty, inCost int64
		want                             int64
	}{
		{"simple blend", 100, 200, 100, 400, 300},
		{"rounds half up", 1, 1, 1, 2, 2},
		{"rounds down", 2, 1, 1, 2, 1},
		{"empty stock uses purchase cost", 0, 999, 500, 250, 250},
		{"negative stock uses purchase cost", -10, 999, 500, 250, 250},
		{"zero purchase qty keeps cost", 100, 200, 0, 400, 200},
		{"large values", 1_000_000, 18, 500_000, 22, 19},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := weightedAverage(tc.oldStock, tc.oldCost, tc.inQty, tc.inCost); got != tc.want {
				t.Fatalf("weightedAverage = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestBOMLineCost(t *testing.T) {
	if got := bomLineCost(120, 22); got != 2640 {
		t.Fatalf("bomLineCost = %d, want 2640", got)
	}
	if got := bomLineCost(0, 22); got != 0 {
		t.Fatalf("zero qty should be free, got %d", got)
	}
	if got := bomLineCost(-5, 22); got != 0 {
		t.Fatalf("negative qty should be clamped, got %d", got)
	}
}

func TestRecipeCostAggregation(t *testing.T) {
	lines := []recipeLine{
		{ingredientID: "kopi", qtyRequired: 18, avgUnitCost: 220},
		{ingredientID: "susu", qtyRequired: 120, avgUnitCost: 22},
		{ingredientID: "gula", qtyRequired: 20, avgUnitCost: 30},
		{ingredientID: "es", qtyRequired: 100, avgUnitCost: 1},
	}
	var total int64
	for _, l := range lines {
		total += bomLineCost(l.qtyRequired, l.avgUnitCost)
	}
	if total != 7300 {
		t.Fatalf("es kopi susu cost = %d, want 7300", total)
	}
}
