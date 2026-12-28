package handlers

import (
	"fmt"
	"html/template"
	"strings"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// RenderDiscapacidadDashboard renders the disability assistance home dashboard.
// Route: GET /discapacidad/inicio
func RenderDiscapacidadDashboard(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var activeCasesCount int64
		var totalCasesCount int64
		var withCUDCount int64
		var withPensionCount int64

		db.Model(&models.FichaDiscapacidad{}).Count(&totalCasesCount)
		db.Model(&models.FichaDiscapacidad{}).Where("estado_caso = ?", "Activo").Count(&activeCasesCount)
		db.Model(&models.FichaDiscapacidad{}).Where("tiene_cud = ?", true).Count(&withCUDCount)
		db.Model(&models.FichaDiscapacidad{}).Where("pension != ? AND pension != ?", "No Posee", "").Count(&withPensionCount)

		// Get recent cases
		var recentFichas []models.FichaDiscapacidad
		db.Preload("Persona").Order("updated_at DESC").Limit(10).Find(&recentFichas)

		// Query pending turnos directed to DISCAPACIDAD
		var turnos []models.Turno
		db.Where("area_destino = ? AND estado = ?", "DISCAPACIDAD", "PENDIENTE").Order("fecha_hora ASC").Find(&turnos)

		return c.Render("discapacidad_inicio", fiber.Map{
			"TotalCases":           totalCasesCount,
			"ActiveCases":          activeCasesCount,
			"WithCUD":              withCUDCount,
			"WithPension":          withPensionCount,
			"RecentFichas":         recentFichas,
			"TurnosPendientes":     turnos,
			"OfficeControl":        template.HTML(GetOfficeControlHTML(db, "discapacidad")),
		}, "layout")
	}
}

// BuscarPersonaDiscapacidad searches for unified personas to link/view in the Discapacidad module.
// Route: POST /discapacidad/personas/buscar
func BuscarPersonaDiscapacidad(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		term := strings.TrimSpace(c.FormValue("dni"))

		if len(term) < 3 {
			return c.SendString(`<div class="bg-slate-100 border border-dashed border-slate-300 rounded-xl p-8 text-center text-slate-500">
				<p class="text-sm">Ingrese al menos 3 caracteres para buscar...</p>
			</div>`)
		}

		var allPersonas []models.Persona
		if err := db.Find(&allPersonas).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("<div class='text-red-500'>Error de búsqueda: " + err.Error() + "</div>")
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
			}
		}

		existingDnis := make(map[string]bool)
		for _, p := range allPersonas {
			existingDnis[p.DNI] = true
		}

		for _, e := range allElectores {
			if existingDnis[e.DNI] {
				continue
			}
			if strings.Contains(normalizeStr(e.Nombre), normTerm) || strings.Contains(normalizeStr(e.Apellido), normTerm) || strings.Contains(normalizeStr(e.DNI), normTerm) {
				personas = append(personas, models.Persona{
					DNI:      e.DNI,
					Nombre:   e.Nombre,
					Apellido: e.Apellido,
				})
			}
		}

		if len(personas) == 0 {
			return c.SendString(fmt.Sprintf(`<div class="bg-slate-100 border border-dashed border-slate-300 rounded-xl p-8 text-center text-slate-500">
				<p class="text-sm">No se encontraron personas con "%s" en la base unificada ni en el padrón.</p>
				<div class="mt-4">
					<a href="/asistencia/personas/nuevo?area=discapacidad" class="inline-flex items-center px-4 py-2.5 border border-transparent rounded-xl text-xs font-black text-white bg-emerald-600 hover:bg-emerald-700 shadow-md transition-all">
						+ Registrar Nueva Persona
					</a>
				</div>
			</div>`, term))
		}

		var html strings.Builder
		html.WriteString(`<div class="bg-white rounded-xl shadow-sm border border-slate-200 overflow-hidden">
			<table class="min-w-full divide-y divide-slate-200">
				<thead class="bg-slate-50">
					<tr>
						<th class="px-6 py-3 text-left text-xs font-semibold text-slate-500 uppercase">Beneficiario</th>
						<th class="px-6 py-3 text-left text-xs font-semibold text-slate-500 uppercase">DNI</th>
						<th class="px-6 py-3 text-left text-xs font-semibold text-slate-500 uppercase">Estado en Área Discapacidad</th>
						<th class="px-6 py-3 text-right text-xs font-semibold text-slate-500 uppercase">Acción</th>
					</tr>
				</thead>
				<tbody class="bg-white divide-y divide-slate-200">`)

		for _, p := range personas {
			var ficha models.FichaDiscapacidad
			hasFicha := false
			if existingDnis[p.DNI] {
				hasFicha = db.Where("persona_dni = ?", p.DNI).First(&ficha).Error == nil
			}

			statusBadge := `<span class="px-2 py-1 text-xs font-bold rounded-full bg-slate-100 text-slate-600">Sin ficha de asistencia</span>`
			if hasFicha {
				badgeColor := "bg-sky-100 text-sky-800"
				if ficha.EstadoCaso == "Activo" {
					badgeColor = "bg-emerald-100 text-emerald-800"
				} else if ficha.EstadoCaso == "En Seguimiento" {
					badgeColor = "bg-amber-100 text-amber-800"
				} else if ficha.EstadoCaso == "Cerrado" {
					badgeColor = "bg-green-100 text-green-800"
				}
				cudText := ""
				if ficha.TieneCUD {
					cudText = " (CUD Vigente)"
				}
				statusBadge = fmt.Sprintf(`<span class="px-2 py-1 text-xs font-bold rounded-full %s">%s%s</span>`, badgeColor, ficha.EstadoCaso, cudText)
			}

			btnText := "Abrir / Crear Ficha"
			if hasFicha {
				btnText = "Ver Expediente"
			} else if !existingDnis[p.DNI] {
				btnText = "Registrar y Crear Ficha"
			}

			badgeP := ""
			if !existingDnis[p.DNI] {
				badgeP = ` <span class="ml-1.5 text-[10px] font-bold text-blue-650 bg-blue-50 border border-blue-200 px-2 py-0.5 rounded-md inline-block align-middle">✓ Padrón</span>`
			}

			html.WriteString(fmt.Sprintf(`
				<tr>
					<td class="px-6 py-4 whitespace-nowrap text-sm font-semibold text-slate-900">%s %s%s</td>
					<td class="px-6 py-4 whitespace-nowrap text-sm text-slate-500">%s</td>
					<td class="px-6 py-4 whitespace-nowrap text-sm">%s</td>
					<td class="px-6 py-4 whitespace-nowrap text-right text-sm font-medium">
						<a href="/discapacidad/ficha/%s" class="text-emerald-600 hover:text-emerald-900 font-bold bg-emerald-50 hover:bg-emerald-100 px-3 py-1.5 rounded-lg border border-emerald-200 transition-colors">
							%s &rarr;
						</a>
					</td>
				</tr>`, p.Nombre, p.Apellido, badgeP, p.DNI, statusBadge, p.DNI, btnText))
		}

		html.WriteString(`</tbody></table></div>`)
		return c.SendString(html.String())
	}
}

