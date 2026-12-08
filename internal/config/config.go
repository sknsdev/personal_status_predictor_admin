// Package config — конфигурация админки из переменных окружения.
//
// PSP_ADMIN_ADDR    — адрес, на котором слушает админка (по умолчанию :8081)
// PSP_API_URL       — базовый URL бэкенда (по умолчанию http://localhost:8080)
// PSP_ADMIN_TOKEN   — токен админ-API бэкенда (обязателен)
package config

import (
	"log"
	"os"
	"strings"
	"time"
)

// Config — параметры админки.
type Config struct {
	Addr       string        // PSP_ADMIN_ADDR
	APIURL     string        // PSP_API_URL — без хвостового '/'
	AdminToken string        // PSP_ADMIN_TOKEN
	Timeout    time.Duration // таймаут запросов к бэкенду
}

// Load — чтение конфигурации; при пустом PSP_ADMIN_TOKEN процесс
// останавливается: без токена админка бесполезна, а молча отдавать
// пустую панель вводит в заблуждение.
func Load() Config {
	cfg := Config{
		Addr:       env("PSP_ADMIN_ADDR", ":8081"),
		APIURL:     strings.TrimRight(env("PSP_API_URL", "http://localhost:8080"), "/"),
		AdminToken: os.Getenv("PSP_ADMIN_TOKEN"),
		Timeout:    30 * time.Second,
	}
	if cfg.AdminToken == "" {
		log.Fatal("config: PSP_ADMIN_TOKEN is empty — set it to the backend admin token (see personal_status_predictor/.env)")
	}
	return cfg
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
