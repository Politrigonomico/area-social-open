package handlers

import (
	"fmt"
	"html/template"
	"strconv"
	"strings"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// GetChatMessages retrieves the latest 50 chat messages and renders them.
// Route: GET /api/chat
func GetChatMessages(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var messages []models.MensajeChat
		// Fetch latest 50 messages, ordered ascending so the oldest is at the top, newest at the bottom.
		// However, we want to get the *latest* 50. So we order DESC, limit 50, then reverse them in memory.
		// Excluyendo mensajes automáticos de sistema.
		var rawMessages []models.MensajeChat
		if err := db.Where("area != ?", "sistema").Order("created_at DESC, id DESC").Limit(50).Find(&rawMessages).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al cargar mensajes.")
		}

		// Reverse rawMessages so it goes chronologically
		for i := len(rawMessages) - 1; i >= 0; i-- {
			messages = append(messages, rawMessages[i])
		}

		// Define CSS bubble style mapping for areas
		areaStyles := map[string]struct {
			BadgeBg   string
			BadgeText string
			BubbleBg  string
			Border    string
		}{
			// "social" es el alias unificado para genéro/niñez/discapacidad/especial
			"social":       {"bg-teal-100", "text-teal-800", "bg-teal-50/50", "border-teal-100"},
			// Mantenemos los individuales por retrocompatibilidad con mensajes viejos
			"genero":       {"bg-teal-100", "text-teal-800", "bg-teal-50/50", "border-teal-100"},
			"ninez":        {"bg-teal-100", "text-teal-800", "bg-teal-50/50", "border-teal-100"},
			"discapacidad": {"bg-teal-100", "text-teal-800", "bg-teal-50/50", "border-teal-100"},
			"especial":     {"bg-teal-100", "text-teal-800", "bg-teal-50/50", "border-teal-100"},
			"asistencia":   {"bg-sky-100", "text-sky-800", "bg-sky-50/50", "border-sky-100"},
			"admin":        {"bg-amber-100", "text-amber-800", "bg-amber-50/50", "border-amber-100"},
			"dev":          {"bg-purple-100", "text-purple-800", "bg-purple-50/50", "border-purple-100"},
			"sistema":      {"bg-slate-200", "text-slate-800", "bg-slate-100", "border-slate-300"},
		}

		type MsgView struct {
			ID          uint
			AreaLabel   string
			Remitente   string
			Mensaje     template.HTML
			Fecha       string
			IsSystem    bool
			StyleBadgeBg string
			StyleBadgeText string
			StyleBubbleBg  string
			StyleBorder    string
		}

		var viewMsgs []MsgView
		for _, m := range messages {
			style := areaStyles[m.Area]
			if m.Area == "sistema" {
				style = areaStyles["sistema"]
			}

			// Format area name for badge
			areaName := strings.ToUpper(m.Area)
			switch m.Area {
			case "sistema":
				areaName = "📢 SISTEMA"
			case "asistencia":
				areaName = "ASISTENCIA DIRECTA"
			case "dev":
				areaName = "DESARROLLO"
			case "social", "genero", "ninez", "discapacidad", "especial":
				// Todos los mensajes del equipo técnico social se muestran unificados
				areaName = "ÁREA SOCIAL"
			}

			// Escape and support linebreaks for message
			formattedMsg := template.HTMLEscapeString(m.Mensaje)
			formattedMsg = strings.ReplaceAll(formattedMsg, "\n", "<br>")

			viewMsgs = append(viewMsgs, MsgView{
				ID:             m.ID,
				AreaLabel:      areaName,
				Remitente:      m.Remitente,
				Mensaje:        template.HTML(formattedMsg),
				Fecha:          m.CreatedAt.Format("02/01 15:04"),
				IsSystem:       m.Area == "sistema",
				StyleBadgeBg:   style.BadgeBg,
				StyleBadgeText: style.BadgeText,
				StyleBubbleBg:  style.BubbleBg,
				StyleBorder:    style.Border,
			})
		}

		return c.Render("components/chat_mensajes", fiber.Map{
			"Mensajes": viewMsgs,
		})
	}
}

