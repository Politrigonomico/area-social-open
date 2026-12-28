package handlers

import (
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"

	"area-social-fighiera/internal/config"
	"area-social-fighiera/internal/models"
	"area-social-fighiera/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// FormatPhoneForWhatsApp cleans a phone number into clean international format (e.g. 5493402506339)
func FormatPhoneForWhatsApp(phone string) string {
	var sb strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			sb.WriteRune(r)
		}
	}
	digits := sb.String()
	if digits == "" {
		return ""
	}
	if len(digits) == 13 && strings.HasPrefix(digits, "549") {
		return digits
	}
	if len(digits) == 12 && strings.HasPrefix(digits, "54") {
		return "549" + digits[2:]
	}
	if len(digits) == 11 && strings.HasPrefix(digits, "15") {
		return "549" + digits[2:]
	}
	if len(digits) == 10 {
		return "549" + digits
	}
	return digits
}

// FormatMessageForURL query escapes text for URL, replacing spaces with %20 and newlines with %0A.
func FormatMessageForURL(text string) string {
	escaped := strings.ReplaceAll(text, "\r\n", "\n")
	escaped = strings.ReplaceAll(escaped, "\r", "\n")
	var sb strings.Builder
	for _, r := range escaped {
		switch r {
		case ' ':
			sb.WriteString("%20")
		case '\n':
			sb.WriteString("%0A")
		case ',':
			sb.WriteString("%2C")
		case '?':
			sb.WriteString("%3F")
		case '!':
			sb.WriteString("%21")
		case ':':
			sb.WriteString("%3A")
		case '=':
			sb.WriteString("%3D")
		case '&':
			sb.WriteString("%26")
		default:
			str := string(r)
			if strings.ContainsAny(str, "/#[]@;\"'<>{}^|`\\") {
				sb.WriteString(strings.ReplaceAll(url.QueryEscape(str), "+", "%20"))
			} else {
				sb.WriteRune(r)
			}
		}
	}
	return sb.String()
}


// RenderNotificaciones renders the panel to send bulk emails to beneficiaries.
func RenderNotificaciones(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var totalBeneficiarios int64
		db.Model(&models.Persona{}).Count(&totalBeneficiarios)

		var totalConEmail int64
		db.Model(&models.Persona{}).Where("email IS NOT NULL AND email != ''").Count(&totalConEmail)

		var totalConTelefono int64
		db.Model(&models.Persona{}).Where("telefono IS NOT NULL AND telefono != ''").Count(&totalConTelefono)

		var totalContactables int64
		db.Model(&models.Persona{}).Where("(email IS NOT NULL AND email != '') OR (telefono IS NOT NULL AND telefono != '')").Count(&totalContactables)

		// Group counts by vulnerability status
		var stats []struct {
			CalidadPersona models.CalidadPersona
			Count          int64
		}
		db.Model(&models.Persona{}).
			Select("calidad_persona, COUNT(*) as count").
			Where("email IS NOT NULL AND email != ''").
			Group("calidad_persona").
			Scan(&stats)

		statsMap := make(map[string]int64)
		for _, s := range stats {
			statsMap[string(s.CalidadPersona)] = s.Count
		}

		// Fetch all personas with valid email or phone, limited to 15 to not overload the server
		var destinatarios []models.Persona
		db.Where("(email IS NOT NULL AND email != '') OR (telefono IS NOT NULL AND telefono != '')").
			Order("apellido ASC, nombre ASC").
			Limit(15).
			Find(&destinatarios)

		// Load message templates from DB
		var plantillas []models.PlantillaMensaje
		db.Order("nombre ASC").Find(&plantillas)

		return c.Render("notificaciones", fiber.Map{
			"Title":              "Notificaciones Masivas",
			"TotalBeneficiarios": totalBeneficiarios,
			"TotalConEmail":      totalConEmail,
			"TotalConTelefono":   totalConTelefono,
			"TotalContactables":  totalContactables,
			"Stats":              statsMap,
			"Destinatarios":      destinatarios,
			"Plantillas":         plantillas,
		}, "layout")
	}
}

