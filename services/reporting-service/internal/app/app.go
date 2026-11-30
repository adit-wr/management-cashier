package app

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/adit-wr/management-cashier/services/reporting-service/internal/config"
	"github.com/adit-wr/management-cashier/services/reporting-service/internal/db"
	"github.com/adit-wr/management-cashier/services/reporting-service/internal/handler"
	"github.com/adit-wr/management-cashier/services/reporting-service/internal/redis"
)

type App struct {
	Service *handler.Service
	pool    *pgxpool.Pool
}

func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	pool, err := db.Connect(ctx, cfg.DatabaseURL, cfg.Schema)
	if err != nil {
		return nil, err
	}
	if err := db.Migrate(ctx, pool, cfg.Schema); err != nil {
		pool.Close()
		return nil, err
	}
	rdb := redis.New(cfg.RedisRESTURL, cfg.RedisRESTToken)
	return &App{Service: handler.New(cfg, pool, rdb, log), pool: pool}, nil
}

func (a *App) Close() { a.pool.Close() }
