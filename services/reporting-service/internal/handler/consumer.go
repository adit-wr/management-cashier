package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/adit-wr/management-cashier/services/reporting-service/internal/broker"
)

type transactionItem struct {
	MenuID    string `json:"menu_id"`
	MenuName  string `json:"menu_name"`
	Qty       int    `json:"qty"`
	UnitPrice int64  `json:"unit_price"`
	UnitCOGS  int64  `json:"unit_cogs_snapshot"`
}

type transactionPayload struct {
	TransactionID string            `json:"transaction_id"`
	ClientTxID    string            `json:"client_tx_id"`
	ReceiptNumber string            `json:"receipt_number"`
	PaymentMethod string            `json:"payment_method"`
	Subtotal      int64             `json:"subtotal"`
	Discount      int64             `json:"discount"`
	Tax           int64             `json:"tax"`
	TotalAmount   int64             `json:"total_amount"`
	EstimatedCOGS int64             `json:"estimated_cogs"`
	Items         []transactionItem `json:"items"`
}

func (s *Service) handleEventHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "cannot read body")
		return
	}
	evt, err := broker.ParseEvent(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.ProcessEvent(r.Context(), evt); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "accepted", "event_id": evt.EventID, "trace_id": evt.TraceID})
}

func (s *Service) ProcessEvent(ctx context.Context, evt broker.Event) error {
	start := time.Now()
	if s.chaosActive(ctx, "reporting-service") {
		s.recordTrace(ctx, evt, "FAILED", time.Since(start).Milliseconds(), "chaos switch enabled: reporting-service down")
		return errors.New("chaos switch enabled: reporting-service down")
	}
	var err error
	switch evt.EventType {
	case "TransactionCompleted":
		err = s.projectCompleted(ctx, evt)
	case "TransactionVoided":
		err = s.projectVoided(ctx, evt)
	default:
		err = fmt.Errorf("unsupported event type %q", evt.EventType)
	}
	if err != nil {
		s.recordTrace(ctx, evt, "FAILED", time.Since(start).Milliseconds(), err.Error())
		return err
	}
	s.recordTrace(ctx, evt, "PROCESSED", time.Since(start).Milliseconds(), "")
	return nil
}

func parseTransactionPayload(raw json.RawMessage) (*transactionPayload, error) {
	var p transactionPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("decode payload: %w", err)
	}
	if _, err := uuid.Parse(p.TransactionID); err != nil {
		return nil, errors.New("payload transaction_id must be a uuid")
	}
	if len(p.Items) == 0 {
		return nil, errors.New("payload items are required")
	}
	if p.Subtotal < 0 || p.Discount < 0 || p.TotalAmount < 0 || p.EstimatedCOGS < 0 {
		return nil, errors.New("payload amounts must be non-negative")
	}
	if p.Discount > p.Subtotal {
		return nil, errors.New("payload discount exceeds subtotal")
	}
	return &p, nil
}

// netRevenue is the revenue the business keeps: subtotal less discounts. Tax
// collected on behalf of the state is a liability, not revenue.
func netRevenue(p transactionPayload) int64 {
	return p.Subtotal - p.Discount
}