// BuscarDestinatariosNotificacion handles HTMX search for notifications panel.
// Route: GET /api/notificaciones/buscar
func BuscarDestinatariosNotificacion(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		term := strings.TrimSpace(c.Query("q"))

		query := db.Model(&models.Persona{}).
			Where("(email IS NOT NULL AND email != '') OR (telefono IS NOT NULL AND telefono != '')")

		if term != "" {
			words := strings.Fields(term)
			for _, word := range words {
				likeWord := "%" + word + "%"
				query = query.Where("(nombre LIKE ? OR apellido LIKE ? OR dni LIKE ?)", likeWord, likeWord, likeWord)
			}
		}

		var destinatarios []models.Persona
		if err := query.Order("apellido ASC, nombre ASC").Limit(15).Find(&destinatarios).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("<tr><td colspan='5' class='px-4 py-8 text-center text-red-500'>Error al buscar destinatarios</td></tr>")
		}

		return c.Render("components/notificaciones_rows", fiber.Map{
			"Destinatarios": destinatarios,
		})
	}
}


// SendMassNotification handles the broadcast sending process for specific alert types.
func SendMassNotification(db *gorm.DB, cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		tipoAlerta := c.FormValue("tipo_alerta")

		// Look up message template from database
		var plantilla models.PlantillaMensaje
		if err := db.Where("clave = ?", tipoAlerta).First(&plantilla).Error; err != nil {
			return c.Status(fiber.StatusBadRequest).SendString(
				"<div class='bg-amber-50 border border-amber-200 text-amber-800 p-4 rounded-lg text-sm mb-4'><strong>Tipo de aviso inválido:</strong> No se encontró la plantilla seleccionada.</div>",
			)
		}

		// Filter active personas with email
		var destinatarios []models.Persona
		err := db.Where("email IS NOT NULL AND email != ''").Find(&destinatarios).Error
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al consultar destinatarios: " + err.Error())
		}

		count := len(destinatarios)
		if count == 0 {
			return c.Status(fiber.StatusOK).SendString(
				"<div class='bg-amber-50 border border-amber-200 text-amber-800 p-4 rounded-lg text-sm mb-4'><strong>Sin destinatarios:</strong> No hay beneficiarios con correo registrado para notificar.</div>",
			)
		}

		asunto := plantilla.Asunto
		rawBody := plantilla.Cuerpo

		// Trigger background sending and log timestamp to database to avoid duplicates
		go func(people []models.Persona, sub, body, alertType string, gdb *gorm.DB) {
			log.Printf("📢 Iniciando envío masivo de alertas '%s' a %d destinatarios...", alertType, len(people))
			
			// Base HTML template with official email, phone, and branding
			htmlWrapper := fmt.Sprintf(`
			<!DOCTYPE html>
			<html>
			<head>
				<style>
					body { font-family: 'Helvetica Neue', Arial, sans-serif; color: #334155; line-height: 1.6; margin: 0; padding: 0; }
					.container { max-width: 600px; margin: 0 auto; border: 1px solid #e2e8f0; border-radius: 8px; overflow: hidden; }
					.header { background-color: #0c4a6e; padding: 24px; text-align: center; color: #ffffff; }
					.header h1 { margin: 0; font-size: 20px; letter-spacing: 0.5px; }
					.content { padding: 32px; background-color: #ffffff; }
					.footer { background-color: #f8fafc; padding: 16px; text-align: center; font-size: 11px; color: #94a3b8; border-top: 1px solid #e2e8f0; }
					.footer a { color: #0284c7; text-decoration: none; }
				</style>
			</head>
			<body>
				<div class="container">
					<div class="header">
						<h1>ÁREA SOCIAL — COMUNA DE FIGHIERA</h1>
					</div>
					<div class="content">
						%%s
					</div>
					<div class="footer">
						Secretaría de Área Social de la Comuna de Fighiera<br>
						Teléfono de contacto oficial: <strong>%s</strong> | Email: %s<br>
						Si deseas desuscribirte o actualizar tus datos, por favor comunícate directamente.
					</div>
				</div>
			</body>
			</html>
			`, config.OFICIAL_TELEFONO, config.OFICIAL_EMAIL)

			successMailCount := 0
			nowTime := time.Now()

			for _, p := range people {
				emailToSend, recipientName, relationMsg := findNotificationEmail(gdb, p)
				if emailToSend == "" {
					continue
				}

				// Construct personalized text
				saludo := fmt.Sprintf("<p>Hola <strong>%s</strong>%s,</p>", recipientName, relationMsg)
				mainMsg := fmt.Sprintf("<p>%s</p>", strings.ReplaceAll(body, "\n", "<br>"))
				fullHtmlContent := fmt.Sprintf(htmlWrapper, saludo+mainMsg)

				if errMail := services.SendEmail(cfg, emailToSend, sub, fullHtmlContent); errMail == nil {
					successMailCount++
					// Save the timestamp to avoid duplicate notifications and log in GORM
					gdb.Model(&p).Update("ultima_notificacion", nowTime)
					log.Printf("✅ [Envío Exitoso] Notificado %s (%s) el %s", recipientName, emailToSend, nowTime.Format("02/01/2006 15:04:05"))
				} else {
					log.Printf("❌ Fallo al notificar a %s: %s", emailToSend, errMail.Error())
				}
			}
			log.Printf("📢 Notificación masiva completada. %d/%d correos de alerta procesados.", successMailCount, len(people))
		}(destinatarios, asunto, rawBody, tipoAlerta, db)

		return c.Status(fiber.StatusOK).SendString(
			fmt.Sprintf(
				"<div class='bg-green-50 border border-green-200 text-green-800 p-4 rounded-lg text-sm mb-4'>"+
					"<strong>¡Envío de alerta '%s' iniciado!</strong> Se están procesando %d correos en segundo plano. Se actualizará la fecha de notificación de cada socio para control de auditoría."+
					"</div>", asunto, count,
			),
		)
	}
}

