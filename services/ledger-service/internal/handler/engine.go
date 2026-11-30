package handler

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type Line struct {
	AccountCode string `json:"account_code"`
	Debit       int64  `json:"debit"`
	Credit      int64  `json:"credit"`
}

type Journal struct {
	ID            string    `json:"id"`
	EntryNumber   string    `json:"entry_number"`
	ReferenceID   string    `json:"reference_id"`
	Description   string    `json:"description"`
	EntryDate     string    `json:"entry_date"`
	ReversalOfID  string    `json:"reversal_of_id,omitempty"`
	SourceEventID string    `json:"source_event_id,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	Lines         []Line    `json:"lines"`
	TotalDebit    int64     `json:"total_debit"`
	TotalCredit   int64     `json:"total_credit"`
}

type PostParams struct {
	ReferenceID   string
	Description   string
	EntryDate     time.Time
	ReversalOfID  string
	SourceEventID string
	Lines         []Line
}

var errUnbalanced = errors.New("journal is not balanced")

// ValidateLines is the service-layer double-entry invariant. The database
// enforces the same rules with a deferred constraint trigger at COMMIT.
func ValidateLines(lines []Line) error {
	if len(lines) < 2 {
		return fmt.Errorf("%w: at least two lines are required", errUnbalanced)
	}
	var debit, credit int64
	for i, l := range lines {
		if l.AccountCode == "" {
			return fmt.Errorf("%w: line %d has no account code", errUnbalanced, i+1)
		}
		if l.Debit < 0 || l.Credit < 0 {
			return fmt.Errorf("%w: line %d has a negative amount", errUnbalanced, i+1)
		}
		if (l.Debit > 0) == (l.Credit > 0) {
			return fmt.Errorf("%w: line %d must have exactly one of debit or credit", errUnbalanced, i+1)
		}
		debit += l.Debit
		credit += l.Credit
	}
	if debit != credit {
		return fmt.Errorf("%w: debit %d != credit %d", errUnbalanced, debit, credit)
	}
	if debit == 0 {
		return fmt.Errorf("%w: journal total must be greater than zero", errUnbalanced)
	}
	return nil
}

func reverseLines(lines []Line) []Line {
	out := make([]Line, 0, len(lines))
	for _, l := range lines {
		out = append(out, Line{AccountCode: l.AccountCode, Debit: l.Credit, Credit: l.Debit})
	}
	return out
}

func totals(lines []Line) (int64, int64) {
	var debit, credit int64
	for _, l := range lines {
		debit += l.Debit
		credit += l.Credit
	}
	return debit, credit
}

// postJournal appends an immutable journal inside the caller's transaction.
func (s *Service) postJournal(ctx context.Context, tx querier, p PostParams) (*Journal, error) {
	if err := ValidateLines(p.Lines); err != nil {
		return nil, err
	}
	if p.Description == "" {
		p.Description = "Manual journal"
	}
	entryDate := p.EntryDate
	if entryDate.IsZero() {
		entryDate = jakartaNow()
	}
	dateKey := entryDate.Format("20060102")
	entryNumber, err := nextEntryNumber(ctx, tx, dateKey)
	if err != nil {
		return nil, err
	}
	id := uuid.NewString()
	var reversal any
	if p.ReversalOfID != "" {
		reversal = p.ReversalOfID
	}
	var source any
	if p.SourceEventID != "" {
		source = p.SourceEventID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO journal_entries
		(id, entry_number, reference_id, description, entry_date, reversal_of_id, source_event_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		id, entryNumber, p.ReferenceID, p.Description, entryDate.Format("2006-01-02"), reversal, source); err != nil {
		return nil, err
	}
	for _, l := range p.Lines {
		if _, err := tx.Exec(ctx, `INSERT INTO journal_lines
			(id, journal_entry_id, account_code, debit, credit) VALUES ($1,$2,$3,$4,$5)`,
			uuid.NewString(), id, l.AccountCode, l.Debit, l.Credit); err != nil {
			return nil, err
		}
	}
	debit, credit := totals(p.Lines)
	return &Journal{
		ID: id, EntryNumber: entryNumber, ReferenceID: p.ReferenceID, Description: p.Description,
		EntryDate: entryDate.Format("2006-01-02"), ReversalOfID: p.ReversalOfID, SourceEventID: p.SourceEventID,
		CreatedAt: time.Now().UTC(), Lines: p.Lines, TotalDebit: debit, TotalCredit: credit,
	}, nil
}

func nextEntryNumber(ctx context.Context, q querier, dateKey string) (string, error) {
	if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "kasa:journal:"+dateKey); err != nil {
		return "", err
	}
	var count int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE entry_number LIKE $1`, "JE-"+dateKey+"-%").Scan(&count); err != nil {
		return "", err
	}
	return fmt.Sprintf("JE-%s-%04d", dateKey, count+1), nil
}

