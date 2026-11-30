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

	"github.com/adit-wr/management-cashier/services/inventory-service/internal/broker"
)

type transactionPayload struct {
	TransactionID string `json:"transaction_id"`
	Items         []struct {
		MenuID string `json:"menu_id"`
		Qty    int    `json:"qty"`
	} `json:"items"`
}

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

// ProcessEvent is the single idempotent entrypoint for every fan-out delivery
// (QStash, local HTTP, or RabbitMQ).
func (s *Service) ProcessEvent(ctx context.Context, evt broker.Event) error {
	start := time.Now()
	if s.chaosActive(ctx) {
		s.emitTrace(evt, "FAILED", time.Since(start).Milliseconds(), "chaos switch enabled: inventory-service down")
		return errors.New("chaos switch enabled: inventory-service down")
	}

	var err error
	switch evt.EventType {
	case "TransactionCompleted":
		_, err = s.processCompleted(ctx, evt)
	case "TransactionVoided":
		_, err = s.processVoided(ctx, evt)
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

func (s *Service) processCompleted(ctx context.Context, evt broker.Event) (bool, error) {
	payload, err := parseTransactionPayload(evt.Payload)
	if err != nil {
		return false, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	duplicate, err := claimEvent(ctx, tx, evt)
	if err != nil || duplicate {
		return duplicate, err
	}

	for _, item := range payload.Items {
		lines, err := s.recipeLines(ctx, tx, item.MenuID)
		if err != nil {
			return false, err
		}
		for _, line := range lines {
			required := line.qtyRequired * int64(item.Qty)
			if required <= 0 {
				continue
			}
			var balance int64
			if err := tx.QueryRow(ctx, `UPDATE ingredients SET current_stock = current_stock - $2,
				updated_at = now() WHERE id = $1 RETURNING current_stock`, line.ingredientID, required).Scan(&balance); err != nil {
				return false, fmt.Errorf("deduct ingredient %s: %w", line.ingredientID, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO stock_movements
				(id, ingredient_id, movement_type, reference_id, qty_delta, unit_cost, balance_after, note)
				VALUES ($1,$2,'OUT_SALE',$3,$4,$5,$6,$7)`,
				uuid.NewString(), line.ingredientID, payload.TransactionID, -required, line.avgUnitCost, balance,
				"BOM explosion for "+item.MenuID); err != nil {
				return false, err
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return false, nil
}

func (s *Service) processVoided(ctx context.Context, evt broker.Event) (bool, error) {
	payload, err := parseTransactionPayload(evt.Payload)
	if err != nil {
		return false, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	duplicate, err := claimEvent(ctx, tx, evt)
	if err != nil || duplicate {
		return duplicate, err
	}

	// Only restore stock if the original sale was actually deducted. This keeps
	// a void for an unprocessed sale from inflating inventory.
	var saleExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM stock_movements WHERE reference_id = $1 AND movement_type = 'OUT_SALE'
	)`, payload.TransactionID).Scan(&saleExists); err != nil {
		return false, err
	}
	if saleExists {
		for _, item := range payload.Items {
			lines, err := s.recipeLines(ctx, tx, item.MenuID)
			if err != nil {
				return false, err
			}
			for _, line := range lines {
				restored := line.qtyRequired * int64(item.Qty)
				if restored <= 0 {
					continue
				}
				var balance int64
				if err := tx.QueryRow(ctx, `UPDATE ingredients SET current_stock = current_stock + $2,
					updated_at = now() WHERE id = $1 RETURNING current_stock`, line.ingredientID, restored).Scan(&balance); err != nil {
					return false, fmt.Errorf("restore ingredient %s: %w", line.ingredientID, err)
				}
				if _, err := tx.Exec(ctx, `INSERT INTO stock_movements
					(id, ingredient_id, movement_type, reference_id, qty_delta, unit_cost, balance_after, note)
					VALUES ($1,$2,'IN_VOID',$3,$4,$5,$6,$7)`,
					uuid.NewString(), line.ingredientID, payload.TransactionID, restored, line.avgUnitCost, balance,
					"Void restoration for "+item.MenuID); err != nil {
					return false, err
				}
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return false, nil
}

func claimEvent(ctx context.Context, tx querier, evt broker.Event) (bool, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO processed_events (event_id, event_type) VALUES ($1,$2)
		ON CONFLICT (event_id) DO NOTHING`, evt.EventID, evt.EventType)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 0, nil
}

type recipeLine struct {
	ingredientID string
	qtyRequired  int64
	avgUnitCost  int64
}

func (s *Service) recipeLines(ctx context.Context, q querier, menuID string) ([]recipeLine, error) {
	rows, err := q.Query(ctx, `SELECT r.ingredient_id, r.qty_required, i.avg_unit_cost
		FROM recipes r JOIN ingredients i ON i.id = r.ingredient_id
		WHERE r.menu_id = $1 ORDER BY r.ingredient_id`, menuID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lines := []recipeLine{}
	for rows.Next() {
		var l recipeLine
		if err := rows.Scan(&l.ingredientID, &l.qtyRequired, &l.avgUnitCost); err != nil {
			return nil, err
		}
		lines = append(lines, l)
	}
	return lines, rows.Err()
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
	return &p, nil
}

func (s *Service) emitTrace(evt broker.Event, status string, latencyMS int64, errMessage string) {
	payload, _ := json.Marshal(Trace{
		EventID:         evt.EventID,
		TraceID:         evt.TraceID,
		EventType:       evt.EventType,
		ConsumerService: "inventory-service",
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