// PostChatMessage creates a new chat message and returns the updated list.
// Route: POST /api/chat
func PostChatMessage(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		mensaje := strings.TrimSpace(c.FormValue("mensaje"))
		if mensaje == "" {
			return c.Status(fiber.StatusBadRequest).SendString("El mensaje no puede estar vacío.")
		}

		activeArea := c.Cookies("social_area")
		if activeArea == "" {
			if localArea, ok := c.Locals("Area").(string); ok && localArea != "" {
				activeArea = localArea
			}
		}

		if activeArea == "" {
			userVal := c.Locals("User")
			if user, ok := userVal.(models.Usuario); ok {
				if user.EsAdmin() {
					activeArea = "admin"
				} else if user.Rol == "DEV" {
					activeArea = "dev"
				}
			}
		}

		if activeArea == "" {
			return c.Status(fiber.StatusForbidden).SendString("Debe ingresar a un área para enviar mensajes.")
		}

		// Las 4 áreas técnicas se unifican bajo el nombre "Área Social"
		var area string
		switch activeArea {
		case "asistencia":
			area = "asistencia"
		case "genero", "ninez", "discapacidad", "especial", "social":
			area = "social"
		case "dev":
			area = "dev"
		default:
			area = activeArea
		}

		userVal := c.Locals("User")
		user, ok := userVal.(models.Usuario)
		var remitente string

		if ok && user.Nombre != "" && user.Apellido != "" {
			switch area {
			case "asistencia":
				remitente = fmt.Sprintf("%s (Asistencia)", user.NombreCompleto())
			case "social":
				remitente = fmt.Sprintf("%s (Área Social)", user.NombreCompleto())
			default:
				remitente = fmt.Sprintf("%s (%s)", user.NombreCompleto(), strings.ToUpper(area))
			}
		} else {
			switch area {
			case "asistencia":
				remitente = "Asistencia Directa"
			case "social":
				remitente = "Área Social"
			default:
				remitente = strings.ToUpper(area)
			}
		}

		msg := models.MensajeChat{
			Area:      area,
			Remitente: remitente,
			Mensaje:   mensaje,
			CreatedAt: time.Now(),
		}

		if err := db.Create(&msg).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al guardar mensaje en base de datos.")
		}

		return GetChatMessages(db)(c)
	}
}

// GetUnreadChatCount checks if there are new messages from Asistencia Social and returns the HTMX badge.
// Route: GET /api/chat/unread-count
func GetUnreadChatCount(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		lastReadStr := c.Cookies("last_read_chat_time")
		
		var lastRead time.Time
		var err error
		if lastReadStr != "" {
			lastRead, err = time.Parse(time.RFC3339, lastReadStr)
		}
		
		if lastReadStr == "" || err != nil {
			// Default to last 1 hour if no cookie exists yet
			lastRead = time.Now().Add(-1 * time.Hour)
		}

		var count int64
		// We count only messages from other technical areas (Asistencia Social request messages)
		db.Model(&models.MensajeChat{}).
			Where("created_at > ? AND area != ? AND area != ?", lastRead, "asistencia", "sistema").
			Count(&count)

		if count > 0 {
			// Returns badge with unread count
			return c.SendString(fmt.Sprintf(`
			<span id="chat-notif-badge" class="flex h-5 w-5 items-center justify-center rounded-full bg-red-500 text-[10px] text-white font-extrabold animate-bounce shadow-sm">
				%d
			</span>`, count))
		}

		// Return empty wrapper to replace the tag when there are no notifications
		return c.SendString(`<span id="chat-notif-badge"></span>`)
	}
}

