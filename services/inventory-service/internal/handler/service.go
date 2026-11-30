package handler

import (
	"context"
	"encoding/json"
	"errors"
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

	"github.com/adit-wr/management-cashier/services/inventory-service/internal/config"
	"github.com/adit-wr/management-cashier/services/inventory-service/internal/middleware"
	"github.com/adit-wr/management-cashier/services/inventory-service/internal/redis"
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
	protected.HandleFunc("GET /api/v1/ingredients", s.listIngredients)
	protected.HandleFunc("GET /api/v1/recipes", s.listRecipes)
	protected.HandleFunc("GET /api/v1/stock-movements", s.listMovements)
	protected.HandleFunc("GET /api/v1/low-stock", s.listLowStock)
	protected.HandleFunc("GET /api/v1/menu-costs", s.listMenuCosts)
	protected.Handle("POST /api/v1/ingredients", middleware.RequireRole("OWNER", "INVENTORY")(http.HandlerFunc(s.createIngredient)))
	protected.Handle("PATCH /api/v1/ingredients/{id}", middleware.RequireRole("OWNER", "INVENTORY")(http.HandlerFunc(s.patchIngredient)))
	protected.Handle("POST /api/v1/ingredients/{id}/restock", middleware.RequireRole("OWNER", "INVENTORY")(http.HandlerFunc(s.restock)))
	protected.Handle("POST /api/v1/ingredients/{id}/adjust", middleware.RequireRole("OWNER", "INVENTORY")(http.HandlerFunc(s.adjust)))
	protected.Handle("PUT /api/v1/recipes/{menuID}", middleware.RequireRole("OWNER", "INVENTORY")(http.HandlerFunc(s.putRecipe)))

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
		"service":  "inventory-service",
		"database": dbOK,
		"redis":    redisOK,
	})
}

type Ingredient struct {
	ID           string    `json:"id"`
	SKU          string    `json:"sku"`
	Name         string    `json:"name"`
	Unit         string    `json:"unit"`
	CurrentStock int64     `json:"current_stock"`
	MinStock     int64     `json:"min_stock"`
	AvgUnitCost  int64     `json:"avg_unit_cost"`
	LowStock     bool      `json:"low_stock"`
	UpdatedAt    time.Time `json:"updated_at"`
}

const ingredientColumns = `id, sku, name, unit, current_stock, min_stock, avg_unit_cost, updated_at`

func scanIngredient(row pgx.Row) (*Ingredient, error) {
	var i Ingredient
	if err := row.Scan(&i.ID, &i.SKU, &i.Name, &i.Unit, &i.CurrentStock, &i.MinStock, &i.AvgUnitCost, &i.UpdatedAt); err != nil {
		return nil, err
	}
	i.LowStock = i.CurrentStock <= i.MinStock
	return &i, nil
}

func (s *Service) listIngredients(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `SELECT `+ingredientColumns+` FROM ingredients ORDER BY name`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load ingredients")
		return
	}
	defer rows.Close()
	out := []Ingredient{}
	for rows.Next() {
		i, err := scanIngredient(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read ingredients")
			return
		}
		out = append(out, *i)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ingredients": out})
}

func (s *Service) listLowStock(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `SELECT `+ingredientColumns+`
		FROM ingredients WHERE current_stock <= min_stock ORDER BY (current_stock - min_stock), name`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load low stock")
		return
	}
	defer rows.Close()
	out := []Ingredient{}
	for rows.Next() {
		i, err := scanIngredient(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read low stock")
			return
		}
		out = append(out, *i)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ingredients": out})
}

