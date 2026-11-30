package config

import (
	"os"
	"strings"
)

// Config is the fully resolved runtime configuration for pos-service.
type Config struct {
	Port        string
	DatabaseURL string
	Schema      string
	AppEnv      string

	RedisRESTURL   string
	RedisRESTToken string

	BrokerMode          string
	QStashURLGroup      string
	QStashToken         string
	QStashCurrentKey    string
	QStashNextKey       string
	AMQPURL             string
	InventoryServiceURL string
	LedgerServiceURL    string
	ReportingServiceURL string

	JWTSecret      string
	InternalSecret string
	CORSOrigins    []string

	DemoOutletID string
}

func Load() Config {
	return Config{
		Port:                env("PORT", "8081"),
		DatabaseURL:         env("DATABASE_URL", "postgres://kasa:kasa@localhost:5432/kasa?sslmode=disable"),
		Schema:              "pos",
		AppEnv:              env("APP_ENV", "development"),
		RedisRESTURL:        strings.TrimRight(env("REDIS_REST_URL", ""), "/"),
		RedisRESTToken:      env("REDIS_REST_TOKEN", ""),
		BrokerMode:          strings.ToLower(env("BROKER_MODE", "local")),
		QStashURLGroup:      env("QSTASH_URL_GROUP", ""),
		QStashToken:         env("QSTASH_TOKEN", ""),
		QStashCurrentKey:    env("QSTASH_CURRENT_SIGNING_KEY", ""),
		QStashNextKey:       env("QSTASH_NEXT_SIGNING_KEY", ""),
		AMQPURL:             env("AMQP_URL", ""),
		InventoryServiceURL: strings.TrimRight(env("INVENTORY_SERVICE_URL", "http://localhost:8082"), "/"),
		LedgerServiceURL:    strings.TrimRight(env("LEDGER_SERVICE_URL", "http://localhost:8083"), "/"),
		ReportingServiceURL: strings.TrimRight(env("REPORTING_SERVICE_URL", "http://localhost:8084"), "/"),
		JWTSecret:           env("JWT_SECRET", "dev-only-change-me-kasa-jwt-secret-0001"),
		InternalSecret:      env("INTERNAL_SECRET", "dev-only-change-me-kasa-internal-0001"),
		CORSOrigins:         split(env("CORS_ORIGINS", "http://localhost:3000")),
		DemoOutletID:        env("DEMO_OUTLET_ID", "outlet-main-01"),
	}
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

func split(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
