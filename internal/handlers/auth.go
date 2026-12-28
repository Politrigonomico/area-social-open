package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"area-social-fighiera/internal/config"
	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// ===========================================================================
// Caché de sesión (evita un hit a DB por cada request)
// ===========================================================================

type userCacheEntry struct {
	user      models.Usuario
	expiresAt time.Time
}

var (
	sessionCacheMu sync.RWMutex
	sessionCache   = make(map[string]userCacheEntry)
)

func getCachedUser(username string) (models.Usuario, bool) {
	sessionCacheMu.RLock()
	entry, ok := sessionCache[username]
	sessionCacheMu.RUnlock()
	if !ok {
		return models.Usuario{}, false
	}
	if time.Now().After(entry.expiresAt) {
		sessionCacheMu.Lock()
		delete(sessionCache, username)
		sessionCacheMu.Unlock()
		return models.Usuario{}, false
	}
	return entry.user, true
}

func setCachedUser(username string, user models.Usuario) {
	sessionCacheMu.Lock()
	sessionCache[username] = userCacheEntry{
		user:      user,
		expiresAt: time.Now().Add(5 * time.Minute),
	}
	sessionCacheMu.Unlock()
}

func invalidateCachedUser(username string) {
	sessionCacheMu.Lock()
	delete(sessionCache, username)
	sessionCacheMu.Unlock()
}

// ===========================================================================
// Constantes y helpers de sesión
// ===========================================================================

const AuthCookieName = "social_session"
const AreaCookieName = "social_area"

// ServerSessionToken es el SECRETO con el que se firman las cookies de sesión.
// Se genera de forma criptográficamente aleatoria y NUNCA debe exponerse al
// cliente (ni inyectarse en plantillas). Quien lo conozca puede falsificar la
// sesión de cualquier usuario.
var ServerSessionToken = generateSecureToken()

// PublicInstanceID identifica el arranque actual del servidor. Es un valor
// PÚBLICO (no secreto): puede inyectarse en las vistas. Cambia en cada reinicio
// y se usa únicamente para invalidar cachés del lado del cliente (p. ej. el
// historial del copiloto cuando el servidor se reinicia o cambia el usuario).
var PublicInstanceID = fmt.Sprintf("%d", time.Now().UnixNano())

