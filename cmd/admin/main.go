// Админка personal_status_predictor — веб-панель поверх admin-API бэкенда.
//
// Запуск: PSP_ADMIN_TOKEN=<токен из .env бэкенда> go run ./cmd/admin
// По умолчанию слушает :8081 и ходит в боевой бэкенд https://psp.fq3.ru
// (локально: PSP_API_URL=http://localhost:8080).
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"psp_admin/internal/api"
	"psp_admin/internal/config"
	"psp_admin/internal/web"
)

func main() {
	cfg := config.Load()
	cli := api.NewClient(cfg.APIURL, cfg.AdminToken, cfg.Timeout)

	srv, err := web.New(cli, cfg.Password)
	if err != nil {
		log.Fatalf("templates: %v", err)
	}

	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("admin UI on http://localhost%s (backend %s)", cfg.Addr, cfg.APIURL)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Println("shutting down")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}