// SendIndividualNotification handles a targeted SMTP alert send to a single beneficiary, limited to once per calendar day.
func SendIndividualNotification(db *gorm.DB, cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString(
				`<span class="px-2 py-1 rounded text-[10px] font-bold border bg-red-50 text-red-700 border-red-200">Socio no encontrado</span>`,
			)
		}

		emailToSend, recipientName, relationMsg := findNotificationEmail(db, persona)

		if emailToSend == "" {
			return c.Status(fiber.StatusBadRequest).SendString(
				`<span class="px-2 py-1 rounded text-[10px] font-bold border bg-amber-50 text-amber-700 border-amber-200">Sin correo</span>`,
			)
		}

		// Anti-spam control: Once per calendar day (TEMPORARILY DISABLED FOR TESTING)
		now := time.Now()
		/*
		if persona.UltimaNotificacion != nil && persona.UltimaNotificacion.Format("2006-01-02") == now.Format("2006-01-02") {
			return c.Status(fiber.StatusTooManyRequests).SendString(
				`<span class="px-2 py-1 rounded text-[10px] font-bold border bg-amber-50 text-amber-700 border-amber-200" title="Ya notificado hoy. Evite el spam masivo.">Ya notificado hoy</span>`,
			)
		}
		*/

		tipoAlerta := c.FormValue("tipo_alerta")

		// Look up message template from database
		var plantilla models.PlantillaMensaje
		if err := db.Where("clave = ?", tipoAlerta).First(&plantilla).Error; err != nil {
			return c.Status(fiber.StatusBadRequest).SendString(
				`<span class="px-2 py-1 rounded text-[10px] font-bold border bg-red-50 text-red-700 border-red-200">Plantilla no encontrada</span>`,
			)
		}

		asunto := plantilla.Asunto
		bodyText := strings.ReplaceAll(plantilla.Cuerpo, "\n", " ")

		// Base HTML template
		htmlWrapper := fmt.Sprintf(`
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
					<p>Hola <strong>%s</strong>%s,</p>
					<p>%s</p>
				</div>
				<div class="footer">
					Teléfono de contacto oficial: <strong>%s</strong> | Email: %s
				</div>
			</div>
		</body>
		</html>
		`, recipientName, relationMsg, bodyText, config.OFICIAL_TELEFONO, config.OFICIAL_EMAIL)

		// Send email (asynchronously to keep UI instant, but update db immediately)
		go func(p models.Persona, sub, html, toMail string) {
			if errMail := services.SendEmail(cfg, toMail, sub, html); errMail != nil {
				log.Printf("❌ Fallo al notificar individualmente a %s: %s", toMail, errMail.Error())
			}
		}(persona, asunto, htmlWrapper, emailToSend)

		// Save notification log
		if err := db.Model(&persona).Update("ultima_notificacion", now).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString(
				`<span class="px-2 py-1 rounded text-[10px] font-bold border bg-red-50 text-red-700 border-red-200">Error BD</span>`,
			)
		}

		log.Printf("✅ [Envío Exitoso Individual] Notificado DNI %s (%s) hoy %s", persona.DNI, emailToSend, now.Format("02/01/2006 15:04:05"))

		c.Set("HX-Trigger", "notificadoExito")
		return c.SendString(
			`<span class="px-2 py-1 rounded text-[10px] font-bold border bg-green-50 text-green-700 border-green-200" title="Notificado con éxito">¡Notificado!</span>`,
		)
	}
}
