package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/adit-wr/management-cashier/services/ledger-service/internal/config"
	"github.com/adit-wr/management-cashier/services/ledger-service/internal/middleware"
	"github.com/adit-wr/management-cashier/services/ledger-service/internal/redis"
)

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

type Service struct {
	cfg  config.Config
	pool *pgxpool.Pool
	rdb  *redis.Client
	log  *slog.Logger
	http *http.Client
}

func New(cfg config.Config, pool *pgxpool.Pool, rdb *redis.Client, log *slog.Logger) *Service {
	return &Service{cfg: cfg, pool: pool, rdb: rdb, log: log, http: &http.Client{Timeout: 5 * time.Second}}
}

func (s *Service) Routes() http.Handler {
	public := http.NewServeMux()
	public.HandleFunc("GET /health", s.health)

	internal := http.NewServeMux()
	internal.HandleFunc("POST /api/v1/events", s.handleEventHTTP)
	internal.HandleFunc("POST /api/v1/events/transaction-completed", s.handleEventHTTP)
	internal.HandleFunc("POST /api/v1/events/transaction-voided", s.handleEventHTTP)

	protected := http.NewServeMux()
	protected.HandleFunc("GET /api/v1/accounts", s.listAccounts)
	protected.HandleFunc("GET /api/v1/journals", s.listJournalsHTTP)
	protected.HandleFunc("GET /api/v1/journals/{id}", s.getJournalHTTP)
	protected.HandleFunc("GET /api/v1/trial-balance", s.handleTrialBalance)
	protected.HandleFunc("GET /api/v1/income-statement", s.handleIncomeStatement)
	protected.HandleFunc("GET /api/v1/balance-sheet", s.handleBalanceSheet)
	protected.Handle("POST /api/v1/journals", middleware.RequireRole("OWNER", "FINANCE")(http.HandlerFunc(s.createJournalHTTP)))

	root := http.NewServeMux()
	root.Handle("/health", public)
	root.Handle("/api/v1/events", middleware.InternalAuth(s.cfg.InternalSecret, s.cfg.QStashCurrentKey, s.cfg.QStashNextKey)(internal))
	root.Handle("/api/v1/events/", middleware.InternalAuth(s.cfg.InternalSecret, s.cfg.QStashCurrentKey, s.cfg.QStashNextKey)(internal))
	root.Handle("/api/v1/", middleware.Auth(s.cfg.JWTSecret)(protected))

	return middleware.Chain(root,
		middleware.Recover(s.log),
		middleware.TraceID,
		middleware.Logger(s.log),
		middleware.CORS(s.cfg.CORSOrigins),
	)
}

func (s *Service) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	dbOK := s.pool.Ping(ctx) == nil
	redisOK := s.rdb.Ping(ctx) == nil
	status := http.StatusOK
	if !dbOK {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, map[string]any{
		"status":   map[bool]string{true: "ok", false: "degraded"}[dbOK],
		"service":  "ledger-service",
		"database": dbOK,
		"redis":    redisOK,
	})
}

type Account struct {
	Code          string `json:"code"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	NormalBalance string `json:"normal_balance"`
	IsActive      bool   `json:"is_active"`
}

func (s *Service) listAccounts(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `SELECT code, name, type, normal_balance, is_active
		FROM accounts ORDER BY code`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load accounts")
		return
	}
	defer rows.Close()
	out := []Account{}
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.Code, &a.Name, &a.Type, &a.NormalBalance, &a.IsActive); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read accounts")
			return
		}
		out = append(out, a)
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": out})
}

func (s *Service) listJournalsHTTP(w http.ResponseWriter, r *http.Request) {
	limit := parseInt(r.URL.Query().Get("limit"), 50)
	if limit < 1 || limit > 200 {
		limit = 50
	}
	journals, err := s.listJournals(r.Context(), r.URL.Query().Get("reference_id"), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load journals")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"journals": journals})
}

func (s *Service) getJournalHTTP(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, http.StatusBadRequest, "invalid journal id")
		return
	}
	j, err := s.loadJournal(r.Context(), s.pool, id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "journal not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load journal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"journal": j})
}

func (s *Service) createJournalHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Description string `json:"description"`
		ReferenceID string `json:"reference_id"`
		EntryDate   string `json:"entry_date"`
		Lines       []Line `json:"lines"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if err := ValidateLines(body.Lines); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	entryDate, err := parseDate(body.EntryDate, todayJakarta())
	if err != nil {
		writeError(w, http.StatusBadRequest, "entry_date must be YYYY-MM-DD")
		return
	}
	date, _ := time.Parse("2006-01-02", entryDate)

	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot start transaction")
		return
	}
	defer tx.Rollback(ctx)
	journal, err := s.postJournal(ctx, tx, PostParams{
		ReferenceID: body.ReferenceID,
		Description: body.Description,
		EntryDate:   date,
		Lines:       body.Lines,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusBadRequest, "journal rejected: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"journal": journal})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func parseInt(v string, fallback int) int {
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func jakartaLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		return time.FixedZone("WIB", 7*60*60)
	}
	return loc
}

func jakartaNow() time.Time { return time.Now().In(jakartaLocation()) }

func todayJakarta() string { return jakartaNow().Format("2006-01-02") }

func parseDate(value, fallback string) (string, error) {
	if value == "" {
		return fallback, nil
	}
	t, err := time.Parse("2006-01-02", value)
	if err != nil {
		return "", err
	}
	return t.Format("2006-01-02"), nil
}

func firstOfMonth(date string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}

func (s *Service) chaosActive(ctx context.Context) bool {
	v, ok, err := s.rdb.Get(ctx, "chaos:service:ledger-service:down")
	if err != nil {
		return false
	}
	return ok && v == "1"
}
