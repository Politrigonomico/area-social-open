package handlers

import (
	"fmt"
	"html"
	htmlTemplate "html/template"
	"log"
	"strconv"
	"strings"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// ResumenEconomicoRow holds pre-computed income data for one family member.
type ResumenEconomicoRow struct {
	Apellido    string
	Nombre      string
	Parentesco  string
	Instruccion string
	Ocupacion   string
	Formal      float64
	Informal    float64
	Total       float64
}

// GrupoAlerta represents an active warning flagged for any member of a family group.
type GrupoAlerta struct {
	PersonaNombre string
	Label         string
	BgClass       string
	TextClass     string
	BorderClass   string
}

// registrarHistorial logs an action to the GrupoFamiliar audit trail.
// Errors are logged because audit trail failures must never go unnoticed.
func registrarHistorial(db *gorm.DB, grupoID uint, area, email, accion, detalle string) {
	if err := db.Create(&models.HistorialGF{
		GrupoFamiliarID: grupoID,
		Area:            area,
		UsuarioEmail:    email,
		Accion:          accion,
		Detalle:         detalle,
	}).Error; err != nil {
		log.Printf("❌ [Historial] Error al registrar auditoría (grupo %d, acción %s): %v", grupoID, accion, err)
	}
}

// RenderBuscarGruposFamiliares renders the search/entry page for the module.
// Route: GET /grupos-familiares/buscar
func RenderBuscarGruposFamiliares(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var totalGrupos int64
		db.Model(&models.GrupoFamiliar{}).Count(&totalGrupos)

		queryVal := strings.TrimSpace(c.Query("q"))
		dirVal := strings.TrimSpace(c.Query("dir"))
		var gruposRecientes []models.GrupoFamiliar

		if queryVal != "" {
			likeQuery := "%" + queryVal + "%"
			var groupIDs []uint
			db.Model(&models.Persona{}).
				Select("grupo_familiar_id").
				Where("(dni = ? OR nombre LIKE ? OR apellido LIKE ?) AND grupo_familiar_id IS NOT NULL", queryVal, likeQuery, likeQuery).
				Pluck("grupo_familiar_id", &groupIDs)

			if len(groupIDs) > 0 {
				db.Preload("Integrantes").Where("id IN ?", groupIDs).Order("updated_at DESC").Find(&gruposRecientes)
			} else {
				gruposRecientes = []models.GrupoFamiliar{}
			}
		} else if dirVal != "" {
			likeDir := "%" + dirVal + "%"
			db.Preload("Integrantes").Where("direccion LIKE ?", likeDir).Order("updated_at DESC").Find(&gruposRecientes)
		} else {
			db.Preload("Integrantes").Order("updated_at DESC").Limit(10).Find(&gruposRecientes)
		}

		// Load DNI list of people who have an active complaint or high risk in Gender
		var denunciadosDNI []string
		db.Model(&models.FichaGenero{}).
			Where("tiene_denuncia = ? OR nivel_riesgo = ?", true, "Alto").
			Pluck("persona_dni", &denunciadosDNI)

		denunciadosMap := make(map[string]bool)
		for _, dni := range denunciadosDNI {
			denunciadosMap[dni] = true
		}

		area := getAreaFromContext(c)

		activeArea := c.Cookies("social_area")
		returnURL := "/selector"
		returnLabel := "Volver al Selector"

		if activeArea == "asistencia" {
			returnURL = "/asistencia/inicio"
			returnLabel = "Volver a Asistencia Directa"
		} else if activeArea == "genero" {
			returnURL = "/genero/inicio"
			returnLabel = "Volver a Área Género"
		} else if activeArea == "ninez" {
			returnURL = "/ninez/inicio"
			returnLabel = "Volver a Área Niñez"
		} else if activeArea == "discapacidad" {
			returnURL = "/discapacidad/inicio"
			returnLabel = "Volver a Área Discapacidad"
		}

		return c.Render("grupos_familiares_buscar", fiber.Map{
			"Title":           "Grupos Familiares",
			"TotalGrupos":     totalGrupos,
			"GruposRecientes": gruposRecientes,
			"Query":           queryVal,
			"DirQuery":        dirVal,
			"DenunciadosMap":  denunciadosMap,
			"Area":            area,
			"ReturnURL":       returnURL,
			"ReturnLabel":     returnLabel,
		}, "layout")
	}
}

