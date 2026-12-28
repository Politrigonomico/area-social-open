package handlers

import (
	"encoding/csv"
	"strings"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// ExportarSociosCSV generates a CSV file with all active beneficiaries.
func ExportarSociosCSV(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var personas []models.Persona
		if err := db.Order("apellido ASC, nombre ASC").Find(&personas).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al consultar beneficiarios: " + err.Error())
		}

		c.Set("Content-Type", "text/csv; charset=utf-8")
		c.Set("Content-Disposition", "attachment; filename=beneficiarios.csv")

		// Write UTF-8 BOM so Excel opens it with correct character encoding
		_, _ = c.Write([]byte{0xEF, 0xBB, 0xBF})

		writer := csv.NewWriter(c.Response().BodyWriter())
		
		// Write Header
		if err := writer.Write([]string{"DNI", "Nombre", "Apellido", "CalidadPersona", "Telefono", "Direccion"}); err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al escribir cabecera CSV.")
		}

		// Write Rows
		for _, p := range personas {
			row := []string{
				p.DNI,
				p.Nombre,
				p.Apellido,
				string(p.CalidadPersona),
				p.Telefono,
				p.Direccion,
			}
			if err := writer.Write(row); err != nil {
				return c.Status(fiber.StatusInternalServerError).SendString("Error al escribir registro CSV.")
			}
		}

		writer.Flush()
		return nil
	}
}

// fetchPadronSuggestions populates SugerenciasPadron for a slice of personas if a different DNI is found.
func fetchPadronSuggestions(db *gorm.DB, personas []models.Persona) {
	for idx, p := range personas {
		var sugs []models.PadronElectoral
		pQuery := db.Model(&models.PadronElectoral{})
		words := strings.Fields(p.Nombre + " " + p.Apellido)
		for _, w := range words {
			if len(w) > 2 {
				pQuery = pQuery.Where("nombre LIKE ? OR apellido LIKE ?", "%"+w+"%", "%"+w+"%")
			}
		}
		var temp []models.PadronElectoral
		if errS := pQuery.Limit(5).Find(&temp).Error; errS == nil {
			for _, e := range temp {
				if e.DNI != p.DNI {
					sugs = append(sugs, e)
				}
			}
			if len(sugs) > 0 {
				personas[idx].SugerenciasPadron = sugs
			}
		}
	}
}

// RenderAuditoria queries beneficiaries with data quality issues and renders the auditing dashboard.
func RenderAuditoria(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// --- Total personas count ---
		var totalPersonas int64
		db.Model(&models.Persona{}).Count(&totalPersonas)

		// --- Category 1: Suspicious DNI (length < 7 or > 8) ---
		var personasSospechosas []models.Persona
		err := db.Where("length(dni) < 7 OR length(dni) > 8").
			Order("apellido ASC, nombre ASC").
			Find(&personasSospechosas).Error
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al auditar beneficiarios: " + err.Error())
		}
		fetchPadronSuggestions(db, personasSospechosas)

		// --- Category 2: Historical/Incomplete records (INC% or estado=Incompleto) ---
		var registrosHistoricos []models.Persona
		err = db.Preload("Entregas.Articulo").Where("dni LIKE ? OR estado = ?", "INC%", models.EstadoIncompleto).
			Order("apellido ASC, nombre ASC").
			Find(&registrosHistoricos).Error
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al auditar registros históricos: " + err.Error())
		}
		fetchPadronSuggestions(db, registrosHistoricos)

		// --- Category 3: Missing contact info (no phone AND no address) ---
		var personasSinContacto []models.Persona
		err = db.Where("(telefono IS NULL OR telefono = '') AND (direccion IS NULL OR direccion = '')").
			Order("apellido ASC, nombre ASC").
			Find(&personasSinContacto).Error
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al auditar contactos: " + err.Error())
		}
		fetchPadronSuggestions(db, personasSinContacto)

		// --- Calculate health index ---
		totalIssues := int64(len(personasSospechosas) + len(registrosHistoricos) + len(personasSinContacto))
		indiceSalud := 100
		if totalPersonas > 0 {
			indiceSalud = int(((totalPersonas - totalIssues) * 100) / totalPersonas)
			if indiceSalud < 0 {
				indiceSalud = 0
			}
		}

		return c.Render("auditoria", fiber.Map{
			"Title":               "Auditoría de Datos",
			"TotalPersonas":       totalPersonas,
			"TotalSospechosos":    len(personasSospechosas),
			"TotalIncompletos":    len(registrosHistoricos),
			"TotalSinContacto":    len(personasSinContacto),
			"IndiceSalud":         indiceSalud,
			"PersonasSospechosas": personasSospechosas,
			"RegistrosHistoricos": registrosHistoricos,
			"PersonasSinContacto": personasSinContacto,
		}, "layout")
	}
}
