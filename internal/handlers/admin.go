package handlers

import (
	"fmt"
	"log"
	"strings"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// RenderPanelUsuarios renderiza el panel de gestión de operadores (solo ADMIN).
// Muestra las solicitudes pendientes de aprobación y la nómina de personal activo.
// Route: GET /admin/usuarios
func RenderPanelUsuarios(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var pendientes []models.Usuario
		db.Where("aprobado = ? AND activo = ?", false, true).
			Order("created_at ASC").Find(&pendientes)

		var activos []models.Usuario
		db.Preload("Profesional").Where("aprobado = ? AND activo = ?", true, true).
			Order("rol ASC, apellido ASC").Find(&activos)

		return c.Render("admin_usuarios", fiber.Map{
			"Pendientes": pendientes,
			"Activos":    activos,
		}, "layout")
	}
}

// AprobarUsuario habilita el ingreso de un operador (aprobado = true).
// Route: POST /admin/usuarios/aprobar/:id
func AprobarUsuario(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")

		var usuario models.Usuario
		if err := db.First(&usuario, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Usuario no encontrado")
		}

		if err := db.Model(&usuario).Update("aprobado", true).Error; err != nil {
			log.Printf("❌ [Admin] Error aprobando usuario %s: %v", id, err)
			return c.Status(fiber.StatusInternalServerError).SendString("Error al aprobar el usuario")
		}
		invalidateCachedUser(usuario.Username)
		log.Printf("✅ [Admin] Usuario habilitado: %s (%s / %s)", usuario.Username, usuario.Rol, usuario.AreaAsignada)

		// La fila pendiente se elimina vía hx-swap="delete"; insertamos la fila en la
		// nómina activa mediante un swap fuera de banda (OOB) para reflejarlo en vivo.
		// Si era la última pendiente, se inserta también el placeholder de tabla vacía.
		var pendientes int64
		db.Model(&models.Usuario{}).Where("aprobado = ? AND activo = ?", false, true).Count(&pendientes)

		usuario.Aprobado = true
		return c.Render("partials/admin_usuario_activo", fiber.Map{
			"U":             usuario,
			"OOB":           true,
			"SinPendientes": pendientes == 0,
		})
	}
}

// RechazarUsuario deniega el ingreso de un operador (lo elimina físicamente o lo inactiva).
// Route: POST /admin/usuarios/rechazar/:id
func RechazarUsuario(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")

		var usuario models.Usuario
		if err := db.First(&usuario, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Usuario no encontrado")
		}

		// Al rechazar, eliminamos físicamente el registro de pre-registro
		if err := db.Delete(&usuario).Error; err != nil {
			log.Printf("❌ [Admin] Error rechazando/eliminando usuario %s: %v", id, err)
			return c.Status(fiber.StatusInternalServerError).SendString("Error al rechazar el usuario")
		}
		invalidateCachedUser(usuario.Username)
		log.Printf("❌ [Admin] Solicitud de usuario rechazada y eliminada: %s", usuario.Username)

		return c.SendString("") // Retorna vacío para remover la fila vía HTMX
	}
}

// DarDeBajaUsuario desactiva la cuenta de un operador (activo = false).
// Route: POST /admin/usuarios/baja/:id
func DarDeBajaUsuario(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")

		var usuario models.Usuario
		if err := db.First(&usuario, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Usuario no encontrado")
		}

		// No permitir auto-baja ni dejar el sistema sin administradores.
		if usuario.Rol == models.RolAdmin {
			var admins int64
			db.Model(&models.Usuario{}).Where("rol = ? AND activo = ?", models.RolAdmin, true).Count(&admins)
			if admins <= 1 {
				return c.Status(fiber.StatusForbidden).SendString("No se puede desactivar al único administrador del sistema.")
			}
		}

		if err := db.Model(&usuario).Update("activo", false).Error; err != nil {
			log.Printf("❌ [Admin] Error dando de baja al usuario %s: %v", id, err)
			return c.Status(fiber.StatusInternalServerError).SendString("Error al desactivar la cuenta")
		}

		// Sincronizar desactivación del perfil de profesional
		if usuario.EsProfesional {
			db.Model(&models.Profesional{}).Where("usuario_id = ?", usuario.ID).Update("activo", false)
		}

		invalidateCachedUser(usuario.Username)
		log.Printf("🚫 [Admin] Cuenta desactivada: %s", usuario.Username)

		// La fila se elimina del listado vía hx-swap="delete".
		return c.SendString("")
	}
}

