package handlers

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"area-social-fighiera/internal/config"
	"area-social-fighiera/internal/models"
	"area-social-fighiera/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// TurnoView embeds Turno and adds fields for frontend actions.
type TurnoView struct {
	models.Turno
	Telefono    string
	Email       string
	WhatsappURL string
}

func getTurnosViews(db *gorm.DB, turnos []models.Turno) []TurnoView {
	viewsList := make([]TurnoView, len(turnos))
	for i, t := range turnos {
		var p models.Persona
		db.Where("dni = ?", t.DniBeneficiario).First(&p)
		
		telFormated := ""
		emailVal := ""
		waURL := ""
		if p.DNI != "" {
			if p.Email != nil {
				emailVal = *p.Email
			}
			if p.Telefono != "" {
				telFormated = FormatPhoneForWhatsApp(p.Telefono)
				msgText := fmt.Sprintf("Hola %s, le recordamos su turno para el área de %s reservado el %s. Motivo: %s. Comuna de Fighiera.", t.NombreBeneficiario, areaNombre(t.AreaDestino), t.FechaHora, t.Motivo)
				waURL = "https://wa.me/" + telFormated + "?text=" + FormatMessageForURL(msgText)
			}
		}
		
		viewsList[i] = TurnoView{
			Turno:       t,
			Telefono:    telFormated,
			Email:       emailVal,
			WhatsappURL: waURL,
		}
	}
	return viewsList
}

// RenderMercaderiaTurnos renders the main turnos management page.
// Route: GET /asistencia/turnos
func RenderMercaderiaTurnos(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var turnos []models.Turno
		db.Order("created_at DESC").Find(&turnos)

		return c.Render("asistencia_turnos", fiber.Map{
			"Area":   "asistencia",
			"Title":  "Gestión de Turnos y Derivaciones",
			"Turnos": getTurnosViews(db, turnos),
		}, "layout")
	}
}

// AsignarTurno creates a new Turno and returns the updated turnos table HTML.
// Route: POST /api/turnos/assign
func AsignarTurno(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := strings.TrimSpace(c.FormValue("dni_beneficiario"))
		nombre := strings.TrimSpace(c.FormValue("nombre_beneficiario"))
		areaDestino := strings.TrimSpace(c.FormValue("area_destino"))
		fechaHora := strings.TrimSpace(c.FormValue("fecha_hora"))
		motivo := strings.TrimSpace(c.FormValue("motivo"))

		if dni == "" || nombre == "" || areaDestino == "" || fechaHora == "" || motivo == "" {
			return c.Status(fiber.StatusBadRequest).SendString("<div class='text-red-500 font-bold p-3'>Todos los campos son obligatorios.</div>")
		}

		// Reformat fecha_hora for display (YYYY-MM-DDTHH:MM -> DD/MM/YYYY HH:MM)
		parts := strings.Split(fechaHora, "T")
		if len(parts) == 2 {
			dateParts := strings.Split(parts[0], "-")
			if len(dateParts) == 3 {
				fechaHora = dateParts[2] + "/" + dateParts[1] + "/" + dateParts[0] + " " + parts[1]
			}
		}

		// Auto-create Persona in unified base if not exists (with default HabilitadoAsistencia = false)
		var persona models.Persona
		err := db.First(&persona, "dni = ?", dni).Error
		if err == gorm.ErrRecordNotFound {
			var apellido, nombreReal string
			if idx := strings.Index(nombre, ","); idx != -1 {
				apellido = strings.TrimSpace(nombre[:idx])
				nombreReal = strings.TrimSpace(nombre[idx+1:])
			} else {
				partsName := strings.Fields(nombre)
				if len(partsName) > 1 {
					apellido = partsName[0]
					nombreReal = strings.Join(partsName[1:], " ")
				} else {
					apellido = nombre
					nombreReal = "—"
				}
			}

			newPersona := models.Persona{
				DNI:                  dni,
				Nombre:               nombreReal,
				Apellido:             apellido,
				Estado:               models.EstadoIncompleto,
				CalidadPersona:       models.CalidadSituacionMedia,
				Activo:               true,
				HabilitadoAsistencia: false,
			}
			if err := db.Create(&newPersona).Error; err != nil {
				return c.Status(fiber.StatusInternalServerError).SendString("<div class='text-red-500 font-bold p-3'>Error al registrar perfil: " + err.Error() + "</div>")
			}
		}

		turno := models.Turno{
			DniBeneficiario:    dni,
			NombreBeneficiario: nombre,
			AreaDestino:        areaDestino,
			Motivo:             motivo,
			FechaHora:          fechaHora,
			Estado:             "PENDIENTE",
			CreadoPor:          "Asistencia",
		}

		if err := db.Create(&turno).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("<div class='text-red-500 font-bold p-3'>Error al registrar turno: " + err.Error() + "</div>")
		}

		// Render the updated table list
		var turnos []models.Turno
		db.Order("created_at DESC").Find(&turnos)

		return c.Render("components/turnos_table", fiber.Map{
			"Turnos": getTurnosViews(db, turnos),
		})
	}
}