// GetUnreadChatCountJSON returns the unread count as plain JSON for the floating widget.
// Route: GET /api/chat/unread-count-json
func GetUnreadChatCountJSON(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		lastReadStr := c.Cookies("last_read_chat_time")

		var lastRead time.Time
		var err error
		if lastReadStr != "" {
			lastRead, err = time.Parse(time.RFC3339, lastReadStr)
		}

		if lastReadStr == "" || err != nil {
			lastRead = time.Now().Add(-1 * time.Hour)
		}

		currentArea := c.Cookies("social_area")

		// Las 4 áreas técnicas se agrupan como "social" para no mostrar sus propios mensajes
		isSocialArea := currentArea == "genero" || currentArea == "ninez" ||
			currentArea == "discapacidad" || currentArea == "especial" || currentArea == "social"

		var count int64
		if isSocialArea {
			// Las áreas sociales solo ven como "nuevos" los mensajes de asistencia directa
			db.Model(&models.MensajeChat{}).
				Where("created_at > ? AND area = ?", lastRead, "asistencia").
				Count(&count)
		} else {
			// Asistencia directa ve como "nuevos" los mensajes del área social
			db.Model(&models.MensajeChat{}).
				Where("created_at > ? AND area NOT IN ? AND area != ?",
					lastRead,
					[]string{"asistencia", "sistema", "admin"},
					"sistema").
				Count(&count)
		}

		// Sumar mensajes privados no leídos
		var privateCount int64 = 0
		userVal := c.Locals("User")
		if user, ok := userVal.(models.Usuario); ok && user.ID > 0 {
			db.Model(&models.MensajePrivado{}).
				Where("destinatario_id = ? AND leido = ?", user.ID, false).
				Count(&privateCount)
		}

		return c.JSON(fiber.Map{
			"count":         count + privateCount,
			"private_count": privateCount,
		})
	}
}

// MarkChatRead resets the last_read_chat_time cookie so the badge clears.
// Route: POST /api/chat/mark-read
func MarkChatRead() fiber.Handler {
	return func(c *fiber.Ctx) error {
		c.Cookie(&fiber.Cookie{
			Name:     "last_read_chat_time",
			Value:    time.Now().Format(time.RFC3339),
			Expires:  time.Now().Add(365 * 24 * time.Hour),
			HTTPOnly: true,
			Path:     "/",
		})
		return c.JSON(fiber.Map{"ok": true})
	}
}

// Helper to extract initials
func getInitials(name, lastName string) string {
	initials := ""
	nameRunes := []rune(strings.TrimSpace(name))
	if len(nameRunes) > 0 {
		initials += string(nameRunes[0])
	}
	lastNameRunes := []rune(strings.TrimSpace(lastName))
	if len(lastNameRunes) > 0 {
		initials += string(lastNameRunes[0])
	}
	if initials == "" {
		initials = "?"
	}
	return strings.ToUpper(initials)
}

// GetPrivateChatUsers returns the list of active users to chat with.
// Route: GET /api/chat/privado/usuarios
func GetPrivateChatUsers(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userVal := c.Locals("User")
		currentUser, ok := userVal.(models.Usuario)
		if !ok || currentUser.ID == 0 {
			return c.Status(fiber.StatusUnauthorized).SendString("No autorizado.")
		}

		var users []models.Usuario
		if err := db.Where("aprobado = ? AND activo = ? AND id != ? AND rol != ?", true, true, currentUser.ID, "VISOR").
			Order("apellido ASC, nombre ASC").Find(&users).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al cargar usuarios.")
		}

		type UserView struct {
			ID             uint
			NombreCompleto string
			Area           string
			Iniciales      string
			UnreadCount    int64
		}

		var viewUsers []UserView
		for _, u := range users {
			var unread int64
			db.Model(&models.MensajePrivado{}).
				Where("remitente_id = ? AND destinatario_id = ? AND leido = ?", u.ID, currentUser.ID, false).
				Count(&unread)

			// Format area name for display
			areaDisplay := strings.ToUpper(u.AreaAsignada)
			if u.AreaAsignada == "ADMIN" {
				areaDisplay = "Dirección"
			}

			viewUsers = append(viewUsers, UserView{
				ID:             u.ID,
				NombreCompleto: u.NombreCompleto(),
				Area:           areaDisplay,
				Iniciales:      getInitials(u.Nombre, u.Apellido),
				UnreadCount:    unread,
			})
		}

		return c.Render("components/chat_privado_usuarios", fiber.Map{
			"Usuarios": viewUsers,
		})
	}
}