// RenderFichaDiscapacidad renders the case file, CUD status, pensions, and interviews for a person.
// Route: GET /discapacidad/ficha/:dni
func RenderFichaDiscapacidad(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				// Check in padron_electoral
				var padron models.PadronElectoral
				if errPadron := db.First(&padron, "dni = ?", dni).Error; errPadron == nil {
					persona = models.Persona{DNI: padron.DNI}
					result := db.Where("dni = ?", padron.DNI).Attrs(models.Persona{
						Nombre:               padron.Nombre,
						Apellido:             padron.Apellido,
						Estado:               models.EstadoCompleto,
						CalidadPersona:       models.CalidadSituacionMedia,
						Activo:               true,
						HabilitadoAsistencia: false,
					}).FirstOrCreate(&persona)
					if result.Error != nil {
						return c.Status(fiber.StatusInternalServerError).SendString("Error al crear persona: " + result.Error.Error())
					}
				} else {
					return c.Status(fiber.StatusNotFound).SendString("Persona no encontrada en el sistema ni en el padrón electoral.")
				}
			} else {
				return c.Status(fiber.StatusInternalServerError).SendString("Error al buscar persona: " + err.Error())
			}
		}

		var ficha models.FichaDiscapacidad
		err := db.Preload("Persona").Where("persona_dni = ?", dni).First(&ficha).Error
		if err == gorm.ErrRecordNotFound {
			ficha = models.FichaDiscapacidad{
				PersonaDNI: dni,
				Persona:    persona,
				EstadoCaso: "Activo",
				TieneCUD:   false,
			}
		}

		var entrevistas []models.EntrevistaDiscapacidad
		db.Where("persona_dni = ?", dni).Order("fecha DESC, id DESC").Find(&entrevistas)

		var familiarHabilitado string
		if persona.GrupoFamiliarID != nil {
			var alreadyEnabled models.Persona
			if err := db.Where("grupo_familiar_id = ? AND habilitado_asistencia = ? AND dni != ?", *persona.GrupoFamiliarID, true, persona.DNI).Limit(1).Find(&alreadyEnabled).Error; err == nil && alreadyEnabled.DNI != "" {
				familiarHabilitado = fmt.Sprintf("%s %s", alreadyEnabled.Nombre, alreadyEnabled.Apellido)
			}
		}

		// Load list of active professionals
		profesionales := profesionalesActivos(db)

		// Buscar si el usuario actual tiene un perfil de profesional enlazado
		var userProfesionalID uint
		if currentUser, ok := c.Locals("User").(models.Usuario); ok {
			var userProf models.Profesional
			if db.Where("usuario_id = ? AND activo = ?", currentUser.ID, true).Limit(1).Find(&userProf).Error == nil && userProf.ID != 0 {
				userProfesionalID = userProf.ID
			}
		}

		docs := documentosVisiblesPara(c, db, dni)

		return c.Render("discapacidad_ficha", fiber.Map{
			"Ficha":              ficha,
			"Entrevistas":        entrevistas,
			"FamiliarHabilitado": familiarHabilitado,
			"Profesionales":      profesionales,
			"UserProfesionalID":  userProfesionalID,
			"Persona":            persona,
			"Documentos":         buildDocumentosView(docs),
		}, "layout")
	}
}

