package routes

import (
	"area-social-fighiera/internal/config"
	"area-social-fighiera/internal/handlers"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"gorm.io/gorm"
)

// Setup registers all API v1 routes on the given Fiber app.
func Setup(app *fiber.App, db *gorm.DB) {
	cfg := config.Load()

	// --- Restricción de Horario (Seguridad General) ---
	app.Use(handlers.TimeRestrictionMiddleware())
	app.Get("/fuera-de-horario", handlers.RenderFueraDeHorario)

	// Inject ProductionMode and ServerSessionToken into views locals
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("ProductionMode", cfg.ProductionMode)
		// IMPORTANTE: nunca exponer el secreto de sesión (ServerSessionToken) en
		// las vistas. Se inyecta un identificador público de instancia para que
		// el cliente pueda invalidar cachés en reinicios sin filtrar el secreto.
		c.Locals("InstanceID", handlers.PublicInstanceID)
		c.Locals("IsGeminiBlocked", handlers.IsGeminiBlocked())
		return c.Next()
	})



	// --- Planilla Caja de Cobranza (Pública con clave específica) ---
	app.Get("/subsidios/diarios", handlers.GetCajaDiarios(db, cfg))
	app.Post("/subsidios/diarios/login", handlers.PostCajaDiariosLogin(cfg))
	app.Post("/subsidios/diarios/canjear/:uuid", handlers.PostCajaDiariosCanjear(db))

	// --- Gmail Gate (Primer paso de seguridad general) ---
	app.Use(handlers.GmailGateRequired())
	app.Get("/gate", handlers.RenderGmailGate)
	
	// Limiter para el Gate (10 intentos por minuto)
	app.Post("/gate", limiter.New(limiter.Config{
		Max:        10,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return c.SendString(`<div class="bg-red-50 border border-red-200 text-red-800 p-4 rounded-xl text-xs font-bold mt-2">Demasiados intentos de verificación. Por favor, intente de nuevo en un minuto.</div>`)
		},
	}), handlers.ProcessGmailGate(cfg))

	// --- Rutas Públicas (Sin Autenticación) ---
	app.Static("/logos", "./logos")
	app.Static("/storage", "./storage")
	app.Get("/login", handlers.RenderLogin)
	
	// Limiter para el Login (10 intentos por minuto)
	app.Post("/login", limiter.New(limiter.Config{
		Max:        10,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			prodMode, _ := c.Locals("ProductionMode").(bool)
			return c.Render("login", fiber.Map{
				"Title":          "Iniciar Sesión",
				"Error":          "Demasiados intentos de inicio de sesión fallidos. Por favor, intente de nuevo en un minuto.",
				"ProductionMode": prodMode,
			})
		},
	}), handlers.Login(db, cfg))

	app.Get("/dev-login-auto", handlers.DevLoginAuto(db, cfg))
	
	// --- Login y Acceso exclusivo del Visor Comunal (Sólo clave, no gate) ---
	app.Get("/visor/login", handlers.RenderVisorLogin)
	app.Post("/visor/login", limiter.New(limiter.Config{
		Max:        10,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return c.Render("visor_login", fiber.Map{
				"Title": "Acceso Visor Comunal",
				"Error": "Demasiados intentos. Por favor, espere un minuto antes de reintentar.",
			})
		},
	}), handlers.PostVisorLogin(db, cfg))

	// Registro autónomo de operadores (quedan pendientes de aprobación).
	app.Get("/register", handlers.RenderRegistro)
	
	// Limiter para Registro (5 intentos por minuto para prevenir spam)
	app.Post("/register", limiter.New(limiter.Config{
		Max:        5,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return c.Status(fiber.StatusTooManyRequests).Render("partials/registro_box", fiber.Map{
				"Error": "Demasiadas solicitudes de registro desde esta dirección. Por favor, intente de nuevo en un minuto.",
			})
		},
	}), handlers.RegistrarUsuario(db))
	app.Get("/logout", handlers.Logout)
	app.Get("/comprobante/digital", handlers.RenderComprobanteDigital(db))

	// --- Middleware de Autenticación (Protege todas las rutas posteriores) ---
	app.Use(handlers.AuthRequired(db))

	// --- Middleware de Contexto de Área (Detectado por prefijo de la URL) ---
	app.Use(func(c *fiber.Ctx) error {
		path := c.Path()
		var area string
		fromPath := true
		if len(path) >= 6 && path[:6] == "/admin" {
			area = "admin"
		} else if len(path) >= 11 && path[:11] == "/asistencia" {
			area = "asistencia"
		} else if len(path) >= 8 && path[:8] == "/genero" {
			area = "genero"
		} else if len(path) >= 7 && path[:7] == "/ninez" {
			area = "ninez"
		} else if len(path) >= 13 && path[:13] == "/discapacidad" {
			area = "discapacidad"
		} else {
			area = handlers.GetCurrentArea(c) // Fallback to cookie
			fromPath = false
		}

		if fromPath && area != "" {
			c.Cookie(&fiber.Cookie{
				Name:     "social_area",
				Value:    area,
				Expires:  time.Now().Add(24 * time.Hour),
				HTTPOnly: true,
				Path:     "/",
			})
		}

		c.Locals("Area", area)
		return c.Next()
	})

	// --- Metadata de Usuario ---
	app.Get("/api/usuario/rol", handlers.GetUserRol)
	app.Get("/api/personas/check-dni", handlers.CheckDNI(db))
	app.Get("/api/personas/check-nombre", handlers.CheckNombre(db))

	// --- Compatibilidad: el antiguo selector ahora redirige al inicio según rol ---
	app.Get("/selector", handlers.RedirectHome)

	// --- Panel de Administración de Operadores (solo Dirección General / ADMIN) ---
	adminGroup := app.Group("/admin", handlers.RoleRequired("ADMIN"))
	adminGroup.Get("/usuarios", handlers.RenderPanelUsuarios(db))
	adminGroup.Post("/usuarios/aprobar/:id", handlers.AprobarUsuario(db))
	adminGroup.Post("/usuarios/rechazar/:id", handlers.RechazarUsuario(db))
	adminGroup.Post("/usuarios/baja/:id", handlers.DarDeBajaUsuario(db))
	adminGroup.Post("/usuarios/eliminar/:id", handlers.EliminarUsuario(db))
	adminGroup.Post("/usuarios/crear", handlers.CrearUsuarioPorAdmin(db))
	adminGroup.Get("/usuarios/editar/:id", handlers.GetEditarUsuarioModal(db))
	adminGroup.Post("/usuarios/actualizar/:id", handlers.ActualizarUsuario(db))

	// --- Gestión de Oficinas ---
	adminGroup.Get("/oficinas", handlers.RenderAdminOficinas(db))
	adminGroup.Post("/oficinas", handlers.CreateOficina(db))
	adminGroup.Get("/oficinas/:id/edit-row", handlers.EditOficinaRow(db))
	adminGroup.Post("/oficinas/:id/update", handlers.UpdateOficina(db))
	adminGroup.Get("/oficinas/:id/cancel-row", handlers.CancelOficinaRow(db))
	adminGroup.Post("/oficinas/:id/delete", handlers.DeleteOficina(db))


	// --- Mi Perfil (Autogestión de Firma y Datos) ---
	app.Get("/mi-perfil", handlers.RenderMiPerfil(db))
	app.Post("/mi-perfil/actualizar-password", handlers.ActualizarMiPerfilPassword(db))
	app.Post("/mi-perfil/actualizar-profesional", handlers.ActualizarMiPerfilProfesional(db))

	// --- Panel de Visor Comunal ---
	app.Get("/visor/dashboard", handlers.RoleRequired("ADMIN", "VISOR"), handlers.RenderVisorDashboard(db))
	app.Get("/api/visor/stats", handlers.RoleRequired("ADMIN", "VISOR"), handlers.GetVisorStatsAPI(db))

	// --- Tablero de Informes Técnicos ---
	app.Get("/tecnico/informes", handlers.RoleRequired("ADMIN", "GENERO", "NINEZ", "DISCAPACIDAD"), handlers.RenderTableroInformesTecnicos(db))
	app.Get("/tecnico/informes/imprimir/:area/:id", handlers.RoleRequired("ADMIN", "GENERO", "NINEZ", "DISCAPACIDAD"), handlers.RenderImprimirEntrevista(db))

	// --- Portero de Seguridad: Redirección Raíz (según rol) ---
	app.Get("/", handlers.RedirectHome)

	// --- PANEL DEV (oculto, solo ADMIN y DEV) ---
	devGroup := app.Group("/dev", handlers.RoleRequired("ADMIN", "DEV"))
	devGroup.Get("/panel", handlers.RenderDevPanel(db))
	devGroup.Post("/panel/clear", handlers.DevPanelClear)
	devGroup.Get("/panel/api/requests", handlers.DevPanelAPIRequests)
	devGroup.Post("/panel/incidents/clear", handlers.ClearIncidents(db))
	devGroup.Post("/panel/incidents/:id/delete", handlers.DeleteIncident(db))
	devGroup.Post("/operators/aprobar/:id", handlers.DevAprobarUsuario(db))
	devGroup.Post("/operators/rechazar/:id", handlers.DevRechazarUsuario(db))
	devGroup.Post("/operators/baja/:id", handlers.DevBajaUsuario(db))
	devGroup.Post("/chat/limpiar-dia", handlers.DevLimpiarChatDia(db))
	devGroup.Post("/chat/borrar/:id", handlers.DevBorrarMensajeChat(db))

	// --- Alta de Persona Unificada (Disponible para todos los operadores de área) ---
	app.Get("/asistencia/personas/nuevo", handlers.RoleRequired("ADMIN", "MERCADERIA", "GENERO", "NINEZ", "DISCAPACIDAD"), handlers.RenderAltaBeneficiario())

	// --- GRUPO 1: ASISTENCIA DIRECTA (Vistas y Controladores) ---
	asistenciaGroup := app.Group("/asistencia", handlers.RoleRequired("ADMIN", "MERCADERIA"), func(c *fiber.Ctx) error {
		c.Locals("Area", "asistencia")
		return c.Next()
	})
	
	asistenciaGroup.Get("/inicio", handlers.RenderDashboard(db))
	asistenciaGroup.Get("/carga-foto", handlers.RenderCargaFoto(db))
	asistenciaGroup.Get("/notificaciones", handlers.RenderNotificaciones(db))
	asistenciaGroup.Get("/auditoria", handlers.RenderAuditoria(db))
	asistenciaGroup.Get("/inventario", handlers.RenderInventario(db))
	asistenciaGroup.Post("/inventario/cargar", handlers.CargarStock(db))
	asistenciaGroup.Post("/inventario/nuevo", handlers.CrearInsumoNuevo(db))
	asistenciaGroup.Get("/informes", handlers.RenderInformes(db))
	asistenciaGroup.Get("/informes/sin-retiro/completo", handlers.RenderSinRetiroCompleto(db))
	asistenciaGroup.Get("/turnos", handlers.RenderMercaderiaTurnos(db))
	asistenciaGroup.Get("/subsidios", handlers.GetSubsidios(db))

	// --- GRUPOS DEL EQUIPO TÉCNICO ---
	// Aislamiento estricto por área (Ley 25.326): cada TECNICO sólo accede a su
	// AreaAsignada. ADMIN tiene acceso pleno (RoleRequired lo habilita siempre).

	// --- GRUPO 2: GÉNERO (Vistas y Controladores) ---
	generoGroup := app.Group("/genero", handlers.RoleRequired("GENERO"), func(c *fiber.Ctx) error {
		c.Locals("Area", "genero")
		return c.Next()
	})
	
	generoGroup.Get("/inicio", handlers.RenderGeneroDashboard(db))
	generoGroup.Post("/personas/buscar", handlers.BuscarPersonaGenero(db))
	generoGroup.Get("/ficha/:dni", handlers.RenderFichaGenero(db))
	generoGroup.Post("/ficha/:dni/update", handlers.CrearOActualizarFichaGenero(db))
	generoGroup.Post("/ficha/:dni/entrevistas/nueva", handlers.AgregarEntrevistaGenero(db))
	generoGroup.Post("/ficha/:dni/inicializar", handlers.InicializarFichaGeneroRapida(db))
	generoGroup.Get("/seguimiento", handlers.RenderSeguimientoArea(db, "genero"))

	// --- GRUPO 3: NIÑEZ (Vistas y Controladores) ---
	ninezGroup := app.Group("/ninez", handlers.RoleRequired("NINEZ"), func(c *fiber.Ctx) error {
		c.Locals("Area", "ninez")
		return c.Next()
	})
	
	ninezGroup.Get("/inicio", handlers.RenderNinezDashboard(db))
	ninezGroup.Post("/personas/buscar", handlers.BuscarPersonaNinez(db))
	ninezGroup.Get("/ficha/:dni", handlers.RenderFichaNinez(db))
	ninezGroup.Post("/ficha/:dni/update", handlers.CrearOActualizarFichaNinez(db))
	ninezGroup.Post("/ficha/:dni/entrevistas/nueva", handlers.AgregarEntrevistaNinez(db))
	ninezGroup.Get("/seguimiento", handlers.RenderSeguimientoArea(db, "ninez"))

	// --- GRUPO 4: DISCAPACIDAD (Vistas y Controladores) ---
	discapacidadGroup := app.Group("/discapacidad", handlers.RoleRequired("DISCAPACIDAD"), func(c *fiber.Ctx) error {
		c.Locals("Area", "discapacidad")
		return c.Next()
	})
	
	discapacidadGroup.Get("/inicio", handlers.RenderDiscapacidadDashboard(db))
	discapacidadGroup.Post("/personas/buscar", handlers.BuscarPersonaDiscapacidad(db))
	discapacidadGroup.Get("/ficha/:dni", handlers.RenderFichaDiscapacidad(db))
	discapacidadGroup.Post("/ficha/:dni/update", handlers.CrearOActualizarFichaDiscapacidad(db))
	discapacidadGroup.Post("/ficha/:dni/entrevistas/nueva", handlers.AgregarEntrevistaDiscapacidad(db))
	discapacidadGroup.Get("/seguimiento", handlers.RenderSeguimientoArea(db, "discapacidad"))

	// --- GRUPO 5: CASOS ESPECIALES ---
	especialGroup := app.Group("/especial", handlers.RoleRequired("ESPECIAL"), func(c *fiber.Ctx) error {
		c.Locals("Area", "especial")
		return c.Next()
	})
	
	especialGroup.Get("/inicio", handlers.RenderEspecialDashboard(db))
	especialGroup.Post("/personas/buscar", handlers.BuscarPersonaEspecial(db))
	especialGroup.Get("/ficha/:dni", handlers.RenderFichaEspecial(db))
	especialGroup.Post("/ficha/:dni/update", handlers.CrearOActualizarFichaEspecial(db))
	especialGroup.Post("/ficha/:dni/entrevistas/nueva", handlers.AgregarEntrevistaEspecial(db))
	especialGroup.Get("/seguimiento", handlers.RenderSeguimientoArea(db, "especial"))

	// --- MÓDULO: GRUPOS FAMILIARES (Módulo Independiente) ---
	gruposGroup := app.Group("/grupos-familiares", handlers.RoleRequired("ADMIN", "MERCADERIA", "GENERO", "NINEZ", "DISCAPACIDAD", "ESPECIAL"), func(c *fiber.Ctx) error {
		c.Locals("Area", "grupos-familiares")
		return c.Next()
	})
	gruposGroup.Get("/buscar", handlers.RenderBuscarGruposFamiliares(db))
	gruposGroup.Get("/:id", handlers.RenderGrupoFamiliar(db))

	// --- API CENTRAL DE TURNOS Y DERIVACIONES ---
	app.Post("/api/turnos/asignar", handlers.AsignarTurno(db))
	app.Get("/api/turnos/emitidos", handlers.ListarTurnosEmitidos(db))
	app.Post("/api/turnos/:id/atender", handlers.MarcarTurnoAtendido(db))
	app.Get("/api/turnos/:id/editar", handlers.RenderEditarTurnoRow(db))
	app.Post("/api/turnos/:id/update", handlers.UpdateTurno(db))
	app.Delete("/api/turnos/:id", handlers.EliminarTurno(db))
	app.Post("/api/turnos/:id/notificar/email", handlers.NotificarTurnoEmail(db))
	app.Get("/api/turnos/:id/comprobante", handlers.RenderComprobanteTurno(db))

	// --- API DE MONITOREO DE OFICINAS ---
	app.Get("/api/oficinas/estado", handlers.GetOficinasEstado(db))
	app.Post("/api/oficinas/:id/toggle", handlers.ToggleOficinaEstado(db))

	// --- CHAT DE COORDINACIÓN INTER-ÁREAS Y PRIVADO ---
	app.Get("/api/chat", handlers.GetChatMessages(db))
	app.Post("/api/chat", handlers.PostChatMessage(db))
	app.Get("/api/chat/unread-count", handlers.GetUnreadChatCount(db))
	app.Get("/api/chat/unread-count-json", handlers.GetUnreadChatCountJSON(db))
	app.Post("/api/chat/mark-read", handlers.MarkChatRead())
	app.Get("/api/chat/privado/usuarios", handlers.GetPrivateChatUsers(db))
	app.Get("/api/chat/privado/:usuarioId", handlers.GetPrivateChatMessages(db))
	app.Post("/api/chat/privado/:usuarioId", handlers.PostPrivateChatMessage(db))

	// --- COPILOTO DE INTELIGENCIA ARTIFICIAL (GEMINI) ---
	app.Post("/api/copiloto/preguntar", handlers.PreguntarCopiloto(db, cfg))


	// --- ENDPOINTS REST Y AUXILIARES DE MERCADERÍA (Protegidos) ---
	app.Get("/api/socios/:dni/editar", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.RenderEditarSocio(db))
	app.Get("/api/socios/:dni/row", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.RenderAuditoriaRow(db))
	app.Get("/api/socios/alta-formulario-prellenado", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.RenderAltaFormularioPrellenado(db))
	app.Post("/api/socios/buscar", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.BuscarSocio(db))
	app.Get("/api/socios/recientes", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.RenderListaRecientes(db))
	app.Get("/api/exportar/socios", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.ExportarSociosCSV(db))
	// Inventario (forms HTML usan /api/inventario/*)
	app.Post("/api/inventario/cargar", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.CargarStock(db))
	app.Post("/api/inventario/nuevo", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.CrearInsumoNuevo(db))
	app.Delete("/api/inventario/:id", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.DeleteArticulo(db))
	app.Post("/api/notificaciones/enviar", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.SendMassNotification(db, cfg))
	app.Post("/api/notificaciones/enviar/individual/:dni", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.SendIndividualNotification(db, cfg))
	app.Get("/api/notificaciones/buscar", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.BuscarDestinatariosNotificacion(db))
	// Plantillas de Mensajes (CRUD)
	app.Get("/api/plantillas", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.ListPlantillas(db))
	app.Get("/api/plantillas/options", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.RenderPlantillasOptions(db))
	app.Get("/api/plantillas/:id", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.GetPlantilla(db))
	app.Post("/api/plantillas", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.CreatePlantilla(db))
	app.Put("/api/plantillas/:id", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.UpdatePlantilla(db))
	app.Delete("/api/plantillas/:id", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.DeletePlantilla(db))
	app.Delete("/api/socios/:dni", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.DeletePersona(db))
	app.Post("/api/socios/:dni/toggle-activo", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.ToggleActivoPersona(db))

	// --- Descargas de PDF (Nativo - Protegidos) ---
	app.Get("/api/socios/:dni/pdf", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.ExportSocioPDF(db))
	app.Get("/api/informes/mensual/pdf", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.ExportInformeMensualPDF(db))
	app.Get("/api/informes/barrio/pdf", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.ExportInformeBarrioPDF(db))
	app.Get("/api/entregas/multiple/comprobante", handlers.RoleRequired("ADMIN", "MERCADERIA"), handlers.RenderComprobanteEntrega(db))
	app.Get("/subsidios/comprobante/:uuid", handlers.GetComprobanteSubsidio(db))
	app.Get("/subsidios/verificar/:uuid", handlers.VerificarSubsidio(db))
	app.Post("/subsidios/verificar/:uuid/canjear", handlers.CanjearSubsidioPublico(db, cfg))

	// --- API REST v1 ---
	api := app.Group("/api/v1")

	// --- Personas ---
	personas := api.Group("/personas", handlers.RoleRequired("ADMIN", "MERCADERIA", "GENERO", "NINEZ", "DISCAPACIDAD"))
	personas.Get("/", handlers.GetPersonas(db))
	personas.Get("/:dni", handlers.GetPersona(db))
	personas.Post("/", handlers.CreatePersona(db))
	personas.Post("/desde-padron", handlers.CrearPersonaDesdePadron(db))
	personas.Put("/:dni", handlers.UpdatePersona(db))
	personas.Post("/:dni/habilitar", handlers.HabilitarPersonaAsistencia(db))
	personas.Post("/:dni/deshabilitar", handlers.DeshabilitarPersonaAsistencia(db))
	personas.Post("/:dni/desvincular-grupo", handlers.DesvincularPersonaGrupoIndependiente(db))
	personas.Post("/:dni/observacion-convivencia", handlers.GuardarObservacionConvivencia(db))
	personas.Post("/:dni/socioeconomico", handlers.UpdateSocioeconomico(db))
	personas.Get("/:dni/ficha-imprimible", handlers.GetFichaImprimible(db))
	personas.Post("/:dni/citaciones", handlers.CrearCitacion(db))
	personas.Post("/:dni/citaciones/:id/estado", handlers.CambiarEstadoCitacion(db))
	personas.Post("/ocr-dni", handlers.OCRPersonaDNI(db, cfg))
	personas.Get("/:dni/ficha-corta", handlers.GetFichaCortaHTML(db))
	// Documentos de expediente: sólo gabinetes técnicos y ADMIN (Mercadería/
	// Asistencia queda excluida por privacidad). El aislamiento por área se
	// refuerza además a nivel de cada documento dentro de los handlers.
	docsAcceso := handlers.RoleRequired("ADMIN", "GENERO", "NINEZ", "DISCAPACIDAD", "ESPECIAL")
	personas.Post("/:dni/documentos", docsAcceso, handlers.SubirDocumentoExpediente(db))
	personas.Get("/:dni/documentos/:id/descargar", docsAcceso, handlers.DescargarDocumentoExpediente(db))
	personas.Delete("/:dni/documentos/:id", docsAcceso, handlers.EliminarDocumentoExpediente(db))
	personas.Get("/:dni/subsidios", handlers.GetSubsidiosFichaSocio(db))

	// --- Grupo Mercadería Interno ---
	mercaderiaRest := api.Group("/mercaderia", handlers.RoleRequired("ADMIN", "MERCADERIA"))

	// --- Artículos (dentro de Mercadería) ---
	articulos := mercaderiaRest.Group("/articulos")
	articulos.Get("/", handlers.GetArticulos(db))
	articulos.Get("/:id", handlers.GetArticulo(db))
	articulos.Post("/", handlers.CreateArticulo(db))
	articulos.Put("/:id", handlers.UpdateArticulo(db))

	// --- Entregas (dentro de Mercadería) ---
	entregas := mercaderiaRest.Group("/entregas")
	entregas.Get("/", handlers.GetEntregas(db))
	entregas.Get("/persona/:dni", handlers.GetEntregasByPersona(db))
	entregas.Post("/", handlers.CreateEntrega(db, cfg))
	entregas.Post("/multiple", handlers.CreateEntregasLote(db, cfg))
	entregas.Post("/ocr", handlers.AnalyzePhotoOCR(db, cfg))
	entregas.Get("/buscar-socio", handlers.BuscarSocioJSON(db))
	entregas.Get("/manual-lote", handlers.GetManualLote(db))
	entregas.Post("/lote", handlers.SaveLote(db))

	// --- Subsidios (dentro de Mercadería) ---
	subsidiosApi := mercaderiaRest.Group("/subsidios")
	subsidiosApi.Post("/crear", handlers.CrearSubsidio(db, cfg))
	subsidiosApi.Post("/canjear/:uuid", handlers.CanjearSubsidio(db))
	subsidiosApi.Post("/anular/:uuid", handlers.AnularSubsidio(db))
	subsidiosApi.Get("/informe-diario/pdf", handlers.ExportarInformeDiarioSubsidiosPDF(db))

	// --- Autorizaciones (dentro de Mercadería) ---
	autorizaciones := mercaderiaRest.Group("/autorizaciones")
	autorizaciones.Get("/", handlers.GetAutorizaciones(db))
	autorizaciones.Get("/titular/:dni", handlers.GetAutorizacionesByTitular(db))
	autorizaciones.Post("/", handlers.CreateAutorizacion(db, cfg))
	autorizaciones.Delete("/:id", handlers.DeleteAutorizacion(db))
	autorizaciones.Post("/:id/link", handlers.LinkAutorizacionDNI(db))

	// --- Resto de Áreas REST ---
	_ = api.Group("/genero", handlers.RoleRequired("ADMIN", "GENERO"))
	_ = api.Group("/ninez", handlers.RoleRequired("ADMIN", "NINEZ"))

	// --- Grupos Familiares API ---
	gruposRead := api.Group("/grupos-familiares", handlers.RoleRequired("ADMIN", "MERCADERIA", "GENERO", "NINEZ", "DISCAPACIDAD"))
	gruposRead.Get("/buscar-persona", handlers.BuscarPersonaParaGrupo(db))
	gruposRead.Get("/:id/historial", handlers.GetHistorialGFHTML(db))
	gruposRead.Get("/:id/pdf", handlers.ExportGrupoPDF(db))
	gruposRead.Get("/:id", handlers.GetGrupoFamiliarAPI(db))

	gruposMut := api.Group("/grupos-familiares", handlers.RoleRequired("ADMIN", "MERCADERIA", "GENERO", "NINEZ", "DISCAPACIDAD"))
	gruposMut.Post("/", handlers.CreateGrupoFamiliar(db))
	gruposMut.Post("/:id/vincular", handlers.VincularPersonaAGrupo(db))
	gruposMut.Post("/:id/desvincular", handlers.DesvincularPersona(db))
	gruposMut.Post("/:id/update", handlers.UpdateGrupoFamiliar(db))
	gruposMut.Post("/:id/crear-y-vincular", handlers.CrearYVincularPersona(db))
	gruposMut.Post("/:id/cambiar-parentesco", handlers.CambiarParentesco(db))

	// --- Informes REST ---
	informes := api.Group("/informes", handlers.RoleRequired("ADMIN", "MERCADERIA"))
	informes.Get("/mensual", handlers.GetInformeMensual(db))
}