func (s *Service) projectCompleted(ctx context.Context, evt broker.Event) error {
	p, err := parseTransactionPayload(evt.Payload)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	duplicate, err := claimEvent(ctx, tx, evt)
	if err != nil || duplicate {
		return err
	}
	summaryDate := eventDate(evt.OccurredAt).Format("2006-01-02")
	tag, err := tx.Exec(ctx, `INSERT INTO projected_transactions (transaction_id, outlet_id, summary_date)
		VALUES ($1,$2,$3) ON CONFLICT (transaction_id) DO NOTHING`, p.TransactionID, evt.OutletID, summaryDate)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return tx.Commit(ctx)
	}

	if _, err := tx.Exec(ctx, `INSERT INTO daily_sales_summary
		(summary_date, outlet_id, tx_count, gross_revenue, net_revenue, total_cogs, gross_profit)
		VALUES ($1,$2,1,$3,$4,$5,($4::bigint - $5::bigint))
		ON CONFLICT (summary_date, outlet_id) DO UPDATE SET
			tx_count = daily_sales_summary.tx_count + 1,
			gross_revenue = daily_sales_summary.gross_revenue + EXCLUDED.gross_revenue,
			net_revenue = daily_sales_summary.net_revenue + EXCLUDED.net_revenue,
			total_cogs = daily_sales_summary.total_cogs + EXCLUDED.total_cogs,
			gross_profit = daily_sales_summary.gross_profit + EXCLUDED.gross_profit,
			updated_at = now()`,
		summaryDate, evt.OutletID, p.Subtotal, netRevenue(*p), p.EstimatedCOGS); err != nil {
		return err
	}
	for _, item := range p.Items {
		if _, err := tx.Exec(ctx, `INSERT INTO menu_performance (menu_id, menu_name, qty_sold, revenue, cogs)
			VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (menu_id) DO UPDATE SET
				menu_name = EXCLUDED.menu_name,
				qty_sold = menu_performance.qty_sold + EXCLUDED.qty_sold,
				revenue = menu_performance.revenue + EXCLUDED.revenue,
				cogs = menu_performance.cogs + EXCLUDED.cogs,
				updated_at = now()`,
			item.MenuID, item.MenuName, item.Qty, int64(item.Qty)*item.UnitPrice, int64(item.Qty)*item.UnitCOGS); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Service) projectVoided(ctx context.Context, evt broker.Event) error {
	p, err := parseTransactionPayload(evt.Payload)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	duplicate, err := claimEvent(ctx, tx, evt)
	if err != nil || duplicate {
		return err
	}

	var outletID string
	var summaryDate time.Time
	var voided bool
	err = tx.QueryRow(ctx, `SELECT outlet_id, summary_date, voided FROM projected_transactions
		WHERE transaction_id = $1 FOR UPDATE`, p.TransactionID).Scan(&outletID, &summaryDate, &voided)
	if errors.Is(err, pgx.ErrNoRows) {
		return tx.Commit(ctx)
	}
	if err != nil {
		return err
	}
	if voided {
		return tx.Commit(ctx)
	}

	if _, err := tx.Exec(ctx, `UPDATE daily_sales_summary SET
			tx_count = tx_count - 1,
			gross_revenue = gross_revenue - $3,
			net_revenue = net_revenue - $4,
			total_cogs = total_cogs - $5,
			gross_profit = gross_profit - ($4::bigint - $5::bigint),
			updated_at = now()
		WHERE summary_date = $1 AND outlet_id = $2`,
		summaryDate.Format("2006-01-02"), outletID, p.Subtotal, netRevenue(*p), p.EstimatedCOGS); err != nil {
		return err
	}
	for _, item := range p.Items {
		if _, err := tx.Exec(ctx, `UPDATE menu_performance SET
				qty_sold = qty_sold - $2,
				revenue = revenue - $3,
				cogs = cogs - $4,
				updated_at = now()
			WHERE menu_id = $1`,
			item.MenuID, item.Qty, int64(item.Qty)*item.UnitPrice, int64(item.Qty)*item.UnitCOGS); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE projected_transactions SET voided = true WHERE transaction_id = $1`, p.TransactionID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func claimEvent(ctx context.Context, tx querier, evt broker.Event) (bool, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO processed_events (event_id, event_type) VALUES ($1,$2)
		ON CONFLICT (event_id) DO NOTHING`, evt.EventID, evt.EventType)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 0, nil
}

func (s *Service) recordTrace(ctx context.Context, evt broker.Event, status string, latencyMS int64, errMessage string) {
	_, err := s.pool.Exec(ctx, `INSERT INTO event_traces
		(id, event_id, trace_id, event_type, consumer_service, status, latency_ms, error_message, payload)
		VALUES ($1,$2,$3,$4,'reporting-service',$5,$6,$7,$8)`,
		uuid.NewString(), evt.EventID, evt.TraceID, evt.EventType, status, latencyMS, errMessage, string(evt.Payload))
	if err != nil {
		s.log.Warn("trace_record_failed", "error", err, "trace_id", evt.TraceID)
	}
}

func eventDate(occurredAt string) time.Time {
	if t, err := time.Parse(time.RFC3339, occurredAt); err == nil {
		return t.In(jakartaLocation())
	}
	return jakartaNow()
}
