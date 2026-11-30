package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/adit-wr/management-cashier/services/pos-service/internal/middleware"
)

type Shift struct {
	ID           string     `json:"id"`
	OutletID     string     `json:"outlet_id"`
	Cashier      string     `json:"cashier"`
	OpeningCash  int64      `json:"opening_cash"`
	CountedCash  *int64     `json:"counted_cash"`
	ExpectedCash *int64     `json:"expected_cash"`
	Variance     *int64     `json:"variance"`
	Status       string     `json:"status"`
	OpenedAt     time.Time  `json:"opened_at"`
	ClosedAt     *time.Time `json:"closed_at,omitempty"`
	Note         string     `json:"note"`
}

func scanShift(row pgx.Row) (*Shift, error) {
	var s Shift
	var counted, expected, variance pgtype.Int8
	var closed pgtype.Timestamptz
	err := row.Scan(&s.ID, &s.OutletID, &s.Cashier, &s.OpeningCash, &counted, &expected, &variance,
		&s.Status, &s.OpenedAt, &closed, &s.Note)
	if err != nil {
		return nil, err
	}
	if counted.Valid {
		v := counted.Int64
		s.CountedCash = &v
	}
	if expected.Valid {
		v := expected.Int64
		s.ExpectedCash = &v
	}
	if variance.Valid {
		v := variance.Int64
		s.Variance = &v
	}
	if closed.Valid {
		v := closed.Time
		s.ClosedAt = &v
	}
	return &s, nil
}

const shiftColumns = `id::text, outlet_id, cashier, opening_cash, counted_cash, expected_cash,
	variance, status, opened_at, closed_at, note`

func (s *Service) currentShift(w http.ResponseWriter, r *http.Request) {
	outlet := r.URL.Query().Get("outlet_id")
	if outlet == "" {
		outlet = s.cfg.DemoOutletID
	}
	shift, err := scanShift(s.pool.QueryRow(r.Context(), `SELECT `+shiftColumns+`
		FROM shifts WHERE outlet_id = $1 AND status = 'OPEN'`, outlet))
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusOK, map[string]any{"shift": nil, "outlet_id": outlet})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load shift")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"shift": shift, "outlet_id": outlet})
}

func (s *Service) listShifts(w http.ResponseWriter, r *http.Request) {
	outlet := r.URL.Query().Get("outlet_id")
	limit := parseInt(r.URL.Query().Get("limit"), 20)
	if limit < 1 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(r.Context(), `SELECT `+shiftColumns+`
		FROM shifts WHERE ($1 = '' OR outlet_id = $1) ORDER BY opened_at DESC LIMIT $2`, outlet, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load shifts")
		return
	}
	defer rows.Close()
	out := []Shift{}
	for rows.Next() {
		sh, err := scanShift(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read shifts")
			return
		}
		out = append(out, *sh)
	}
	writeJSON(w, http.StatusOK, map[string]any{"shifts": out})
}

func (s *Service) openShift(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OutletID    string `json:"outlet_id"`
		OpeningCash int64  `json:"opening_cash"`
		Cashier     string `json:"cashier"`
		Note        string `json:"note"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if body.OutletID == "" {
		body.OutletID = s.cfg.DemoOutletID
	}
	if body.OpeningCash < 0 {
		writeError(w, http.StatusBadRequest, "opening_cash must be non-negative")
		return
	}
	cashier := strings.TrimSpace(body.Cashier)
	if cashier == "" {
		if claims := middleware.ClaimsFrom(r.Context()); claims != nil {
			cashier = claims.Name
		}
	}
	if cashier == "" {
		cashier = "Cashier"
	}
	id := uuid.NewString()
	shift, err := scanShift(s.pool.QueryRow(r.Context(), `INSERT INTO shifts
		(id, outlet_id, cashier, opening_cash, status, opened_at, note)
		VALUES ($1,$2,$3,$4,'OPEN',now(),$5) RETURNING `+shiftColumns,
		id, body.OutletID, cashier, body.OpeningCash, body.Note))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "a shift is already open for this outlet")
			return
		}
		s.log.Error("open_shift_failed", "error", err)
		writeError(w, http.StatusInternalServerError, "cannot open shift")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"shift": shift})
}

func (s *Service) closeShift(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ShiftID     string `json:"shift_id"`
		CountedCash int64  `json:"counted_cash"`
		Note        string `json:"note"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if _, err := uuid.Parse(body.ShiftID); err != nil {
		writeError(w, http.StatusBadRequest, "shift_id must be a uuid")
		return
	}
	if body.CountedCash < 0 {
		writeError(w, http.StatusBadRequest, "counted_cash must be non-negative")
		return
	}
	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot start transaction")
		return
	}
	defer tx.Rollback(ctx)

	var opening int64
	var status string
	if err := tx.QueryRow(ctx, `SELECT opening_cash, status FROM shifts WHERE id = $1 FOR UPDATE`, body.ShiftID).
		Scan(&opening, &status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "shift not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "cannot lock shift")
		return
	}
	if status != "OPEN" {
		writeError(w, http.StatusConflict, "shift is already closed")
		return
	}
	var cashSales int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(total_amount),0) FROM transactions
		WHERE shift_id = $1 AND payment_method = 'CASH' AND status = 'COMPLETED'`, body.ShiftID).Scan(&cashSales); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot sum shift cash")
		return
	}
	expected := opening + cashSales
	variance := body.CountedCash - expected
	shift, err := scanShift(tx.QueryRow(ctx, `UPDATE shifts SET status = 'CLOSED', counted_cash = $2,
		expected_cash = $3, variance = $4, closed_at = now(), note = CASE WHEN $5 = '' THEN note ELSE $5 END
		WHERE id = $1 RETURNING `+shiftColumns, body.ShiftID, body.CountedCash, expected, variance, body.Note))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot close shift")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot commit shift")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"shift": shift})
}

func (s *Service) shiftCashTotal(ctx context.Context, shiftID string) (int64, error) {
	var total int64
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(SUM(total_amount),0) FROM transactions
		WHERE shift_id = $1 AND payment_method = 'CASH' AND status = 'COMPLETED'`, shiftID).Scan(&total)
	return total, err
}
