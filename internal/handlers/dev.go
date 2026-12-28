package handlers

import (
	"encoding/json"
	"fmt"
	"time"

	"area-social-fighiera/internal/devlogger"
	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// ---- Dev Panel Handler ----

// DevPanelData holds all data rendered in the dev panel view.
type DevPanelData struct {
	Title     string
	Stats     devlogger.Stats
	Requests  []RequestRow
	AppLogs   []AppLogRow
	Errors    []AppLogRow
	Incidents []IncidentView
	Tab       string // "requests" | "logs" | "errors" | "system" | "incidents"
}

// IncidentView is a view representation of a stored error incident
type IncidentView struct {
	ID        uint
	Nombre    string
	Mensaje   string
	Logs      []devlogger.LogSequenceItem
	CreatedAt time.Time
}

// RequestRow is a view-friendly representation of a request entry.
type RequestRow struct {
	Time       string
	Method     string
	Path       string
	Status     int
	StatusText string
	StatusClass string
	Latency    string
	IP         string
	User       string
	HasError   bool
	Error      string
}

// AppLogRow is a view-friendly representation of an app log entry.
type AppLogRow struct {
	Time      string
	Level     string
	LevelClass string
	Message   string
	Source    string
	Extra     map[string]string
}

// RenderDevPanel serves the developer panel page.
// Route: GET /dev/panel
// Access: ADMIN role only — hidden from normal navigation.
func RenderDevPanel(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		tab := c.Query("tab", "requests")

		stats := devlogger.Logger.Stats()
		rawRequests := devlogger.Logger.Requests(150)
		rawAppLogs := devlogger.Logger.AppLogs(200)
		rawErrors := devlogger.Logger.Errors(100)

		requests := make([]RequestRow, 0, len(rawRequests))
		for _, r := range rawRequests {
			row := RequestRow{
				Time:     formatDevTime(r.Timestamp),
				Method:   r.Method,
				Path:     r.Path,
				Status:   r.StatusCode,
				Latency:  fmt.Sprintf("%.2fms", float64(r.Latency.Microseconds())/1000),
				IP:       r.IP,
				User:     r.UserEmail,
				HasError: r.Error != "",
				Error:    r.Error,
			}
			row.StatusText, row.StatusClass = statusInfo(r.StatusCode)
			requests = append(requests, row)
		}

		appLogs := toAppLogRows(rawAppLogs)
		errors := toAppLogRows(rawErrors)

		// Query persistent incidents
		var rawIncidents []models.IncidenteError
		db.Order("created_at DESC").Find(&rawIncidents)

		incidents := make([]IncidentView, 0, len(rawIncidents))
		for _, inc := range rawIncidents {
			var logs []devlogger.LogSequenceItem
			_ = json.Unmarshal([]byte(inc.Detalle), &logs)

			incidents = append(incidents, IncidentView{
				ID:        inc.ID,
				Nombre:    inc.Nombre,
				Mensaje:   inc.Mensaje,
				Logs:      logs,
				CreatedAt: inc.CreatedAt,
			})
		}

		// Obtener usuarios pendientes y activos para el tab de operadores de dev
		var devPendientes []models.Usuario
		db.Where("aprobado = ? AND activo = ?", false, true).Order("created_at ASC").Find(&devPendientes)

		var devActivos []models.Usuario
		db.Where("aprobado = ? AND activo = ?", true, true).Order("rol ASC, apellido ASC").Find(&devActivos)

		// Lógica del Tab de Chat Logs
		type ChatMsgGroup struct {
			Fecha string
			Total int
		}
		var groups []ChatMsgGroup
		// Agrupar mensajes del chat público por fecha
		db.Raw(`
			SELECT TO_CHAR(created_at, 'DD/MM/YYYY') as fecha, COUNT(*) as total 
			FROM mensaje_chats 
			GROUP BY TO_CHAR(created_at, 'DD/MM/YYYY') 
			ORDER BY TO_CHAR(created_at, 'DD/MM/YYYY') DESC
		`).Scan(&groups)

		// Consultar si hay una fecha específica seleccionada
		fechaSeleccionada := c.Query("chat_fecha")
		var selectedMessages []models.MensajeChat
		if fechaSeleccionada != "" {
			db.Where("TO_CHAR(created_at, 'DD/MM/YYYY') = ?", fechaSeleccionada).Order("created_at ASC").Find(&selectedMessages)
		}

		// Ensure Area is empty so layout hides the sidebar on the dev panel
		c.Locals("Area", "")

		// dev_panel.html is a full standalone HTML — rendered without layout
		return c.Render("dev_panel", fiber.Map{
			"Title":             "Panel Dev — PIGS",
			"Stats":             stats,
			"Requests":          requests,
			"AppLogs":           appLogs,
			"Errors":            errors,
			"Incidents":         incidents,
			"Tab":               tab,
			"ActiveUsers":       GetActiveSessions(),
			"Pendientes":        devPendientes,
			"Activos":           devActivos,
			"ChatGroups":        groups,
			"ChatFecha":         fechaSeleccionada,
			"SelectedMessages":  selectedMessages,
		})
	}
}

// DevPanelClear clears the in-memory log buffers.
// Route: POST /dev/panel/clear
func DevPanelClear(c *fiber.Ctx) error {
	devlogger.Logger.Clear()
	// Re-initialize the logger buffers by logging a clear event
	devlogger.Logger.Info("🗑️ Buffers limpiados por operador desde el panel Dev", map[string]string{
		"ip": c.IP(),
	})
	return c.Redirect("/dev/panel")
}