// RenderGrupoFamiliar renders the full group view with genogram, detail panel, and chatlog.
// Route: GET /grupos-familiares/:id
func RenderGrupoFamiliar(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := strconv.ParseUint(c.Params("id"), 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de grupo inválido")
		}

		var grupo models.GrupoFamiliar
		if err := db.Preload("Integrantes").Preload("Historial", func(db *gorm.DB) *gorm.DB {
			return db.Order("created_at DESC")
		}).First(&grupo, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Grupo familiar no encontrado.")
		}

		// Classify members by parentesco for genogram layout
		var jefes, conyuges, hijos, abuelos, otros []models.Persona
		for _, p := range grupo.Integrantes {
			switch p.Parentesco {
			case models.ParentescoJefeHogar, models.ParentescoJefeHogarMadre, models.ParentescoJefeHogarPadre, models.ParentescoMadre, models.ParentescoPadre:
				jefes = append(jefes, p)
			case models.ParentescoConyuge:
				conyuges = append(conyuges, p)
			case models.ParentescoHijo:
				hijos = append(hijos, p)
			case models.ParentescoAbuelo:
				abuelos = append(abuelos, p)
			default:
				otros = append(otros, p)
			}
		}

		// Single pass over members: income totals, resumen rows, and DNI index for batch queries.
		var (
			ingresoTotal, ingresoFormal, ingresoInformal float64
			filaResumen                                  []ResumenEconomicoRow
			grupoAlertas                                 []GrupoAlerta
			entregasGrupo                                []models.Entrega
		)

		if len(grupo.Integrantes) > 0 {
			dnis := make([]string, 0, len(grupo.Integrantes))
			nombreMap := make(map[string]string, len(grupo.Integrantes))

			for _, p := range grupo.Integrantes {
				dnis = append(dnis, p.DNI)
				nombreMap[p.DNI] = p.Nombre + " " + p.Apellido
				rowTotal := p.IngresosFormales + p.IngresosInformales
				ingresoFormal += p.IngresosFormales
				ingresoInformal += p.IngresosInformales
				ingresoTotal += rowTotal
				filaResumen = append(filaResumen, ResumenEconomicoRow{
					Apellido:    p.Apellido,
					Nombre:      p.Nombre,
					Parentesco:  models.ParentescoLabel(p.Parentesco),
					Instruccion: p.NivelInstruccion,
					Ocupacion:   p.Ocupacion,
					Formal:      p.IngresosFormales,
					Informal:    p.IngresosInformales,
					Total:       rowTotal,
				})
			}

			// Batch-load technical files for consolidated group alerts (3 queries, no N+1).
			var fichasGen []models.FichaGenero
			db.Select("persona_dni", "nivel_riesgo", "tiene_denuncia").
				Where("persona_dni IN ?", dnis).Find(&fichasGen)
			for _, fg := range fichasGen {
				nombre := nombreMap[fg.PersonaDNI]
				if fg.NivelRiesgo == "Alto" {
					grupoAlertas = append(grupoAlertas, GrupoAlerta{
						PersonaNombre: nombre, Label: "Riesgo Alto (Género)",
						BgClass: "bg-red-100", TextClass: "text-red-800", BorderClass: "border-red-300",
					})
				}
				if fg.TieneDenuncia {
					grupoAlertas = append(grupoAlertas, GrupoAlerta{
						PersonaNombre: nombre, Label: "Denuncia en Curso",
						BgClass: "bg-red-100", TextClass: "text-red-800", BorderClass: "border-red-300",
					})
				}
			}

			var fichasDisc []models.FichaDiscapacidad
			db.Select("persona_dni", "tiene_cud", "vencimiento_cud").
				Where("persona_dni IN ?", dnis).Find(&fichasDisc)
			for _, fd := range fichasDisc {
				if fd.TieneCUD && fd.VencimientoCUD != "" {
					if vDate, err := time.Parse("2006-01-02", fd.VencimientoCUD); err == nil && vDate.Before(time.Now()) {
						grupoAlertas = append(grupoAlertas, GrupoAlerta{
							PersonaNombre: nombreMap[fd.PersonaDNI], Label: "CUD Vencido",
							BgClass: "bg-orange-100", TextClass: "text-orange-800", BorderClass: "border-orange-300",
						})
					}
				}
			}

			var fichasNin []models.FichaNinez
			db.Select("persona_dni", "tiene_medida_excepcional").
				Where("persona_dni IN ?", dnis).Find(&fichasNin)
			for _, fn := range fichasNin {
				if fn.TieneMedidaExcepcional {
					grupoAlertas = append(grupoAlertas, GrupoAlerta{
						PersonaNombre: nombreMap[fn.PersonaDNI], Label: "Medida Excepcional (Niñez)",
						BgClass: "bg-violet-100", TextClass: "text-violet-800", BorderClass: "border-violet-300",
					})
				}
			}

			// Last 20 deliveries across all group members.
			db.Preload("Persona").Preload("Articulo").
				Where("persona_dni IN ?", dnis).
				Order("fecha_entrega DESC").
				Limit(20).
				Find(&entregasGrupo)
		}

		user, _ := c.Locals("User").(models.Usuario)
		area := getAreaFromContext(c)

		activeArea := c.Cookies("social_area")
		returnURL := "/grupos-familiares/buscar"
		returnLabel := "Volver al Buscador"

		if activeArea == "asistencia" {
			returnURL = "/asistencia/inicio"
			returnLabel = "Volver a Asistencia Directa"
		} else if activeArea == "genero" {
			returnURL = "/genero/inicio"
			returnLabel = "Volver a Género"
		} else if activeArea == "ninez" {
			returnURL = "/ninez/inicio"
			returnLabel = "Volver a Niñez"
		} else if activeArea == "discapacidad" {
			returnURL = "/discapacidad/inicio"
			returnLabel = "Volver a Discapacidad"
		}

		return c.Render("grupo_familiar", fiber.Map{
			"Title":           fmt.Sprintf("Grupo Familiar #%d", grupo.ID),
			"Grupo":           grupo,
			"Jefes":           jefes,
			"Conyuges":        conyuges,
			"Hijos":           hijos,
			"Abuelos":         abuelos,
			"Otros":           otros,
			"IngresoTotal":    ingresoTotal,
			"IngresoFormal":   ingresoFormal,
			"IngresoInformal": ingresoInformal,
			"FilaResumen":     filaResumen,
			"EntregasGrupo":   entregasGrupo,
			"GrupoAlertas":    grupoAlertas,
			"User":            user,
			"Area":            area,
			"ReturnURL":       returnURL,
			"ReturnLabel":     returnLabel,
		}, "layout")
	}
}

