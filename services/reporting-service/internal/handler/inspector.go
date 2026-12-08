package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/adit-wr/management-cashier/services/reporting-service/internal/broker"
)

type Trace struct {
	ID              string          `json:"id"`
	EventID         string          `json:"event_id"`
	TraceID         string          `json:"trace_id"`
	EventType       string          `json:"event_type"`
	ConsumerService string          `json:"consumer_service"`
	Status          string          `json:"status"`
	LatencyMS       int64           `json:"latency_ms"`
	ErrorMessage    string          `json:"error_message,omitempty"`
	Payload         json.RawMessage `json:"payload"`
	CreatedAt       time.Time       `json:"created_at"`
}

func (s *Service) ingestTrace(w http.ResponseWriter, r *http.Request) {
	var t Trace
	if err := decodeJSON(r, &t); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if _, err := uuid.Parse(t.EventID); err != nil {
		writeError(w, http.StatusBadRequest, "event_id must be a uuid")
		return
	}
	if _, err := uuid.Parse(t.TraceID); err != nil {
		writeError(w, http.StatusBadRequest, "trace_id must be a uuid")
		return
	}
	switch t.Status {
	case "RECEIVED", "PROCESSED", "FAILED", "REPLAYED":
	default:
		writeError(w, http.StatusBadRequest, "invalid trace status")
		return
	}
	if t.EventType == "" || t.ConsumerService == "" {
		writeError(w, http.StatusBadRequest, "event_type and consumer_service are required")
		return
	}
	if len(t.Payload) == 0 {
		t.Payload = json.RawMessage(`{}`)
	}
	id := uuid.NewString()
	if _, err := s.pool.Exec(r.Context(), `INSERT INTO event_traces
		(id, event_id, trace_id, event_type, consumer_service, status, latency_ms, error_message, payload)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		id, t.EventID, t.TraceID, t.EventType, t.ConsumerService, t.Status, t.LatencyMS, t.ErrorMessage, string(t.Payload)); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot store trace")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (s *Service) listTraces(w http.ResponseWriter, r *http.Request) {
	limit := parseInt(r.URL.Query().Get("limit"), 100)
	if limit < 1 || limit > 500 {
		limit = 100
	}
	traceID := r.URL.Query().Get("trace_id")
	var rows pgx.Rows
	var err error
	if traceID != "" {
		if _, parseErr := uuid.Parse(traceID); parseErr != nil {
			writeError(w, http.StatusBadRequest, "trace_id must be a uuid")
			return
		}
		rows, err = s.pool.Query(r.Context(), `SELECT id::text, event_id::text, trace_id::text, event_type,
			consumer_service, status, latency_ms, error_message, payload, created_at
			FROM event_traces WHERE trace_id = $1 ORDER BY created_at DESC LIMIT $2`, traceID, limit)
	} else {
		rows, err = s.pool.Query(r.Context(), `SELECT id::text, event_id::text, trace_id::text, event_type,
			consumer_service, status, latency_ms, error_message, payload, created_at
			FROM event_traces ORDER BY created_at DESC LIMIT $1`, limit)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load traces")
		return
	}
	defer rows.Close()
	out := []Trace{}
	for rows.Next() {
		var t Trace
		var payload []byte
		if err := rows.Scan(&t.ID, &t.EventID, &t.TraceID, &t.EventType, &t.ConsumerService,
			&t.Status, &t.LatencyMS, &t.ErrorMessage, &payload, &t.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read traces")
			return
		}
		t.Payload = json.RawMessage(payload)
		out = append(out, t)
	}
	writeJSON(w, http.StatusOK, map[string]any{"traces": out})
}

type ReplayTarget struct {
	Service string `json:"service"`
	OK      bool   `json:"ok"`
	Status  int    `json:"status"`
	Error   string `json:"error,omitempty"`
}

// replay re-dispatches the original event envelope to every consumer with the
// same event_id, so consumers that already applied it ignore the duplicate and
// only the failed one performs work.
func (s *Service) replay(w http.ResponseWriter, r *http.Request) {
	traceID := r.PathValue("traceID")
	if _, err := uuid.Parse(traceID); err != nil {
		writeError(w, http.StatusBadRequest, "invalid trace id")
		return
	}

	var eventID, eventType string
	var payload []byte
	err := s.pool.QueryRow(r.Context(), `SELECT event_id::text, event_type, payload
		FROM event_traces WHERE trace_id = $1 ORDER BY created_at DESC LIMIT 1`, traceID).
		Scan(&eventID, &eventType, &payload)
	outletID := ""
	if err == nil {
		var envelope struct {
			OutletID string `json:"outlet_id"`
		}
		if jsonErr := json.Unmarshal(payload, &envelope); jsonErr == nil {
			outletID = envelope.OutletID
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "trace not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load trace")
		return
	}

	evt := broker.Event{
		EventID:    eventID,
		TraceID:    traceID,
		EventType:  eventType,
		OccurredAt: time.Now().UTC().Format(time.RFC3339),
		OutletID:   outletID,
		Payload:    json.RawMessage(payload),
	}
	body, err := json.Marshal(evt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot build replay event")
		return
	}

	targets := []struct {
		service string
		url     string
	}{
		{"inventory-service", s.cfg.InventoryServiceURL},
		{"ledger-service", s.cfg.LedgerServiceURL},
		{"reporting-service", s.cfg.ReportingServiceURL},
	}
	results := make([]ReplayTarget, 0, len(targets))
	for _, target := range targets {
		result := ReplayTarget{Service: target.service}
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, target.url+"/api/v1/events", bytes.NewReader(body))
		if reqErr != nil {
			cancel()
			result.Error = reqErr.Error()
			results = append(results, result)
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Internal-Secret", s.cfg.InternalSecret)
		req.Header.Set("X-Trace-Id", traceID)
		resp, doErr := s.http.Do(req)
		cancel()
		if doErr != nil {
			result.Error = doErr.Error()
			results = append(results, result)
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
		resp.Body.Close()
		result.Status = resp.StatusCode
		result.OK = resp.StatusCode < 300
		if !result.OK {
			result.Error = http.StatusText(resp.StatusCode)
		}
		results = append(results, result)
	}

	_, _ = s.pool.Exec(r.Context(), `UPDATE event_traces SET status = 'REPLAYED'
		WHERE trace_id = $1 AND status = 'FAILED'`, traceID)

	writeJSON(w, http.StatusOK, map[string]any{
		"trace_id": traceID,
		"event_id": eventID,
		"results":  results,
	})
}
