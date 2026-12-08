package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/adit-wr/management-cashier/services/pos-service/internal/broker"
	"github.com/adit-wr/management-cashier/services/pos-service/internal/middleware"
)

var (
	errInvalidRequest = errors.New("invalid request")
	errInProgress     = errors.New("duplicate request in progress")
)

type CheckoutItem struct {
	MenuID string `json:"menu_id"`
	Qty    int    `json:"qty"`
}

type CheckoutRequest struct {
	ClientTxID    string         `json:"client_tx_id"`
	OutletID      string         `json:"outlet_id"`
	ShiftID       string         `json:"shift_id"`
	PaymentMethod string         `json:"payment_method"`
	Items         []CheckoutItem `json:"items"`
	Discount      int64          `json:"discount"`
	Tax           int64          `json:"tax"`
	Cashier       string         `json:"cashier"`
}

type TransactionItem struct {
	MenuID    string `json:"menu_id"`
	MenuName  string `json:"menu_name"`
	Qty       int    `json:"qty"`
	UnitPrice int64  `json:"unit_price"`
	UnitCOGS  int64  `json:"unit_cogs_snapshot"`
	LineTotal int64  `json:"line_total"`
}

type Transaction struct {
	ID            string            `json:"id"`
	ClientTxID    string            `json:"client_tx_id"`
	ReceiptNumber string            `json:"receipt_number"`
	OutletID      string            `json:"outlet_id"`
	ShiftID       string            `json:"shift_id,omitempty"`
	Cashier       string            `json:"cashier"`
	PaymentMethod string            `json:"payment_method"`
	Subtotal      int64             `json:"subtotal"`
	Discount      int64             `json:"discount"`
	Tax           int64             `json:"tax"`
	TotalAmount   int64             `json:"total_amount"`
	EstimatedCOGS int64             `json:"estimated_cogs"`
	Status        string            `json:"status"`
	TraceID       string            `json:"trace_id"`
	CreatedAt     time.Time         `json:"created_at"`
	VoidedAt      *time.Time        `json:"voided_at,omitempty"`
	VoidReason    string            `json:"void_reason,omitempty"`
	Items         []TransactionItem `json:"items,omitempty"`
}

type eventItem struct {
	MenuID    string `json:"menu_id"`
	MenuName  string `json:"menu_name"`
	Qty       int    `json:"qty"`
	UnitPrice int64  `json:"unit_price"`
	UnitCOGS  int64  `json:"unit_cogs_snapshot"`
}

type eventPayload struct {
	TransactionID string      `json:"transaction_id"`
	ClientTxID    string      `json:"client_tx_id"`
	ReceiptNumber string      `json:"receipt_number"`
	OutletID      string      `json:"outlet_id"`
	PaymentMethod string      `json:"payment_method"`
	Subtotal      int64       `json:"subtotal"`
	Discount      int64       `json:"discount"`
	Tax           int64       `json:"tax"`
	TotalAmount   int64       `json:"total_amount"`
	EstimatedCOGS int64       `json:"estimated_cogs"`
	Items         []eventItem `json:"items"`
	VoidReason    string      `json:"void_reason,omitempty"`
	VoidedAt      string      `json:"voided_at,omitempty"`
}

func (s *Service) checkout(w http.ResponseWriter, r *http.Request) {
	var req CheckoutRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	tx, idempotent, err := s.processCheckout(r.Context(), req, middleware.TraceFrom(r.Context()))
	if err != nil {
		switch {
		case errors.Is(err, errInvalidRequest):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, errInProgress):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, pgx.ErrNoRows):
			writeError(w, http.StatusNotFound, "outlet or menu item not found")
		default:
			s.log.Error("checkout_failed", "error", err, "trace_id", middleware.TraceFrom(r.Context()))
			writeError(w, http.StatusInternalServerError, "checkout failed")
		}
		return
	}
	status := http.StatusCreated
	if idempotent {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{"transaction": tx, "idempotent": idempotent, "trace_id": tx.TraceID})
}

