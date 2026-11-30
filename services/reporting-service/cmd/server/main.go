package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/adit-wr/management-cashier/services/reporting-service/internal/app"
	"github.com/adit-wr/management-cashier/services/reporting-service/internal/broker"
	"github.com/adit-wr/management-cashier/services/reporting-service/internal/config"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg := config.Load()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	application, err := app.New(ctx, cfg, log)
	cancel()
	if err != nil {
		log.Error("startup_failed", "error", err)
		os.Exit(1)
	}
	defer application.Close()

	if cfg.BrokerMode == "local" && cfg.AMQPURL != "" {
		go broker.RunAMQPConsumer(cfg.AMQPURL, "reporting-service.events", application.Service.ProcessEvent, log)
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           application.Service.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)
	go func() {
		log.Info("server_started", "port", cfg.Port, "broker", cfg.BrokerMode)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server_failed", "error", err)
			os.Exit(1)
		}
	}()

	<-shutdown
	log.Info("server_stopping")
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer stopCancel()
	_ = srv.Shutdown(stopCtx)
}