// GetGrupoFamiliarAPI returns the group as JSON.
// Route: GET /api/v1/grupos-familiares/:id
func GetGrupoFamiliarAPI(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := strconv.ParseUint(c.Params("id"), 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "ID inválido"})
		}

		var grupo models.GrupoFamiliar
		if err := db.Preload("Integrantes").Preload("Historial", func(db *gorm.DB) *gorm.DB {
			return db.Order("created_at DESC")
		}).First(&grupo, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Grupo no encontrado"})
		}

		return c.JSON(grupo)
	}
}

// CreateGrupoFamiliar creates a new family group.
// Route: POST /api/v1/grupos-familiares/
func CreateGrupoFamiliar(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userEmail, _ := c.Locals("UserEmail").(string)
		area := c.Cookies("social_area")
		if area == "" {
			area = "admin"
		}

		grupo := models.GrupoFamiliar{
			Direccion:     strings.TrimSpace(c.FormValue("direccion")),
			ViviendaTipo:  strings.TrimSpace(c.FormValue("vivienda_tipo")),
			Tenencia:      strings.TrimSpace(c.FormValue("tenencia")),
			Observaciones: strings.TrimSpace(c.FormValue("observaciones")),
		}

		if err := db.Create(&grupo).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString(
				`<div class="bg-red-50 border border-red-200 text-red-800 p-4 rounded-xl text-sm"><strong>Error:</strong> ` + err.Error() + `</div>`)
		}

		registrarHistorial(db, grupo.ID, area, userEmail, "CREACION",
			fmt.Sprintf("Grupo familiar #%d creado en dirección: %s. Vivienda: %s, Tenencia: %s", grupo.ID, grupo.Direccion, grupo.ViviendaTipo, grupo.Tenencia))

		// Redirect to the new group page
		c.Set("HX-Redirect", fmt.Sprintf("/grupos-familiares/%d", grupo.ID))
		return c.SendString(
			fmt.Sprintf(`<div class="bg-green-50 border border-green-200 text-green-800 p-4 rounded-xl text-sm"><strong>¡Grupo #%d creado!</strong> Redirigiendo...</div>`, grupo.ID))
	}
}

// VincularPersonaAGrupo links a person to a family group.
// Route: POST /api/v1/grupos-familiares/:id/vincular
func VincularPersonaAGrupo(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userEmail, _ := c.Locals("UserEmail").(string)
		area := c.Cookies("social_area")
		if area == "" {
			area = "admin"
		}

		grupoID, err := strconv.ParseUint(c.Params("id"), 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de grupo inválido")
		}

		dni := strings.TrimSpace(c.FormValue("dni"))
		parentesco := strings.TrimSpace(c.FormValue("parentesco"))

		if dni == "" || parentesco == "" {
			return c.Status(fiber.StatusBadRequest).SendString(
				`<div class="bg-amber-50 border border-amber-200 text-amber-800 p-4 rounded-xl text-sm">DNI y parentesco son obligatorios.</div>`)
		}

		err = db.Transaction(func(tx *gorm.DB) error {
			// Verify group exists
			var grupo models.GrupoFamiliar
			if err := tx.First(&grupo, grupoID).Error; err != nil {
				return fiber.NewError(fiber.StatusNotFound, "Grupo no encontrado")
			}

			// Verify person exists
			var persona models.Persona
			if err := tx.First(&persona, "dni = ?", dni).Error; err != nil {
				if err == gorm.ErrRecordNotFound {
					// Check in padron_electoral
					var padron models.PadronElectoral
					if errPadron := tx.First(&padron, "dni = ?", dni).Error; errPadron == nil {
						// Auto-create Persona from padron
						persona = models.Persona{
							DNI:                  padron.DNI,
							Nombre:               padron.Nombre,
							Apellido:             padron.Apellido,
							Estado:               models.EstadoCompleto,
							CalidadPersona:       models.CalidadSituacionMedia,
							Activo:               true,
							HabilitadoAsistencia: false, // Default to false when linked to a group
						}
						if errCreate := tx.Create(&persona).Error; errCreate != nil {
							return errCreate
						}
					} else {
						return fiber.NewError(fiber.StatusNotFound, fmt.Sprintf("No se encontró persona con DNI %s en el sistema ni en el padrón electoral.", dni))
					}
				} else {
					return err
				}
			}

			// Check if already in another group
			if persona.GrupoFamiliarID != nil && *persona.GrupoFamiliarID != uint(grupoID) {
				return fiber.NewError(fiber.StatusConflict, fmt.Sprintf("Atención: %s %s ya pertenece al Grupo Familiar #%d. Debe desvincularse primero.", persona.Nombre, persona.Apellido, *persona.GrupoFamiliarID))
			}

			// If person being linked is enabled, make sure target group doesn't already have someone enabled
			if persona.HabilitadoAsistencia {
				var count int64
				tx.Model(&models.Persona{}).Where("grupo_familiar_id = ? AND habilitado_asistencia = ? AND dni != ?", grupoID, true, persona.DNI).Count(&count)
				if count > 0 {
					var enabledMember models.Persona
					tx.Where("grupo_familiar_id = ? AND habilitado_asistencia = ?", grupoID, true).First(&enabledMember)
					return fiber.NewError(fiber.StatusConflict, fmt.Sprintf("No se puede vincular a la persona porque ya está habilitada para recibir mercadería y el grupo familiar ya tiene a %s %s (DNI: %s) habilitado/a.", enabledMember.Nombre, enabledMember.Apellido, enabledMember.DNI))
				}
			}

			// Link person to group
			gid := uint(grupoID)
			persona.GrupoFamiliarID = &gid
			persona.Parentesco = parentesco

			if err := tx.Save(&persona).Error; err != nil {
				return err
			}

			// Log to audit trail
			registrarHistorial(tx, uint(grupoID), area, userEmail, "ALTA_MIEMBRO",
				fmt.Sprintf("Se vinculó a %s %s (DNI: %s) como %s", persona.Nombre, persona.Apellido, persona.DNI, models.ParentescoLabel(parentesco)))

			// Update group's UpdatedAt
			tx.Model(&grupo).Update("updated_at", time.Now())

			return nil
		})

		if err != nil {
			if fe, ok := err.(*fiber.Error); ok {
				return c.Status(fe.Code).SendString(fmt.Sprintf(`<div class="bg-amber-50 border border-amber-200 text-amber-800 p-4 rounded-xl text-sm">%s</div>`, fe.Message))
			}
			return c.Status(fiber.StatusInternalServerError).SendString("Error al vincular persona: " + err.Error())
		}

		// If requested from Asistencia Directa module, re-render the beneficiary card instead of a full page reload!
		currentPath := c.Get("HX-Current-Path")
		if strings.Contains(currentPath, "/asistencia") {
			var updatedPersona models.Persona
			db.First(&updatedPersona, "dni = ?", dni)
			return renderFichaSocio(c, db, updatedPersona)
		}

		// Return HX-Refresh to reload the page
		c.Set("HX-Refresh", "true")
		return c.SendString(`<div class="bg-green-50 border border-green-200 text-green-800 p-4 rounded-xl text-sm">Persona vinculada correctamente.</div>`)
	}
}

