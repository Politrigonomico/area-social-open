package handlers

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// mensajeConfidencialidad es el texto que reemplaza al relato/intervención cuando
// el operador no posee el rol habilitante para el área de origen del informe.
const mensajeConfidencialidad = "🔒 Acceso Restringido por Confidencialidad (Ley 25.326). El contenido de este abordaje sólo es visible para profesionales del área de origen."

type ReporteTecnicoUnificado struct {
	ID           uint      `json:"id"`
	PersonaDNI   string    `json:"persona_dni"`
	NombreSocio  string    `json:"nombre_socio"`
	Fecha        time.Time `json:"fecha"`
	CreatedAt    time.Time `json:"created_at"`
	Profesional  string    `json:"profesional"`
	Relato       string    `json:"relato"`
	Intervencion string    `json:"intervencion"`
	Area         string    `json:"area"` // "genero", "ninez", "discapacidad", "especial"
	Restringido  bool      `json:"restringido"`
}

type PersonaConReportes struct {
	DNI         string                    `json:"dni"`
	NombreSocio string                    `json:"nombre_socio"`
	Reportes    []ReporteTecnicoUnificado `json:"reportes"`
	UltimaFecha time.Time                 `json:"ultima_fecha"`
	Areas       []string                  `json:"areas"` // áreas distintas intervinientes (para badges)
}

// agruparReportesPorPersona agrupa los reportes (ya ordenados por fecha
// descendente) en bloques por ciudadano. Cada bloque conserva sus reportes en
// orden cronológico inverso y los bloques se ordenan por su actividad más
// reciente (Ley 25.326: seguimiento por persona).
func agruparReportesPorPersona(reportes []ReporteTecnicoUnificado) []PersonaConReportes {
	grupoMap := make(map[string]*PersonaConReportes)
	areaSet := make(map[string]map[string]bool)
	var orden []*PersonaConReportes

	for _, r := range reportes {
		g, ok := grupoMap[r.PersonaDNI]
		if !ok {
			g = &PersonaConReportes{
				DNI:         r.PersonaDNI,
				NombreSocio: r.NombreSocio,
				UltimaFecha: r.Fecha,
			}
			grupoMap[r.PersonaDNI] = g
			areaSet[r.PersonaDNI] = make(map[string]bool)
			orden = append(orden, g)
		}
		g.Reportes = append(g.Reportes, r)
		if r.Fecha.After(g.UltimaFecha) {
			g.UltimaFecha = r.Fecha
		}
		if !areaSet[r.PersonaDNI][r.Area] {
			areaSet[r.PersonaDNI][r.Area] = true
			g.Areas = append(g.Areas, r.Area)
		}
	}

	sort.SliceStable(orden, func(i, j int) bool {
		return orden[i].UltimaFecha.After(orden[j].UltimaFecha)
	})

	personas := make([]PersonaConReportes, 0, len(orden))
	for _, g := range orden {
		personas = append(personas, *g)
	}
	return personas
}

// usuarioActual extrae el models.Usuario autenticado desde los locals de la sesión.
func usuarioActual(c *fiber.Ctx) (models.Usuario, bool) {
	if v := c.Locals("User"); v != nil {
		if u, ok := v.(models.Usuario); ok {
			return u, true
		}
	}
	return models.Usuario{}, false
}

// mapaNombresPersonas devuelve el mapa DNI → "Nombre Apellido" de todos los
// beneficiarios. Selecciona sólo las columnas necesarias: la tabla personas
// almacena las fotos del DNI en base64 y un Find completo las arrastraría.
func mapaNombresPersonas(db *gorm.DB) map[string]string {
	var personas []models.Persona
	db.Select("dni", "nombre", "apellido").Find(&personas)
	nombres := make(map[string]string, len(personas))
	for _, p := range personas {
		nombres[p.DNI] = p.Nombre + " " + p.Apellido
	}
	return nombres
}

// usuarioPuedeVerArea determina si un usuario tiene habilitación legal para leer el
// contenido sensible (relato/intervención) de un informe de un área dada.
// ADMIN tiene acceso pleno; el OPERADOR sólo ve sus áreas asignadas (los Casos
// Especiales son caseload compartido entre las áreas técnicas).
// Segregación de datos sensibles exigida por Ley 25.326, Ley 26.485 y Ley 26.061.
func usuarioPuedeVerArea(u models.Usuario, area string) bool {
	if u.Rol == models.RolAdmin {
		return true
	}
	if u.Rol == models.RolOperador {
		a := strings.ToLower(area)
		if a == "especial" {
			return u.TieneArea(models.AreaEspecial) || u.TieneArea(models.AreaGenero) || u.TieneArea(models.AreaNinez) || u.TieneArea(models.AreaDiscapacidad)
		}
		return u.TieneArea(a)
	}
	return false
}

