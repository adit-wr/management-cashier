package handler

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/adit-wr/management-cashier/services/pos-service/internal/broker"
	"github.com/adit-wr/management-cashier/services/pos-service/internal/config"
	"github.com/adit-wr/management-cashier/services/pos-service/internal/middleware"
	"github.com/adit-wr/management-cashier/services/pos-service/internal/redis"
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
	pub  broker.Publisher
	log  *slog.Logger
	http *http.Client
}

func New(cfg config.Config, pool *pgxpool.Pool, rdb *redis.Client, pub broker.Publisher, log *slog.Logger) *Service {
	return &Service{
		cfg:  cfg,
		pool: pool,
		rdb:  rdb,
		pub:  pub,
		log:  log,
		http: &http.Client{Timeout: 5 * time.Second},
	}
}

func (s *Service) Routes() http.Handler {
	public := http.NewServeMux()
	public.HandleFunc("GET /health", s.health)
	public.HandleFunc("POST /api/v1/auth/demo-token", s.demoToken)

	internal := http.NewServeMux()
	internal.HandleFunc("POST /api/v1/internal/outbox/flush", s.flushOutbox)
	internal.HandleFunc("POST /api/v1/internal/menu-cogs", s.updateMenuCogs)
	internal.HandleFunc("GET /api/v1/internal/outbox", s.listOutbox)

	protected := http.NewServeMux()
	protected.HandleFunc("GET /api/v1/outlets", s.listOutlets)
	protected.HandleFunc("GET /api/v1/menu", s.listMenu)
	protected.HandleFunc("GET /api/v1/transactions", s.listTransactions)
	protected.HandleFunc("GET /api/v1/transactions/{id}", s.getTransaction)
	protected.HandleFunc("GET /api/v1/shifts/current", s.currentShift)
	protected.HandleFunc("GET /api/v1/shifts", s.listShifts)

	protected.Handle("POST /api/v1/transactions", middleware.RequireRole("OWNER", "CASHIER")(http.HandlerFunc(s.checkout)))
	protected.Handle("POST /api/v1/transactions/sync", middleware.RequireRole("OWNER", "CASHIER")(http.HandlerFunc(s.syncBatch)))
	protected.Handle("POST /api/v1/transactions/{id}/void", middleware.RequireRole("OWNER", "FINANCE")(http.HandlerFunc(s.voidTransaction)))
	protected.Handle("POST /api/v1/shifts/open", middleware.RequireRole("OWNER", "CASHIER")(http.HandlerFunc(s.openShift)))
	protected.Handle("POST /api/v1/shifts/close", middleware.RequireRole("OWNER", "CASHIER")(http.HandlerFunc(s.closeShift)))

	root := http.NewServeMux()
	root.Handle("/health", public)
	root.Handle("/api/v1/auth/demo-token", public)
	root.Handle("/api/v1/internal/", middleware.InternalAuth(s.cfg.InternalSecret, s.cfg.QStashCurrentKey, s.cfg.QStashNextKey)(internal))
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
		"service":  "pos-service",
		"database": dbOK,
		"redis":    redisOK,
		"broker":   s.pub.Mode(),
	})
}

func (s *Service) demoToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Role string `json:"role"`
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	role := strings.ToUpper(strings.TrimSpace(body.Role))
	switch role {
	case "OWNER", "CASHIER", "INVENTORY", "FINANCE":
	default:
		writeError(w, http.StatusBadRequest, "role must be OWNER, CASHIER, INVENTORY, or FINANCE")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = map[string]string{
			"OWNER":     "Adit Wicaksana",
			"CASHIER":   "Rina Pratama",
			"INVENTORY": "Bayu Santoso",
			"FINANCE":   "Sari Utami",
		}[role]
	}
	token, err := middleware.IssueToken(s.cfg.JWTSecret, role, name, 12*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot issue token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":      token,
		"role":       role,
		"name":       name,
		"expires_in": 43200,
	})
}

func (s *Service) listOutlets(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `SELECT id, name, address, timezone FROM outlets ORDER BY name`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load outlets")
		return
	}
	defer rows.Close()
	type outlet struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Address  string `json:"address"`
		Timezone string `json:"timezone"`
	}
	out := []outlet{}
	for rows.Next() {
		var o outlet
		if err := rows.Scan(&o.ID, &o.Name, &o.Address, &o.Timezone); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read outlets")
			return
		}
		out = append(out, o)
	}
	writeJSON(w, http.StatusOK, map[string]any{"outlets": out})
}

type menuItem struct {
	ID        string `json:"id"`
	OutletID  string `json:"outlet_id"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	Price     int64  `json:"price"`
	UnitCOGS  int64  `json:"unit_cogs"`
	Active    bool   `json:"active"`
	SortOrder int    `json:"sort_order"`
}

func (s *Service) listMenu(w http.ResponseWriter, r *http.Request) {
	outlet := r.URL.Query().Get("outlet_id")
	if outlet == "" {
		outlet = s.cfg.DemoOutletID
	}
	rows, err := s.pool.Query(r.Context(), `SELECT id, outlet_id, name, category, price, unit_cogs_snapshot, active, sort_order
		FROM menu_items WHERE outlet_id = $1 AND active = true ORDER BY category, sort_order`, outlet)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load menu")
		return
	}
	defer rows.Close()
	items := []menuItem{}
	for rows.Next() {
		var m menuItem
		if err := rows.Scan(&m.ID, &m.OutletID, &m.Name, &m.Category, &m.Price, &m.UnitCOGS, &m.Active, &m.SortOrder); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read menu")
			return
		}
		items = append(items, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"outlet_id": outlet, "menu": items})
}

// updateMenuCogs lets inventory-service push recomputed BOM costs into the POS
// catalogue cache. Protected by the internal secret / QStash signature.
func (s *Service) updateMenuCogs(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Items []struct {
			MenuID   string `json:"menu_id"`
			UnitCOGS int64  `json:"unit_cogs"`
		} `json:"items"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	updated := 0
	for _, it := range body.Items {
		if it.MenuID == "" || it.UnitCOGS < 0 {
			continue
		}
		tag, err := s.pool.Exec(r.Context(), `UPDATE menu_items SET unit_cogs_snapshot = $2, updated_at = now() WHERE id = $1`, it.MenuID, it.UnitCOGS)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "cannot update menu cogs")
			return
		}
		updated += int(tag.RowsAffected())
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": updated})
}

func (s *Service) listOutbox(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `SELECT id, event_id, event_type, status, retry_count, last_error, created_at, published_at
		FROM outbox_events ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load outbox")
		return
	}
	defer rows.Close()
	type row struct {
		ID          string     `json:"id"`
		EventID     string     `json:"event_id"`
		EventType   string     `json:"event_type"`
		Status      string     `json:"status"`
		RetryCount  int        `json:"retry_count"`
		LastError   string     `json:"last_error"`
		CreatedAt   time.Time  `json:"created_at"`
		PublishedAt *time.Time `json:"published_at,omitempty"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		var published *time.Time
		if err := rows.Scan(&x.ID, &x.EventID, &x.EventType, &x.Status, &x.RetryCount, &x.LastError, &x.CreatedAt, &published); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read outbox")
			return
		}
		x.PublishedAt = published
		out = append(out, x)
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": out})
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

func jakartaNow() time.Time {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		loc = time.FixedZone("WIB", 7*60*60)
	}
	return time.Now().In(loc)
}

func newID() string { return uuid.NewString() }
