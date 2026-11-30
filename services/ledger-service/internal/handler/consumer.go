package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/adit-wr/management-cashier/services/ledger-service/internal/broker"
)

type Trace struct {
	EventID         string          `json:"event_id"`
	TraceID         string          `json:"trace_id"`
	EventType       string          `json:"event_type"`
	ConsumerService string          `json:"consumer_service"`
	Status          string          `json:"status"`
	LatencyMS       int64           `json:"latency_ms"`
	ErrorMessage    string          `json:"error_message,omitempty"`
	Payload         json.RawMessage `json:"payload"`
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
	if s.chaosActive(ctx) {
		s.emitTrace(evt, "FAILED", time.Since(start).Milliseconds(), "chaos switch enabled: ledger-service down")
		return errors.New("chaos switch enabled: ledger-service down")
	}
	var err error
	switch evt.EventType {
	case "TransactionCompleted":
		err = s.postSale(ctx, evt)
	case "TransactionVoided":
		err = s.postVoid(ctx, evt)
	default:
		err = fmt.Errorf("unsupported event type %q", evt.EventType)
	}
	if err != nil {
		s.emitTrace(evt, "FAILED", time.Since(start).Milliseconds(), err.Error())
		return err
	}
	s.emitTrace(evt, "PROCESSED", time.Since(start).Milliseconds(), "")
	return nil
}

func parseSalePayload(raw json.RawMessage) (*salePayload, error) {
	var p salePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("decode payload: %w", err)
	}
	if _, err := uuid.Parse(p.TransactionID); err != nil {
		return nil, errors.New("payload transaction_id must be a uuid")
	}
	if p.Subtotal < 0 || p.Discount < 0 || p.Tax < 0 || p.TotalAmount < 0 || p.EstimatedCOGS < 0 {
		return nil, errors.New("payload amounts must be non-negative")
	}
	return &p, nil
}

func (s *Service) postSale(ctx context.Context, evt broker.Event) error {
	p, err := parseSalePayload(evt.Payload)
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
	lines := buildSaleLines(*p)
	if len(lines) == 0 {
		// A fully zero-value sale has no accounting effect.
		return tx.Commit(ctx)
	}
	_, err = s.postJournal(ctx, tx, PostParams{
		ReferenceID:   p.TransactionID,
		Description:   "Sale " + p.ReceiptNumber,
		EntryDate:     eventDate(evt.OccurredAt),
		SourceEventID: evt.EventID,
		Lines:         lines,
	})
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) postVoid(ctx context.Context, evt broker.Event) error {
	p, err := parseSalePayload(evt.Payload)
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

	var originalID, entryNumber string
	err = tx.QueryRow(ctx, `SELECT id::text, entry_number FROM journal_entries
		WHERE reference_id = $1 AND reversal_of_id IS NULL ORDER BY created_at LIMIT 1`, p.TransactionID).
		Scan(&originalID, &entryNumber)
	if errors.Is(err, pgx.ErrNoRows) {
		// No posted sale (for example a void that raced ahead); nothing to reverse.
		return tx.Commit(ctx)
	}
	if err != nil {
		return err
	}

	original, err := s.loadJournal(ctx, tx, originalID)
	if err != nil {
		return err
	}
	description := "Reversal of " + entryNumber
	if p.VoidReason != "" {
		description += ": " + p.VoidReason
	}
	_, err = s.postJournal(ctx, tx, PostParams{
		ReferenceID:   p.TransactionID,
		Description:   description,
		EntryDate:     eventDate(evt.OccurredAt),
		ReversalOfID:  originalID,
		SourceEventID: evt.EventID,
		Lines:         reverseLines(original.Lines),
	})
	if err != nil {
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

func eventDate(occurredAt string) time.Time {
	if t, err := time.Parse(time.RFC3339, occurredAt); err == nil {
		return t.In(jakartaLocation())
	}
	return jakartaNow()
}

func (s *Service) emitTrace(evt broker.Event, status string, latencyMS int64, errMessage string) {
	payload, _ := json.Marshal(Trace{
		EventID:         evt.EventID,
		TraceID:         evt.TraceID,
		EventType:       evt.EventType,
		ConsumerService: "ledger-service",
		Status:          status,
		LatencyMS:       latencyMS,
		ErrorMessage:    errMessage,
		Payload:         evt.Payload,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.ReportingServiceURL+"/api/v1/internal/traces", bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Secret", s.cfg.InternalSecret)
	req.Header.Set("X-Trace-Id", evt.TraceID)
	resp, err := s.http.Do(req)
	if err != nil {
		s.log.Warn("trace_emit_failed", "error", err, "trace_id", evt.TraceID)
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
}
