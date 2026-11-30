// Package handler is the single Vercel entrypoint for pos-service. Vercel
// builds api/index.go as the only serverless function (Hobby 12-function cap).
package handler

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	apppkg "github.com/adit-wr/management-cashier/services/pos-service/internal/app"
	"github.com/adit-wr/management-cashier/services/pos-service/internal/config"
)

var (
	once    sync.Once
	routes  http.Handler
	bootErr error
)

func Handler(w http.ResponseWriter, r *http.Request) {
	once.Do(func() {
		log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
		cfg := config.Load()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		application, err := apppkg.New(ctx, cfg, log)
		if err != nil {
			bootErr = err
			return
		}
		routes = application.Service.Routes()
	})
	if bootErr != nil {
		http.Error(w, `{"error":"service unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	routes.ServeHTTP(w, r)
}
