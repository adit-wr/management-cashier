package handler

import "testing"

func TestMarginBPS(t *testing.T) {
	tests := []struct {
		revenue, cogs, want int64
	}{
		{100000, 40000, 6000},
		{50000, 50000, 0},
		{100000, 0, 10000},
		{0, 0, 0},
		{7300, 7300, 0},
	}
	for _, tc := range tests {
		if got := marginBPS(tc.revenue, tc.cogs); got != tc.want {
			t.Fatalf("marginBPS(%d,%d) = %d, want %d", tc.revenue, tc.cogs, got, tc.want)
		}
	}
}
