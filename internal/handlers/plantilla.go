package handlers

import (
	"fmt"
	"strings"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// ListPlantillas returns all message templates as JSON (used by the frontend JS).
// Route: GET /api/plantillas
func ListPlantillas(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var plantillas []models.PlantillaMensaje
		if err := db.Order("nombre ASC").Find(&plantillas).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		return c.JSON(plantillas)
	}
}

// RenderPlantillasOptions returns <option> elements for each template (used by HTMX to refresh select).
// Route: GET /api/plantillas/options
func RenderPlantillasOptions(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var plantillas []models.PlantillaMensaje
		if err := db.Order("nombre ASC").Find(&plantillas).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("<option>Error al cargar plantillas</option>")
		}

		var sb strings.Builder
		for _, p := range plantillas {
			sb.WriteString(fmt.Sprintf(`<option value="%s">%s</option>`, p.Clave, p.Nombre))
		}
		return c.SendString(sb.String())
	}
}

// CreatePlantilla creates a new message template.
// Route: POST /api/plantillas
func CreatePlantilla(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		clave := strings.TrimSpace(c.FormValue("clave"))
		nombre := strings.TrimSpace(c.FormValue("nombre"))
		asunto := strings.TrimSpace(c.FormValue("asunto"))
		cuerpo := strings.TrimSpace(c.FormValue("cuerpo"))

		if clave == "" || nombre == "" || asunto == "" || cuerpo == "" {
			return c.Status(fiber.StatusBadRequest).SendString(
				`<div class="bg-amber-50 border border-amber-200 text-amber-800 p-3 rounded-lg text-xs">Todos los campos son obligatorios.</div>`,
			)
		}

		// Normalize clave: uppercase, replace spaces with underscores
		clave = strings.ToUpper(strings.ReplaceAll(clave, " ", "_"))

		// Check for duplicate
		var count int64
		db.Model(&models.PlantillaMensaje{}).Where("clave = ?", clave).Count(&count)
		if count > 0 {
			return c.Status(fiber.StatusConflict).SendString(
				`<div class="bg-amber-50 border border-amber-200 text-amber-800 p-3 rounded-lg text-xs">Ya existe una plantilla con esa clave identificadora.</div>`,
			)
		}

		p := models.PlantillaMensaje{
			Clave:  clave,
			Nombre: nombre,
			Asunto: asunto,
			Cuerpo: cuerpo,
		}
		if err := db.Create(&p).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString(
				fmt.Sprintf(`<div class="bg-red-50 border border-red-200 text-red-800 p-3 rounded-lg text-xs">Error al crear la plantilla: %s</div>`, err.Error()),
			)
		}

		c.Set("HX-Trigger", "plantillaChanged")
		return c.SendString(
			fmt.Sprintf(`<div class="bg-green-50 border border-green-200 text-green-800 p-3 rounded-lg text-xs">✅ Plantilla <strong>%s</strong> creada exitosamente.</div>`, nombre),
		)
	}
}

// UpdatePlantilla edits an existing message template.
// Route: PUT /api/plantillas/:id
func UpdatePlantilla(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")
		var p models.PlantillaMensaje
		if err := db.First(&p, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString(
				`<div class="bg-red-50 border border-red-200 text-red-800 p-3 rounded-lg text-xs">Plantilla no encontrada.</div>`,
			)
		}

		nombre := strings.TrimSpace(c.FormValue("nombre"))
		asunto := strings.TrimSpace(c.FormValue("asunto"))
		cuerpo := strings.TrimSpace(c.FormValue("cuerpo"))

		if nombre == "" || asunto == "" || cuerpo == "" {
			return c.Status(fiber.StatusBadRequest).SendString(
				`<div class="bg-amber-50 border border-amber-200 text-amber-800 p-3 rounded-lg text-xs">Nombre, asunto y cuerpo son obligatorios.</div>`,
			)
		}

		p.Nombre = nombre
		p.Asunto = asunto
		p.Cuerpo = cuerpo

		if err := db.Save(&p).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString(
				fmt.Sprintf(`<div class="bg-red-50 border border-red-200 text-red-800 p-3 rounded-lg text-xs">Error al guardar: %s</div>`, err.Error()),
			)
		}

		c.Set("HX-Trigger", "plantillaChanged")
		return c.SendString(
			fmt.Sprintf(`<div class="bg-green-50 border border-green-200 text-green-800 p-3 rounded-lg text-xs">✅ Plantilla <strong>%s</strong> actualizada correctamente.</div>`, nombre),
		)
	}
}

// DeletePlantilla removes a message template.
// Route: DELETE /api/plantillas/:id
func DeletePlantilla(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")
		var p models.PlantillaMensaje
		if err := db.First(&p, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString(
				`<div class="bg-red-50 border border-red-200 text-red-800 p-3 rounded-lg text-xs">Plantilla no encontrada.</div>`,
			)
		}

		if err := db.Delete(&p).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString(
				fmt.Sprintf(`<div class="bg-red-50 border border-red-200 text-red-800 p-3 rounded-lg text-xs">Error al eliminar: %s</div>`, err.Error()),
			)
		}

		c.Set("HX-Trigger", "plantillaChanged")
		return c.SendString(
			fmt.Sprintf(`<div class="bg-green-50 border border-green-200 text-green-800 p-3 rounded-lg text-xs">🗑️ Plantilla <strong>%s</strong> eliminada.</div>`, p.Nombre),
		)
	}
}

// GetPlantilla returns a single template as JSON (for populating the edit form via JS fetch).
// Route: GET /api/plantillas/:id
func GetPlantilla(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")
		var p models.PlantillaMensaje
		if err := db.First(&p, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "not found"})
		}
		return c.JSON(p)
	}
}