// CrearUsuarioPorAdmin crea una nueva cuenta de operador directamente (aprobado = true).
// Route: POST /admin/usuarios/crear
func CrearUsuarioPorAdmin(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		username := strings.TrimSpace(strings.ToLower(c.FormValue("username")))
		password := c.FormValue("password")
		nombre := strings.TrimSpace(c.FormValue("nombre"))
		apellido := strings.TrimSpace(c.FormValue("apellido"))
		dni := strings.TrimSpace(c.FormValue("dni"))
		email := strings.TrimSpace(c.FormValue("email"))
		var areas []string
		for _, v := range c.Context().PostArgs().PeekMulti("area_asignada") {
			valStr := strings.ToUpper(strings.TrimSpace(string(v)))
			if valStr != "" {
				areas = append(areas, valStr)
			}
		}
		areaAsignada := strings.Join(areas, ",")

		conError := func(msg string) error {
			return c.SendString(fmt.Sprintf(`<div class="bg-red-50 border border-red-200 text-red-800 p-4 rounded-xl text-xs font-bold mt-2">%s</div>`, msg))
		}

		if username == "" || password == "" || nombre == "" || apellido == "" || dni == "" || areaAsignada == "" {
			return conError("Complete todos los campos obligatorios.")
		}

		for _, a := range areas {
			if a != "ADMIN" && a != "GENERO" && a != "NINEZ" && a != "DISCAPACIDAD" && a != "ASISTENCIA" && a != "ESPECIAL" {
				return conError("Seleccione áreas válidas.")
			}
		}
		// Determinar el rol automáticamente según las áreas asignadas
		var rol string = "OPERADOR"
		for _, a := range areas {
			if a == "ADMIN" {
				rol = "ADMIN"
				break
			}
		}

		var existentes int64
		db.Model(&models.Usuario{}).Where("username = ? OR dni = ?", username, dni).Count(&existentes)
		if existentes > 0 {
			return conError("El nombre de usuario o DNI ya está registrado.")
		}

		nuevo := models.Usuario{
			Username:     username,
			Nombre:       nombre,
			Apellido:     apellido,
			DNI:          dni,
			Email:        email,
			AreaAsignada: areaAsignada,
			Rol:          rol,
			Aprobado:     true,
			Activo:       true,
		}

		if err := nuevo.SetPassword(password); err != nil {
			return conError("Error al procesar la contraseña.")
		}

		if err := db.Create(&nuevo).Error; err != nil {
			log.Printf("❌ [Admin] Error creando usuario '%s': %v", username, err)
			return conError("No se pudo completar el registro.")
		}

		log.Printf("👑 [Admin] Operador creado directamente: %s (%s / %s)", username, rol, areaAsignada)
		c.Set("HX-Redirect", "/admin/usuarios")
		return c.SendString("")
	}
}

// EliminarUsuario elimina físicamente un usuario de la base de datos (solo ADMIN).
// Route: POST /admin/usuarios/eliminar/:id
func EliminarUsuario(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")

		var usuario models.Usuario
		if err := db.First(&usuario, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Usuario no encontrado")
		}

		// Impedir eliminar al único administrador del sistema
		if usuario.Rol == models.RolAdmin {
			var admins int64
			db.Model(&models.Usuario{}).Where("rol = ? AND activo = ?", models.RolAdmin, true).Count(&admins)
			if admins <= 1 {
				return c.Status(fiber.StatusForbidden).SendString("No se puede eliminar al único administrador del sistema.")
			}
		}

		// Desvincular y desactivar perfil de profesional ANTES de eliminar el usuario.
		// Esto es necesario porque «profesionals.usuario_id» tiene una FK hacia «usuarios»
		// y PostgreSQL rechaza el DELETE si la referencia sigue activa (SQLSTATE 23503).
		if usuario.EsProfesional {
			db.Model(&models.Profesional{}).Where("usuario_id = ?", usuario.ID).
				Updates(map[string]interface{}{"activo": false, "usuario_id": nil})
		}

		if err := db.Delete(&usuario).Error; err != nil {
			log.Printf("❌ [Admin] Error eliminando usuario %s: %v", id, err)
			return c.Status(fiber.StatusInternalServerError).SendString("Error al eliminar la cuenta")
		}

		invalidateCachedUser(usuario.Username)
		log.Printf("🗑️ [Admin] Cuenta eliminada permanentemente: %s", usuario.Username)

		return c.SendString("") // Retorna vacío para remover la fila vía HTMX
	}
}

// RenderAdminOficinas renders the offices management dashboard (only ADMIN).
// Route: GET /admin/oficinas
func RenderAdminOficinas(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var oficinas []models.Oficina
		if err := db.Order("numero ASC").Find(&oficinas).Error; err != nil {
			log.Printf("❌ [Admin] Error al buscar oficinas: %v", err)
			return c.Status(fiber.StatusInternalServerError).SendString("Error al cargar oficinas")
		}
		return c.Render("admin_oficinas", fiber.Map{
			"Oficinas": oficinas,
		}, "layout")
	}
}

