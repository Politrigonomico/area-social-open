package handlers

import (
	"fmt"
	"strings"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// ListarCitaciones returns the HTML snippet for a person's citations table.
func ListarCitaciones(db *gorm.DB, dni string) string {
	var citaciones []models.Citacion
	db.Where("persona_dni = ?", dni).Order("fecha_hora DESC").Find(&citaciones)

	if len(citaciones) == 0 {
		return `<div class="text-center py-6 text-slate-400 italic text-xs">No se registran citaciones cargadas en este perfil.</div>`
	}

	var b strings.Builder
	b.WriteString(`<div class="overflow-x-auto border border-slate-200 rounded-xl shadow-sm">
		<table class="min-w-full divide-y divide-slate-200 text-xs">
			<thead class="bg-slate-50 text-slate-500 uppercase tracking-wider font-bold">
				<tr>
					<th class="px-4 py-3 text-left">Fecha y Hora</th>
					<th class="px-4 py-3 text-left">Motivo / Citación</th>
					<th class="px-4 py-3 text-left">Solicitado Por</th>
					<th class="px-4 py-3 text-left">Estado</th>
					<th class="px-4 py-3 text-right">Acciones</th>
				</tr>
			</thead>
			<tbody class="divide-y divide-slate-100 text-slate-700 bg-white font-semibold">`)

	for _, c := range citaciones {
		estadoColor := "bg-amber-100 text-amber-800 border-amber-200"
		if c.Estado == "ASISTIO" {
			estadoColor = "bg-green-100 text-green-800 border-green-200"
		} else if c.Estado == "AUSENTE" {
			estadoColor = "bg-red-100 text-red-800 border-red-200"
		} else if c.Estado == "NOTIFICADO" {
			estadoColor = "bg-blue-100 text-blue-800 border-blue-200"
		}

		areaStr := strings.ToUpper(c.CreadoPor)
		if c.CreadoPor == "genero" {
			areaStr = "GÉNERO"
		} else if c.CreadoPor == "ninez" {
			areaStr = "NIÑEZ"
		} else if c.CreadoPor == "discapacidad" {
			areaStr = "DISCAPACIDAD"
		} else if c.CreadoPor == "especial" {
			areaStr = "CASOS ESPECIALES"
		} else if c.CreadoPor == "asistencia" {
			areaStr = "ASISTENCIA DIRECTA"
		}

		b.WriteString(fmt.Sprintf(`
			<tr class="hover:bg-slate-50/50 transition-colors">
				<td class="px-4 py-3 font-mono text-slate-500 whitespace-nowrap">%s</td>
				<td class="px-4 py-3 text-slate-900 font-bold leading-normal">%s</td>
				<td class="px-4 py-3 text-slate-500">%s</td>
				<td class="px-4 py-3">
					<span class="px-2 py-0.5 rounded-full text-[10px] font-bold border %s">%s</span>
				</td>
				<td class="px-4 py-3 text-right whitespace-nowrap space-x-1">
					<button hx-post="/api/v1/personas/%s/citaciones/%d/estado?estado=NOTIFICADO" hx-target="#citaciones-lista-container" class="px-2 py-1 bg-blue-50 text-blue-700 hover:bg-blue-100 border border-blue-200 rounded text-[10px] font-bold transition-all">Notificar</button>
					<button hx-post="/api/v1/personas/%s/citaciones/%d/estado?estado=ASISTIO" hx-target="#citaciones-lista-container" class="px-2 py-1 bg-green-50 text-green-700 hover:bg-green-100 border border-green-200 rounded text-[10px] font-bold transition-all">Asistió</button>
					<button hx-post="/api/v1/personas/%s/citaciones/%d/estado?estado=AUSENTE" hx-target="#citaciones-lista-container" class="px-2 py-1 bg-red-50 text-red-700 hover:bg-red-100 border border-red-200 rounded text-[10px] font-bold transition-all">Ausente</button>
				</td>
			</tr>`,
			c.FechaHora.Format("02/01/2006 15:04"),
			c.Motivo,
			areaStr,
			estadoColor,
			c.Estado,
			dni, c.ID,
			dni, c.ID,
			dni, c.ID,
		))
	}

	b.WriteString(`</tbody></table></div>`)
	return b.String()
}

// CrearCitacion handles registration of a new summons.
// Route: POST /api/v1/personas/:dni/citaciones
func CrearCitacion(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")
		motivo := strings.TrimSpace(c.FormValue("motivo"))
		fechaHoraStr := strings.TrimSpace(c.FormValue("fecha_hora"))

		if motivo == "" || fechaHoraStr == "" {
			return c.Status(fiber.StatusBadRequest).SendString("<div class='text-red-500 font-bold text-xs'>Todos los campos son obligatorios.</div>")
		}

		fechaHora, err := time.Parse("2006-01-02T15:04", fechaHoraStr)
		if err != nil {
			// Fallback parsing just in case
			fechaHora, err = time.Parse("2006-01-02 15:04", fechaHoraStr)
			if err != nil {
				return c.Status(fiber.StatusBadRequest).SendString("<div class='text-red-500 font-bold text-xs'>Formato de fecha inválido.</div>")
			}
		}

		// Verificar que la persona exista en el sistema
		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return c.Status(fiber.StatusNotFound).SendString("<div class='text-red-500 font-bold text-xs'>Persona no encontrada en el sistema.</div>")
			}
			return c.Status(fiber.StatusInternalServerError).SendString("Error al verificar persona")
		}

		activeArea := c.Cookies("social_area")
		if activeArea == "" {
			if localArea, ok := c.Locals("Area").(string); ok && localArea != "" {
				activeArea = localArea
			}
		}
		if activeArea == "" {
			activeArea = "asistencia"
		}

		citacion := models.Citacion{
			PersonaDNI: dni,
			Motivo:     motivo,
			FechaHora:  fechaHora,
			Estado:     "PENDIENTE",
			CreadoPor:  activeArea,
		}

		if err := db.Create(&citacion).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al crear citación")
		}

		// Push notification to chat so other departments see it
		areaStr := "Área Social"
		if activeArea == "asistencia" {
			areaStr = "Asistencia Directa"
		}

		systemMsg := models.MensajeChat{
			Area:      "sistema",
			Remitente: "P.I.G.S.",
			Mensaje:   "Se registró una citación de citar a " + persona.Nombre + " " + persona.Apellido + " (DNI: " + persona.DNI + ") por el área de " + areaStr + " para el día " + fechaHora.Format("02/01/2006 a las 15:04 hs") + ".\nMotivo: " + motivo,
			CreatedAt: time.Now(),
		}
		_ = db.Create(&systemMsg).Error

		return c.SendString(ListarCitaciones(db, dni))
	}
}

// CambiarEstadoCitacion handles changing status of summon (Notificado, Asistió, Ausente).
// Route: POST /api/v1/personas/:dni/citaciones/:id/estado
func CambiarEstadoCitacion(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")
		id := c.Params("id")
		estado := c.Query("estado")

		var citacion models.Citacion
		if err := db.First(&citacion, "id = ? AND persona_dni = ?", id, dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Citación no encontrada")
		}

		citacion.Estado = estado
		if err := db.Save(&citacion).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al actualizar estado")
		}

		return c.SendString(ListarCitaciones(db, dni))
	}
}
