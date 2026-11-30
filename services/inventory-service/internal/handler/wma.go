package handler

// weightedAverage recomputes the weighted moving-average unit cost in whole
// rupiah with half-up rounding. Negative/zero legacy stock is treated as empty
// so a corrupted balance cannot poison the cost basis.
func weightedAverage(oldStock, oldCost, inQty, inCost int64) int64 {
	if inQty <= 0 {
		return oldCost
	}
	if oldStock <= 0 {
		return inCost
	}
	denom := oldStock + inQty
	numerator := oldStock*oldCost + inQty*inCost
	return (numerator + denom/2) / denom
}

// bomLineCost is a single recipe line cost: integer base units x rupiah/unit.
func bomLineCost(qtyRequired, avgUnitCost int64) int64 {
	if qtyRequired <= 0 || avgUnitCost <= 0 {
		return 0
	}
	return qtyRequired * avgUnitCost
}