// generateSecureToken produce un token aleatorio de 32 bytes (64 hex chars).
func generateSecureToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		// Fallback extremadamente improbable: degradar a timestamp.
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// esTokenFuerte valida que un token tenga el formato seguro (hex de >=64 chars).
// Sirve para detectar y migrar tokens heredados con el formato antiguo (timestamp).
func esTokenFuerte(tok string) bool {
	if len(tok) < 64 {
		return false
	}
	for _, r := range tok {
		isHex := (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

// InitServerSessionToken carga el secreto de sesión del servidor desde la base
// de datos de forma persistente. Si no existe —o si el almacenado tiene el
// formato débil heredado (timestamp)— genera uno criptográficamente seguro y lo
// guarda. Migrar un token débil invalida las sesiones previas (re-login único).
func InitServerSessionToken(db *gorm.DB) {
	var cfgGlobal models.ConfigGlobal
	err := db.Limit(1).Find(&cfgGlobal, "clave = ?", "server_session_token").Error
	if err == nil && esTokenFuerte(cfgGlobal.Valor) {
		ServerSessionToken = cfgGlobal.Valor
		log.Printf("🔑 ServerSessionToken cargado desde BD de forma persistente.")
		return
	}

	ServerSessionToken = generateSecureToken()
	cfgGlobal = models.ConfigGlobal{
		Clave: "server_session_token",
		Valor: ServerSessionToken,
	}
	if err := db.Save(&cfgGlobal).Error; err != nil {
		log.Printf("⚠️ Error guardando ServerSessionToken persistente en BD: %v", err)
	} else {
		log.Printf("🔑 ServerSessionToken seguro generado y persistido en BD.")
	}
}

// GetCurrentArea returns the active area from cookie, defaulting to "asistencia".
func GetCurrentArea(c *fiber.Ctx) string {
	area := c.Cookies(AreaCookieName)
	if area == "" {
		return "asistencia"
	}
	return area
}

// rutaHome devuelve la URL de inicio adecuada según el rol/área del usuario.
func rutaHome(u models.Usuario) string {
	switch u.Rol {
	case models.RolAdmin:
		return "/admin/usuarios"
	case "VISOR":
		return "/visor/dashboard"
	case "DEV":
		return "/dev/panel"
	default: // OPERADOR
		if u.TieneArea(models.AreaAsistencia) {
			return "/asistencia/inicio"
		}
		if u.TieneArea(models.AreaGenero) {
			return "/genero/inicio"
		}
		if u.TieneArea(models.AreaNinez) {
			return "/ninez/inicio"
		}
		if u.TieneArea(models.AreaDiscapacidad) {
			return "/discapacidad/inicio"
		}
		if u.TieneArea(models.AreaEspecial) {
			return "/especial/inicio"
		}
		return "/asistencia/inicio"
	}
}

// GetActiveSessions iterates over the active session cache and returns all users with non-expired sessions.
func GetActiveSessions() []models.Usuario {
	var users []models.Usuario
	sessionCacheMu.RLock()
	defer sessionCacheMu.RUnlock()
	for _, entry := range sessionCache {
		if time.Now().Before(entry.expiresAt) {
			users = append(users, entry.user)
		}
	}
	return users
}

// areaNombre returns the display name for a given area ID.
func areaNombre(areaID string) string {
	switch strings.ToLower(areaID) {
	case "asistencia":
		return "Asistencia Directa"
	case "genero":
		return "Género"
	case "ninez":
		return "Niñez"
	case "discapacidad":
		return "Discapacidad"
	case "especial":
		return "Casos Especiales"
	default:
		return strings.ToUpper(areaID)
	}
}

// ===========================================================================
// Login / Logout
// ===========================================================================

// RenderLogin renders the login screen. If already authenticated, go home.
func RenderLogin(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
	c.Set("Pragma", "no-cache")
	c.Set("Expires", "0")

	if c.Cookies(AuthCookieName) != "" {
		return redirectHelper(c, "/")
	}
	// We can use locals or explicit map
	prodMode, _ := c.Locals("ProductionMode").(bool)
	return c.Render("login", fiber.Map{
		"Title":          "Iniciar Sesión",
		"ProductionMode": prodMode,
	})
}

// Login valida credenciales por Username y exige cuenta aprobada y activa.
func Login(db *gorm.DB, cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		username := strings.TrimSpace(c.FormValue("username"))
		password := c.FormValue("password")

		if username == "" || password == "" {
			return c.Render("login", fiber.Map{
				"Error":    "El usuario y la contraseña son requeridos.",
				"Username": username,
			})
		}

		var user models.Usuario
		usernameLower := strings.ToLower(username)
		if err := db.First(&user, "LOWER(username) = ?", usernameLower).Error; err != nil {
			log.Printf("Intento de login fallido para '%s' (usuario inexistente)", username)
			return c.Render("login", fiber.Map{
				"Error":    "Credenciales inválidas. Verifique su usuario y contraseña.",
				"Username": username,
			})
		}

		if !user.CheckPassword(password) {
			log.Printf("Intento de login fallido para '%s' (contraseña incorrecta)", username)
			return c.Render("login", fiber.Map{
				"Error":    "Credenciales inválidas. Verifique su usuario y contraseña.",
				"Username": username,
			})
		}

		// Cuenta pendiente de aprobación por la Dirección General
		if !user.Aprobado {
			log.Printf("Login bloqueado para '%s': cuenta no aprobada", username)
			return c.Status(fiber.StatusUnauthorized).Render("login", fiber.Map{
				"Aviso":    "Su cuenta se encuentra en revisión por la Dirección General. Podrá ingresar una vez que sea habilitada.",
				"Username": username,
			})
		}

		// Cuenta dada de baja
		if !user.Activo {
			log.Printf("Login bloqueado para '%s': cuenta inactiva", username)
			return c.Status(fiber.StatusUnauthorized).Render("login", fiber.Map{
				"Error":    "Su cuenta fue desactivada. Comuníquese con la Dirección General.",
				"Username": username,
			})
		}

		// Sesión válida → cookie
		setCookieHelper(c, AuthCookieName, user.Username+":"+ServerSessionToken, time.Now().Add(24*time.Hour), cfg.ProductionMode)
		setCachedUser(user.Username, user)

		log.Printf("🔓 Sesión iniciada: %s (Rol: %s, Área: %s)", user.Username, user.Rol, user.AreaAsignada)
		return redirectHelper(c, rutaHome(user))
	}
}

// Logout clears the auth cookie and redirects to login.
func Logout(c *fiber.Ctx) error {
	if sessionCookie := c.Cookies(AuthCookieName); sessionCookie != "" {
		parts := strings.Split(sessionCookie, ":")
		if len(parts) == 2 {
			invalidateCachedUser(parts[0])
		}
	}
	setCookieHelper(c, AuthCookieName, "", time.Now().Add(-1*time.Hour), false)
	return redirectHelper(c, "/login")
}

// RenderVisorLogin renders the visor-specific password-only login page.
func RenderVisorLogin(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
	c.Set("Pragma", "no-cache")
	c.Set("Expires", "0")

	if c.Cookies(AuthCookieName) != "" {
		return redirectHelper(c, "/visor/dashboard")
	}
	return c.Render("visor_login", fiber.Map{
		"Title": "Acceso Visor Comunal",
	})
}

// PostVisorLogin handles password-only validation for the comunal visor.
func PostVisorLogin(db *gorm.DB, cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		password := c.FormValue("password")

		if password != "fighiera2026" {
			log.Printf("Intento de acceso a visor fallido (clave incorrecta)")
			return c.Render("visor_login", fiber.Map{
				"Error": "Clave de acceso incorrecta.",
			})
		}

		// Buscar al usuario 'visor' sembrado
		var user models.Usuario
		if err := db.First(&user, "username = ?", "visor").Error; err != nil {
			log.Printf("Error: usuario 'visor' no encontrado en BD para autologin")
			return c.Render("visor_login", fiber.Map{
				"Error": "Acceso no disponible temporalmente.",
			})
		}

		// Sesión válida → cookie de autenticación y de la puerta de enlace para evitar redirecciones
		setCookieHelper(c, GmailGateCookieName, getGmailGateValue(), time.Now().Add(30*24*time.Hour), cfg.ProductionMode)
		setCookieHelper(c, AuthCookieName, user.Username+":"+ServerSessionToken, time.Now().Add(24*time.Hour), cfg.ProductionMode)
		setCachedUser(user.Username, user)

		log.Printf("🔓 Sesión de visor iniciada con clave comunal")
		return redirectHelper(c, "/visor/dashboard")
	}
}

// ===========================================================================
// Registro autónomo de operadores
// ===========================================================================

// RenderRegistro renders the public self-registration page.
func RenderRegistro(c *fiber.Ctx) error {
	if c.Cookies(AuthCookieName) != "" {
		return redirectHelper(c, "/")
	}
	return c.Render("registro", fiber.Map{})
}

// areaAdmitida valida que el área elegida sea una de las áreas operables.
func areaAdmitida(area string) bool {
	switch strings.ToUpper(area) {
	case models.AreaGenero, models.AreaNinez, models.AreaDiscapacidad, models.AreaAsistencia:
		return true
	}
	return false
}

// rolPorArea asigna el rol según el área elegida en el registro (siempre OPERADOR).
func rolPorArea(area string) string {
	return models.RolOperador
}

// RegistrarUsuario procesa el alta autónoma. El usuario queda Aprobado=false.
// Responde con el fragmento HTML correspondiente (HTMX outerHTML sobre #register-box).
func RegistrarUsuario(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		username := strings.TrimSpace(strings.ToLower(c.FormValue("username")))
		password := c.FormValue("password")
		nombre := strings.TrimSpace(c.FormValue("nombre"))
		apellido := strings.TrimSpace(c.FormValue("apellido"))
		dni := strings.TrimSpace(c.FormValue("dni"))
		email := strings.TrimSpace(c.FormValue("email"))
		area := strings.ToUpper(strings.TrimSpace(c.FormValue("area_asignada")))

		datos := fiber.Map{
			"Username": username, "Nombre": nombre, "Apellido": apellido,
			"DNI": dni, "Email": email, "AreaAsignada": area,
		}
		conError := func(msg string) error {
			datos["Error"] = msg
			return c.Status(fiber.StatusUnprocessableEntity).Render("partials/registro_box", datos)
		}

		// Validaciones
		if username == "" || password == "" || nombre == "" || apellido == "" || dni == "" {
			return conError("Complete todos los campos obligatorios (usuario, contraseña, nombre, apellido y DNI).")
		}
		if len(username) < 4 {
			return conError("El nombre de usuario debe tener al menos 4 caracteres.")
		}
		if len(password) < 6 {
			return conError("La contraseña debe tener al menos 6 caracteres.")
		}
		if !areaAdmitida(area) {
			return conError("Seleccione un área de destino válida.")
		}

		// Unicidad de username y DNI
		var existentes int64
		db.Model(&models.Usuario{}).Where("username = ? OR dni = ?", username, dni).Count(&existentes)
		if existentes > 0 {
			return conError("Ya existe un usuario registrado con ese nombre de usuario o DNI.")
		}

		nuevo := models.Usuario{
			Username:     username,
			Nombre:       nombre,
			Apellido:     apellido,
			DNI:          dni,
			Email:        email,
			AreaAsignada: area,
			Rol:          rolPorArea(area),
			Aprobado:     false,
			Activo:       true,
		}
		if err := nuevo.SetPassword(password); err != nil {
			return conError("Error interno al procesar la contraseña. Intente nuevamente.")
		}
		if err := db.Create(&nuevo).Error; err != nil {
			log.Printf("❌ [Registro] Error creando usuario '%s': %v", username, err)
			return conError("No se pudo completar el registro. Verifique los datos e intente nuevamente.")
		}

		log.Printf("📝 [Registro] Nuevo operador pendiente de aprobación: %s (%s / %s)", username, nuevo.Rol, area)
		return c.Render("partials/registro_exito", fiber.Map{
			"NombreCompleto": nuevo.NombreCompleto(),
			"AreaNombre":     areaNombre(strings.ToLower(area)),
		})
	}
}