// ListarTurnosEmitidos lists all turnos for rendering inside the table container.
// Route: GET /api/turnos/emitidos
func ListarTurnosEmitidos(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var turnos []models.Turno
		db.Order("created_at DESC").Find(&turnos)

		return c.Render("components/turnos_table", fiber.Map{
			"Turnos": getTurnosViews(db, turnos),
		})
	}
}

// MarcarTurnoAtendido marks a specific turno as ATENDIDO and returns an empty string to remove the row.
// Route: POST /api/turnos/:id/atender
func MarcarTurnoAtendido(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		idStr := c.Params("id")
		id, err := strconv.Atoi(idStr)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de turno inválido")
		}

		var turno models.Turno
		if err := db.First(&turno, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Turno no encontrado")
		}

		turno.Estado = "ATENDIDO"
		if err := db.Save(&turno).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al actualizar estado: " + err.Error())
		}

		// Automatically occupy the matching office dynamically
		var oficina models.Oficina
		area := turno.AreaDestino
		if area == "ESPECIAL" {
			area = "DISCAPACIDAD"
		}
		
		// 1. Try to see if this area already has an occupied office
		err = db.Where("(area_responsible = ? OR area_responsable = ?) AND estado = ?", area, area, "OCUPADA").First(&oficina).Error
		if err != nil {
			// 2. If not, try to find a free office
			err = db.Where("estado = ?", "LIBRE").Order("numero ASC").First(&oficina).Error
		}
		
		// 3. Fallback to any office if all else fails
		if err != nil {
			err = db.Order("numero ASC").First(&oficina).Error
		}
		
		if err == nil {
			oficina.Estado = "OCUPADA"
			oficina.AreaResponsable = area
			oficina.DniAtendido = turno.DniBeneficiario
			oficina.NombreAtendido = turno.NombreBeneficiario
			oficina.UltimaActualizacion = time.Now()
			_ = db.Save(&oficina).Error
		}

		// Trigger refresh of offices on frontend
		c.Set("HX-Trigger-After-Swap", "refreshOficinas")

		// Return empty response so HTMX outerHTML swap removes the row
		return c.SendString("")
	}
}

// RenderEditarTurnoRow renders the inline edit row for a Turno.
// Route: GET /api/turnos/:id/editar
func RenderEditarTurnoRow(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		idStr := c.Params("id")
		id, err := strconv.Atoi(idStr)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de turno inválido")
		}

		var turno models.Turno
		if err := db.First(&turno, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Turno no encontrado")
		}

		return c.Render("components/turno_edit_row", fiber.Map{
			"Turno": turno,
		})
	}
}

// UpdateTurno updates an existing Turno.
// Route: POST /api/turnos/:id/update
func UpdateTurno(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		idStr := c.Params("id")
		id, err := strconv.Atoi(idStr)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de turno inválido")
		}

		var turno models.Turno
		if err := db.First(&turno, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Turno no encontrado")
		}

		turno.DniBeneficiario = strings.TrimSpace(c.FormValue("dni_beneficiario"))
		turno.NombreBeneficiario = strings.TrimSpace(c.FormValue("nombre_beneficiario"))
		turno.AreaDestino = strings.TrimSpace(c.FormValue("area_destino"))
		turno.Motivo = strings.TrimSpace(c.FormValue("motivo"))
		
		fechaHora := strings.TrimSpace(c.FormValue("fecha_hora"))
		if strings.Contains(fechaHora, "T") {
			parts := strings.Split(fechaHora, "T")
			if len(parts) == 2 {
				dateParts := strings.Split(parts[0], "-")
				if len(dateParts) == 3 {
					fechaHora = dateParts[2] + "/" + dateParts[1] + "/" + dateParts[0] + " " + parts[1]
				}
			}
		}
		turno.FechaHora = fechaHora

		if err := db.Save(&turno).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al actualizar turno")
		}

		var turnos []models.Turno
		db.Order("created_at DESC").Find(&turnos)
		return c.Render("components/turnos_table", fiber.Map{
			"Turnos": getTurnosViews(db, turnos),
		})
	}
}