// CreateOficina registers a new office (only ADMIN).
// Route: POST /admin/oficinas
func CreateOficina(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		numero := strings.TrimSpace(c.FormValue("numero"))

		conError := func(msg string) error {
			return c.SendString(fmt.Sprintf(`<div class="bg-red-50 border border-red-200 text-red-800 p-4 rounded-xl text-xs font-bold mt-2">%s</div>`, msg))
		}

		if numero == "" {
			return conError("El nombre de la oficina no puede estar vacío.")
		}

		// Check if it already exists
		var existing models.Oficina
		if err := db.Where("numero = ?", numero).First(&existing).Error; err == nil {
			return conError("Ya existe una oficina con ese nombre.")
		}

		nueva := models.Oficina{
			Numero:              numero,
			AreaResponsable:     "",
			Estado:              "LIBRE",
			UltimaActualizacion: time.Now(),
		}

		if err := db.Create(&nueva).Error; err != nil {
			log.Printf("❌ [Admin] Error al crear oficina: %v", err)
			return conError("Error al registrar la oficina.")
		}

		// Trigger global refresh for monitors
		c.Set("HX-Trigger", "refreshOficinas")

		// Redirect to refresh the list
		c.Set("HX-Redirect", "/admin/oficinas")
		return c.SendString("")
	}
}

// EditOficinaRow returns the inline edit row template for a specific office (only ADMIN).
// Route: GET /admin/oficinas/:id/edit-row
func EditOficinaRow(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")
		var oficina models.Oficina
		if err := db.First(&oficina, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Oficina no encontrada")
		}
		return c.Render("partials/oficina_edit_row", fiber.Map{
			"ID":                  oficina.ID,
			"Numero":              oficina.Numero,
			"AreaResponsable":     oficina.AreaResponsable,
			"Estado":              oficina.Estado,
			"DniAtendido":         oficina.DniAtendido,
			"NombreAtendido":      oficina.NombreAtendido,
			"UltimaActualizacion": oficina.UltimaActualizacion,
		})
	}
}

// UpdateOficina updates an office's name/number (only ADMIN).
// Route: POST /admin/oficinas/:id/update
func UpdateOficina(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")
		numero := strings.TrimSpace(c.FormValue("numero"))

		var oficina models.Oficina
		if err := db.First(&oficina, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Oficina no encontrada")
		}

		conError := func(msg string) error {
			return c.Render("partials/oficina_edit_row", fiber.Map{
				"ID":                  oficina.ID,
				"Numero":              numero, // Keep user's inputted value
				"AreaResponsable":     oficina.AreaResponsable,
				"Estado":              oficina.Estado,
				"DniAtendido":         oficina.DniAtendido,
				"NombreAtendido":      oficina.NombreAtendido,
				"UltimaActualizacion": oficina.UltimaActualizacion,
				"Error":               msg,
			})
		}

		if numero == "" {
			return conError("El nombre de la oficina no puede estar vacío.")
		}

		// Check if name is already taken by another office
		var existing models.Oficina
		if err := db.Where("numero = ? AND id != ?", numero, id).First(&existing).Error; err == nil {
			return conError("Ya existe otra oficina con ese nombre.")
		}

		oficina.Numero = numero
		oficina.UltimaActualizacion = time.Now()

		if err := db.Save(&oficina).Error; err != nil {
			log.Printf("❌ [Admin] Error al actualizar oficina %s: %v", id, err)
			return conError("Error al guardar cambios.")
		}

		c.Set("HX-Trigger", "refreshOficinas")

		return c.Render("partials/oficina_row", fiber.Map{
			"ID":                  oficina.ID,
			"Numero":              oficina.Numero,
			"AreaResponsable":     oficina.AreaResponsable,
			"Estado":              oficina.Estado,
			"DniAtendido":         oficina.DniAtendido,
			"NombreAtendido":      oficina.NombreAtendido,
			"UltimaActualizacion": oficina.UltimaActualizacion,
		})
	}
}

// CancelOficinaRow cancels editing and returns the normal row (only ADMIN).
// Route: GET /admin/oficinas/:id/cancel-row
func CancelOficinaRow(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")
		var oficina models.Oficina
		if err := db.First(&oficina, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Oficina no encontrada")
		}
		return c.Render("partials/oficina_row", fiber.Map{
			"ID":                  oficina.ID,
			"Numero":              oficina.Numero,
			"AreaResponsable":     oficina.AreaResponsable,
			"Estado":              oficina.Estado,
			"DniAtendido":         oficina.DniAtendido,
			"NombreAtendido":      oficina.NombreAtendido,
			"UltimaActualizacion": oficina.UltimaActualizacion,
		})
	}
}

