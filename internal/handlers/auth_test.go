package handlers

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/template/html/v2"
	"gorm.io/gorm"
)

func TestRegistrarUsuario(t *testing.T) {
	// Setup SQLite memory database
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open memory db: %v", err)
	}

	// Migrate models
	err = db.AutoMigrate(&models.Usuario{})
	if err != nil {
		t.Fatalf("failed to migrate models: %v", err)
	}

	// Create fiber app with html engine (since handler renders templates)
	engine := html.New("../../views", ".html")
	engine.AddFunc("lte", func(a, b int) bool { return a <= b })
	engine.AddFunc("add", func(a, b int) int { return a + b })
	engine.AddFunc("formatPhone", func(s string) string { return s })
	engine.AddFunc("urlEscape", func(s string) string { return s })
	engine.AddFunc("now", func() time.Time { return time.Now() })
	engine.AddFunc("date", func(l string, t time.Time) string { return t.Format(l) })
	engine.AddFunc("safeURL", func(s string) template.URL { return template.URL(s) })
	engine.AddFunc("formatMoney", func(v float64) string { return "" })

	app := fiber.New(fiber.Config{
		Views: engine,
	})

	// Setup route
	app.Post("/register", RegistrarUsuario(db))

	// 1. Success case: register a new user
	form := url.Values{}
	form.Add("username", "Neri") // mixed case input
	form.Add("password", "secret123")
	form.Add("nombre", "Neri")
	form.Add("apellido", "Test")
	form.Add("dni", "12345678")
	form.Add("area_asignada", "GENERO")

	req := httptest.NewRequest("POST", "/register", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected status 200, got %d", resp.StatusCode)
	}

	// Verify database record
	var user models.Usuario
	if err := db.First(&user, "dni = ?", "12345678").Error; err != nil {
		t.Fatalf("user was not saved: %v", err)
	}

	if user.Username != "neri" {
		t.Errorf("expected username to be saved in lowercase 'neri', got '%s'", user.Username)
	}

	if !user.CheckPassword("secret123") {
		t.Errorf("expected password check to succeed")
	}

	// 2. Duplicate case: try to register duplicate username (neri) but with lowercase
	form2 := url.Values{}
	form2.Add("username", "neri")
	form2.Add("password", "secret123")
	form2.Add("nombre", "Neri2")
	form2.Add("apellido", "Test2")
	form2.Add("dni", "87654321")
	form2.Add("area_asignada", "GENERO")

	req2 := httptest.NewRequest("POST", "/register", strings.NewReader(form2.Encode()))
	req2.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp2, err := app.Test(req2)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}

	// It should return 422 Unprocessable Entity (since we use StatusUnprocessableEntity in conError)
	if resp2.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected status 422 for duplicate registration, got %d", resp2.StatusCode)
	}
}