// DesvincularPersona removes a person from a family group.
// Route: POST /api/v1/grupos-familiares/:id/desvincular
func DesvincularPersona(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userEmail, _ := c.Locals("UserEmail").(string)
		area := c.Cookies("social_area")
		if area == "" {
			area = "admin"
		}

		grupoID, err := strconv.ParseUint(c.Params("id"), 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de grupo inválido")
		}

		dni := strings.TrimSpace(c.FormValue("dni"))
		if dni == "" {
			return c.Status(fiber.StatusBadRequest).SendString("DNI es obligatorio.")
		}

		err = db.Transaction(func(tx *gorm.DB) error {
			var persona models.Persona
			if err := tx.First(&persona, "dni = ?", dni).Error; err != nil {
				return fiber.NewError(fiber.StatusNotFound, "Persona no encontrada.")
			}

			oldName := fmt.Sprintf("%s %s", persona.Nombre, persona.Apellido)
			oldParentesco := persona.Parentesco

			// Unlink and set to inactive (de baja) and disable assistance
			if err := tx.Model(&persona).Updates(map[string]interface{}{
				"grupo_familiar_id":     nil,
				"parentesco":            "",
				"activo":                false,
				"habilitado_asistencia": false,
			}).Error; err != nil {
				return err
			}

			registrarHistorial(tx, uint(grupoID), area, userEmail, "BAJA_MIEMBRO",
				fmt.Sprintf("Se desvinculó a %s (DNI: %s, era %s)", oldName, dni, oldParentesco))

			return nil
		})

		if err != nil {
			if fe, ok := err.(*fiber.Error); ok {
				return c.Status(fe.Code).SendString(fe.Message)
			}
			return c.Status(fiber.StatusInternalServerError).SendString("Error al desvincular persona: " + err.Error())
		}

		c.Set("HX-Refresh", "true")
		return c.SendString(`<div class="bg-green-50 border border-green-200 text-green-800 p-4 rounded-xl text-sm">Persona desvinculada del grupo.</div>`)
	}
}

// UpdateGrupoFamiliar updates housing/tenure data.
// Route: POST /api/v1/grupos-familiares/:id/update
func UpdateGrupoFamiliar(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userEmail, _ := c.Locals("UserEmail").(string)
		area := c.Cookies("social_area")
		if area == "" {
			area = "admin"
		}

		grupoID, err := strconv.ParseUint(c.Params("id"), 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de grupo inválido")
		}

		var grupo models.GrupoFamiliar
		if err := db.First(&grupo, grupoID).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Grupo no encontrado.")
		}

		grupo.ViviendaTipo = strings.TrimSpace(c.FormValue("vivienda_tipo"))
		grupo.Tenencia = strings.TrimSpace(c.FormValue("tenencia"))
		grupo.Observaciones = strings.TrimSpace(c.FormValue("observaciones"))

		if err := db.Save(&grupo).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al actualizar: " + err.Error())
		}

		registrarHistorial(db, uint(grupoID), area, userEmail, "EDICION",
			fmt.Sprintf("Datos de vivienda actualizados. Tipo: %s, Tenencia: %s", grupo.ViviendaTipo, grupo.Tenencia))

		return c.SendString(`<div class="bg-green-50 border border-green-200 text-green-800 p-4 rounded-xl text-sm flex items-center space-x-2">
			<svg class="h-5 w-5 text-green-600" fill="none" viewBox="0 0 24 24" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z" /></svg>
			<span>Datos de vivienda actualizados correctamente.</span>
		</div>`)
	}
}