// CrearOActualizarFichaDiscapacidad updates disability file records.
// Route: POST /discapacidad/ficha/:dni/update
func CrearOActualizarFichaDiscapacidad(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Beneficiario no encontrado.")
		}

		var ficha models.FichaDiscapacidad
		hasFicha := db.Where("persona_dni = ?", dni).First(&ficha).Error == nil

		ficha.PersonaDNI = dni
		ficha.EstadoCaso = c.FormValue("estado_caso")
		ficha.TieneCUD = c.FormValue("tiene_cud") == "true"
		ficha.NroCUD = c.FormValue("nro_cud")
		ficha.VencimientoCUD = c.FormValue("vencimiento_cud")
		ficha.TipoDiscapacidad = c.FormValue("tipo_discapacidad")
		ficha.Pension = c.FormValue("pension")
		ficha.ObservacionesDiscapacidad = c.FormValue("observaciones_discapacidad")

		var err error
		if hasFicha {
			err = db.Save(&ficha).Error
		} else {
			err = db.Create(&ficha).Error
		}

		if err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString(`<div class="text-red-600 bg-red-50 p-3 rounded-lg border border-red-200">Error al guardar ficha: ` + err.Error() + `</div>`)
		}

		return c.SendString(`<div class="text-green-800 bg-green-50 p-4 rounded-lg border border-green-200 mb-4 flex items-center space-x-2">
			<svg class="h-5 w-5 text-green-600" fill="none" viewBox="0 0 24 24" stroke="currentColor">
				<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z" />
			</svg>
			<span>¡Expediente de Discapacidad actualizado y guardado correctamente!</span>
		</div>`)
	}
}

