package handlers

import (
	"strconv"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// profesionalesActivos devuelve el listado de profesionales activos ordenado
// por nombre (lista única usada por las fichas de todas las áreas).
func profesionalesActivos(db *gorm.DB) []models.Profesional {
	var profesionales []models.Profesional
	db.Where("activo = ?", true).Order("nombre ASC").Find(&profesionales)
	return profesionales
}

// resolverProfesional interpreta el campo profesional_id del formulario de
// entrevista. Si se seleccionó un profesional registrado devuelve su ID y, si
// el campo de texto venía vacío, completa el nombre desde el registro.
func resolverProfesional(db *gorm.DB, c *fiber.Ctx, profesional *string) *uint {
	profIDStr := c.FormValue("profesional_id")
	if profIDStr == "" || profIDStr == "custom" {
		return nil
	}
	profID, err := strconv.ParseUint(profIDStr, 10, 64)
	if err != nil {
		return nil
	}
	uintID := uint(profID)
	if *profesional == "" {
		var prof models.Profesional
		if db.First(&prof, uintID).Error == nil {
			*profesional = prof.Nombre
		}
	}
	return &uintID
}

// Route: GET /profesionales (Eliminado, ahora se auto-gestionan desde /mi-perfil)