// EliminarTurno deletes a Turno from the database.
// Route: DELETE /api/turnos/:id
func EliminarTurno(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		idStr := c.Params("id")
		id, err := strconv.Atoi(idStr)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de turno inválido")
		}

		if err := db.Delete(&models.Turno{}, id).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al eliminar turno: " + err.Error())
		}

		var turnos []models.Turno
		db.Order("created_at DESC").Find(&turnos)
		return c.Render("components/turnos_table", fiber.Map{
			"Turnos": getTurnosViews(db, turnos),
		})
	}
}

// NotificarTurnoEmail sends an email notification to the beneficiary for their Turno.
// Route: POST /api/turnos/:id/notificar/email
func NotificarTurnoEmail(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		idStr := c.Params("id")
		id, err := strconv.Atoi(idStr)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de turno inválido")
		}

		var turno models.Turno
		if err := db.First(&turno, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Turno no encontrado")
		}

		var persona models.Persona
		if err := db.Where("dni = ?", turno.DniBeneficiario).First(&persona).Error; err != nil {
			return c.SendString(`<span class="px-2 py-1 rounded text-[10px] font-bold border bg-amber-50 text-amber-700 border-amber-200">Sin ficha</span>`)
		}

		if persona.Email == nil || *persona.Email == "" {
			return c.SendString(`<span class="px-2 py-1 rounded text-[10px] font-bold border bg-amber-50 text-amber-700 border-amber-200">Sin email</span>`)
		}

		cfg := config.Load()
		asunto := "Notificación de Turno - Comuna de Fighiera"
		
		body := fmt.Sprintf(`
		<!DOCTYPE html>
		<html>
		<head>
			<style>
				body { font-family: 'Helvetica Neue', Arial, sans-serif; color: #334155; line-height: 1.6; margin: 0; padding: 0; }
				.container { max-width: 600px; margin: 0 auto; border: 1px solid #e2e8f0; border-radius: 8px; overflow: hidden; }
				.header { background-color: #0c4a6e; padding: 20px; text-align: center; color: #ffffff; }
				.header h1 { margin: 0; font-size: 18px; }
				.content { padding: 30px; background-color: #ffffff; }
				.footer { background-color: #f8fafc; padding: 16px; text-align: center; font-size: 11px; color: #94a3b8; border-top: 1px solid #e2e8f0; }
			</style>
		</head>
		<body>
			<div class="container">
				<div class="header">
					<h1>COMUNA DE FIGHIERA — ÁREA SOCIAL</h1>
				</div>
				<div class="content">
					<p>Hola <strong>%s %s</strong>,</p>
					<p>Le recordamos que se ha registrado / reasignado un turno de atención en nuestras oficinas:</p>
					<p>📅 <strong>Fecha y Hora:</strong> %s</p>
					<p>🏢 <strong>Área de Atención:</strong> %s</p>
					<p>📝 <strong>Motivo:</strong> %s</p>
					<br>
					<p>Por favor, recuerde presentarse con su DNI original 10 minutos antes.</p>
				</div>
				<div class="footer">
					Teléfono de contacto oficial: <strong>%s</strong> | Email: %s
				</div>
			</div>
		</body>
		</html>
		`, persona.Nombre, persona.Apellido, turno.FechaHora, areaNombre(turno.AreaDestino), turno.Motivo, config.OFICIAL_TELEFONO, config.OFICIAL_EMAIL)

		go func(emailStr, sub, html string) {
			_ = services.SendEmail(cfg, emailStr, sub, html)
		}(*persona.Email, asunto, body)

		return c.SendString(`<span class="px-2 py-1 rounded text-[10px] font-bold border bg-green-50 text-green-700 border-green-200">¡Notificado!</span>`)
	}
}

// RenderComprobanteTurno renders the printable receipt page for a Turno.
// Route: GET /api/turnos/:id/comprobante
func RenderComprobanteTurno(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		idStr := c.Params("id")
		id, err := strconv.Atoi(idStr)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de turno inválido")
		}

		var turno models.Turno
		if err := db.First(&turno, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Turno no encontrado")
		}

		var persona models.Persona
		db.Where("dni = ?", turno.DniBeneficiario).First(&persona)

		return c.Render("comprobante_turno", fiber.Map{
			"Turno":         turno,
			"Persona":       persona,
			"AreaNombre":    areaNombre(turno.AreaDestino),
			"FechaEmision":  time.Now().Format("02/01/2006 15:04"),
		})
	}
}
