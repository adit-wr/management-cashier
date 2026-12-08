// Package handler is the single Vercel entrypoint for inventory-service.
package handler

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	apppkg "github.com/adit-wr/management-cashier/services/inventory-service/internal/app"
	"github.com/adit-wr/management-cashier/services/inventory-service/internal/config"
)

var (
	bootMu sync.Mutex
	routes http.Handler
)

func Handler(w http.ResponseWriter, r *http.Request) {
	bootMu.Lock()
	if routes == nil {
		log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
		cfg := config.Load()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		application, err := apppkg.New(ctx, cfg, log)
		cancel()
		if err != nil {
			log.Error("boot_failed", "error", err)
			bootMu.Unlock()
			http.Error(w, `{"error":"service unavailable"}`, http.StatusServiceUnavailable)
			return
		}
		routes = application.Service.Routes()
	}
	handler := routes
	bootMu.Unlock()
	handler.ServeHTTP(w, r)
}
