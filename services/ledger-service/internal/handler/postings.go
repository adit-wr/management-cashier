package handler

// Chart of Accounts codes used by the automatic postings.
const (
	AccountCash            = "1010"
	AccountDigitalClearing = "1020"
	AccountInventory       = "1200"
	AccountTaxPayable      = "2010"
	AccountOwnerEquity     = "3010"
	AccountSalesRevenue    = "4010"
	AccountSalesDiscounts  = "4020"
	AccountCOGS            = "5010"
	AccountShrinkage       = "5020"
)

type salePayload struct {
	TransactionID string `json:"transaction_id"`
	ReceiptNumber string `json:"receipt_number"`
	PaymentMethod string `json:"payment_method"`
	Subtotal      int64  `json:"subtotal"`
	Discount      int64  `json:"discount"`
	Tax           int64  `json:"tax"`
	TotalAmount   int64  `json:"total_amount"`
	EstimatedCOGS int64  `json:"estimated_cogs"`
	VoidReason    string `json:"void_reason"`
}

func line(code string, debit, credit int64) Line {
	return Line{AccountCode: code, Debit: debit, Credit: credit}
}

// buildSaleLines maps a completed sale to a balanced journal:
//
//	Dr Cash/QRIS total, Dr Discounts, Dr COGS
//	Cr Revenue subtotal, Cr Tax payable, Cr Inventory COGS
func buildSaleLines(p salePayload) []Line {
	cashAccount := AccountCash
	if p.PaymentMethod == "QRIS" {
		cashAccount = AccountDigitalClearing
	}
	lines := []Line{
		line(cashAccount, p.TotalAmount, 0),
		line(AccountSalesDiscounts, p.Discount, 0),
		line(AccountSalesRevenue, 0, p.Subtotal),
		line(AccountTaxPayable, 0, p.Tax),
		line(AccountCOGS, p.EstimatedCOGS, 0),
		line(AccountInventory, 0, p.EstimatedCOGS),
	}
	out := make([]Line, 0, len(lines))
	for _, l := range lines {
		if l.Debit == 0 && l.Credit == 0 {
			continue
		}
		out = append(out, l)
	}
	return out
}
