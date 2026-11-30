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

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/adit-wr/management-cashier/services/reporting-service/internal/config"
	"github.com/adit-wr/management-cashier/services/reporting-service/internal/middleware"
	"github.com/adit-wr/management-cashier/services/reporting-service/internal/redis"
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
	return &Service{cfg: cfg, pool: pool, rdb: rdb, log: log, http: &http.Client{Timeout: 6 * time.Second}}
}

func (s *Service) Routes() http.Handler {
	public := http.NewServeMux()
	public.HandleFunc("GET /health", s.health)

	internal := http.NewServeMux()
	internal.HandleFunc("POST /api/v1/events", s.handleEventHTTP)
	internal.HandleFunc("POST /api/v1/events/transaction-completed", s.handleEventHTTP)
	internal.HandleFunc("POST /api/v1/events/transaction-voided", s.handleEventHTTP)
	internal.HandleFunc("POST /api/v1/internal/traces", s.ingestTrace)

	protected := http.NewServeMux()
	protected.HandleFunc("GET /api/v1/reports/daily", s.dailyReport)
	protected.HandleFunc("GET /api/v1/reports/summary", s.summaryReport)
	protected.HandleFunc("GET /api/v1/reports/menu-margins", s.menuMargins)
	protected.HandleFunc("GET /api/v1/inspector/traces", s.listTraces)
	protected.HandleFunc("GET /api/v1/chaos", s.getChaos)
	protected.Handle("POST /api/v1/chaos", middleware.RequireRole("OWNER")(http.HandlerFunc(s.setChaos)))
	protected.Handle("POST /api/v1/inspector/replay/{traceID}", middleware.RequireRole("OWNER", "FINANCE")(http.HandlerFunc(s.replay)))

	root := http.NewServeMux()
	root.Handle("/health", public)
	root.Handle("/api/v1/internal/", middleware.InternalAuth(s.cfg.InternalSecret, s.cfg.QStashCurrentKey, s.cfg.QStashNextKey)(internal))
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
		"service":  "reporting-service",
		"database": dbOK,
		"redis":    redisOK,
	})
}

type DailyRow struct {
	Date         string `json:"date"`
	TxCount      int64  `json:"tx_count"`
	GrossRevenue int64  `json:"gross_revenue"`
	NetRevenue   int64  `json:"net_revenue"`
	TotalCOGS    int64  `json:"total_cogs"`
	GrossProfit  int64  `json:"gross_profit"`
}

func (s *Service) dailyReport(w http.ResponseWriter, r *http.Request) {
	days := parseInt(r.URL.Query().Get("days"), 14)
	if days < 1 || days > 90 {
		days = 14
	}
	outlet := r.URL.Query().Get("outlet_id")
	rows, err := s.pool.Query(r.Context(), `SELECT summary_date, SUM(tx_count)::bigint, SUM(gross_revenue)::bigint,
		SUM(net_revenue)::bigint, SUM(total_cogs)::bigint, SUM(gross_profit)::bigint
		FROM daily_sales_summary
		WHERE summary_date >= current_date - ($1::int - 1) AND ($2 = '' OR outlet_id = $2)
		GROUP BY summary_date ORDER BY summary_date`, days, outlet)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load daily report")
		return
	}
	defer rows.Close()
	out := []DailyRow{}
	for rows.Next() {
		var d time.Time
		var row DailyRow
		if err := rows.Scan(&d, &row.TxCount, &row.GrossRevenue, &row.NetRevenue, &row.TotalCOGS, &row.GrossProfit); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read daily report")
			return
		}
		row.Date = d.Format("2006-01-02")
		out = append(out, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"days": days, "rows": out})
}

type Summary struct {
	Days         int   `json:"days"`
	TxCount      int64 `json:"tx_count"`
	GrossRevenue int64 `json:"gross_revenue"`
	NetRevenue   int64 `json:"net_revenue"`
	TotalCOGS    int64 `json:"total_cogs"`
	GrossProfit  int64 `json:"gross_profit"`
	AvgTicket    int64 `json:"avg_ticket"`
	MarginBPS    int64 `json:"margin_bps"`
}

