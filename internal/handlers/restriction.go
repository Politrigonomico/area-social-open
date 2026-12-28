package handlers

import (
	"time"

	"area-social-fighiera/internal/config"

	"github.com/gofiber/fiber/v2"
)

// TimeRestrictionMiddleware bloquea el acceso al sistema fuera del horario laboral (06:00 a 14:00).
func TimeRestrictionMiddleware() fiber.Handler {
	cfg := config.Load()
	return func(c *fiber.Ctx) error {
		path := c.Path()

		// Permitir siempre la ruta de "Fuera de Horario" para evitar bucles de redirección
		if path == "/fuera-de-horario" || path == "/favicon.ico" || path == "/health" {
			return c.Next()
		}

		// Cargar la zona horaria de Argentina
		loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
		if err != nil {
			// Si falla la carga de zona horaria, usamos UTC-3 manualmente como fallback
			loc = time.FixedZone("ART", -3*60*60)
		}

		now := time.Now().In(loc)
		hour := now.Hour()
		weekday := now.Weekday()

		// Restricción: Cerrado fines de semana (Sábado y Domingo)
		isWeekend := (weekday == time.Saturday || weekday == time.Sunday)

		// Restricción: Cerrado de WorkingHourEnd (inclusive) a WorkingHourStart (exclusive)
		isOutOfHours := (hour >= cfg.WorkingHourEnd || hour < cfg.WorkingHourStart)

		if isWeekend || isOutOfHours {
			if c.Get("HX-Request") != "" {
				c.Set("HX-Redirect", "/fuera-de-horario")
				return c.Status(fiber.StatusServiceUnavailable).SendString("Sistema fuera de horario.")
			}
			
			// Si es una petición API JSON, responder con error estructurado
			if len(path) >= 8 && path[:8] == "/api/v1/" {
				return c.Status(fiber.StatusServiceUnavailable).JSON(APIResponse{
					Success: false,
					Message: "El sistema se encuentra fuera de horario de funcionamiento.",
				})
			}

			return c.Redirect("/fuera-de-horario")
		}

		return c.Next()
	}
}

// RenderFueraDeHorario renderiza la vista de sistema cerrado.
func RenderFueraDeHorario(c *fiber.Ctx) error {
	return c.Render("fuera_de_horario", fiber.Map{})
}