// GetPrivateChatMessages returns the private conversation with the target user.
// Route: GET /api/chat/privado/:usuarioId
func GetPrivateChatMessages(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userVal := c.Locals("User")
		currentUser, ok := userVal.(models.Usuario)
		if !ok || currentUser.ID == 0 {
			return c.Status(fiber.StatusUnauthorized).SendString("No autorizado.")
		}

		targetUserIDStr := c.Params("usuarioId")
		targetUserIDVal, err := strconv.ParseUint(targetUserIDStr, 10, 32)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de usuario inválido.")
		}
		targetUserID := uint(targetUserIDVal)

		// Mark incoming messages as read
		db.Model(&models.MensajePrivado{}).
			Where("remitente_id = ? AND destinatario_id = ? AND leido = ?", targetUserID, currentUser.ID, false).
			Update("leido", true)

		// Fetch messages
		var rawMessages []models.MensajePrivado
		if err := db.Where("(remitente_id = ? AND destinatario_id = ?) OR (remitente_id = ? AND destinatario_id = ?)",
			currentUser.ID, targetUserID, targetUserID, currentUser.ID).
			Order("created_at DESC, id DESC").Limit(100).Find(&rawMessages).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al cargar mensajes.")
		}

		type PrivateMsgView struct {
			ID              uint
			IsMe            bool
			RemitenteNombre string
			RemitenteArea   string
			Mensaje         template.HTML
			Fecha           string
			Leido           bool
		}

		var messages []models.MensajePrivado
		for i := len(rawMessages) - 1; i >= 0; i-- {
			messages = append(messages, rawMessages[i])
		}

		// Fetch target user to get their name/area for rendering if needed
		var targetUser models.Usuario
		db.First(&targetUser, targetUserID)

		var viewMsgs []PrivateMsgView
		for _, m := range messages {
			isMe := m.RemitenteID == currentUser.ID
			
			var remName string
			var remArea string
			if isMe {
				remName = currentUser.NombreCompleto()
				remArea = currentUser.AreaAsignada
			} else {
				remName = targetUser.NombreCompleto()
				remArea = targetUser.AreaAsignada
			}

			// Format area name for display
			if remArea == "ADMIN" {
				remArea = "Dirección"
			}

			formattedMsg := template.HTMLEscapeString(m.Mensaje)
			formattedMsg = strings.ReplaceAll(formattedMsg, "\n", "<br>")

			viewMsgs = append(viewMsgs, PrivateMsgView{
				ID:              m.ID,
				IsMe:            isMe,
				RemitenteNombre: remName,
				RemitenteArea:   strings.ToUpper(remArea),
				Mensaje:         template.HTML(formattedMsg),
				Fecha:           m.CreatedAt.Format("02/01 15:04"),
				Leido:           m.Leido,
			})
		}

		return c.Render("components/chat_privado_mensajes", fiber.Map{
			"Mensajes": viewMsgs,
		})
	}
}

// PostPrivateChatMessage sends a private message to target user.
// Route: POST /api/chat/privado/:usuarioId
func PostPrivateChatMessage(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userVal := c.Locals("User")
		currentUser, ok := userVal.(models.Usuario)
		if !ok || currentUser.ID == 0 {
			return c.Status(fiber.StatusUnauthorized).SendString("No autorizado.")
		}

		targetUserIDStr := c.Params("usuarioId")
		targetUserIDVal, err := strconv.ParseUint(targetUserIDStr, 10, 32)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de usuario inválido.")
		}
		targetUserID := uint(targetUserIDVal)

		mensaje := strings.TrimSpace(c.FormValue("mensaje"))
		if mensaje == "" {
			return c.Status(fiber.StatusBadRequest).SendString("El mensaje no puede estar vacío.")
		}

		msg := models.MensajePrivado{
			RemitenteID:    currentUser.ID,
			DestinatarioID: targetUserID,
			Mensaje:        mensaje,
			Leido:          false,
			CreatedAt:      time.Now(),
		}

		if err := db.Create(&msg).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al enviar mensaje.")
		}

		// Re-use GetPrivateChatMessages logic to render updated list
		return GetPrivateChatMessages(db)(c)
	}
}