func (s *Service) createIngredient(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID           string `json:"id"`
		SKU          string `json:"sku"`
		Name         string `json:"name"`
		Unit         string `json:"unit"`
		CurrentStock int64  `json:"current_stock"`
		MinStock     int64  `json:"min_stock"`
		AvgUnitCost  int64  `json:"avg_unit_cost"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	body.SKU = strings.TrimSpace(body.SKU)
	switch body.Unit {
	case "g", "ml", "pcs":
	default:
		writeError(w, http.StatusBadRequest, "unit must be g, ml, or pcs")
		return
	}
	if body.Name == "" || body.SKU == "" {
		writeError(w, http.StatusBadRequest, "name and sku are required")
		return
	}
	if body.CurrentStock < 0 || body.MinStock < 0 || body.AvgUnitCost < 0 {
		writeError(w, http.StatusBadRequest, "stock, min_stock and avg_unit_cost must be non-negative")
		return
	}
	id := strings.TrimSpace(body.ID)
	if id == "" {
		id = "ing-" + slugify(body.Name)
	}

	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot start transaction")
		return
	}
	defer tx.Rollback(ctx)

	ing, err := scanIngredient(tx.QueryRow(ctx, `INSERT INTO ingredients
		(id, sku, name, unit, current_stock, min_stock, avg_unit_cost)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+ingredientColumns,
		id, body.SKU, body.Name, body.Unit, body.CurrentStock, body.MinStock, body.AvgUnitCost))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "ingredient id or sku already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "cannot create ingredient")
		return
	}
	if body.CurrentStock > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO stock_movements
			(id, ingredient_id, movement_type, reference_id, qty_delta, unit_cost, balance_after, note)
			VALUES ($1,$2,'IN_PURCHASE','opening-balance',$3,$4,$3,'Opening balance')`,
			uuid.NewString(), id, body.CurrentStock, body.AvgUnitCost); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot record opening stock")
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot commit ingredient")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ingredient": ing})
}

func (s *Service) patchIngredient(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Name     *string `json:"name"`
		MinStock *int64  `json:"min_stock"`
		SKU      *string `json:"sku"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if body.MinStock != nil && *body.MinStock < 0 {
		writeError(w, http.StatusBadRequest, "min_stock must be non-negative")
		return
	}
	ing, err := scanIngredient(s.pool.QueryRow(r.Context(), `UPDATE ingredients SET
		name = COALESCE($2, name),
		sku = COALESCE($3, sku),
		min_stock = COALESCE($4, min_stock),
		updated_at = now()
		WHERE id = $1 RETURNING `+ingredientColumns,
		id, body.Name, body.SKU, body.MinStock))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "ingredient not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot update ingredient")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ingredient": ing})
}

func (s *Service) restock(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Qty      int64  `json:"qty"`
		UnitCost int64  `json:"unit_cost"`
		Note     string `json:"note"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if body.Qty <= 0 {
		writeError(w, http.StatusBadRequest, "qty must be positive")
		return
	}
	if body.UnitCost < 0 {
		writeError(w, http.StatusBadRequest, "unit_cost must be non-negative")
		return
	}

	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot start transaction")
		return
	}
	defer tx.Rollback(ctx)

	var oldStock, oldCost int64
	if err := tx.QueryRow(ctx, `SELECT current_stock, avg_unit_cost FROM ingredients WHERE id = $1 FOR UPDATE`, id).
		Scan(&oldStock, &oldCost); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "ingredient not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "cannot lock ingredient")
		return
	}
	newAvg := weightedAverage(oldStock, oldCost, body.Qty, body.UnitCost)
	var newStock int64
	if err := tx.QueryRow(ctx, `UPDATE ingredients SET current_stock = current_stock + $2,
		avg_unit_cost = $3, updated_at = now() WHERE id = $1 RETURNING current_stock`,
		id, body.Qty, newAvg).Scan(&newStock); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot update stock")
		return
	}
	movementID := uuid.NewString()
	if _, err := tx.Exec(ctx, `INSERT INTO stock_movements
		(id, ingredient_id, movement_type, reference_id, qty_delta, unit_cost, balance_after, note)
		VALUES ($1,$2,'IN_PURCHASE',$3,$4,$5,$6,$7)`,
		movementID, id, "restock-"+movementID, body.Qty, body.UnitCost, newStock, body.Note); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot record stock movement")
		return
	}
	ing, err := scanIngredient(tx.QueryRow(ctx, `SELECT `+ingredientColumns+` FROM ingredients WHERE id = $1`, id))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot reload ingredient")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot commit restock")
		return
	}

	s.pushMenuCosts(ctx)
	writeJSON(w, http.StatusOK, map[string]any{
		"ingredient":        ing,
		"previous_avg_cost": oldCost,
		"new_avg_cost":      newAvg,
		"movement_id":       movementID,
	})
}

func (s *Service) adjust(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		QtyDelta int64  `json:"qty_delta"`
		Note     string `json:"note"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if body.QtyDelta == 0 {
		writeError(w, http.StatusBadRequest, "qty_delta must be non-zero")
		return
	}
	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot start transaction")
		return
	}
	defer tx.Rollback(ctx)

	var avgCost, newStock int64
	if err := tx.QueryRow(ctx, `SELECT avg_unit_cost FROM ingredients WHERE id = $1 FOR UPDATE`, id).Scan(&avgCost); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "ingredient not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "cannot lock ingredient")
		return
	}
	if err := tx.QueryRow(ctx, `UPDATE ingredients SET current_stock = current_stock + $2, updated_at = now()
		WHERE id = $1 RETURNING current_stock`, id, body.QtyDelta).Scan(&newStock); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot adjust stock")
		return
	}
	movementID := uuid.NewString()
	if _, err := tx.Exec(ctx, `INSERT INTO stock_movements
		(id, ingredient_id, movement_type, reference_id, qty_delta, unit_cost, balance_after, note)
		VALUES ($1,$2,'ADJUSTMENT',$3,$4,$5,$6,$7)`,
		movementID, id, "adjust-"+movementID, body.QtyDelta, avgCost, newStock, body.Note); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot record adjustment")
		return
	}
	ing, err := scanIngredient(tx.QueryRow(ctx, `SELECT `+ingredientColumns+` FROM ingredients WHERE id = $1`, id))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot reload ingredient")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot commit adjustment")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ingredient": ing, "movement_id": movementID})
}