// ===========================================================================
// Middlewares de autenticación y autorización
// ===========================================================================

// AuthRequired protege rutas y carga el usuario autenticado en los locals.
func AuthRequired(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		path := c.Path()

		if path == "/login" || path == "/visor/login" || path == "/register" || path == "/health" || path == "/favicon.ico" || strings.HasPrefix(path, "/logos") || strings.HasPrefix(path, "/storage") || strings.HasPrefix(path, "/subsidios/verificar/") {
			return c.Next()
		}

		c.Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
		c.Set("Pragma", "no-cache")
		c.Set("Expires", "0")

		sessionCookie := c.Cookies(AuthCookieName)
		if sessionCookie == "" {
			return redirigirNoAutorizado(c, path)
		}

		parts := strings.Split(sessionCookie, ":")
		if len(parts) != 2 || parts[1] != ServerSessionToken {
			setCookieHelper(c, AuthCookieName, "", time.Now().Add(-1*time.Hour), false)
			return redirigirNoAutorizado(c, path)
		}
		username := parts[0]

		var user models.Usuario
		if cached, ok := getCachedUser(username); ok {
			user = cached
		} else {
			if err := db.First(&user, "username = ?", username).Error; err != nil {
				setCookieHelper(c, AuthCookieName, "", time.Now().Add(-1*time.Hour), false)
				return redirigirNoAutorizado(c, path)
			}
			setCachedUser(username, user)
		}

		// Defensa adicional: si la cuenta fue desactivada/desaprobada en caliente, cortar.
		if !user.Aprobado || !user.Activo {
			invalidateCachedUser(username)
			setCookieHelper(c, AuthCookieName, "", time.Now().Add(-1*time.Hour), false)
			return redirigirNoAutorizado(c, path)
		}

		c.Locals("User", user)
		c.Locals("UserEmail", user.Username) // identidad de operador para auditoría
		return c.Next()
	}
}

