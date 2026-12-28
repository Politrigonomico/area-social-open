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

// RenderGeneroDashboard renders the gender assistance home dashboard.
// Route: GET /genero/inicio
func RenderGeneroDashboard(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var activeCasesCount int64
		var totalCasesCount int64
		var highRiskCount int64
		var pendingFollowUpCount int64

		db.Model(&models.FichaGenero{}).Count(&totalCasesCount)
		db.Model(&models.FichaGenero{}).Where("estado_caso = ?", "Activo").Count(&activeCasesCount)
		db.Model(&models.FichaGenero{}).Where("nivel_riesgo = ?", "Alto").Count(&highRiskCount)
		db.Model(&models.FichaGenero{}).Where("estado_caso = ?", "En Seguimiento").Count(&pendingFollowUpCount)

		// Get recent cases
		var recentFichas []models.FichaGenero
		db.Preload("Persona").Order("updated_at DESC").Limit(10).Find(&recentFichas)

		// Query pending turnos directed to GENERO
		var turnosPendientes []models.Turno
		db.Where("area_destino = ? AND estado = ?", "GENERO", "PENDIENTE").Order("fecha_hora ASC").Find(&turnosPendientes)

		return c.Render("genero_inicio", fiber.Map{
			"TotalCases":           totalCasesCount,
			"ActiveCases":          activeCasesCount,
			"HighRiskCases":        highRiskCount,
			"PendingFollowUpCases": pendingFollowUpCount,
			"RecentFichas":         recentFichas,
			"TurnosPendientes":     turnosPendientes,
			"OfficeControl":        template.HTML(GetOfficeControlHTML(db, "GENERO")),
		}, "layout")
	}
}