// aplicarConfidencialidad ofusca el relato e intervención de aquellos reportes cuya
// área el operador no está habilitado a leer (defensa en profundidad).
func aplicarConfidencialidad(reportes []ReporteTecnicoUnificado, u models.Usuario) {
	for i := range reportes {
		if !usuarioPuedeVerArea(u, reportes[i].Area) {
			reportes[i].Relato = mensajeConfidencialidad
			reportes[i].Intervencion = ""
			reportes[i].Restringido = true
		}
	}
}

// generarTokenVerificacion produce un hash SHA-256 determinístico que sella una
// extracción de informe, permitiendo el cotejo posterior de autenticidad.
func generarTokenVerificacion(area string, id uint, dni, operador string, t time.Time) string {
	raw := fmt.Sprintf("%s|%d|%s|%s|%d", area, id, dni, operador, t.UnixNano())
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// normalizarDestino estandariza la finalidad declarada de la extracción.
func normalizarDestino(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "oficio", "judicial", "oficio judicial", "oficio_judicial":
		return "Oficio Judicial"
	default:
		return "Consulta Interna"
	}
}

// RenderTableroInformesTecnicos lists all technical interviews/session reports across all areas, searchable.
// Route: GET /tecnico/informes
func RenderTableroInformesTecnicos(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		buscar := strings.TrimSpace(c.Query("buscar"))
		areaParam := strings.ToLower(strings.TrimSpace(c.Query("area")))
		var reportes []ReporteTecnicoUnificado

		personaNombres := mapaNombresPersonas(db)

		like := "%" + buscar + "%"

		// El alcance de la consulta se determina por la identidad del usuario y el parámetro 'area':
		operador, _ := usuarioActual(c)
		verGenero := usuarioPuedeVerArea(operador, "genero") && (areaParam == "" || areaParam == "genero")
		verNinez := usuarioPuedeVerArea(operador, "ninez") && (areaParam == "" || areaParam == "ninez")
		verDiscapacidad := usuarioPuedeVerArea(operador, "discapacidad") && (areaParam == "" || areaParam == "discapacidad")
		verEspecial := usuarioPuedeVerArea(operador, "especial") && (areaParam == "" || areaParam == "especial")

		var areaLabel string
		switch areaParam {
		case "genero":
			areaLabel = "Género"
		case "ninez":
			areaLabel = "Niñez"
		case "discapacidad":
			areaLabel = "Discapacidad"
		case "especial":
			areaLabel = "Casos Especiales"
		default:
			if operador.Rol == models.RolOperador {
				areasList := strings.Split(operador.AreaAsignada, ",")
				var names []string
				for _, a := range areasList {
					names = append(names, areaNombre(strings.ToLower(strings.TrimSpace(a))))
				}
				areaLabel = "Áreas: " + strings.Join(names, ", ")
			} else {
				areaLabel = ""
			}
		}

		// 1. Genero
		if verGenero {
			var eg []models.EntrevistaGenero
			qg := db.Order("fecha DESC")
			if buscar != "" {
				qg = qg.Where("persona_dni LIKE ? OR profesional LIKE ? OR relato LIKE ? OR intervencion LIKE ?", like, like, like, like)
			}
			qg.Find(&eg)
			for _, r := range eg {
				reportes = append(reportes, ReporteTecnicoUnificado{
					ID:           r.ID,
					PersonaDNI:   r.PersonaDNI,
					NombreSocio:  personaNombres[r.PersonaDNI],
					Fecha:        r.Fecha,
					CreatedAt:    r.CreatedAt,
					Profesional:  r.Profesional,
					Relato:       r.Relato,
					Intervencion: r.Intervencion,
					Area:         "genero",
				})
			}
		}

		// 2. Ninez
		if verNinez {
			var en []models.EntrevistaNinez
			qn := db.Order("fecha DESC")
			if buscar != "" {
				qn = qn.Where("persona_dni LIKE ? OR profesional LIKE ? OR relato LIKE ? OR intervencion LIKE ?", like, like, like, like)
			}
			qn.Find(&en)
			for _, r := range en {
				reportes = append(reportes, ReporteTecnicoUnificado{
					ID:           r.ID,
					PersonaDNI:   r.PersonaDNI,
					NombreSocio:  personaNombres[r.PersonaDNI],
					Fecha:        r.Fecha,
					CreatedAt:    r.CreatedAt,
					Profesional:  r.Profesional,
					Relato:       r.Relato,
					Intervencion: r.Intervencion,
					Area:         "ninez",
				})
			}
		}

		// 3. Discapacidad
		if verDiscapacidad {
			var ed []models.EntrevistaDiscapacidad
			qd := db.Order("fecha DESC")
			if buscar != "" {
				qd = qd.Where("persona_dni LIKE ? OR profesional LIKE ? OR relato LIKE ? OR intervencion LIKE ?", like, like, like, like)
			}
			qd.Find(&ed)
			for _, r := range ed {
				reportes = append(reportes, ReporteTecnicoUnificado{
					ID:           r.ID,
					PersonaDNI:   r.PersonaDNI,
					NombreSocio:  personaNombres[r.PersonaDNI],
					Fecha:        r.Fecha,
					CreatedAt:    r.CreatedAt,
					Profesional:  r.Profesional,
					Relato:       r.Relato,
					Intervencion: r.Intervencion,
					Area:         "discapacidad",
				})
			}
		}

		// 4. Especial
		if verEspecial {
			var ee []models.EntrevistaEspecial
			qe := db.Order("fecha DESC")
			if buscar != "" {
				qe = qe.Where("persona_dni LIKE ? OR profesional LIKE ? OR relato LIKE ? OR intervencion LIKE ?", like, like, like, like)
			}
			qe.Find(&ee)
			for _, r := range ee {
				reportes = append(reportes, ReporteTecnicoUnificado{
					ID:           r.ID,
					PersonaDNI:   r.PersonaDNI,
					NombreSocio:  personaNombres[r.PersonaDNI],
					Fecha:        r.Fecha,
					CreatedAt:    r.CreatedAt,
					Profesional:  r.Profesional,
					Relato:       r.Relato,
					Intervencion: r.Intervencion,
					Area:         "especial",
				})
			}
		}

		// Sort by Date Descending, and if equal, by CreatedAt Descending
		sort.SliceStable(reportes, func(i, j int) bool {
			if reportes[i].Fecha.Equal(reportes[j].Fecha) {
				return reportes[i].CreatedAt.After(reportes[j].CreatedAt)
			}
			return reportes[i].Fecha.After(reportes[j].Fecha)
		})

		// Ley 25.326: ofuscar contenido sensible que el operador no está habilitado a leer.
		aplicarConfidencialidad(reportes, operador)

		// Agrupar los reportes por ciudadano para el seguimiento por persona.
		personas := agruparReportesPorPersona(reportes)

		// Detect if HTMX request for search results body swap
		if c.Get("HX-Request") != "" {
			return c.Render("partials/informes_tecnicos_rows", fiber.Map{
				"Personas":    personas,
				"CurrentArea": areaParam,
			})
		}

		return c.Render("tablero_informes_tecnicos", fiber.Map{
			"Personas":      personas,
			"TotalInformes": len(reportes),
			"Buscar":        buscar,
			"AreaLabel":     areaLabel,
			"Area":          areaParam,
			"CurrentArea":   areaParam,
		}, "layout")
	}
}

