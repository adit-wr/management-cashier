// Package app wires configuration, database, cache, broker and HTTP handlers.
// It is shared by the local server entrypoint and the Vercel function.
package app

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/adit-wr/management-cashier/services/pos-service/internal/broker"
	"github.com/adit-wr/management-cashier/services/pos-service/internal/config"
	"github.com/adit-wr/management-cashier/services/pos-service/internal/db"
	"github.com/adit-wr/management-cashier/services/pos-service/internal/handler"
	"github.com/adit-wr/management-cashier/services/pos-service/internal/redis"
)

type App struct {
	Service *handler.Service
	pool    *pgxpool.Pool
	pub     broker.Publisher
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
	pub := broker.NewPublisher(broker.Options{
		Mode:           cfg.BrokerMode,
		QStashURLGroup: cfg.QStashURLGroup,
		QStashToken:    cfg.QStashToken,
		AMQPURL:        cfg.AMQPURL,
		ConsumerURLs:   []string{cfg.InventoryServiceURL, cfg.LedgerServiceURL, cfg.ReportingServiceURL},
		InternalSecret: cfg.InternalSecret,
		Logger:         log,
	})
	return &App{
		Service: handler.New(cfg, pool, rdb, pub, log),
		pool:    pool,
		pub:     pub,
	}, nil
}

func (a *App) Close() {
	_ = a.pub.Close()
	a.pool.Close()
}