type RecipeLine struct {
	IngredientID   string `json:"ingredient_id"`
	IngredientName string `json:"ingredient_name"`
	Unit           string `json:"unit"`
	QtyRequired    int64  `json:"qty_required"`
	AvgUnitCost    int64  `json:"avg_unit_cost"`
	LineCost       int64  `json:"line_cost"`
}

type Recipe struct {
	MenuID   string       `json:"menu_id"`
	UnitCost int64        `json:"unit_cost"`
	Items    []RecipeLine `json:"items"`
}

func (s *Service) listRecipes(w http.ResponseWriter, r *http.Request) {
	recipes, err := s.loadRecipes(r.Context(), s.pool, r.URL.Query().Get("menu_id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load recipes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recipes": recipes})
}

func (s *Service) loadRecipes(ctx context.Context, q querier, menuID string) ([]Recipe, error) {
	rows, err := q.Query(ctx, `SELECT r.menu_id, r.ingredient_id, i.name, i.unit, r.qty_required, i.avg_unit_cost
		FROM recipes r JOIN ingredients i ON i.id = r.ingredient_id
		WHERE ($1 = '' OR r.menu_id = $1)
		ORDER BY r.menu_id, i.name`, menuID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byMenu := map[string]*Recipe{}
	order := []string{}
	for rows.Next() {
		var menu string
		var line RecipeLine
		if err := rows.Scan(&menu, &line.IngredientID, &line.IngredientName, &line.Unit, &line.QtyRequired, &line.AvgUnitCost); err != nil {
			return nil, err
		}
		line.LineCost = line.QtyRequired * line.AvgUnitCost
		rec, ok := byMenu[menu]
		if !ok {
			rec = &Recipe{MenuID: menu, Items: []RecipeLine{}}
			byMenu[menu] = rec
			order = append(order, menu)
		}
		rec.Items = append(rec.Items, line)
		rec.UnitCost += line.LineCost
	}
	out := make([]Recipe, 0, len(order))
	for _, menu := range order {
		out = append(out, *byMenu[menu])
	}
	return out, rows.Err()
}

func (s *Service) putRecipe(w http.ResponseWriter, r *http.Request) {
	menuID := r.PathValue("menuID")
	var body struct {
		Items []struct {
			IngredientID string `json:"ingredient_id"`
			QtyRequired  int64  `json:"qty_required"`
		} `json:"items"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if menuID == "" {
		writeError(w, http.StatusBadRequest, "menu id is required")
		return
	}
	if len(body.Items) == 0 {
		writeError(w, http.StatusBadRequest, "a recipe needs at least one ingredient")
		return
	}
	seen := map[string]bool{}
	for _, it := range body.Items {
		if strings.TrimSpace(it.IngredientID) == "" || it.QtyRequired <= 0 {
			writeError(w, http.StatusBadRequest, "each ingredient needs an id and a positive qty_required")
			return
		}
		if seen[it.IngredientID] {
			writeError(w, http.StatusBadRequest, "duplicate ingredient in recipe")
			return
		}
		seen[it.IngredientID] = true
	}

	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot start transaction")
		return
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM recipes WHERE menu_id = $1`, menuID); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot replace recipe")
		return
	}
	for _, it := range body.Items {
		if _, err := tx.Exec(ctx, `INSERT INTO recipes (menu_id, ingredient_id, qty_required) VALUES ($1,$2,$3)`,
			menuID, it.IngredientID, it.QtyRequired); err != nil {
			writeError(w, http.StatusBadRequest, "unknown ingredient: "+it.IngredientID)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot commit recipe")
		return
	}
	recipes, err := s.loadRecipes(ctx, s.pool, menuID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot reload recipe")
		return
	}
	s.pushMenuCosts(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"recipes": recipes})
}