// AgregarEntrevistaDiscapacidad logs a new intervention or tracking session.
// Route: POST /discapacidad/ficha/:dni/entrevistas/nueva
func AgregarEntrevistaDiscapacidad(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Beneficiario no encontrado.")
		}

		profesional := strings.TrimSpace(c.FormValue("profesional"))
		relato := strings.TrimSpace(c.FormValue("relato"))
		intervencion := strings.TrimSpace(c.FormValue("intervencion"))
		fechaStr := c.FormValue("fecha")
		requiereFirma := c.FormValue("requiere_firma") == "true"
		firmaBase64 := c.FormValue("firma_base64")

		profesionalID := resolverProfesional(db, c, &profesional)

		if profesional == "" {
			profesional = "Equipo de Discapacidad"
		}

		if relato == "" {
			return c.Status(fiber.StatusBadRequest).SendString("El relato de la entrevista es un campo obligatorio.")
		}

		fecha := time.Now()
		if fechaStr != "" {
			if t, err := time.Parse("2006-01-02", fechaStr); err == nil {
				fecha = t
			}
		}

		var firmaRuta, hashIntegridad string
		var firmaFecha *time.Time

		if requiereFirma && firmaBase64 != "" {
			tNow := time.Now()
			ruta, hash, err := GuardarFirmaYCalcularHash(firmaBase64, dni, profesional, relato, tNow)
			if err != nil {
				return c.Status(fiber.StatusInternalServerError).SendString("Error al procesar la firma digital: " + err.Error())
			}
			firmaRuta = ruta
			hashIntegridad = hash
			firmaFecha = &tNow
		}

		entrevista := models.EntrevistaDiscapacidad{
			PersonaDNI:     dni,
			Fecha:          fecha,
			Profesional:    profesional,
			Relato:         relato,
			Intervencion:   intervencion,
			RequiereFirma:  requiereFirma,
			FirmaRuta:      firmaRuta,
			FirmaFecha:     firmaFecha,
			HashIntegridad: hashIntegridad,
			ProfesionalID:  profesionalID,
		}

		if err := db.Create(&entrevista).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al guardar la entrevista: " + err.Error())
		}

		var ficha models.FichaDiscapacidad
		if db.Where("persona_dni = ?", dni).First(&ficha).Error == nil {
			db.Model(&ficha).Update("updated_at", time.Now())
		}

		var entrevistas []models.EntrevistaDiscapacidad
		db.Where("persona_dni = ?", dni).Order("fecha DESC, id DESC").Find(&entrevistas)

		var html strings.Builder
		for _, e := range entrevistas {
			firmaBadge := ""
			if e.RequiereFirma && e.FirmaRuta != "" {
				firmaBadge = fmt.Sprintf(`
				<div class="mt-2 p-2 bg-slate-50 border border-slate-200 rounded-lg text-xs space-y-1">
					<div class="flex items-center text-emerald-600 font-bold space-x-1">
						<svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2.5" d="M9 12l2 2 4-4m5.618-4.016A11.955 11.955 0 0112 2.944a11.955 11.955 0 01-8.618 3.04A12.02 12.02 0 003 9c0 5.591 3.824 10.29 9 11.622 5.176-1.332 9-6.03 9-11.622 0-1.042-.133-2.052-.382-3.016z" />
						</svg>
						<span>✓ Con firma electrónica/ológrafa</span>
					</div>
					<div class="text-[10px] text-slate-500 font-mono select-all truncate" title="%s">Hash: %s</div>
				</div>`, e.HashIntegridad, e.HashIntegridad)
			}

			html.WriteString(fmt.Sprintf(`
			<div class="bg-white p-5 rounded-xl border border-slate-200 space-y-3 relative shadow-sm hover:border-emerald-300 transition-colors">
				<div class="flex justify-between items-start">
					<div>
						<span class="text-sm font-semibold text-slate-800">%s</span>
						<p class="text-xs text-slate-500">Fecha de Registro: %s</p>
					</div>
					<div class="flex flex-col items-end space-y-1">
						<span class="text-xs font-bold bg-emerald-50 text-emerald-700 px-3 py-1 rounded-full border border-emerald-100">
							Prof. %s
						</span>
						<a href="/tecnico/informes/imprimir/discapacidad/%d" target="_blank" class="text-[11px] font-bold text-slate-500 hover:text-slate-800 bg-slate-100 hover:bg-slate-200 px-2.5 py-1 rounded-lg border border-slate-300 transition-all flex items-center space-x-1">
							<svg class="h-3 w-3" fill="none" viewBox="0 0 24 24" stroke="currentColor">
								<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M17 17h2a2 2 0 002-2v-4a2 2 0 00-2-2H5a2 2 0 00-2 2v4a2 2 0 002 2h2m2 4h6a2 2 0 002-2v-4a2 2 0 00-2-2H9a2 2 0 00-2 2v4a2 2 0 002 2zm8-12V5a2 2 0 00-2-2H9a2 2 0 00-2 2v4h10z" />
							</svg>
							<span>Imprimir</span>
						</a>
					</div>
				</div>
				<div class="text-sm text-slate-700 bg-slate-50/50 p-3 rounded-lg border border-slate-100">
					<strong class="block text-xs text-slate-500 mb-1">Relato del Suceso / Sesión:</strong>
					%s
				</div>
				%s
				%s
			</div>`,
				e.Fecha.Format("02/01/2006"),
				e.CreatedAt.Format("02/01/2006 15:04"),
				e.Profesional,
				e.ID,
				strings.ReplaceAll(e.Relato, "\n", "<br>"),
				func() string {
					if e.Intervencion != "" {
						return fmt.Sprintf(`
						<div class="text-sm text-slate-700 bg-emerald-50/30 p-3 rounded-lg border border-emerald-100/50">
							<strong class="block text-xs text-emerald-600 mb-1">Intervención Realizada:</strong>
							%s
						</div>`, strings.ReplaceAll(e.Intervencion, "\n", "<br>"))
					}
					return ""
				}(),
				firmaBadge))
		}

		return c.SendString(html.String())
	}
}