func (s *Service) summaryReport(w http.ResponseWriter, r *http.Request) {
	days := parseInt(r.URL.Query().Get("days"), 14)
	if days < 1 || days > 90 {
		days = 14
	}
	outlet := r.URL.Query().Get("outlet_id")
	var sum Summary
	sum.Days = days
	err := s.pool.QueryRow(r.Context(), `SELECT COALESCE(SUM(tx_count),0)::bigint, COALESCE(SUM(gross_revenue),0)::bigint,
		COALESCE(SUM(net_revenue),0)::bigint, COALESCE(SUM(total_cogs),0)::bigint, COALESCE(SUM(gross_profit),0)::bigint
		FROM daily_sales_summary
		WHERE summary_date >= current_date - ($1::int - 1) AND ($2 = '' OR outlet_id = $2)`, days, outlet).
		Scan(&sum.TxCount, &sum.GrossRevenue, &sum.NetRevenue, &sum.TotalCOGS, &sum.GrossProfit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load summary")
		return
	}
	if sum.TxCount > 0 {
		sum.AvgTicket = sum.NetRevenue / sum.TxCount
	}
	sum.MarginBPS = marginBPS(sum.NetRevenue, sum.TotalCOGS)
	writeJSON(w, http.StatusOK, sum)
}

type MenuMargin struct {
	MenuID      string `json:"menu_id"`
	MenuName    string `json:"menu_name"`
	QtySold     int64  `json:"qty_sold"`
	Revenue     int64  `json:"revenue"`
	COGS        int64  `json:"cogs"`
	GrossProfit int64  `json:"gross_profit"`
	MarginBPS   int64  `json:"margin_bps"`
}

func (s *Service) menuMargins(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `SELECT menu_id, menu_name, qty_sold, revenue, cogs
		FROM menu_performance ORDER BY (revenue - cogs) DESC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load menu margins")
		return
	}
	defer rows.Close()
	out := []MenuMargin{}
	for rows.Next() {
		var m MenuMargin
		if err := rows.Scan(&m.MenuID, &m.MenuName, &m.QtySold, &m.Revenue, &m.COGS); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read menu margins")
			return
		}
		m.GrossProfit = m.Revenue - m.COGS
		m.MarginBPS = marginBPS(m.Revenue, m.COGS)
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"menus": out})
}

func (s *Service) getChaos(w http.ResponseWriter, r *http.Request) {
	flags := map[string]bool{}
	for _, svc := range chaosServices() {
		flags[svc] = s.chaosActive(r.Context(), svc)
	}
	writeJSON(w, http.StatusOK, map[string]any{"chaos": flags})
}

func (s *Service) setChaos(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Service string `json:"service"`
		Down    bool   `json:"down"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	svc, ok := normalizeChaosService(body.Service)
	if !ok {
		writeError(w, http.StatusBadRequest, "service must be inventory, ledger, or reporting")
		return
	}
	key := chaosKey(svc)
	if body.Down {
		if err := s.rdb.Set(r.Context(), key, "1", 0); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot set chaos flag")
			return
		}
	} else if err := s.rdb.Del(r.Context(), key); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot clear chaos flag")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"service": svc, "down": body.Down})
}

func chaosServices() []string {
	return []string{"inventory-service", "ledger-service", "reporting-service"}
}

func chaosKey(service string) string { return "chaos:service:" + service + ":down" }

func normalizeChaosService(v string) (string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.TrimSuffix(v, "-service")
	switch v {
	case "inventory":
		return "inventory-service", true
	case "ledger":
		return "ledger-service", true
	case "reporting":
		return "reporting-service", true
	default:
		return "", false
	}
}

func (s *Service) chaosActive(ctx context.Context, service string) bool {
	v, ok, err := s.rdb.Get(ctx, chaosKey(service))
	if err != nil {
		return false
	}
	return ok && v == "1"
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