// redirigirNoAutorizado responde acorde al tipo de request (HTMX / API / navegador).
func redirigirNoAutorizado(c *fiber.Ctx, path string) error {
	target := "/login"
	if strings.HasPrefix(path, "/visor") || strings.HasPrefix(path, "/api/visor") {
		target = "/visor/login"
	}

	if c.Get("HX-Request") != "" {
		c.Set("HX-Redirect", target)
		return c.Status(fiber.StatusUnauthorized).SendString("Sesión expirada. Redireccionando...")
	}
	if len(path) >= 8 && path[:8] == "/api/v1/" {
		return c.Status(fiber.StatusUnauthorized).JSON(APIResponse{
			Success: false,
			Message: "No autorizado. Inicie sesión por favor.",
		})
	}
	return redirectHelper(c, target)
}

// tokenPermite interpreta un token de permiso (de las rutas existentes) contra el
// modelo de usuario actual, basándose en su rol y en sus áreas asignadas.
func tokenPermite(u models.Usuario, token string) bool {
	if u.Rol == models.RolAdmin {
		return true
	}
	tok := strings.ToUpper(token)
	if u.Rol == "VISOR" {
		return tok == "VISOR"
	}
	if u.Rol != models.RolOperador {
		return false
	}
	switch tok {
	case "MERCADERIA", "ASISTENCIA":
		return u.TieneArea(models.AreaAsistencia)
	case "GENERO", "NINEZ", "DISCAPACIDAD":
		return u.TieneArea(tok)
	case "ESPECIAL":
		// Casos Especiales se comparte entre especial, genero, ninez y discapacidad
		return u.TieneArea(models.AreaEspecial) || u.TieneArea(models.AreaGenero) || u.TieneArea(models.AreaNinez) || u.TieneArea(models.AreaDiscapacidad)
	}
	return false
}