// GetFichaCortaHTML returns an HTMX fragment with a person's socioeconomic summary.
// Accepts optional ?grupo_id=N query param to enable parentesco editing in group context.
// Route: GET /api/v1/personas/:dni/ficha-corta
func GetFichaCortaHTML(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		// Parse optional grupo_id — non-zero means we're inside the grupo familiar view
		grupoIDForTemplate := uint(0)
		if gidStr := c.Query("grupo_id"); gidStr != "" {
			if gid, err := strconv.ParseUint(gidStr, 10, 64); err == nil {
				grupoIDForTemplate = uint(gid)
			}
		}

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString(
				`<div class="text-center text-slate-500 py-8">Persona no encontrada.</div>`)
		}

		// Check for duplicate bolson alert (cross-reference family group) — single query, no COUNT
		var alertaBolson string
		var entregasGrupo []models.Entrega
		if persona.GrupoFamiliarID != nil {
			now := time.Now()
			startOfMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())

			var entregasAlerta []models.Entrega
			db.Preload("Persona").Preload("Articulo").
				Joins("JOIN personas ON personas.dni = entregas.persona_dni").
				Where("personas.grupo_familiar_id = ? AND entregas.fecha_entrega >= ?",
					*persona.GrupoFamiliarID, startOfMonth).
				Find(&entregasAlerta)

			if len(entregasAlerta) > 0 {
				var detalles strings.Builder
				for _, e := range entregasAlerta {
					detalles.WriteString(fmt.Sprintf("<div class='text-xs'>• %s %s retiró %s el %s</div>",
						html.EscapeString(e.Persona.Nombre), html.EscapeString(e.Persona.Apellido),
						html.EscapeString(e.Articulo.Nombre), e.FechaEntrega.Format("02/01/2006")))
				}

				alertaBolson = fmt.Sprintf(`<div class="bg-red-50 border-2 border-red-300 text-red-800 p-4 rounded-xl text-sm mb-4 space-y-2">
					<div class="flex items-center space-x-2 font-bold">
						<svg class="h-5 w-5 text-red-600" fill="none" viewBox="0 0 24 24" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z" /></svg>
						<span>⚠️ ALERTA: Retiro de mercadería registrado este mes</span>
					</div>
					%s
				</div>`, detalles.String())
			}

			// Load recent deliveries for the group
			db.Preload("Persona").Preload("Articulo").
				Joins("JOIN personas ON personas.dni = entregas.persona_dni").
				Where("personas.grupo_familiar_id = ?", *persona.GrupoFamiliarID).
				Order("entregas.fecha_entrega DESC").
				Limit(10).
				Find(&entregasGrupo)
		}

		area := getAreaFromContext(c)
		user, _ := c.Locals("User").(models.Usuario)		// Determine permissions for social areas
		canViewGen := user.Rol == models.RolAdmin || (user.Rol == models.RolOperador && user.TieneArea("GENERO"))
		canViewNin := user.Rol == models.RolAdmin || (user.Rol == models.RolOperador && user.TieneArea("NINEZ"))
		canViewDisc := user.Rol == models.RolAdmin || (user.Rol == models.RolOperador && user.TieneArea("DISCAPACIDAD"))
		canViewEsp := user.Rol == models.RolAdmin || (user.Rol == models.RolOperador && user.TieneArea("ESPECIAL"))
		// Load files from the social areas only if authorized
		var fGen []models.FichaGenero
		var fNin []models.FichaNinez
		var fDisc []models.FichaDiscapacidad
		var fEsp []models.FichaEspecial

		hasFichaGen := false
		if canViewGen {
			db.Where("persona_dni = ?", dni).Limit(1).Find(&fGen)
			hasFichaGen = len(fGen) > 0
		}

		hasFichaNin := false
		if canViewNin {
			db.Where("persona_dni = ?", dni).Limit(1).Find(&fNin)
			hasFichaNin = len(fNin) > 0
		}

		hasFichaDisc := false
		if canViewDisc {
			db.Where("persona_dni = ?", dni).Limit(1).Find(&fDisc)
			hasFichaDisc = len(fDisc) > 0
		}

		hasFichaEsp := false
		if canViewEsp {
			db.Where("persona_dni = ?", dni).Limit(1).Find(&fEsp)
			hasFichaEsp = len(fEsp) > 0
		}

		// Build alerts
		var alertas strings.Builder
		if strings.HasPrefix(string(persona.CalidadPersona), "CRITICA_") {
			alertas.WriteString(`<span class="px-2 py-1 text-[10px] font-bold rounded-full bg-red-100 text-red-700 border border-red-200">` + string(persona.CalidadPersona) + `</span> `)
		}
		if persona.NivelInstruccion == "" {
			alertas.WriteString(`<span class="px-2 py-1 text-[10px] font-bold rounded-full bg-amber-100 text-amber-700 border border-amber-200">Sin instrucción registrada</span> `)
		}

		// Sensitive alerts ONLY visible outside of basic "asistencia" (or for admins) and to authorized roles
		if area != "asistencia" || user.Rol == models.RolAdmin {
			// CUD Status
			if canViewDisc && hasFichaDisc && fDisc[0].TieneCUD {
				fd := fDisc[0]
				if vDate, err := time.Parse("2006-01-02", fd.VencimientoCUD); err == nil {
					if vDate.Before(time.Now()) {
						alertas.WriteString(`<span class="px-2 py-1 text-[10px] font-bold rounded-full bg-orange-100 text-orange-700 border border-orange-200">CUD Vencido</span> `)
					} else {
						alertas.WriteString(`<span class="px-2 py-1 text-[10px] font-bold rounded-full bg-emerald-100 text-emerald-700 border border-emerald-200">CUD Vigente</span> `)
					}
				} else {
					alertas.WriteString(`<span class="px-2 py-1 text-[10px] font-bold rounded-full bg-emerald-100 text-emerald-700 border border-emerald-200">CUD Registrado</span> `)
				}
			}
			// Gender Risk & Denuncia
			if canViewGen && hasFichaGen {
				fg := fGen[0]
				if fg.NivelRiesgo == "Alto" {
					alertas.WriteString(`<span class="px-2 py-1 text-[10px] font-bold rounded-full bg-red-100 text-red-700 border border-red-200 animate-pulse">Riesgo Alto (Género)</span> `)
				}
				if fg.TieneDenuncia {
					alertas.WriteString(`<span class="px-2 py-1 text-[10px] font-bold rounded-full bg-red-100 text-red-700 border border-red-200">Denuncia en Curso</span> `)
				}
				if fg.EstadoCaso == "Activo" || fg.EstadoCaso == "En Seguimiento" {
					alertas.WriteString(`<span class="px-2 py-1 text-[10px] font-bold rounded-full bg-rose-100 text-rose-700 border border-rose-200">Trámite Género Activo</span> `)
				}
			}
			// Childhood exceptions
			if canViewNin && hasFichaNin {
				fn := fNin[0]
				if fn.TieneMedidaExcepcional {
					alertas.WriteString(`<span class="px-2 py-1 text-[10px] font-bold rounded-full bg-violet-100 text-violet-700 border border-violet-200">Medida Excepcional (Niñez)</span> `)
				}
				if fn.EstadoCaso == "Activo" || fn.EstadoCaso == "En Seguimiento" {
					alertas.WriteString(`<span class="px-2 py-1 text-[10px] font-bold rounded-full bg-violet-100 text-violet-700 border border-violet-200">Trámite Niñez Activo</span> `)
				}
			}
			// Special cases
			if canViewEsp && hasFichaEsp {
				fe := fEsp[0]
				if fe.EstadoCaso == "Activo" || fe.EstadoCaso == "En Seguimiento" {
					alertas.WriteString(fmt.Sprintf(`<span class="px-2 py-1 text-[10px] font-bold rounded-full bg-indigo-100 text-indigo-700 border border-indigo-200">Caso Especial: %s</span> `, fe.TipoProblematica))
				}
			}
		}

		// Calculate family group total income if belongs to one
		var grupoIngresoTotal float64
		hasGrupo := false
		if persona.GrupoFamiliarID != nil {
			hasGrupo = true
			var integrantes []models.Persona
			db.Where("grupo_familiar_id = ?", *persona.GrupoFamiliarID).Find(&integrantes)
			for _, m := range integrantes {
				grupoIngresoTotal += m.IngresosFormales + m.IngresosInformales
			}
		}

		return c.Render("components/ficha_corta", fiber.Map{
			"Persona":           persona,
			"AlertaBolson":      htmlTemplate.HTML(alertaBolson),
			"Alertas":           htmlTemplate.HTML(alertas.String()),
			"IngresoTotal":      persona.IngresosFormales + persona.IngresosInformales,
			"EntregasGrupo":     entregasGrupo,
			"HasGrupo":          hasGrupo,
			"GrupoIngresoTotal": grupoIngresoTotal,
			"Area":              area,
			"User":              user,
			"HasFichaGen":       hasFichaGen,
			"HasFichaNin":       hasFichaNin,
			"HasFichaDisc":      hasFichaDisc,
			"HasFichaEsp":       hasFichaEsp,
			"GrupoID":           grupoIDForTemplate,
		})
	}
}

