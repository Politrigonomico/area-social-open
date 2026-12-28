package config

import (
	"fmt"
	"log"
	"os"
	"strings"
	"sync"

	"github.com/joho/godotenv"
)

// warnOnce evita que las alertas de seguridad se repitan: Load() se invoca
// varias veces durante el arranque.
var warnOnce sync.Once

var (
	OFICIAL_EMAIL    = ""
	OFICIAL_TELEFONO = ""
)

// Config holds all configuration values for the application.
type Config struct {
	DBType                      string // "sqlite" or "postgres"
	DBHost                      string
	DBPort                      string
	DBUser                      string
	DBPassword                  string
	DBName                      string
	DBSSLMode                   string
	DBTimezone                  string
	ServerPort                  string
	GeminiAPIKey                string
	SMTPHost                    string
	SMTPPort                    string
	SMTPUser                    string
	SMTPPass                    string
	SMTPSender                  string
	UseProductionServiceAccount bool
	ProductionMode              bool
	AreaUsername                string
	AreaPassword                string
	AllowOrigins                string
	WorkingHourStart            int
	WorkingHourEnd              int
	GateEmail                   string
	GatePassword                string
}

// Load reads environment variables (optionally from a .env file) and returns
// a populated Config with sensible defaults.
func Load() *Config {
	// Ignore error: .env is optional (e.g. in production the vars come from the OS).
	_ = godotenv.Load()
	OFICIAL_EMAIL = os.Getenv("OFICIAL_EMAIL")
	OFICIAL_TELEFONO = os.Getenv("OFICIAL_TELEFONO")

	cfg := &Config{
		DBType:                      getEnv("DB_TYPE", "sqlite"), // Default to SQLite for zero-setup local mode
		DBHost:                      getEnv("DB_HOST", "localhost"),
		DBPort:                      getEnv("DB_PORT", "5432"),
		DBUser:                      getEnv("DB_USER", "postgres"),
		DBPassword:                  getEnv("DB_PASSWORD", ""),
		DBName:                      getEnv("DB_NAME", "area_social.db"), // Fallback to filename for sqlite
		DBSSLMode:                   getEnv("DB_SSLMODE", "disable"),
		DBTimezone:                  getEnv("DB_TIMEZONE", "America/Argentina/Buenos_Aires"),
		ServerPort:                  getEnv("SERVER_PORT", "3000"),
		GeminiAPIKey:                getEnv("GEMINI_API_KEY", ""),
		SMTPHost:                    getEnv("SMTP_HOST", ""),
		SMTPPort:                    getEnv("SMTP_PORT", "587"),
		SMTPUser:                    getEnv("SMTP_USER", ""),
		SMTPPass:                    strings.ReplaceAll(getEnv("SMTP_PASS", ""), " ", ""),
		SMTPSender:                  getEnv("SMTP_SENDER", ""),
		UseProductionServiceAccount: getEnv("USE_PRODUCTION_SERVICE_ACCOUNT", "false") == "true",
		ProductionMode:              getEnv("PRODUCTION_MODE", "false") == "true",
		AreaUsername:                getEnv("AREA_USERNAME", "admin"),
		AreaPassword:                getEnv("AREA_PASSWORD", ""),
		AllowOrigins:                getEnv("CORS_ALLOW_ORIGINS", "*"),
		WorkingHourStart:            getEnvInt("WORKING_HOUR_START", 6),
		WorkingHourEnd:              getEnvInt("WORKING_HOUR_END", 14),
		GateEmail:                   getEnv("GATE_EMAIL", ""),
		GatePassword:                getEnv("GATE_PASSWORD", ""),
	}

	if !cfg.ProductionMode {
		OFICIAL_EMAIL = ""
	}

	cfg.warnInsecureDefaults()

	return cfg
}

// warnInsecureDefaults alerta de forma ruidosa si el servidor arranca en modo
// producción manteniendo secretos por defecto. No aborta el arranque, pero deja
// constancia clara en los logs para que se corrijan antes de exponer el sistema.
func (c *Config) warnInsecureDefaults() {
	warnOnce.Do(func() {
		if !c.ProductionMode {
			log.Printf("ℹ️  PRODUCTION_MODE=false: modo desarrollo (auto-login /dev-login-auto habilitado).")
			return
		}

		if c.GatePassword == "fighiera2026" {
			log.Printf("🚨 SEGURIDAD: GATE_PASSWORD usa el valor por defecto en PRODUCCIÓN. Configure GATE_PASSWORD.")
		}
		if c.DBType == "postgres" && (c.DBPassword == "postgres" || c.DBPassword == "") {
			log.Printf("🚨 SEGURIDAD: DB_PASSWORD débil/por defecto en PRODUCCIÓN. Configure una contraseña fuerte.")
		}
		if c.AllowOrigins == "*" {
			log.Printf("🚨 SEGURIDAD: CORS_ALLOW_ORIGINS='*' en PRODUCCIÓN. Restrinja a los dominios permitidos.")
		}
	})
}

// getEnv returns the value of an environment variable or a fallback default.
func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if value := os.Getenv(key); value != "" {
		var i int
		fmt.Sscanf(value, "%d", &i)
		return i
	}
	return fallback
}
