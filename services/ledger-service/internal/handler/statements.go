package handler

import (
	"context"
	"net/http"
)

type TrialRow struct {
	Code          string `json:"code"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	NormalBalance string `json:"normal_balance"`
	Debit         int64  `json:"debit"`
	Credit        int64  `json:"credit"`
	Balance       int64  `json:"balance"`
}

type TrialBalance struct {
	AsOf        string     `json:"as_of"`
	Rows        []TrialRow `json:"rows"`
	TotalDebit  int64      `json:"total_debit"`
	TotalCredit int64      `json:"total_credit"`
	Balanced    bool       `json:"balanced"`
}

func (s *Service) trialBalance(ctx context.Context, asOf string) (*TrialBalance, error) {
	rows, err := s.pool.Query(ctx, `SELECT a.code, a.name, a.type, a.normal_balance,
		COALESCE(SUM(CASE WHEN e.entry_date <= $1 THEN l.debit ELSE 0 END), 0)::bigint,
		COALESCE(SUM(CASE WHEN e.entry_date <= $1 THEN l.credit ELSE 0 END), 0)::bigint
		FROM accounts a
		LEFT JOIN journal_lines l ON l.account_code = a.code
		LEFT JOIN journal_entries e ON e.id = l.journal_entry_id
		GROUP BY a.code, a.name, a.type, a.normal_balance
		ORDER BY a.code`, asOf)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &TrialBalance{AsOf: asOf, Rows: []TrialRow{}}
	for rows.Next() {
		var r TrialRow
		if err := rows.Scan(&r.Code, &r.Name, &r.Type, &r.NormalBalance, &r.Debit, &r.Credit); err != nil {
			return nil, err
		}
		r.Balance = r.Debit - r.Credit
		if r.NormalBalance == "CREDIT" {
			r.Balance = r.Credit - r.Debit
		}
		out.TotalDebit += r.Debit
		out.TotalCredit += r.Credit
		out.Rows = append(out.Rows, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out.Balanced = out.TotalDebit == out.TotalCredit
	return out, nil
}

type StatementLine struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Amount int64  `json:"amount"`
}

type IncomeStatement struct {
	From           string          `json:"from"`
	To             string          `json:"to"`
	Revenue        []StatementLine `json:"revenue"`
	Expenses       []StatementLine `json:"expenses"`
	TotalRevenue   int64           `json:"total_revenue"`
	TotalDiscounts int64           `json:"total_discounts"`
	NetRevenue     int64           `json:"net_revenue"`
	TotalCOGS      int64           `json:"total_cogs"`
	GrossProfit    int64           `json:"gross_profit"`
	TotalExpenses  int64           `json:"total_expenses"`
	NetIncome      int64           `json:"net_income"`
}

func (s *Service) incomeStatementData(ctx context.Context, from, to string) (*IncomeStatement, error) {
	rows, err := s.pool.Query(ctx, `SELECT a.code, a.name, a.normal_balance,
		COALESCE(SUM(l.debit), 0)::bigint, COALESCE(SUM(l.credit), 0)::bigint
		FROM accounts a
		JOIN journal_lines l ON l.account_code = a.code
		JOIN journal_entries e ON e.id = l.journal_entry_id
		WHERE a.type IN ('REVENUE', 'EXPENSE') AND e.entry_date BETWEEN $1 AND $2
		GROUP BY a.code, a.name, a.normal_balance
		ORDER BY a.code`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := &IncomeStatement{From: from, To: to, Revenue: []StatementLine{}, Expenses: []StatementLine{}}
	for rows.Next() {
		var code, name, normal string
		var debit, credit int64
		if err := rows.Scan(&code, &name, &normal, &debit, &credit); err != nil {
			return nil, err
		}
		amount := debit - credit
		if normal == "CREDIT" {
			amount = credit - debit
		}
		sl := StatementLine{Code: code, Name: name, Amount: amount}
		switch {
		case code == AccountSalesDiscounts:
			out.TotalDiscounts += amount
			out.Revenue = append(out.Revenue, sl)
		case code == AccountCOGS:
			out.TotalCOGS += amount
			out.Expenses = append(out.Expenses, sl)
		case normal == "CREDIT":
			out.TotalRevenue += amount
			out.Revenue = append(out.Revenue, sl)
		default:
			out.Expenses = append(out.Expenses, sl)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out.NetRevenue = out.TotalRevenue - out.TotalDiscounts
	for _, e := range out.Expenses {
		out.TotalExpenses += e.Amount
	}
	out.GrossProfit = out.NetRevenue - out.TotalCOGS
	out.NetIncome = out.NetRevenue - out.TotalExpenses
	return out, nil
}

type BalanceSheet struct {
	AsOf                      string          `json:"as_of"`
	Assets                    []StatementLine `json:"assets"`
	Liabilities               []StatementLine `json:"liabilities"`
	Equity                    []StatementLine `json:"equity"`
	TotalAssets               int64           `json:"total_assets"`
	TotalLiabilities          int64           `json:"total_liabilities"`
	TotalEquity               int64           `json:"total_equity"`
	RetainedEarnings          int64           `json:"retained_earnings"`
	TotalLiabilitiesAndEquity int64           `json:"total_liabilities_and_equity"`
	Balanced                  bool            `json:"balanced"`
}

func (s *Service) balanceSheetData(ctx context.Context, asOf string) (*BalanceSheet, error) {
	rows, err := s.pool.Query(ctx, `SELECT a.code, a.name, a.type, a.normal_balance,
		COALESCE(SUM(CASE WHEN e.entry_date <= $1 THEN l.debit ELSE 0 END), 0)::bigint,
		COALESCE(SUM(CASE WHEN e.entry_date <= $1 THEN l.credit ELSE 0 END), 0)::bigint
		FROM accounts a
		LEFT JOIN journal_lines l ON l.account_code = a.code
		LEFT JOIN journal_entries e ON e.id = l.journal_entry_id
		GROUP BY a.code, a.name, a.type, a.normal_balance
		ORDER BY a.code`, asOf)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := &BalanceSheet{AsOf: asOf, Assets: []StatementLine{}, Liabilities: []StatementLine{}, Equity: []StatementLine{}}
	for rows.Next() {
		var code, name, typ, normal string
		var debit, credit int64
		if err := rows.Scan(&code, &name, &typ, &normal, &debit, &credit); err != nil {
			return nil, err
		}
		amount := debit - credit
		if normal == "CREDIT" {
			amount = credit - debit
		}
		sl := StatementLine{Code: code, Name: name, Amount: amount}
		switch typ {
		case "ASSET":
			out.Assets = append(out.Assets, sl)
			out.TotalAssets += amount
		case "LIABILITY":
			out.Liabilities = append(out.Liabilities, sl)
			out.TotalLiabilities += amount
		case "EQUITY":
			out.Equity = append(out.Equity, sl)
			out.TotalEquity += amount
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	pl, err := s.incomeStatementData(ctx, "2000-01-01", asOf)
	if err != nil {
		return nil, err
	}
	out.RetainedEarnings = pl.NetIncome
	out.TotalEquity += out.RetainedEarnings
	out.TotalLiabilitiesAndEquity = out.TotalLiabilities + out.TotalEquity
	out.Balanced = out.TotalAssets == out.TotalLiabilitiesAndEquity
	return out, nil
}

func (s *Service) handleTrialBalance(w http.ResponseWriter, r *http.Request) {
	asOf, err := parseDate(r.URL.Query().Get("as_of"), todayJakarta())
	if err != nil {
		writeError(w, http.StatusBadRequest, "as_of must be YYYY-MM-DD")
		return
	}
	tb, err := s.trialBalance(r.Context(), asOf)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot build trial balance")
		return
	}
	writeJSON(w, http.StatusOK, tb)
}

func (s *Service) handleIncomeStatement(w http.ResponseWriter, r *http.Request) {
	to, err := parseDate(r.URL.Query().Get("to"), todayJakarta())
	if err != nil {
		writeError(w, http.StatusBadRequest, "to must be YYYY-MM-DD")
		return
	}
	from, err := parseDate(r.URL.Query().Get("from"), firstOfMonth(to))
	if err != nil {
		writeError(w, http.StatusBadRequest, "from must be YYYY-MM-DD")
		return
	}
	if from > to {
		writeError(w, http.StatusBadRequest, "from must be before or equal to to")
		return
	}
	pl, err := s.incomeStatementData(r.Context(), from, to)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot build income statement")
		return
	}
	writeJSON(w, http.StatusOK, pl)
}

func (s *Service) handleBalanceSheet(w http.ResponseWriter, r *http.Request) {
	asOf, err := parseDate(r.URL.Query().Get("as_of"), todayJakarta())
	if err != nil {
		writeError(w, http.StatusBadRequest, "as_of must be YYYY-MM-DD")
		return
	}
	bs, err := s.balanceSheetData(r.Context(), asOf)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot build balance sheet")
		return
	}
	writeJSON(w, http.StatusOK, bs)
}