// GetHistorialGFHTML returns the chatlog/timeline as an HTMX fragment.
// Route: GET /api/v1/grupos-familiares/:id/historial
func GetHistorialGFHTML(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := strconv.ParseUint(c.Params("id"), 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID inválido")
		}

		area := getAreaFromContext(c)

		query := db.Where("grupo_familiar_id = ?", id)
		// If in Asistencia Directa, we must restrict sensitive logs
		if area == "asistencia" {
			query = query.Where("area IN (?, ?, ?)", "asistencia", "admin", "")
		}

		var historial []models.HistorialGF
		query.Order("created_at DESC").Find(&historial)

		return c.Render("components/historial_gf", fiber.Map{
			"Historial": historial,
		})
	}
}

// BuscarPersonaParaGrupo searches for a person to link to a group.
// Route: GET /api/v1/grupos-familiares/buscar-persona
func BuscarPersonaParaGrupo(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		term := strings.TrimSpace(c.Query("q"))
		if len(term) < 3 {
			return c.SendString(`<div class="text-center text-xs text-slate-400 py-3">Escribí al menos 3 caracteres...</div>`)
		}

		var allPersonas []models.Persona
		if err := db.Select("dni", "nombre", "apellido", "grupo_familiar_id", "parentesco").Find(&allPersonas).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al buscar personas")
		}

		var allElectores []models.PadronElectoral
		if err := db.Find(&allElectores).Error; err != nil {
			// Ignore
		}

		normTerm := normalizeStr(term)

		var personas []models.Persona
		for _, p := range allPersonas {
			if strings.Contains(normalizeStr(p.Nombre), normTerm) || strings.Contains(normalizeStr(p.Apellido), normTerm) || strings.Contains(normalizeStr(p.DNI), normTerm) {
				personas = append(personas, p)
				if len(personas) >= 8 {
					break
				}
			}
		}

		existingDnis := make(map[string]bool)
		for _, p := range allPersonas {
			existingDnis[p.DNI] = true
		}

		var electores []models.PadronElectoral
		for _, e := range allElectores {
			if existingDnis[e.DNI] {
				continue
			}
			if strings.Contains(normalizeStr(e.Nombre), normTerm) || strings.Contains(normalizeStr(e.Apellido), normTerm) || strings.Contains(normalizeStr(e.DNI), normTerm) {
				electores = append(electores, e)
				if len(electores) >= 8 {
					break
				}
			}
		}

		if len(personas) == 0 && len(electores) == 0 {
			return c.SendString(fmt.Sprintf(`<div class="text-center text-xs text-slate-400 py-3">Sin resultados para "%s"</div>`, html.EscapeString(term)))
		}

		var sb strings.Builder
		for _, p := range personas {
			grupoInfo := ""
			if p.GrupoFamiliarID != nil {
				grupoInfo = fmt.Sprintf(`<span class="text-[10px] text-amber-600 font-bold">Ya en Grupo #%d</span>`, *p.GrupoFamiliarID)
			}

			sb.WriteString(fmt.Sprintf(`
			<div class="flex items-center justify-between px-3 py-2.5 hover:bg-sky-50 rounded-lg cursor-pointer transition-colors border border-transparent hover:border-sky-200"
				 onclick="seleccionarPersonaGrupo('%s', '%s %s')">
				<div>
					<div class="text-sm font-semibold text-slate-800">%s %s</div>
					<div class="text-xs text-slate-500">DNI: %s %s</div>
				</div>
				<svg class="h-4 w-4 text-slate-400" fill="none" viewBox="0 0 24 24" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4" /></svg>
			</div>`,
				html.EscapeString(p.DNI),
				html.EscapeString(p.Nombre), html.EscapeString(p.Apellido),
				html.EscapeString(p.Nombre), html.EscapeString(p.Apellido),
				html.EscapeString(p.DNI), grupoInfo))
		}

		for _, e := range electores {
			sb.WriteString(fmt.Sprintf(`
			<div class="flex items-center justify-between px-3 py-2.5 hover:bg-blue-50/20 rounded-lg cursor-pointer transition-colors border border-transparent hover:border-blue-200"
				 onclick="seleccionarPersonaGrupo('%s', '%s %s')">
				<div>
					<div class="text-sm font-semibold text-slate-800">%s %s <span class="ml-1.5 text-[9px] font-bold text-blue-650 bg-blue-50 border border-blue-200 px-1.5 py-0.5 rounded-md inline-block align-middle">✓ Padrón</span></div>
					<div class="text-xs text-slate-500">DNI: %s (No registrado)</div>
				</div>
				<svg class="h-4 w-4 text-blue-400" fill="none" viewBox="0 0 24 24" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4" /></svg>
			</div>`,
				html.EscapeString(e.DNI),
				html.EscapeString(e.Nombre), html.EscapeString(e.Apellido),
				html.EscapeString(e.Nombre), html.EscapeString(e.Apellido),
				html.EscapeString(e.DNI)))
		}

		return c.SendString(sb.String())
	}
}