// BuscarPersonaGenero searches for general personas to link/view in the Género module.
// Route: POST /genero/personas/buscar
func BuscarPersonaGenero(db *gorm.DB) fiber.Handler {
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
					<a href="/asistencia/personas/nuevo?area=genero" class="inline-flex items-center px-4 py-2.5 border border-transparent rounded-xl text-xs font-black text-white bg-rose-600 hover:bg-rose-700 shadow-md transition-all">
						+ Registrar Nueva Persona
					</a>
				</div>
			</div>`, term))
		}

		// Check which of these have active gender cases
		var html strings.Builder
		html.WriteString(`<div class="bg-white rounded-xl shadow-sm border border-slate-200 overflow-hidden">
			<table class="min-w-full divide-y divide-slate-200">
				<thead class="bg-slate-50">
					<tr>
						<th class="px-6 py-3 text-left text-xs font-semibold text-slate-500 uppercase">Beneficiario</th>
						<th class="px-6 py-3 text-left text-xs font-semibold text-slate-500 uppercase">DNI</th>
						<th class="px-6 py-3 text-left text-xs font-semibold text-slate-500 uppercase">Estado en Área Género</th>
						<th class="px-6 py-3 text-right text-xs font-semibold text-slate-500 uppercase">Acción</th>
					</tr>
				</thead>
				<tbody class="bg-white divide-y divide-slate-200">`)

		for _, p := range personas {
			var ficha models.FichaGenero
			hasFicha := false
			if existingDnis[p.DNI] {
				hasFicha = db.Where("persona_dni = ?", p.DNI).First(&ficha).Error == nil
			}

			statusBadge := `<span class="px-2 py-1 text-xs font-bold rounded-full bg-slate-150 text-slate-600">Sin expediente de género</span>`
			if hasFicha {
				badgeColor := "bg-sky-100 text-sky-800"
				if ficha.EstadoCaso == "Activo" {
					badgeColor = "bg-rose-100 text-rose-800"
				} else if ficha.EstadoCaso == "En Seguimiento" {
					badgeColor = "bg-amber-100 text-amber-800"
				} else if ficha.EstadoCaso == "Cerrado" {
					badgeColor = "bg-green-100 text-green-800"
				}
				statusBadge = fmt.Sprintf(`<span class="px-2 py-1 text-xs font-bold rounded-full %s">%s (Riesgo: %s)</span>`, badgeColor, ficha.EstadoCaso, ficha.NivelRiesgo)
			}

			var actionCol string
			if hasFicha {
				actionCol = fmt.Sprintf(`
					<a href="/genero/ficha/%s" class="text-rose-600 hover:text-rose-900 font-bold bg-rose-50 hover:bg-rose-100 px-3 py-1.5 rounded-lg border border-rose-200 transition-colors inline-block">
						Ver Expediente &rarr;
					</a>`, p.DNI)
			} else {
				labelInfo := "Existe en base de datos."
				labelClass := "text-xs text-amber-600 font-semibold bg-amber-50 border border-amber-100 px-2.5 py-1 rounded-lg"
				if !existingDnis[p.DNI] {
					labelInfo = "✓ Padrón Electoral"
					labelClass = "text-xs text-blue-650 font-bold bg-blue-50 border border-blue-100 px-2.5 py-1 rounded-lg"
				}

				actionCol = fmt.Sprintf(`
					<div class="flex flex-col sm:flex-row items-end sm:items-center justify-end gap-2">
						<span class="%s">
							%s
						</span>
						<button hx-post="/genero/ficha/%s/inicializar"
								hx-target="#busqueda-fila-%s"
								hx-swap="outerHTML"
								hx-disabled-elt="this"
								hx-indicator="closest tr"
								class="text-white hover:bg-rose-700 font-bold bg-rose-600 px-3 py-1.5 rounded-lg transition-colors inline-block text-xs border border-rose-700 cursor-pointer shadow-sm disabled:opacity-50 disabled:cursor-not-allowed">
							Crear Ficha y Continuar
						</button>
					</div>`, labelClass, labelInfo, p.DNI, p.DNI)
			}

			html.WriteString(fmt.Sprintf(`
				<tr id="busqueda-fila-%s">
					<td class="px-6 py-4 whitespace-nowrap text-sm font-semibold text-slate-900">%s %s</td>
					<td class="px-6 py-4 whitespace-nowrap text-sm text-slate-500">%s</td>
					<td class="px-6 py-4 whitespace-nowrap text-sm">%s</td>
					<td class="px-6 py-4 whitespace-nowrap text-right text-sm font-medium">%s</td>
				</tr>`, p.DNI, p.Nombre, p.Apellido, p.DNI, statusBadge, actionCol))
		}

		html.WriteString(`</tbody></table></div>`)
		return c.SendString(html.String())
	}
}

// InicializarFichaGeneroRapida initializes a FichaGenero for an existing person.
// Route: POST /genero/ficha/:dni/inicializar
func InicializarFichaGeneroRapida(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				// Check in padron_electoral
				var padron models.PadronElectoral
				if errPadron := db.First(&padron, "dni = ?", dni).Error; errPadron == nil {
					// Use FirstOrCreate to prevent duplicate PK error from multiple
					// simultaneous clicks (the second click would find the persona
					// already created by the first click and just return it).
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

		// Use FirstOrCreate to prevent race-condition duplicates from multiple clicks
		ficha := models.FichaGenero{
			PersonaDNI: dni,
		}
		result := db.Where("persona_dni = ?", dni).Attrs(models.FichaGenero{
			EstadoCaso:  "Activo",
			NivelRiesgo: "No Definido",
		}).FirstOrCreate(&ficha)

		if result.Error != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al crear ficha de género: " + result.Error.Error())
		}

		// Return a replacement <tr> with the updated state (Ver Expediente link)
		html := fmt.Sprintf(`
			<tr id="busqueda-fila-%s" class="bg-green-50/50">
				<td class="px-6 py-4 whitespace-nowrap text-sm font-semibold text-slate-900">%s %s</td>
				<td class="px-6 py-4 whitespace-nowrap text-sm text-slate-500">%s</td>
				<td class="px-6 py-4 whitespace-nowrap text-sm">
					<span class="px-2 py-1 text-xs font-bold rounded-full bg-green-100 text-green-800">✓ Ficha creada</span>
				</td>
				<td class="px-6 py-4 whitespace-nowrap text-right text-sm font-medium">
					<a href="/genero/ficha/%s" class="text-rose-600 hover:text-rose-900 font-bold bg-rose-50 hover:bg-rose-100 px-3 py-1.5 rounded-lg border border-rose-200 transition-colors inline-block">
						Ver Expediente &rarr;
					</a>
				</td>
			</tr>`, dni, persona.Nombre, persona.Apellido, dni, dni)

		return c.SendString(html)
	}
}

// RenderFichaGenero renders the case file, judicial context, and interviews for a person.
// Route: GET /genero/ficha/:dni
func RenderFichaGenero(db *gorm.DB) fiber.Handler {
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

		var ficha models.FichaGenero
		err := db.Preload("Persona").Where("persona_dni = ?", dni).First(&ficha).Error
		if err == gorm.ErrRecordNotFound {
			// Initialize preliminary empty Ficha
			ficha = models.FichaGenero{
				PersonaDNI:  dni,
				Persona:     persona,
				EstadoCaso:  "Activo",
				NivelRiesgo: "No Definido",
			}
		}

		var entrevistas []models.EntrevistaGenero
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

		return c.Render("genero_ficha", fiber.Map{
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

// CrearOActualizarFichaGenero updates risk profile or registers judicial details.
// Route: POST /genero/ficha/:dni/update
func CrearOActualizarFichaGenero(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Beneficiario no encontrado.")
		}

		var ficha models.FichaGenero
		hasFicha := db.Where("persona_dni = ?", dni).First(&ficha).Error == nil

		ficha.PersonaDNI = dni
		ficha.EstadoCaso = c.FormValue("estado_caso")
		ficha.NivelRiesgo = c.FormValue("nivel_riesgo")
		ficha.TieneDenuncia = c.FormValue("tiene_denuncia") == "true"

		// Tipificación de violencia conforme Art. 5 Ley 26.485 (Ley Olimpia 27.736 para digital)
		ficha.ViolenciaFisica = c.FormValue("violencia_fisica") == "true"
		ficha.ViolenciaPsicologica = c.FormValue("violencia_psicologica") == "true"
		ficha.ViolenciaEconomica = c.FormValue("violencia_economica") == "true"
		ficha.ViolenciaSexual = c.FormValue("violencia_sexual") == "true"
		ficha.ViolenciaDigital = c.FormValue("violencia_digital") == "true"
		ficha.JuzgadoInterviniente = c.FormValue("juzgado_interviniente")
		ficha.NroExpediente = c.FormValue("nro_expediente")
		ficha.MedidasCautelares = c.FormValue("medidas_cautelares")
		ficha.ObservacionesRiesgo = c.FormValue("observaciones_riesgo")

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
			<span>¡Expediente actualizado y guardado correctamente!</span>
		</div>`)
	}
}