func (s *Service) processCheckout(ctx context.Context, req CheckoutRequest, traceID string) (*Transaction, bool, error) {
	if err := validateCheckout(req); err != nil {
		return nil, false, err
	}
	if traceID == "" {
		traceID = uuid.NewString()
	}
	// Fast duplicate path: the client retried after a successful commit.
	if existing, err := s.loadByClientTx(ctx, req.ClientTxID); err == nil {
		return existing, true, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, false, err
	}

	idemKey := "idem:tx:" + req.ClientTxID
	claimed, err := s.rdb.SetNX(ctx, idemKey, "in_progress", 24*time.Hour)
	if err != nil {
		s.log.Warn("idempotency_redis_unavailable", "error", err)
	} else if !claimed {
		if existing, err := s.loadByClientTx(ctx, req.ClientTxID); err == nil {
			return existing, true, nil
		}
		return nil, false, errInProgress
	}

	lines, subtotal, cogs, err := s.priceCart(ctx, req.OutletID, req.Items)
	if err != nil {
		_ = s.rdb.Del(ctx, idemKey)
		return nil, false, err
	}
	total, err := computeTotal(subtotal, req.Discount, req.Tax)
	if err != nil {
		_ = s.rdb.Del(ctx, idemKey)
		return nil, false, err
	}

	now := jakartaNow()
	txID := uuid.NewString()

	cashier := strings.TrimSpace(req.Cashier)
	if cashier == "" {
		if claims := middleware.ClaimsFrom(ctx); claims != nil {
			cashier = claims.Name
		}
	}
	if cashier == "" {
		cashier = "Cashier"
	}

	var outboxID string
	var shiftID any
	if req.ShiftID != "" {
		shiftID = req.ShiftID
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		_ = s.rdb.Del(ctx, idemKey)
		return nil, false, err
	}
	defer tx.Rollback(ctx)

	receipt, err := s.nextReceiptNumber(ctx, tx, now.Format("20060102"))
	if err != nil {
		_ = s.rdb.Del(ctx, idemKey)
		return nil, false, err
	}

	payload := eventPayload{
		TransactionID: txID,
		ClientTxID:    req.ClientTxID,
		ReceiptNumber: receipt,
		OutletID:      req.OutletID,
		PaymentMethod: req.PaymentMethod,
		Subtotal:      subtotal,
		Discount:      req.Discount,
		Tax:           req.Tax,
		TotalAmount:   total,
		EstimatedCOGS: cogs,
		Items:         make([]eventItem, 0, len(lines)),
	}
	for _, l := range lines {
		payload.Items = append(payload.Items, eventItem{
			MenuID: l.MenuID, MenuName: l.MenuName, Qty: l.Qty, UnitPrice: l.UnitPrice, UnitCOGS: l.UnitCOGS,
		})
	}
	rawPayload, _ := json.Marshal(payload)
	evt := broker.Event{
		EventID:    uuid.NewString(),
		TraceID:    traceID,
		EventType:  "TransactionCompleted",
		OccurredAt: time.Now().UTC().Format(time.RFC3339),
		OutletID:   req.OutletID,
		Payload:    rawPayload,
	}

	if _, err := tx.Exec(ctx, `INSERT INTO transactions
		(id, client_tx_id, receipt_number, outlet_id, shift_id, cashier, payment_method,
		 subtotal, discount, tax, total_amount, estimated_cogs, status, trace_id, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'COMPLETED',$13,$14)`,
		txID, req.ClientTxID, receipt, req.OutletID, shiftID, cashier, req.PaymentMethod,
		subtotal, req.Discount, req.Tax, total, cogs, traceID, now); err != nil {
		_ = tx.Rollback(ctx)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if existing, loadErr := s.loadByClientTx(ctx, req.ClientTxID); loadErr == nil {
				return existing, true, nil
			}
		}
		_ = s.rdb.Del(ctx, idemKey)
		return nil, false, err
	}
	for _, l := range lines {
		if _, err := tx.Exec(ctx, `INSERT INTO transaction_items
			(id, transaction_id, menu_id, menu_name, qty, unit_price, unit_cogs_snapshot, line_total)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			uuid.NewString(), txID, l.MenuID, l.MenuName, l.Qty, l.UnitPrice, l.UnitCOGS, l.LineTotal); err != nil {
			_ = s.rdb.Del(ctx, idemKey)
			return nil, false, err
		}
	}
	outboxID, err = s.enqueueEvent(ctx, tx, evt)
	if err != nil {
		_ = s.rdb.Del(ctx, idemKey)
		return nil, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		_ = s.rdb.Del(ctx, idemKey)
		return nil, false, err
	}

	_ = s.rdb.Set(ctx, idemKey, txID, 24*time.Hour)
	s.dispatchEvent(outboxID, evt)

	created := &Transaction{
		ID: txID, ClientTxID: req.ClientTxID, ReceiptNumber: receipt, OutletID: req.OutletID,
		ShiftID: req.ShiftID, Cashier: cashier, PaymentMethod: req.PaymentMethod,
		Subtotal: subtotal, Discount: req.Discount, Tax: req.Tax, TotalAmount: total,
		EstimatedCOGS: cogs, Status: "COMPLETED", TraceID: traceID, CreatedAt: now,
	}
	for _, l := range lines {
		created.Items = append(created.Items, TransactionItem{
			MenuID: l.MenuID, MenuName: l.MenuName, Qty: l.Qty, UnitPrice: l.UnitPrice,
			UnitCOGS: l.UnitCOGS, LineTotal: l.LineTotal,
		})
	}
	return created, false, nil
}

type pricedLine struct {
	MenuID    string
	MenuName  string
	Qty       int
	UnitPrice int64
	UnitCOGS  int64
	LineTotal int64
}

func validateCheckout(req CheckoutRequest) error {
	if _, err := uuid.Parse(req.ClientTxID); err != nil {
		return fmt.Errorf("%w: client_tx_id must be a uuid", errInvalidRequest)
	}
	if strings.TrimSpace(req.OutletID) == "" {
		return fmt.Errorf("%w: outlet_id is required", errInvalidRequest)
	}
	switch req.PaymentMethod {
	case "CASH", "QRIS":
	default:
		return fmt.Errorf("%w: payment_method must be CASH or QRIS", errInvalidRequest)
	}
	if len(req.Items) == 0 {
		return fmt.Errorf("%w: at least one item is required", errInvalidRequest)
	}
	if len(req.Items) > 100 {
		return fmt.Errorf("%w: too many line items", errInvalidRequest)
	}
	if req.Discount < 0 || req.Tax < 0 {
		return fmt.Errorf("%w: discount and tax must be non-negative", errInvalidRequest)
	}
	for _, it := range req.Items {
		if strings.TrimSpace(it.MenuID) == "" {
			return fmt.Errorf("%w: menu_id is required", errInvalidRequest)
		}
		if it.Qty < 1 || it.Qty > 999 {
			return fmt.Errorf("%w: qty must be between 1 and 999", errInvalidRequest)
		}
	}
	return nil
}

// computeTotal is the single money authority for a sale: whole rupiah only.
func computeTotal(subtotal, discount, tax int64) (int64, error) {
	if subtotal < 0 || discount < 0 || tax < 0 {
		return 0, fmt.Errorf("%w: amounts must be non-negative", errInvalidRequest)
	}
	if discount > subtotal {
		return 0, fmt.Errorf("%w: discount exceeds subtotal", errInvalidRequest)
	}
	return subtotal - discount + tax, nil
}

// priceCart merges duplicate menu ids, prices authoritatively from the
// catalogue cache and returns subtotal + estimated COGS in whole rupiah.
func (s *Service) priceCart(ctx context.Context, outletID string, items []CheckoutItem) ([]pricedLine, int64, int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name, price, unit_cogs_snapshot
		FROM menu_items WHERE outlet_id = $1 AND active = true`, outletID)
	if err != nil {
		return nil, 0, 0, err
	}
	defer rows.Close()

	type cached struct {
		name  string
		price int64
		cogs  int64
	}
	menu := map[string]cached{}
	for rows.Next() {
		var id string
		var c cached
		if err := rows.Scan(&id, &c.name, &c.price, &c.cogs); err != nil {
			return nil, 0, 0, err
		}
		menu[id] = c
	}
	if err := rows.Err(); err != nil {
		return nil, 0, 0, err
	}
	if len(menu) == 0 {
		return nil, 0, 0, fmt.Errorf("%w: outlet has no active menu", errInvalidRequest)
	}

	merged := map[string]int{}
	for _, it := range items {
		merged[it.MenuID] += it.Qty
	}
	ids := make([]string, 0, len(merged))
	for id := range merged {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	lines := make([]pricedLine, 0, len(ids))
	var subtotal, cogs int64
	for _, id := range ids {
		m, ok := menu[id]
		if !ok {
			return nil, 0, 0, fmt.Errorf("%w: menu item %s is not available at this outlet", errInvalidRequest, id)
		}
		qty := merged[id]
		lines = append(lines, pricedLine{
			MenuID: id, MenuName: m.name, Qty: qty, UnitPrice: m.price, UnitCOGS: m.cogs,
			LineTotal: m.price * int64(qty),
		})
		subtotal += m.price * int64(qty)
		cogs += m.cogs * int64(qty)
	}
	return lines, subtotal, cogs, nil
}

func (s *Service) nextReceiptNumber(ctx context.Context, q querier, date string) (string, error) {
	if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "kasa:receipt:"+date); err != nil {
		return "", err
	}
	var count int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM transactions WHERE receipt_number LIKE $1`, "KS-"+date+"-%").Scan(&count); err != nil {
		return "", err
	}
	return fmt.Sprintf("KS-%s-%04d", date, count+1), nil
}

func (s *Service) enqueueEvent(ctx context.Context, q querier, evt broker.Event) (string, error) {
	payload, err := json.Marshal(evt)
	if err != nil {
		return "", err
	}
	id := uuid.NewString()
	_, err = q.Exec(ctx, `INSERT INTO outbox_events (id, event_id, event_type, trace_id, payload, status)
		VALUES ($1,$2,$3,$4,$5,'PENDING')`, id, evt.EventID, evt.EventType, evt.TraceID, string(payload))
	return id, err
}

func (s *Service) dispatchEvent(outboxID string, evt broker.Event) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.pub.Publish(ctx, evt); err != nil {
		s.log.Warn("outbox_publish_failed", "event_id", evt.EventID, "error", err)
		_, _ = s.pool.Exec(ctx, `UPDATE outbox_events SET status = 'FAILED', retry_count = retry_count + 1, last_error = $2 WHERE id = $1`,
			outboxID, truncate(err.Error(), 500))
		return
	}
	_, _ = s.pool.Exec(ctx, `UPDATE outbox_events SET status = 'PUBLISHED', published_at = now(), last_error = '' WHERE id = $1`, outboxID)
}

func truncate(v string, n int) string {
	if len(v) <= n {
		return v
	}
	return v[:n]
}

func (s *Service) loadByClientTx(ctx context.Context, clientTxID string) (*Transaction, error) {
	return s.loadTransaction(ctx, s.pool, `client_tx_id = $1`, clientTxID)
}

func (s *Service) loadTransaction(ctx context.Context, q querier, where string, arg any) (*Transaction, error) {
	var t Transaction
	var shiftID string
	var voidedAt pgtype.Timestamptz
	err := q.QueryRow(ctx, `SELECT id::text, client_tx_id::text, receipt_number, outlet_id,
		COALESCE(shift_id::text,''), cashier, payment_method, subtotal, discount, tax, total_amount,
		estimated_cogs, status, trace_id::text, created_at, voided_at, void_reason
		FROM transactions WHERE `+where, arg).Scan(
		&t.ID, &t.ClientTxID, &t.ReceiptNumber, &t.OutletID, &shiftID, &t.Cashier,
		&t.PaymentMethod, &t.Subtotal, &t.Discount, &t.Tax, &t.TotalAmount,
		&t.EstimatedCOGS, &t.Status, &t.TraceID, &t.CreatedAt, &voidedAt, &t.VoidReason)
	if err != nil {
		return nil, err
	}
	t.ShiftID = shiftID
	if voidedAt.Valid {
		v := voidedAt.Time
		t.VoidedAt = &v
	}
	items, err := s.loadItems(ctx, q, t.ID)
	if err != nil {
		return nil, err
	}
	t.Items = items
	return &t, nil
}

func (s *Service) loadItems(ctx context.Context, q querier, txID string) ([]TransactionItem, error) {
	rows, err := q.Query(ctx, `SELECT menu_id, menu_name, qty, unit_price, unit_cogs_snapshot, line_total
		FROM transaction_items WHERE transaction_id = $1 ORDER BY menu_id`, txID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []TransactionItem{}
	for rows.Next() {
		var it TransactionItem
		if err := rows.Scan(&it.MenuID, &it.MenuName, &it.Qty, &it.UnitPrice, &it.UnitCOGS, &it.LineTotal); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

func (s *Service) getTransaction(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, http.StatusBadRequest, "invalid transaction id")
		return
	}
	t, err := s.loadTransaction(r.Context(), s.pool, `id = $1`, id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "transaction not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load transaction")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"transaction": t})
}

func (s *Service) listTransactions(w http.ResponseWriter, r *http.Request) {
	outlet := r.URL.Query().Get("outlet_id")
	limit := parseInt(r.URL.Query().Get("limit"), 50)
	if limit < 1 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(r.Context(), `SELECT id::text, client_tx_id::text, receipt_number, outlet_id,
		COALESCE(shift_id::text,''), cashier, payment_method, subtotal, discount, tax, total_amount,
		estimated_cogs, status, trace_id::text, created_at, voided_at, void_reason
		FROM transactions WHERE ($1 = '' OR outlet_id = $1) ORDER BY created_at DESC LIMIT $2`, outlet, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load transactions")
		return
	}
	defer rows.Close()
	out := []Transaction{}
	for rows.Next() {
		var t Transaction
		var shiftID string
		var voidedAt pgtype.Timestamptz
		if err := rows.Scan(&t.ID, &t.ClientTxID, &t.ReceiptNumber, &t.OutletID, &shiftID, &t.Cashier,
			&t.PaymentMethod, &t.Subtotal, &t.Discount, &t.Tax, &t.TotalAmount, &t.EstimatedCOGS,
			&t.Status, &t.TraceID, &t.CreatedAt, &voidedAt, &t.VoidReason); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read transactions")
			return
		}
		t.ShiftID = shiftID
		if voidedAt.Valid {
			v := voidedAt.Time
			t.VoidedAt = &v
		}
		out = append(out, t)
	}
	writeJSON(w, http.StatusOK, map[string]any{"transactions": out})
}

func (s *Service) voidTransaction(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, http.StatusBadRequest, "invalid transaction id")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	_ = decodeJSON(r, &body)

	ctx := r.Context()
	traceID := middleware.TraceFrom(ctx)
	if traceID == "" {
		traceID = uuid.NewString()
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot start transaction")
		return
	}
	defer tx.Rollback(ctx)

	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM transactions WHERE id = $1 FOR UPDATE`, id).Scan(&status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "transaction not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "cannot lock transaction")
		return
	}
	if status == "VOIDED" {
		t, err := s.loadTransaction(ctx, s.pool, `id = $1`, id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "cannot load transaction")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"transaction": t, "idempotent": true, "trace_id": t.TraceID})
		return
	}

	now := time.Now().UTC()
	if _, err := tx.Exec(ctx, `UPDATE transactions SET status = 'VOIDED', voided_at = $2, void_reason = $3 WHERE id = $1`,
		id, now, body.Reason); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot void transaction")
		return
	}
	t, err := s.loadTransaction(ctx, tx, `id = $1`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load transaction")
		return
	}
	t.Status = "VOIDED"
	t.VoidedAt = &now
	t.VoidReason = body.Reason
	t.TraceID = traceID

	payload := eventPayload{
		TransactionID: t.ID, ClientTxID: t.ClientTxID, ReceiptNumber: t.ReceiptNumber,
		OutletID:      t.OutletID,
		PaymentMethod: t.PaymentMethod, Subtotal: t.Subtotal, Discount: t.Discount, Tax: t.Tax,
		TotalAmount: t.TotalAmount, EstimatedCOGS: t.EstimatedCOGS,
		VoidReason: body.Reason, VoidedAt: now.Format(time.RFC3339),
	}
	for _, it := range t.Items {
		payload.Items = append(payload.Items, eventItem{
			MenuID: it.MenuID, MenuName: it.MenuName, Qty: it.Qty, UnitPrice: it.UnitPrice, UnitCOGS: it.UnitCOGS,
		})
	}
	raw, _ := json.Marshal(payload)
	evt := broker.Event{
		EventID:    uuid.NewString(),
		TraceID:    traceID,
		EventType:  "TransactionVoided",
		OccurredAt: time.Now().UTC().Format(time.RFC3339),
		OutletID:   t.OutletID,
		Payload:    raw,
	}
	outboxID, err := s.enqueueEvent(ctx, tx, evt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot enqueue void event")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot commit void")
		return
	}
	s.dispatchEvent(outboxID, evt)
	writeJSON(w, http.StatusOK, map[string]any{"transaction": t, "idempotent": false, "trace_id": traceID})
}

