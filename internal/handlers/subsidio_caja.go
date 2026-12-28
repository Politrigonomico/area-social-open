package handlers

import (
	"area-social-fighiera/internal/config"
	"area-social-fighiera/internal/models"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// GetCajaDiarios renders the list of daily subsidies for the cash desk.
func GetCajaDiarios(db *gorm.DB, cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// Check cookie auth
		if c.Cookies("caja_auth_pass") != "fighiera2026" {
			return c.Render("caja_login", fiber.Map{
				"Title": "Acceso Caja de Cobranza",
			})
		}

		// Query today's subsidies
		loc, _ := time.LoadLocation("America/Argentina/Buenos_Aires")
		now := time.Now().In(loc)
		desde := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
		hasta := desde.AddDate(0, 0, 1)

		var subsidios []models.Subsidio
		if err := db.Preload("Persona").
			Where("fecha_emision >= ? AND fecha_emision < ? AND persona_dni NOT IN ('99999999', '99999998')", desde, hasta).
			Order("fecha_emision desc").
			Find(&subsidios).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al consultar la base de datos.")
		}

		return c.Render("caja_diarios", fiber.Map{
			"Title":     "Retiros del Día - Caja de Cobranza",
			"Subsidios": subsidios,
			"Fecha":     now.Format("02/01/2006"),
		})
	}
}

// PostCajaDiariosLogin checks the password and sets cookie.
func PostCajaDiariosLogin(cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		password := c.FormValue("password")
		correctPass := "fighiera2026" // Default to fighiera2026 as per request

		if password == correctPass {
			// Set auth cookie
			c.Cookie(&fiber.Cookie{
				Name:     "caja_auth_pass",
				Value:    "fighiera2026",
				Expires:  time.Now().Add(30 * 24 * time.Hour),
				HTTPOnly: true,
				SameSite: "Lax",
				Secure:   cfg.ProductionMode,
			})
			c.Set("HX-Redirect", "/subsidios/diarios")
			return c.SendString("")
		}

		return c.SendString(`<div class="bg-rose-50 border border-rose-200 text-rose-800 p-4 rounded-xl text-xs font-bold mt-2 text-center">Clave de acceso incorrecta.</div>`)
	}
}

// PostCajaDiariosCanjear marks a subsidy as COBRADO.
func PostCajaDiariosCanjear(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// Verify auth
		if c.Cookies("caja_auth_pass") != "fighiera2026" {
			return c.Status(fiber.StatusUnauthorized).SendString("No autorizado")
		}

		uuidParam := c.Params("uuid")
		var sub models.Subsidio
		if err := db.Preload("Persona").Where("uuid = ?", uuidParam).First(&sub).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Vale no encontrado.")
		}

		if sub.Estado != "EMITIDO" {
			return c.Status(fiber.StatusBadRequest).SendString("El vale no está activo.")
		}

		now := time.Now()
		operator := "Caja de Cobranza (Sistema)"
		sub.Estado = "COBRADO"
		sub.FechaCobro = &now
		sub.OperadorCobrador = &operator

		if err := db.Save(&sub).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al guardar en base de datos.")
		}

		// Return success HTML (can replace HTMX row or button)
		return c.SendString(`
			<span class="inline-flex items-center px-2 py-0.5 rounded-full text-[10px] font-bold bg-emerald-50 text-emerald-700 border border-emerald-100">
				Cobrado
			</span>
		`)
	}
}