// AgregarEntrevistaGenero logs a new intervention or session report.
// Route: POST /genero/ficha/:dni/entrevistas/nueva
func AgregarEntrevistaGenero(db *gorm.DB) fiber.Handler {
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
			profesional = "Equipo de Género"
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

		entrevista := models.EntrevistaGenero{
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

		// Make sure Ficha exists and update UpdatedAt to trigger sorting
		var ficha models.FichaGenero
		if db.Where("persona_dni = ?", dni).First(&ficha).Error == nil {
			db.Model(&ficha).Update("updated_at", time.Now())
		}

		// Re-fetch all interviews and render the list
		var entrevistas []models.EntrevistaGenero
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
			<div class="bg-white p-5 rounded-xl border border-slate-200 space-y-3 relative shadow-sm hover:border-rose-300 transition-colors">
				<div class="flex justify-between items-start">
					<div>
						<span class="text-sm font-semibold text-slate-800">%s</span>
						<p class="text-xs text-slate-500">Fecha de Registro: %s</p>
					</div>
					<div class="flex flex-col items-end space-y-1">
						<span class="text-xs font-bold bg-rose-50 text-rose-700 px-3 py-1 rounded-full border border-rose-100">
							Prof. %s
						</span>
						<a href="/tecnico/informes/imprimir/genero/%d" target="_blank" class="text-[11px] font-bold text-slate-500 hover:text-slate-800 bg-slate-100 hover:bg-slate-200 px-2.5 py-1 rounded-lg border border-slate-300 transition-all flex items-center space-x-1">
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
						<div class="text-sm text-slate-700 bg-rose-50/30 p-3 rounded-lg border border-rose-100/50">
							<strong class="block text-xs text-rose-600 mb-1">Intervención Realizada:</strong>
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