type SyncItemResult struct {
	ClientTxID    string `json:"client_tx_id"`
	Status        string `json:"status"`
	TransactionID string `json:"transaction_id,omitempty"`
	ReceiptNumber string `json:"receipt_number,omitempty"`
	Error         string `json:"error,omitempty"`
}

func (s *Service) syncBatch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OutletID     string            `json:"outlet_id"`
		ShiftID      string            `json:"shift_id"`
		Transactions []CheckoutRequest `json:"transactions"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if len(body.Transactions) == 0 {
		writeError(w, http.StatusBadRequest, "transactions array is empty")
		return
	}
	if len(body.Transactions) > 200 {
		writeError(w, http.StatusBadRequest, "batch is limited to 200 transactions")
		return
	}
	traceID := middleware.TraceFrom(r.Context())
	results := make([]SyncItemResult, 0, len(body.Transactions))
	for _, req := range body.Transactions {
		if req.OutletID == "" {
			req.OutletID = body.OutletID
		}
		if req.ShiftID == "" {
			req.ShiftID = body.ShiftID
		}
		res := SyncItemResult{ClientTxID: req.ClientTxID}
		tx, idempotent, err := s.processCheckout(r.Context(), req, traceID)
		switch {
		case err != nil:
			res.Status = "FAILED"
			res.Error = err.Error()
		case idempotent:
			res.Status = "DUPLICATE_IGNORED"
			res.TransactionID = tx.ID
			res.ReceiptNumber = tx.ReceiptNumber
		default:
			res.Status = "SYNCED"
			res.TransactionID = tx.ID
			res.ReceiptNumber = tx.ReceiptNumber
		}
		results = append(results, res)
	}
	synced, duplicates, failed := 0, 0, 0
	for _, res := range results {
		switch res.Status {
		case "SYNCED":
			synced++
		case "DUPLICATE_IGNORED":
			duplicates++
		default:
			failed++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results": results, "synced": synced, "duplicates": duplicates, "failed": failed, "trace_id": traceID,
	})
}