// RoleRequired restringe el acceso. ADMIN siempre pasa; el resto debe satisfacer
// al menos uno de los tokens de permiso de la ruta.
func RoleRequired(tokens ...string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userVal := c.Locals("User")
		user, ok := userVal.(models.Usuario)
		if !ok {
			return c.Status(fiber.StatusUnauthorized).JSON(APIResponse{
				Success: false,
				Message: "No autorizado. Inicie sesión.",
			})
		}

		autorizado := user.Rol == models.RolAdmin
		if !autorizado {
			if user.Rol == "DEV" {
				for _, t := range tokens {
					if strings.ToUpper(t) == "DEV" {
						autorizado = true
						break
					}
				}
			} else {
				for _, t := range tokens {
					if tokenPermite(user, t) {
						autorizado = true
						break
					}
				}
			}
		}

		if autorizado {
			return c.Next()
		}

		if c.Get("HX-Request") != "" {
			return c.Status(fiber.StatusForbidden).SendString(`<div class="bg-red-50 border border-red-200 text-red-800 p-6 rounded-xl text-center shadow-sm">
				<h3 class="font-bold text-sm">Acceso Denegado</h3>
				<p class="text-xs mt-1">Su usuario no posee los permisos requeridos para esta sección.</p>
			</div>`)
		}
		path := c.Path()
		if len(path) >= 8 && path[:8] == "/api/v1/" {
			return c.Status(fiber.StatusForbidden).JSON(APIResponse{
				Success: false,
				Message: "Permisos insuficientes para realizar esta operación.",
			})
		}
		return c.Status(fiber.StatusForbidden).Render("login", fiber.Map{
			"Error": "Acceso denegado: su usuario no posee los permisos requeridos para esta sección.",
		})
	}
}

// GetUserRol returns the active user's role and identity.
// Route: GET /api/usuario/rol
func GetUserRol(c *fiber.Ctx) error {
	userVal := c.Locals("User")
	user, ok := userVal.(models.Usuario)
	if !ok {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"success": false,
			"message": "Usuario no autenticado",
		})
	}
	return c.JSON(fiber.Map{
		"success":  true,
		"rol":      user.Rol,
		"area":     user.AreaAsignada,
		"username": user.Username,
		"nombre":   user.NombreCompleto(),
	})
}

// RedirectHome envía al usuario a su pantalla de inicio según su rol.
// Reemplaza al antiguo selector de áreas.
func RedirectHome(c *fiber.Ctx) error {
	userVal := c.Locals("User")
	user, ok := userVal.(models.Usuario)
	if !ok {
		return redirectHelper(c, "/login")
	}
	return redirectHelper(c, rutaHome(user))
}

// DevLoginAuto performs an automatic login for the 'dev' account.
// Bypasses the GmailGate and logs directly into /dev/panel.
// Disabled in production mode.
// Route: GET /dev-login-auto
func DevLoginAuto(db *gorm.DB, cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if cfg.ProductionMode {
			return c.Status(fiber.StatusForbidden).SendString("Auto-login deshabilitado en modo producción.")
		}

		// Intentar con el usuario 'dev' primero, luego con cfg.AreaUsername como fallback
		var user models.Usuario
		if err := db.First(&user, "username = ?", "dev").Error; err != nil {
			// Fallback: intentar con el AreaUsername configurado
			if err2 := db.First(&user, "username = ?", cfg.AreaUsername).Error; err2 != nil {
				return c.Status(fiber.StatusInternalServerError).SendString("Usuario dev no encontrado. Ejecute las migraciones primero.")
			}
		}

		// Establecer también la cookie del GmailGate para evitar bloqueos
		setCookieHelper(c, GmailGateCookieName, getGmailGateValue(), time.Now().Add(30*24*time.Hour), false)
		setCookieHelper(c, AuthCookieName, user.Username+":"+ServerSessionToken, time.Now().Add(24*time.Hour), false)
		setCachedUser(user.Username, user)

		log.Printf("🔓 Dev Auto-Login: %s (Rol: %s)", user.Username, user.Rol)
		return redirectHelper(c, "/dev/panel")
	}
}

