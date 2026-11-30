package handler

// marginBPS expresses gross margin in basis points (10000 = 100%) so the API
// never leaks floats into money math.
func marginBPS(revenue, cogs int64) int64 {
	if revenue <= 0 {
		return 0
	}
	return (revenue - cogs) * 10000 / revenue
}