// DevPanelAPIRequests returns recent requests as JSON (for live-refresh).
// Route: GET /dev/panel/api/requests
func DevPanelAPIRequests(c *fiber.Ctx) error {
	raw := devlogger.Logger.Requests(50)
	rows := make([]fiber.Map, 0, len(raw))
	for _, r := range raw {
		statusText, _ := statusInfo(r.StatusCode)
		rows = append(rows, fiber.Map{
			"time":    formatDevTime(r.Timestamp),
			"method":  r.Method,
			"path":    r.Path,
			"status":  r.StatusCode,
			"statusT": statusText,
			"latency": fmt.Sprintf("%.2fms", float64(r.Latency.Microseconds())/1000),
			"ip":      r.IP,
			"user":    r.UserEmail,
			"error":   r.Error,
		})
	}
	return c.JSON(fiber.Map{"requests": rows, "stats": devlogger.Logger.Stats()})
}

// ---- Helpers ----

func formatDevTime(t time.Time) string {
	return t.Format("15:04:05.000")
}

func statusInfo(code int) (text string, class string) {
	switch {
	case code >= 500:
		return "5xx Error", "status-5xx"
	case code >= 400:
		return "4xx Client", "status-4xx"
	case code >= 300:
		return "3xx Redirect", "status-3xx"
	case code >= 200:
		return "2xx OK", "status-2xx"
	default:
		return "1xx Info", "status-1xx"
	}
}

func levelClass(level string) string {
	switch level {
	case "ERROR":
		return "level-error"
	case "WARN":
		return "level-warn"
	case "SUCCESS":
		return "level-success"
	case "DEBUG":
		return "level-debug"
	default:
		return "level-info"
	}
}

func toAppLogRows(entries []devlogger.AppLogEntry) []AppLogRow {
	rows := make([]AppLogRow, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, AppLogRow{
			Time:       formatDevTime(e.Timestamp),
			Level:      string(e.Level),
			LevelClass: levelClass(string(e.Level)),
			Message:    e.Message,
			Source:     fmt.Sprintf("%s:%d", e.File, e.Line),
			Extra:      e.Extra,
		})
	}
	return rows
}

// ClearIncidents deletes all persistent error trace records from the database.
// Route: POST /dev/panel/incidents/clear
func ClearIncidents(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if err := db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&models.IncidenteError{}).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al limpiar incidentes.")
		}
		return c.Redirect("/dev/panel?tab=incidents")
	}
}

// DeleteIncident deletes a specific persistent error trace by ID.
// Route: POST /dev/panel/incidents/:id/delete
func DeleteIncident(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")
		if err := db.Delete(&models.IncidenteError{}, id).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al eliminar incidente.")
		}
		return c.Redirect("/dev/panel?tab=incidents")
	}
}

// DevAprobarUsuario aprueba una solicitud de acceso de operador y redirige al panel dev.
// Route: POST /dev/operators/aprobar/:id
func DevAprobarUsuario(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")
		var usuario models.Usuario
		if err := db.First(&usuario, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Usuario no encontrado")
		}
		if err := db.Model(&usuario).Update("aprobado", true).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al aprobar el usuario")
		}
		invalidateCachedUser(usuario.Username)
		return c.Redirect("/dev/panel?tab=operators")
	}
}

// DevRechazarUsuario rechaza y elimina físicamente una solicitud de acceso de operador y redirige al panel dev.
// Route: POST /dev/operators/rechazar/:id
func DevRechazarUsuario(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")
		var usuario models.Usuario
		if err := db.First(&usuario, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Usuario no encontrado")
		}
		if err := db.Delete(&usuario).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al rechazar el usuario")
		}
		invalidateCachedUser(usuario.Username)
		return c.Redirect("/dev/panel?tab=operators")
	}
}

// DevBajaUsuario desactiva la cuenta de un operador activo y redirige al panel dev.
// Route: POST /dev/operators/baja/:id
func DevBajaUsuario(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")
		var usuario models.Usuario
		if err := db.First(&usuario, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Usuario no encontrado")
		}
		// No permitir auto-desactivación de administradores
		if usuario.Rol == models.RolAdmin {
			var admins int64
			db.Model(&models.Usuario{}).Where("rol = ? AND activo = ?", models.RolAdmin, true).Count(&admins)
			if admins <= 1 {
				return c.Status(fiber.StatusForbidden).SendString("No se puede desactivar al único administrador.")
			}
		}
		if err := db.Model(&usuario).Update("activo", false).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al desactivar operador")
		}
		if usuario.EsProfesional {
			db.Model(&models.Profesional{}).Where("usuario_id = ?", usuario.ID).Update("activo", false)
		}
		invalidateCachedUser(usuario.Username)
		return c.Redirect("/dev/panel?tab=operators")
	}
}

// DevLimpiarChatDia elimina todos los mensajes del chat general de un día específico.
// Route: POST /dev/chat/limpiar-dia
func DevLimpiarChatDia(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		fecha := c.FormValue("fecha")
		if fecha == "" {
			return c.Status(fiber.StatusBadRequest).SendString("Fecha requerida.")
		}
		if err := db.Exec("DELETE FROM mensaje_chats WHERE TO_CHAR(created_at, 'DD/MM/YYYY') = ?", fecha).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al limpiar mensajes del día.")
		}
		return c.Redirect("/dev/panel?tab=chat_logs")
	}
}

// DevBorrarMensajeChat elimina un único mensaje del chat por ID.
// Route: POST /dev/chat/borrar/:id
func DevBorrarMensajeChat(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")
		fecha := c.Query("fecha") // Para poder volver a la misma fecha
		if err := db.Delete(&models.MensajeChat{}, id).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al borrar mensaje.")
		}
		return c.Redirect("/dev/panel?tab=chat_logs&chat_fecha=" + fecha)
	}
}