const GmailGateCookieName = "gmail_gate_auth"

func getGmailGateValue() string {
	return "authorized_gate_" + ServerSessionToken
}

// RenderGmailGate renders the first-stage Gmail credentials login gate.
func RenderGmailGate(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
	c.Set("Pragma", "no-cache")
	c.Set("Expires", "0")

	if c.Cookies(GmailGateCookieName) == getGmailGateValue() {
		return redirectHelper(c, "/login")
	}
	return c.Render("gmail_gate", fiber.Map{
		"Title": "Acceso de Seguridad - Área Social",
	})
}

// ProcessGmailGate validates the shared Gmail credentials.
// Las credenciales se configuran por entorno (GATE_EMAIL / GATE_PASSWORD).
func ProcessGmailGate(cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		email := strings.TrimSpace(strings.ToLower(c.FormValue("email")))
		password := c.FormValue("password")

		if email == strings.ToLower(cfg.GateEmail) && password == cfg.GatePassword {
			setCookieHelper(c, GmailGateCookieName, getGmailGateValue(), time.Now().Add(30*24*time.Hour), cfg.ProductionMode)
			c.Set("HX-Redirect", "/login")
			return c.SendString("")
		}

		return c.SendString(`<div class="bg-red-50 border border-red-200 text-red-800 p-4 rounded-xl text-xs font-bold mt-2">Credenciales de seguridad incorrectas. Verifique el correo o la clave.</div>`)
	}
}

// GmailGateRequired enforces that the user has completed the shared Gmail Gate.
// El usuario 'dev' y las rutas de desarrollo quedan excluidas de este gate.
func GmailGateRequired() fiber.Handler {
	return func(c *fiber.Ctx) error {
		path := c.Path()

		// Rutas públicas o que no requieren el gate
		skipPaths := []string{"/gate", "/favicon.ico", "/logout", "/dev-login-auto", "/health", "/comprobante/digital", "/login"}
		for _, p := range skipPaths {
			if path == p {
				return c.Next()
			}
		}
		// Rutas del panel dev, logos, storage y visor tampoco requieren gate para permitir el acceso directo comunal
		if strings.HasPrefix(path, "/logos") || strings.HasPrefix(path, "/storage") || strings.HasPrefix(path, "/dev") || strings.HasPrefix(path, "/subsidios/verificar/") || strings.HasPrefix(path, "/visor") || strings.HasPrefix(path, "/api/visor") {
			return c.Next()
		}

		if c.Cookies(GmailGateCookieName) != getGmailGateValue() {
			if c.Get("HX-Request") != "" {
				c.Set("HX-Redirect", "/gate")
				return c.Status(fiber.StatusUnauthorized).SendString("Acceso no autorizado.")
			}
			return redirectHelper(c, "/gate")
		}

		return c.Next()
	}
}

// setCookieHelper sets cookies with domain and security properties respecting proxies
func setCookieHelper(c *fiber.Ctx, name, value string, expires time.Time, secure bool) {
	domain := ""
	host := c.Get("Host")
	// Permitir dominio público o subdominios sin validación estricta de puerto o subdominio
	if strings.Contains(host, "controlhorario.example.invalid") {
		domain = "controlhorario.example.invalid"
	}

	isSecure := secure || c.Protocol() == "https" || c.Get("X-Forwarded-Proto") == "https"

	c.Cookie(&fiber.Cookie{
		Name:     name,
		Value:    value,
		Expires:  expires,
		HTTPOnly: true,
		Secure:   isSecure,
		SameSite: "Lax",
		Path:     "/",
		Domain:   domain,
	})
}

// redirectHelper sends relative HTTP redirects
func redirectHelper(c *fiber.Ctx, path string) error {
	if c.Get("HX-Request") != "" {
		c.Set("HX-Redirect", path)
		return c.Status(fiber.StatusUnauthorized).SendString("Redireccionando...")
	}
	c.Set("Location", path)
	return c.Status(fiber.StatusFound).SendString("") // 302
}
