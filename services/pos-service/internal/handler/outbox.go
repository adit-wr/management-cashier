package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/adit-wr/management-cashier/services/pos-service/internal/broker"
)

// flushOutbox republishes pending/failed outbox rows. It is invoked by an
// Upstash QStash schedule (Vercel Hobby has only a daily cron) or by a local
// operator. Safe to call concurrently: rows are claimed with SKIP LOCKED.
func (s *Service) flushOutbox(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Limit int `json:"limit"`
	}
	_ = decodeJSON(r, &body)
	limit := body.Limit
	if limit < 1 || limit > 200 {
		limit = 50
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()

	rows, err := s.pool.Query(ctx, `WITH claimed AS (
			SELECT id FROM outbox_events
			WHERE status IN ('PENDING','FAILED') AND retry_count < 10
			ORDER BY created_at
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE outbox_events o SET status = 'PENDING'
		FROM claimed c WHERE o.id = c.id
		RETURNING o.id::text, o.payload`, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot claim outbox rows")
		return
	}

	type job struct {
		id      string
		payload []byte
	}
	jobs := []job{}
	for rows.Next() {
		var id string
		var payload []byte
		if err := rows.Scan(&id, &payload); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "cannot read outbox rows")
			return
		}
		jobs = append(jobs, job{id: id, payload: payload})
	}
	rows.Close()

	published, failed := 0, 0
	for _, j := range jobs {
		var evt broker.Event
		if err := json.Unmarshal(j.payload, &evt); err != nil {
			failed++
			_, _ = s.pool.Exec(ctx, `UPDATE outbox_events SET status='FAILED', retry_count=retry_count+1, last_error=$2 WHERE id=$1`,
				j.id, "invalid event payload: "+err.Error())
			continue
		}
		pubCtx, cancelPub := context.WithTimeout(ctx, 8*time.Second)
		err := s.pub.Publish(pubCtx, evt)
		cancelPub()
		if err != nil {
			failed++
			_, _ = s.pool.Exec(ctx, `UPDATE outbox_events SET status='FAILED', retry_count=retry_count+1, last_error=$2 WHERE id=$1`,
				j.id, truncate(err.Error(), 500))
			continue
		}
		published++
		_, _ = s.pool.Exec(ctx, `UPDATE outbox_events SET status='PUBLISHED', published_at=now(), last_error='' WHERE id=$1`, j.id)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"attempted": len(jobs),
		"published": published,
		"failed":    failed,
		"broker":    s.pub.Mode(),
	})
}