// RenderImprimirEntrevista renders a print-optimized window for a single technical interview.
// Cada extracción se registra en AuditoriaImpresion (Ley 25.326) y se sella el documento
// con un token de verificación que se imprime en el pie de página.
// Route: GET /tecnico/informes/imprimir/:area/:id
func RenderImprimirEntrevista(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		area := c.Params("area")
		idStr := c.Params("id")
		id, _ := strconv.Atoi(idStr)

		// Ley 25.326: sólo el área de origen (o ADMIN) puede extraer el documento completo.
		operador, _ := usuarioActual(c)
		if !usuarioPuedeVerArea(operador, area) {
			return c.Status(fiber.StatusForbidden).SendString(`
				<div style="font-family: sans-serif; max-width: 600px; margin: 80px auto; text-align: center; padding: 32px; border: 1px solid #fecaca; border-radius: 12px; background: #fef2f2; color: #991b1b;">
					<h2 style="margin: 0 0 12px;">🔒 Acceso Restringido</h2>
					<p style="margin: 0; font-size: 14px; line-height: 1.6;">No posee los permisos requeridos para extraer este informe. El contenido constituye un <strong>dato sensible</strong> protegido por la Ley 25.326 y sólo puede ser impreso por profesionales del área de origen o por la administración.</p>
				</div>`)
		}

		var dni, profesional, relato, intervencion string
		var fecha time.Time
		var requiereFirma bool
		var firmaRuta, hashIntegridad string
		var firmaFecha *time.Time
		var profesionalObj *models.Profesional

		switch area {
		case "genero":
			var r models.EntrevistaGenero
			if err := db.Preload("ProfesionalObj").First(&r, id).Error; err != nil {
				return c.Status(fiber.StatusNotFound).SendString("Informe no encontrado")
			}
			dni, profesional, relato, intervencion, fecha = r.PersonaDNI, r.Profesional, r.Relato, r.Intervencion, r.Fecha
			requiereFirma, firmaRuta, hashIntegridad, firmaFecha = r.RequiereFirma, r.FirmaRuta, r.HashIntegridad, r.FirmaFecha
			profesionalObj = r.ProfesionalObj
		case "ninez":
			var r models.EntrevistaNinez
			if err := db.Preload("ProfesionalObj").First(&r, id).Error; err != nil {
				return c.Status(fiber.StatusNotFound).SendString("Informe no encontrado")
			}
			dni, profesional, relato, intervencion, fecha = r.PersonaDNI, r.Profesional, r.Relato, r.Intervencion, r.Fecha
			requiereFirma, firmaRuta, hashIntegridad, firmaFecha = r.RequiereFirma, r.FirmaRuta, r.HashIntegridad, r.FirmaFecha
			profesionalObj = r.ProfesionalObj
		case "discapacidad":
			var r models.EntrevistaDiscapacidad
			if err := db.Preload("ProfesionalObj").First(&r, id).Error; err != nil {
				return c.Status(fiber.StatusNotFound).SendString("Informe no encontrado")
			}
			dni, profesional, relato, intervencion, fecha = r.PersonaDNI, r.Profesional, r.Relato, r.Intervencion, r.Fecha
			requiereFirma, firmaRuta, hashIntegridad, firmaFecha = r.RequiereFirma, r.FirmaRuta, r.HashIntegridad, r.FirmaFecha
			profesionalObj = r.ProfesionalObj
		case "especial":
			var r models.EntrevistaEspecial
			if err := db.Preload("ProfesionalObj").First(&r, id).Error; err != nil {
				return c.Status(fiber.StatusNotFound).SendString("Informe no encontrado")
			}
			dni, profesional, relato, intervencion, fecha = r.PersonaDNI, r.Profesional, r.Relato, r.Intervencion, r.Fecha
			requiereFirma, firmaRuta, hashIntegridad, firmaFecha = r.RequiereFirma, r.FirmaRuta, r.HashIntegridad, r.FirmaFecha
			profesionalObj = r.ProfesionalObj
		default:
			return c.Status(fiber.StatusBadRequest).SendString("Área inválida")
		}

		var persona models.Persona
		db.First(&persona, "dni = ?", dni)

		areaLabels := map[string]string{
			"genero":       "Área de Género",
			"ninez":        "Área de Niñez y Familia",
			"discapacidad": "Área de Discapacidad",
			"especial":     "Casos Especiales y Complejos",
		}

		// --- Ley 25.326: registro de auditoría de la extracción ---
		operadorNombre := operador.Email
		if operadorNombre == "" {
			operadorNombre = "operador-no-identificado"
		}
		destino := normalizarDestino(c.Query("destino"))
		ahora := time.Now()
		token := generarTokenVerificacion(area, uint(id), dni, operadorNombre, ahora)

		audit := models.AuditoriaImpresion{
			OperadorEmail:     operadorNombre,
			OperadorNombre:    operadorNombre,
			OperadorRol:       operador.Rol,
			PersonaDNI:        dni,
			AreaInforme:       area,
			InformeID:         uint(id),
			Destino:           destino,
			TokenVerificacion: token,
			IPOrigen:          c.IP(),
			FechaImpresion:    ahora,
		}
		if err := db.Create(&audit).Error; err != nil {
			// No bloqueamos la impresión, pero dejamos constancia del fallo de auditoría.
			log.Printf("⚠️ [AuditoriaImpresion] No se pudo registrar la extracción (area=%s id=%d operador=%s): %v", area, id, operadorNombre, err)
		} else {
			log.Printf("🖨️ [AuditoriaImpresion] %s extrajo informe %s/%d (DNI %s) — Destino: %s — Token: %s", operadorNombre, area, id, dni, destino, token[:16])
		}

		return c.Render("imprimir_entrevista", fiber.Map{
			"NombreSocio":    persona.Nombre + " " + persona.Apellido,
			"DNI":            dni,
			"Fecha":          fecha.Format("02/01/2006"),
			"Profesional":    profesional,
			"Relato":         relato,
			"Intervencion":   intervencion,
			"AreaLabel":      areaLabels[area],
			"RequiereFirma":  requiereFirma,
			"FirmaRuta":      firmaRuta,
			"HashIntegridad": hashIntegridad,
			"FirmaFecha":     firmaFecha,
			"ProfesionalObj": profesionalObj,
			// Sello de auditoría para el pie del documento (Ley 25.326)
			"OperadorNombre":    operadorNombre,
			"TokenVerificacion": token,
			"FechaImpresion":    ahora.Format("02/01/2006 15:04:05"),
			"DestinoExtraccion": destino,
		})
	}
}