func scanJournalEntry(row pgx.Row) (*Journal, error) {
	var j Journal
	var entryDate time.Time
	var reversal, source pgtype.Text
	if err := row.Scan(&j.ID, &j.EntryNumber, &j.ReferenceID, &j.Description, &entryDate, &reversal, &source, &j.CreatedAt); err != nil {
		return nil, err
	}
	j.EntryDate = entryDate.Format("2006-01-02")
	if reversal.Valid {
		j.ReversalOfID = reversal.String
	}
	if source.Valid {
		j.SourceEventID = source.String
	}
	j.Lines = []Line{}
	return &j, nil
}

const journalSelect = `SELECT id::text, entry_number, reference_id, description, entry_date,
	reversal_of_id::text, source_event_id::text, created_at FROM journal_entries`

func (s *Service) loadJournal(ctx context.Context, q querier, id string) (*Journal, error) {
	j, err := scanJournalEntry(q.QueryRow(ctx, journalSelect+` WHERE id = $1`, id))
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT account_code, debit, credit FROM journal_lines
		WHERE journal_entry_id = $1 ORDER BY account_code`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l Line
		if err := rows.Scan(&l.AccountCode, &l.Debit, &l.Credit); err != nil {
			return nil, err
		}
		j.Lines = append(j.Lines, l)
		j.TotalDebit += l.Debit
		j.TotalCredit += l.Credit
	}
	return j, rows.Err()
}

// listJournals returns entries (newest first) with their lines grouped in Go.
func (s *Service) listJournals(ctx context.Context, reference string, limit int) ([]Journal, error) {
	rows, err := s.pool.Query(ctx, `WITH picked AS (
			SELECT * FROM journal_entries
			WHERE ($1 = '' OR reference_id = $1)
			ORDER BY entry_date DESC, created_at DESC
			LIMIT $2
		)
		SELECT p.id::text, p.entry_number, p.reference_id, p.description, p.entry_date,
			p.reversal_of_id::text, p.source_event_id::text, p.created_at,
			l.account_code, l.debit, l.credit
		FROM picked p JOIN journal_lines l ON l.journal_entry_id = p.id
		ORDER BY p.entry_date DESC, p.created_at DESC, l.account_code`, reference, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := map[string]*Journal{}
	order := []string{}
	for rows.Next() {
		var j Journal
		var entryDate time.Time
		var reversal, source pgtype.Text
		var l Line
		if err := rows.Scan(&j.ID, &j.EntryNumber, &j.ReferenceID, &j.Description, &entryDate,
			&reversal, &source, &j.CreatedAt, &l.AccountCode, &l.Debit, &l.Credit); err != nil {
			return nil, err
		}
		existing, ok := byID[j.ID]
		if !ok {
			j.EntryDate = entryDate.Format("2006-01-02")
			if reversal.Valid {
				j.ReversalOfID = reversal.String
			}
			if source.Valid {
				j.SourceEventID = source.String
			}
			j.Lines = []Line{}
			existing = &j
			byID[j.ID] = existing
			order = append(order, j.ID)
		}
		existing.Lines = append(existing.Lines, l)
		existing.TotalDebit += l.Debit
		existing.TotalCredit += l.Credit
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Journal, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].EntryDate >= out[j].EntryDate })
	return out, nil
}