func (s *Service) listMovements(w http.ResponseWriter, r *http.Request) {
	ingredient := r.URL.Query().Get("ingredient_id")
	limit := parseInt(r.URL.Query().Get("limit"), 100)
	if limit < 1 || limit > 500 {
		limit = 100
	}
	rows, err := s.pool.Query(r.Context(), `SELECT m.id::text, m.ingredient_id, i.name, m.movement_type,
		m.reference_id, m.qty_delta, m.unit_cost, m.balance_after, m.note, m.created_at
		FROM stock_movements m JOIN ingredients i ON i.id = m.ingredient_id
		WHERE ($1 = '' OR m.ingredient_id = $1)
		ORDER BY m.created_at DESC, m.id DESC LIMIT $2`, ingredient, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load movements")
		return
	}
	defer rows.Close()
	type movement struct {
		ID           string    `json:"id"`
		IngredientID string    `json:"ingredient_id"`
		Ingredient   string    `json:"ingredient_name"`
		Type         string    `json:"movement_type"`
		ReferenceID  string    `json:"reference_id"`
		QtyDelta     int64     `json:"qty_delta"`
		UnitCost     int64     `json:"unit_cost"`
		BalanceAfter int64     `json:"balance_after"`
		Note         string    `json:"note"`
		CreatedAt    time.Time `json:"created_at"`
	}
	out := []movement{}
	for rows.Next() {
		var m movement
		if err := rows.Scan(&m.ID, &m.IngredientID, &m.Ingredient, &m.Type, &m.ReferenceID,
			&m.QtyDelta, &m.UnitCost, &m.BalanceAfter, &m.Note, &m.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read movements")
			return
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"movements": out})
}

type menuCost struct {
	MenuID   string `json:"menu_id"`
	UnitCost int64  `json:"unit_cogs"`
}

func (s *Service) menuCosts(ctx context.Context) ([]menuCost, error) {
	rows, err := s.pool.Query(ctx, `SELECT r.menu_id, SUM(r.qty_required * i.avg_unit_cost)::bigint
		FROM recipes r JOIN ingredients i ON i.id = r.ingredient_id
		GROUP BY r.menu_id ORDER BY r.menu_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []menuCost{}
	for rows.Next() {
		var m menuCost
		if err := rows.Scan(&m.MenuID, &m.UnitCost); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Service) listMenuCosts(w http.ResponseWriter, r *http.Request) {
	costs, err := s.menuCosts(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot load menu costs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"menu_costs": costs})
}

// pushMenuCosts keeps the POS catalogue's COGS cache coherent after any cost or
// BOM change. Failures are logged: the cache is advisory, inventory is truth.
func (s *Service) pushMenuCosts(ctx context.Context) {
	costs, err := s.menuCosts(ctx)
	if err != nil || len(costs) == 0 {
		return
	}
	body, _ := json.Marshal(map[string]any{"items": costs})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.POSServiceURL+"/api/v1/internal/menu-cogs", strings.NewReader(string(body)))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Secret", s.cfg.InternalSecret)
	resp, err := s.http.Do(req)
	if err != nil {
		s.log.Warn("menu_cost_push_failed", "error", err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		s.log.Warn("menu_cost_push_status", "status", resp.StatusCode)
	}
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

func slugify(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	var b strings.Builder
	lastDash := false
	for _, r := range v {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

func (s *Service) chaosActive(ctx context.Context) bool {
	v, ok, err := s.rdb.Get(ctx, "chaos:service:inventory-service:down")
	if err != nil {
		return false
	}
	return ok && v == "1"
}