// DeleteOficina removes an office (only ADMIN).
// Route: POST /admin/oficinas/:id/delete
func DeleteOficina(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")
		var oficina models.Oficina
		if err := db.First(&oficina, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Oficina no encontrada")
		}

		if err := db.Delete(&oficina).Error; err != nil {
			log.Printf("❌ [Admin] Error al eliminar oficina %s: %v", id, err)
			return c.Status(fiber.StatusInternalServerError).SendString("Error al eliminar la oficina.")
		}

		c.Set("HX-Trigger", "refreshOficinas")

		return c.SendString("") // HTMX will remove the row
	}
}

// GetEditarUsuarioModal renders the edit modal for user areas and details (only ADMIN).
// Route: GET /admin/usuarios/editar/:id
func GetEditarUsuarioModal(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")

		var usuario models.Usuario
		if err := db.Preload("Profesional").First(&usuario, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Usuario no encontrado")
		}

		return c.Render("partials/modal_editar_usuario", fiber.Map{
			"U": usuario,
		})
	}
}

// ActualizarUsuario updates basic details, areas of access, and professional status for an operator (only ADMIN).
// Route: POST /admin/usuarios/actualizar/:id
func ActualizarUsuario(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")

		var usuario models.Usuario
		if err := db.Preload("Profesional").First(&usuario, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Usuario no encontrado")
		}

		nombre := strings.TrimSpace(c.FormValue("nombre"))
		apellido := strings.TrimSpace(c.FormValue("apellido"))
		dni := strings.TrimSpace(c.FormValue("dni"))
		email := strings.TrimSpace(c.FormValue("email"))

		conError := func(msg string) error {
			return c.SendString(fmt.Sprintf(`<div class="bg-red-50 border border-red-200 text-red-800 p-4 rounded-xl text-xs font-bold mt-2">%s</div>`, msg))
		}

		if nombre == "" || apellido == "" || dni == "" {
			return conError("Complete todos los campos obligatorios (Nombre, Apellido, DNI).")
		}

		// Validar DNI único si cambia
		if dni != usuario.DNI {
			var existentes int64
			db.Model(&models.Usuario{}).Where("dni = ? AND id != ?", dni, usuario.ID).Count(&existentes)
			if existentes > 0 {
				return conError("El DNI ingresado ya está registrado en otra cuenta.")
			}
		}

		// Obtener áreas seleccionadas
		var areas []string
		for _, v := range c.Context().PostArgs().PeekMulti("area_asignada") {
			valStr := strings.ToUpper(strings.TrimSpace(string(v)))
			if valStr != "" {
				areas = append(areas, valStr)
			}
		}
		areaAsignada := strings.Join(areas, ",")

		if areaAsignada == "" {
			return conError("Debe seleccionar al menos un área de acceso.")
		}

		// Validar áreas válidas
		for _, a := range areas {
			if a != "ADMIN" && a != "GENERO" && a != "NINEZ" && a != "DISCAPACIDAD" && a != "ASISTENCIA" && a != "ESPECIAL" {
				return conError("Seleccione áreas válidas.")
			}
		}

		// Determinar rol. Los roles especiales (VISOR/DEV) no se gestionan desde
		// este formulario de áreas, así que se preservan tal cual. Para el resto,
		// el rol se calcula según si se marcó el área ADMIN.
		rol := usuario.Rol
		if rol != "VISOR" && rol != "DEV" {
			rol = models.RolOperador
			for _, a := range areas {
				if a == "ADMIN" {
					rol = models.RolAdmin
					break
				}
			}
		}

		// Protección: No permitir quitarle el rol ADMIN al único administrador
		if usuario.Rol == models.RolAdmin && rol != models.RolAdmin {
			var admins int64
			db.Model(&models.Usuario{}).Where("rol = ? AND activo = ?", models.RolAdmin, true).Count(&admins)
			if admins <= 1 {
				return conError("No puede quitarle el rol de Dirección General al único administrador del sistema.")
			}
		}

		usuario.Nombre = nombre
		usuario.Apellido = apellido
		usuario.DNI = dni
		usuario.Email = email
		usuario.AreaAsignada = areaAsignada
		usuario.Rol = rol

		txErr := db.Save(&usuario).Error

		if txErr != nil {
			log.Printf("❌ [Admin] Error al guardar cambios del usuario %s: %v", id, txErr)
			return conError("Error interno al guardar los cambios en la base de datos.")
		}

		invalidateCachedUser(usuario.Username)
		log.Printf("📝 [Admin] Usuario actualizado: %s (%s / %s)", usuario.Username, usuario.Rol, usuario.AreaAsignada)

		// Preload final antes de renderizar la fila de nuevo
		db.Preload("Profesional").First(&usuario, usuario.ID)

		return c.Render("partials/admin_usuario_activo", fiber.Map{
			"U":   usuario,
			"OOB": false,
		})
	}
}