// RenderSeguimientoArea renders the tracking history page for a specific technical area (genero, niniez, discapacidad, especial).
// Route: GET /:area/seguimiento
func RenderSeguimientoArea(db *gorm.DB, area string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// Ley 25.326: el TECNICO sólo puede acceder al seguimiento de su propia área.
		operador, _ := usuarioActual(c)
		if !usuarioPuedeVerArea(operador, area) {
			return c.Status(fiber.StatusForbidden).SendString(`
				<div style="font-family: sans-serif; max-width: 600px; margin: 80px auto; text-align: center; padding: 32px; border: 1px solid #fecaca; border-radius: 12px; background: #fef2f2; color: #991b1b;">
					<h2 style="margin: 0 0 12px;">🔒 Acceso Restringido</h2>
					<p style="margin: 0; font-size: 14px; line-height: 1.6;">No posee permisos para consultar el seguimiento de esta oficina. El contenido constituye un <strong>dato sensible</strong> protegido por la Ley 25.326.</p>
				</div>`)
		}

		var reportes []ReporteTecnicoUnificado

		personaNombres := mapaNombresPersonas(db)

		areaNames := map[string]string{
			"genero":       "Área de Género",
			"ninez":        "Área de Niñez",
			"discapacidad": "Área de Discapacidad",
			"especial":     "Casos Especiales",
		}

		switch area {
		case "genero":
			var eg []models.EntrevistaGenero
			db.Order("fecha DESC").Find(&eg)
			for _, r := range eg {
				reportes = append(reportes, ReporteTecnicoUnificado{
					ID:           r.ID,
					PersonaDNI:   r.PersonaDNI,
					NombreSocio:  personaNombres[r.PersonaDNI],
					Fecha:        r.Fecha,
					Profesional:  r.Profesional,
					Relato:       r.Relato,
					Intervencion: r.Intervencion,
					Area:         "genero",
				})
			}
		case "ninez":
			var en []models.EntrevistaNinez
			db.Order("fecha DESC").Find(&en)
			for _, r := range en {
				reportes = append(reportes, ReporteTecnicoUnificado{
					ID:           r.ID,
					PersonaDNI:   r.PersonaDNI,
					NombreSocio:  personaNombres[r.PersonaDNI],
					Fecha:        r.Fecha,
					Profesional:  r.Profesional,
					Relato:       r.Relato,
					Intervencion: r.Intervencion,
					Area:         "ninez",
				})
			}
		case "discapacidad":
			var ed []models.EntrevistaDiscapacidad
			db.Order("fecha DESC").Find(&ed)
			for _, r := range ed {
				reportes = append(reportes, ReporteTecnicoUnificado{
					ID:           r.ID,
					PersonaDNI:   r.PersonaDNI,
					NombreSocio:  personaNombres[r.PersonaDNI],
					Fecha:        r.Fecha,
					Profesional:  r.Profesional,
					Relato:       r.Relato,
					Intervencion: r.Intervencion,
					Area:         "discapacidad",
				})
			}
		case "especial":
			var ee []models.EntrevistaEspecial
			db.Order("fecha DESC").Find(&ee)
			for _, r := range ee {
				reportes = append(reportes, ReporteTecnicoUnificado{
					ID:           r.ID,
					PersonaDNI:   r.PersonaDNI,
					NombreSocio:  personaNombres[r.PersonaDNI],
					Fecha:        r.Fecha,
					Profesional:  r.Profesional,
					Relato:       r.Relato,
					Intervencion: r.Intervencion,
					Area:         "especial",
				})
			}
		}

		// Sort by Date Descending
		sort.Slice(reportes, func(i, j int) bool {
			return reportes[i].Fecha.After(reportes[j].Fecha)
		})

		// Defensa en profundidad (ya validado el acceso al área arriba).
		aplicarConfidencialidad(reportes, operador)

		return c.Render("seguimiento_tecnico", fiber.Map{
			"AreaID":     area,
			"AreaNombre": areaNames[area],
			"Reportes":   reportes,
		}, "layout")
	}
}
