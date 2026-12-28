package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/gofiber/template/html/v2"

	"area-social-fighiera/internal/config"
	"area-social-fighiera/internal/database"
	"area-social-fighiera/internal/devlogger"
	"area-social-fighiera/internal/handlers"
	"area-social-fighiera/internal/models"
	"area-social-fighiera/internal/routes"
)

func main() {
	// Load configuration
	cfg := config.Load()

	// Connect to database
	db, err := database.Connect(cfg)
	if err != nil {
		log.Fatalf("Error conectando a la base de datos: %v", err)
	}

	// Run migrations
	if err := database.Migrate(db); err != nil {
		log.Fatalf("Error ejecutando migraciones: %v", err)
	}

	log.Println("✅ Migraciones ejecutadas correctamente")

	// Inicializar token de sesión persistente del servidor
	handlers.InitServerSessionToken(db)

	// Configurar callback para incidentes de error persistentes en devlogger
	devlogger.OnErrorCallback = func(errMsg string, logs []devlogger.LogSequenceItem) {
		// Serializar logs como JSON
		logsJson, jsonErr := json.Marshal(logs)
		if jsonErr != nil {
			log.Printf("Error serializando logs para incidente: %v", jsonErr)
			return
		}

		// Contar incidentes actuales para nombrar
		var count int64
		if countErr := db.Model(&models.IncidenteError{}).Count(&count).Error; countErr != nil {
			log.Printf("Error contando incidentes: %v", countErr)
			return
		}

		// Crear registro
		incidente := models.IncidenteError{
			Nombre:    fmt.Sprintf("Error %d", count+1),
			Mensaje:   errMsg,
			Detalle:   string(logsJson),
			CreatedAt: time.Now(),
		}

		if dbErr := db.Create(&incidente).Error; dbErr != nil {
			log.Printf("Error guardando incidente en base de datos: %v", dbErr)
		} else {
			log.Printf("🛡️ Incidente de error guardado en BD de forma persistente: %s", incidente.Nombre)
		}
	}

	// Backup diario automático de la base SQLite (carpeta ./backups, retención 7 días)
	database.StartBackupScheduler(db, cfg)

	// Configurar motor de plantillas HTML
	viewsDir := "./views"
	if _, err := os.Stat(viewsDir); os.IsNotExist(err) {
		if _, err := os.Stat("../../views"); err == nil {
			viewsDir = "../../views"
		} else if _, err := os.Stat("../views"); err == nil {
			viewsDir = "../views"
		}
	}
	engine := html.New(viewsDir, ".html")
	engine.AddFunc("lte", func(a, b int) bool {
		return a <= b
	})
	engine.AddFunc("add", func(a, b int) int {
		return a + b
	})
	engine.AddFunc("formatPhone", handlers.FormatPhoneForWhatsApp)
	engine.AddFunc("urlEscape", handlers.FormatMessageForURL)
	engine.AddFunc("now", func() time.Time {
		return time.Now()
	})
	engine.AddFunc("date", func(layout string, t time.Time) string {
		return t.Format(layout)
	})
	engine.AddFunc("safeURL", func(s string) template.URL {
		return template.URL(s)
	})
	engine.AddFunc("formatMoney", func(v float64) string {
		if v == 0 {
			return "—"
		}
		if v == float64(int64(v)) {
			return fmt.Sprintf("$%.0f", v)
		}
		return fmt.Sprintf("$%.2f", v)
	})

	// Create Fiber app
	app := fiber.New(fiber.Config{
		AppName:           "Área Social - Fighiera",
		Views:             engine,
		PassLocalsToViews: true,             // Inyecta c.Locals() automáticamente en todos los templates
		BodyLimit:         12 * 1024 * 1024, // 12 MB: suficiente para fotos/PDFs de expediente, acota el uso de memoria
		ProxyHeader:       fiber.HeaderXForwardedFor, // Permite leer la IP real del cliente si está detrás de un proxy (Nginx, Cloudflare, etc.)
	})

	// Middleware
	app.Use(logger.New())
	app.Use(recover.New())
	app.Use(cors.New(cors.Config{
		AllowOrigins: cfg.AllowOrigins,
		AllowMethods: "GET,POST,PUT,DELETE,OPTIONS",
		AllowHeaders: "Origin,Content-Type,Accept,Authorization",
	}))
	// Dev Logger — captura todos los requests en memoria para el panel /dev/panel
	app.Use(devlogger.Middleware())

	// Health check
	app.Get("/health", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{
			"status":  "ok",
			"service": "area-social-fighiera",
		})
	})

	// Setup routes
	routes.Setup(app, db)

	// Graceful shutdown
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-c
		log.Println("🛑 Apagando servidor...")
		_ = app.Shutdown()
	}()

	// Start server
	addr := fmt.Sprintf(":%s", cfg.ServerPort)
	log.Printf("🚀 Servidor iniciado en http://localhost%s", addr)

	if err := app.Listen(addr); err != nil {
		log.Fatalf("Error iniciando servidor: %v", err)
	}
}