// CrearYVincularPersona creates a new person and links them to the group familiar directly.
// Route: POST /api/v1/grupos-familiares/:id/crear-y-vincular
func CrearYVincularPersona(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userEmail, _ := c.Locals("UserEmail").(string)
		area := c.Cookies("social_area")
		if area == "" {
			area = "admin"
		}

		grupoID, err := strconv.ParseUint(c.Params("id"), 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de grupo inválido")
		}

		dni := strings.TrimSpace(c.FormValue("dni"))
		nombre := strings.TrimSpace(c.FormValue("nombre"))
		apellido := strings.TrimSpace(c.FormValue("apellido"))
		parentesco := strings.TrimSpace(c.FormValue("parentesco"))
		telefono := strings.TrimSpace(c.FormValue("telefono"))
		direccion := strings.TrimSpace(c.FormValue("direccion"))
		recibeMercaderia := c.FormValue("habilitado_asistencia") == "on"

		if dni == "" || nombre == "" || apellido == "" || parentesco == "" {
			return c.Status(fiber.StatusBadRequest).SendString(
				`<div class="bg-amber-50 border border-amber-200 text-amber-800 p-4 rounded-xl text-sm">DNI, Nombre, Apellido y Parentesco son obligatorios.</div>`)
		}

		// Validar que el DNI contenga solo dígitos
		if !dniRegex.MatchString(dni) {
			return c.Status(fiber.StatusBadRequest).SendString(
				`<div class="bg-amber-50 border border-amber-200 text-amber-800 p-4 rounded-xl text-sm">El DNI debe contener solo dígitos.</div>`)
		}

		err = db.Transaction(func(tx *gorm.DB) error {
			// Verify group exists
			var grupo models.GrupoFamiliar
			if err := tx.First(&grupo, grupoID).Error; err != nil {
				return fiber.NewError(fiber.StatusNotFound, "Grupo no encontrado")
			}

			// Verify person doesn't exist
			var existing models.Persona
			if err := tx.First(&existing, "dni = ?", dni).Error; err == nil {
				return fiber.NewError(fiber.StatusConflict, fmt.Sprintf("Ya existe una persona con el DNI %s en el sistema.", dni))
			}

			// If receives merchandise, verify no one else in the group is already enabled
			if recibeMercaderia {
				var count int64
				tx.Model(&models.Persona{}).Where("grupo_familiar_id = ? AND habilitado_asistencia = ?", grupoID, true).Count(&count)
				if count > 0 {
					var enabledMember models.Persona
					tx.Where("grupo_familiar_id = ? AND habilitado_asistencia = ?", grupoID, true).First(&enabledMember)
					return fiber.NewError(fiber.StatusConflict, fmt.Sprintf("No se puede habilitar esta persona porque ya existe otro miembro del grupo familiar habilitado: %s %s (DNI: %s).", enabledMember.Nombre, enabledMember.Apellido, enabledMember.DNI))
				}
			}

			// Create persona
			gid := uint(grupoID)
			persona := models.Persona{
				DNI:                  dni,
				Nombre:               nombre,
				Apellido:             apellido,
				Telefono:             telefono,
				Direccion:            direccion,
				GrupoFamiliarID:      &gid,
				Parentesco:           parentesco,
				HabilitadoAsistencia: recibeMercaderia,
				Estado:               models.EstadoCompleto,
				Activo:               true,
			}

			if recibeMercaderia {
				persona.HabilitadoPor = "Grupos Familiares"
				persona.MotivoHabilitacion = "Habilitado desde la creación en el módulo de Grupos Familiares"
			}

			if err := tx.Create(&persona).Error; err != nil {
				return err
			}

			// Log to audit trail
			mercaderiaMsg := "NO recibe mercadería"
			if recibeMercaderia {
				mercaderiaMsg = "recibe mercadería"
			}

			registrarHistorial(tx, uint(grupoID), area, userEmail, "ALTA_MIEMBRO",
				fmt.Sprintf("Se creó y vinculó a %s %s (DNI: %s) como %s. Estado: %s", persona.Nombre, persona.Apellido, persona.DNI, models.ParentescoLabel(parentesco), mercaderiaMsg))

			// Update group's UpdatedAt
			tx.Model(&grupo).Update("updated_at", time.Now())

			return nil
		})

		if err != nil {
			if fe, ok := err.(*fiber.Error); ok {
				return c.Status(fe.Code).SendString(fmt.Sprintf(`<div class="bg-amber-50 border border-amber-200 text-amber-800 p-4 rounded-xl text-sm">%s</div>`, fe.Message))
			}
			return c.Status(fiber.StatusInternalServerError).SendString("Error al crear y vincular persona: " + err.Error())
		}

		c.Set("HX-Refresh", "true")
		return c.SendString(`<div class="bg-green-50 border border-green-200 text-green-800 p-4 rounded-xl text-sm">Persona creada y vinculada correctamente.</div>`)
	}
}

// CambiarParentesco updates the parentesco of a person already linked to a family group.
// Route: POST /api/v1/grupos-familiares/:id/cambiar-parentesco
func CambiarParentesco(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userEmail, _ := c.Locals("UserEmail").(string)
		area := getAreaFromContext(c)
		if area == "" {
			area = "admin"
		}

		grupoID, err := strconv.ParseUint(c.Params("id"), 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de grupo inválido")
		}

		dni := strings.TrimSpace(c.FormValue("dni"))
		nuevoParentesco := strings.TrimSpace(c.FormValue("parentesco"))

		if dni == "" || nuevoParentesco == "" {
			return c.Status(fiber.StatusBadRequest).SendString(
				`<div class="bg-amber-50 border border-amber-200 text-amber-800 p-3 rounded-xl text-xs">DNI y parentesco son obligatorios.</div>`)
		}

		var persona models.Persona
		if err := db.First(&persona, "dni = ? AND grupo_familiar_id = ?", dni, grupoID).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString(
				`<div class="bg-red-50 border border-red-200 text-red-800 p-3 rounded-xl text-xs">Persona no encontrada en este grupo.</div>`)
		}

		anteriorParentesco := persona.Parentesco
		if anteriorParentesco == nuevoParentesco {
			return c.SendString(
				`<div class="bg-slate-50 border border-slate-200 text-slate-500 p-2 rounded-lg text-xs">Sin cambios.</div>`)
		}

		if err := db.Model(&persona).Update("parentesco", nuevoParentesco).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al actualizar: " + err.Error())
		}

		registrarHistorial(db, uint(grupoID), area, userEmail, "CAMBIO_PARENTESCO",
			fmt.Sprintf("Parentesco de %s %s (DNI: %s) cambiado: '%s' → '%s'",
				persona.Nombre, persona.Apellido, persona.DNI,
				models.ParentescoLabel(anteriorParentesco),
				models.ParentescoLabel(nuevoParentesco)))

		c.Set("HX-Refresh", "true")
		return c.SendString("ok")
	}
}
