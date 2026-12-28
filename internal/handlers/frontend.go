package handlers

import (
	"fmt"
	htmlTemplate "html/template"
	"strconv"
	"strings"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// CleanDNI normaliza un DNI eliminando puntos, comas y espacios.
func CleanDNI(raw string) string {
	return strings.NewReplacer(".", "", ",", "", " ", "").Replace(raw)
}

// findPadronSuggestions busca coincidencias en el Padrón Electoral para una persona:
// primero por DNI exacto, luego por apellido/nombre específicos y, como último
// recurso, por coincidencia cruzada de cada palabra del nombre completo.
// Descarta sugerencias donde el DNI coincide con el DNI actual (ya es correcto).
func findPadronSuggestions(db *gorm.DB, p models.Persona, limit int) []models.PadronElectoral {
	var sugerencias []models.PadronElectoral

	// Si no empieza con INC y tiene largo válido, y ya está en el padrón con ese DNI,
	// significa que el DNI ya es el correcto. En ese caso no sugerimos nada más.
	if !strings.HasPrefix(p.DNI, "INC") && len(p.DNI) >= 7 && len(p.DNI) <= 9 {
		var exact []models.PadronElectoral
		db.Where("dni = ?", p.DNI).Limit(1).Find(&exact)
		if len(exact) > 0 {
			// El DNI ya es el del padrón. No hay anomalía.
			return nil
		}
	}

	if len(p.Apellido) <= 2 && len(p.Nombre) <= 2 {
		return nil
	}

	// Coincidencia específica: apellido contra apellido, nombre contra nombre.
	q := db.Model(&models.PadronElectoral{})
	hasCondition := false
	if len(p.Apellido) > 2 {
		q = q.Where("apellido LIKE ?", "%"+p.Apellido+"%")
		hasCondition = true
	}
	if len(p.Nombre) > 2 {
		q = q.Where("nombre LIKE ?", "%"+p.Nombre+"%")
		hasCondition = true
	}
	var temp []models.PadronElectoral
	if hasCondition {
		q.Limit(limit).Find(&temp)
		for _, e := range temp {
			if e.DNI != p.DNI {
				sugerencias = append(sugerencias, e)
			}
		}
	}

	// Fallback: coincidencia cruzada de palabras si no hubo resultados específicos.
	if len(sugerencias) == 0 {
		q2 := db.Model(&models.PadronElectoral{})
		hasWord := false
		for _, w := range strings.Fields(p.Nombre + " " + p.Apellido) {
			if len(w) > 2 {
				likeWord := "%" + w + "%"
				q2 = q2.Where("nombre LIKE ? OR apellido LIKE ?", likeWord, likeWord)
				hasWord = true
			}
		}
		if hasWord {
			var tempFallback []models.PadronElectoral
			q2.Limit(limit).Find(&tempFallback)
			for _, e := range tempFallback {
				if e.DNI != p.DNI {
					sugerencias = append(sugerencias, e)
				}
			}
		}
	}
	return sugerencias
}

// formatRecentPersonas loads the latest beneficiaries for the dashboard sidebar list.
func formatRecentPersonas(db *gorm.DB) []map[string]interface{} {
	var formatted []map[string]interface{}

	// Cargar y formatear el usuario de prueba primero
	var testPersona models.Persona
	if err := db.Where("dni = ?", "99999999").First(&testPersona).Error; err == nil {
		label := string(testPersona.CalidadPersona)
		if l, ok := calidadLabels[testPersona.CalidadPersona]; ok {
			label = l
		}
		badgeColor := "bg-indigo-100 text-indigo-800 border border-indigo-200"
		formatted = append(formatted, map[string]interface{}{
			"DNI":        testPersona.DNI,
			"Nombre":     testPersona.Nombre + " [TEST]",
			"Apellido":   testPersona.Apellido,
			"Estado":     testPersona.Estado,
			"Calidad":    label,
			"BadgeClass": badgeColor,
		})
	}

	// Cargar beneficiarios reales recientes (excluyendo al usuario de prueba)
	var personas []models.Persona
	db.Select("dni", "nombre", "apellido", "calidad_persona", "estado", "updated_at").
		Where("activo = ? AND habilitado_asistencia = ? AND dni != ?", true, true, "99999999").
		Order("updated_at DESC").Limit(14).Find(&personas)

	for _, p := range personas {
		label := string(p.CalidadPersona)
		if l, ok := calidadLabels[p.CalidadPersona]; ok {
			label = l
		}
		badgeColor := "bg-slate-100 text-slate-800"
		if strings.HasPrefix(string(p.CalidadPersona), "CRITICA_") {
			badgeColor = "bg-red-100 text-red-800"
		} else if p.CalidadPersona == models.CalidadSituacionMedia {
			badgeColor = "bg-amber-100 text-amber-800"
		} else if p.CalidadPersona == models.CalidadNoRequiere {
			badgeColor = "bg-green-100 text-green-800"
		}

		formatted = append(formatted, map[string]interface{}{
			"DNI":        p.DNI,
			"Nombre":     p.Nombre,
			"Apellido":   p.Apellido,
			"Estado":     p.Estado,
			"Calidad":    label,
			"BadgeClass": badgeColor,
		})
	}
	return formatted
}


// triggerRefreshRecentes tells HTMX clients to reload the dashboard recent-beneficiaries list.
func triggerRefreshRecentes(c *fiber.Ctx) {
	if c.Get("HX-Request") != "" {
		c.Set("HX-Trigger", "refreshRecentes")
	}
}

// RenderDashboard renders the main dashboard HTML page.
// Route: GET /mercaderia/inicio
func RenderDashboard(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		return c.Render("dashboard", fiber.Map{
			"RecentPersonas": formatRecentPersonas(db),
		}, "layout")
	}
}

// RenderListaRecientes returns the HTMX fragment for the recent beneficiaries list.
// Route: GET /api/socios/recientes
func RenderListaRecientes(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		return c.Render("components/lista_recientes", fiber.Map{
			"RecentPersonas": formatRecentPersonas(db),
		})
	}
}

// RenderAltaBeneficiario renders the new beneficiary creation page view.
// Route: GET /personas/nuevo
func RenderAltaBeneficiario() fiber.Handler {
	return func(c *fiber.Ctx) error {
		area := c.Query("area") // e.g. "genero", "ninez", "discapacidad", "especial"
		if area != "" {
			c.Locals("Area", area)
		}
		return c.Render("alta_beneficiario", fiber.Map{
			"RedirectArea": area,
		}, "layout")
	}
}

// RenderEditarSocio renders the edit beneficiary form template.
// Route: GET /api/socios/:dni/editar
func RenderEditarSocio(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("<div class='text-red-500'>Socio no encontrado</div>")
		}

		// Buscar sugerencias automáticas en el padrón electoral basadas en el DNI o nombre/apellido
		sugerenciasPadron := findPadronSuggestions(db, persona, 5)

		if c.Query("row") == "true" {
			return c.Render("components/row_editar", fiber.Map{
				"Persona":           persona,
				"SugerenciasPadron": sugerenciasPadron,
				"Tab":               c.Query("tab"),
			})
		}

		return c.Render("components/formulario_editar", fiber.Map{
			"Persona":           persona,
			"SugerenciasPadron": sugerenciasPadron,
		})
	}
}

// RenderAuditoriaRow renders a single row of the auditoría table.
// Route: GET /api/socios/:dni/row
func RenderAuditoriaRow(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Socio no encontrado")
		}

		// Buscar sugerencias automáticas en el padrón electoral basadas en el DNI o nombre/apellido
		persona.SugerenciasPadron = findPadronSuggestions(db, persona, 5)

		tab := c.Query("tab")
		if tab == "sincontacto" {
			return c.Render("components/row_auditoria_sincontacto", persona)
		} else if tab == "historicos" {
			// Preload deliveries for the incomplete/historical record view
			db.Preload("Entregas.Articulo").First(&persona, "dni = ?", persona.DNI)
			return c.Render("components/row_auditoria_historico", persona)
		} else if tab == "sospechosos" {
			return c.Render("components/row_auditoria", persona)
		}

		return c.Render("components/row_auditoria", persona)
	}
}

// BuscarSocio handles the HTMX post search under POST /api/socios/buscar.
// It supports searching by numeric DNI or name/surname, rendering either the profile card,
// a list of matches, or the registration form.
func BuscarSocio(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		term := strings.TrimSpace(c.FormValue("dni"))

		// Render empty block if search term is too short
		if len(term) < 3 {
			return c.SendString(`<div class="bg-slate-100 border border-dashed border-slate-300 rounded-xl p-12 text-center text-slate-500">
				<p class="text-sm">Ingrese al menos 3 caracteres para buscar...</p>
			</div>`)
		}

		// Check if it is a direct DNI query (numeric or starts with INC)
		isDirectDni := true
		termUpper := strings.ToUpper(term)
		if !strings.HasPrefix(termUpper, "INC") {
			for _, char := range term {
				if (char < '0' || char > '9') && char != '.' && char != ',' && char != ' ' {
					isDirectDni = false
					break
				}
			}
		}

		if isDirectDni {
			cleanedDni := strings.ToUpper(term)
			if !strings.HasPrefix(cleanedDni, "INC") {
				cleanedDni = strings.ReplaceAll(cleanedDni, ".", "")
				cleanedDni = strings.ReplaceAll(cleanedDni, ",", "")
				cleanedDni = strings.ReplaceAll(cleanedDni, " ", "")
			}

			// Allow numeric search but check length if it's a DNI
			if !strings.HasPrefix(cleanedDni, "INC") && len(cleanedDni) < 6 {
				return c.SendString(`<div class="bg-slate-100 border border-dashed border-slate-300 rounded-xl p-12 text-center text-slate-500">
					<p class="text-sm">Ingrese al menos 6 dígitos del DNI para buscar...</p>
				</div>`)
			}

			var persona models.Persona
			err := db.First(&persona, "dni = ?", cleanedDni).Error

			if err == gorm.ErrRecordNotFound {
				// Check in padron_electoral first
				var padron models.PadronElectoral
				errPadron := db.First(&padron, "dni = ?", cleanedDni).Error
				if errPadron == nil {
					return c.Render("components/alta_padron_preview", fiber.Map{
						"DNI":      padron.DNI,
						"Nombre":   padron.Nombre,
						"Apellido": padron.Apellido,
					})
				}

				// Render standard alta form component
				return c.Render("components/formulario_alta", fiber.Map{
					"DNI": cleanedDni,
				})
			} else if err != nil {
				return c.Status(fiber.StatusInternalServerError).SendString("<div class='text-red-500'>Error al buscar socio: " + err.Error() + "</div>")
			}

			return renderFichaSocio(c, db, persona)
		} else {
			// Name search - supports multiple keywords (e.g. "robledo ever")
			var allPersonas []models.Persona
			if err := db.Model(&models.Persona{}).Where("activo = ?", true).Find(&allPersonas).Error; err != nil {
				return c.Status(fiber.StatusInternalServerError).SendString("<div class='text-red-500'>Error en la búsqueda por nombre: " + err.Error() + "</div>")
			}

			var allElectores []models.PadronElectoral
			if err := db.Model(&models.PadronElectoral{}).Find(&allElectores).Error; err != nil {
				// Ignore or log
			}

			words := strings.Fields(term)
			var normWords []string
			for _, w := range words {
				normWords = append(normWords, normalizeStr(w))
			}

			// Filter personas in memory
			var personas []models.Persona
			for _, p := range allPersonas {
				normNombre := normalizeStr(p.Nombre)
				normApellido := normalizeStr(p.Apellido)
				normDni := normalizeStr(p.DNI)
				
				match := true
				for _, w := range normWords {
					if !strings.Contains(normNombre, w) && !strings.Contains(normApellido, w) && !strings.Contains(normDni, w) {
						match = false
						break
					}
				}
				if match {
					personas = append(personas, p)
				}
			}

			// Exclude electores already in personas (by checking both active and inactive personas)
			existingDnis := make(map[string]bool)
			var dbPersonas []models.Persona
			db.Select("dni").Find(&dbPersonas)
			for _, dp := range dbPersonas {
				existingDnis[dp.DNI] = true
			}

			// Filter electores in memory
			var electores []models.PadronElectoral
			for _, e := range allElectores {
				if existingDnis[e.DNI] {
					continue
				}
				normNombre := normalizeStr(e.Nombre)
				normApellido := normalizeStr(e.Apellido)
				normDni := normalizeStr(e.DNI)

				match := true
				for _, w := range normWords {
					if !strings.Contains(normNombre, w) && !strings.Contains(normApellido, w) && !strings.Contains(normDni, w) {
						match = false
						break
					}
				}
				if match {
					electores = append(electores, e)
					if len(electores) >= 15 {
						break
					}
				}
			}

			if len(personas) == 0 && len(electores) == 0 {
				return c.SendString(fmt.Sprintf(`<div class="bg-slate-100 border border-dashed border-slate-300 rounded-xl p-12 text-center text-slate-500">
					<p class="text-sm">No se encontraron beneficiarios ni electores que coincidan con "%s".</p>
				</div>`, term))
			}

			// Always show list of matches so the user can explicitly choose, preventing automatic jumping
			return renderListaResultados(c, personas, electores, term)
		}
	}
}

// renderFichaSocio compiles delivery logs, stock levels, and authorized people to draw the detailed profile.
func renderFichaSocio(c *fiber.Ctx, db *gorm.DB, persona models.Persona) error {
	var articulos []models.Articulo
	db.Where("categoria != ?", "TEST").Order("nombre ASC").Find(&articulos)

	var entregas []models.Entrega
	db.Preload("Articulo").Where("persona_dni = ?", persona.DNI).Order("fecha_entrega DESC").Find(&entregas)

	var autorizaciones []models.Autorizacion
	db.Where("titular_dni = ?", persona.DNI).Order("created_at DESC").Find(&autorizaciones)

	// Automatically include other family members of the group as authorized pickups
	if persona.GrupoFamiliarID != nil {
		var familyMembers []models.Persona
		db.Where("grupo_familiar_id = ? AND dni != ?", *persona.GrupoFamiliarID, persona.DNI).Find(&familyMembers)
		for _, fm := range familyMembers {
			autorizaciones = append(autorizaciones, models.Autorizacion{
				TitularDNI:         persona.DNI,
				AutorizadoDNI:      fm.DNI,
				AutorizadoNombre:   fmt.Sprintf("%s %s", fm.Nombre, fm.Apellido),
				ParentescoRelacion: fmt.Sprintf("Familia: %s", models.ParentescoLabel(fm.Parentesco)),
			})
		}
	}

	// Build a custom view list to determine if authorized persons are linked to padron or DB
	type AutorizadoView struct {
		ID                 uint
		AutorizadoNombre   string
		AutorizadoDNI      string
		ParentescoRelacion string
		EsMiembroFamilia   bool
		ExisteEnBD         bool
		EsProvisional      bool
		SugerenciasPadron  []models.PadronElectoral
	}

	var autorizadosView []AutorizadoView
	for _, aut := range autorizaciones {
		esProvisional := strings.HasPrefix(aut.AutorizadoDNI, "AUTINC") || strings.HasPrefix(aut.AutorizadoDNI, "INC")
		
		var personDB models.Persona
		existeEnBD := false
		if !esProvisional {
			errP := db.First(&personDB, "dni = ?", aut.AutorizadoDNI).Error
			existeEnBD = (errP == nil)
		}

		var sugs []models.PadronElectoral
		// If provisional or not linked to padron yet, look up in padron_electoral by name/lastname
		if esProvisional || !existeEnBD {
			pQuery := db.Model(&models.PadronElectoral{})
			words := strings.Fields(aut.AutorizadoNombre)
			hasWord := false
			for _, w := range words {
				if len(w) > 2 {
					likeWord := "%" + w + "%"
					pQuery = pQuery.Where("nombre LIKE ? OR apellido LIKE ?", likeWord, likeWord)
					hasWord = true
				}
			}
			if hasWord {
				_ = pQuery.Limit(2).Find(&sugs).Error
			}
		}

		autorizadosView = append(autorizadosView, AutorizadoView{
			ID:                 aut.ID,
			AutorizadoNombre:   aut.AutorizadoNombre,
			AutorizadoDNI:      aut.AutorizadoDNI,
			ParentescoRelacion: aut.ParentescoRelacion,
			EsMiembroFamilia:   strings.HasPrefix(aut.ParentescoRelacion, "Familia:"),
			ExisteEnBD:         existeEnBD,
			EsProvisional:      esProvisional,
			SugerenciasPadron:  sugs,
		})
	}

	var fichasGenero []models.FichaGenero
	db.Where("persona_dni = ?", persona.DNI).Limit(1).Find(&fichasGenero)
	hasFichaGenero := len(fichasGenero) > 0
	var fichaGenero models.FichaGenero
	if hasFichaGenero {
		fichaGenero = fichasGenero[0]
	}

	calidadLabel := string(persona.CalidadPersona)
	if label, ok := calidadLabels[persona.CalidadPersona]; ok {
		calidadLabel = label
	}
	if calidadLabel == "" {
		calidadLabel = "Sin clasificar"
	}

	badgeColor := "#6b7280"
	if strings.HasPrefix(string(persona.CalidadPersona), "CRITICA_") {
		badgeColor = "#dc2626"
	} else if persona.CalidadPersona == models.CalidadSituacionMedia {
		badgeColor = "#f59e0b"
	} else if persona.CalidadPersona == models.CalidadNoRequiere {
		badgeColor = "#16a34a"
	}

	// Group deliveries by timestamp & operator
	type GroupedItem struct {
		FechaStr    string
		Articulos   []string
		Categorias  []string
		Cantidad    int
		Transaccion string
		RetiradoPor string
		Operador    string
		IDs         string
	}

	var grouped []GroupedItem
	type groupKey struct {
		Timestamp int64
		Retirado  string
	}

	groups := make(map[groupKey][]models.Entrega)
	var keysOrdered []groupKey

	for _, e := range entregas {
		key := groupKey{
			Timestamp: e.FechaEntrega.Unix(),
			Retirado:  e.RetiradoPor,
		}
		if _, ok := groups[key]; !ok {
			keysOrdered = append(keysOrdered, key)
		}
		groups[key] = append(groups[key], e)
	}

	for _, key := range keysOrdered {
		groupEntregas := groups[key]
		
		var itemsText []string
		var cats []string
		var ids []string
		totalCant := 0
		var totalAbonado, totalSubsidio float64
		hasSubsidio := false

		for _, e := range groupEntregas {
			itemsText = append(itemsText, fmt.Sprintf("%s (x%d)", e.Articulo.Nombre, e.Cantidad))
			
			// Deduplicate categories
			catFound := false
			for _, cat := range cats {
				if cat == e.Articulo.Categoria {
					catFound = true
					break
				}
			}
			if !catFound {
				cats = append(cats, e.Articulo.Categoria)
			}
			
			ids = append(ids, strconv.FormatUint(uint64(e.ID), 10))
			totalCant += e.Cantidad
			totalAbonado += e.MontoAbonado
			totalSubsidio += e.MontoSubsidio
			if e.MontoAbonado > 0 || e.MontoSubsidio > 0 {
				hasSubsidio = true
			}
		}

		transaccionStr := "—"
		if hasSubsidio {
			transaccionStr = fmt.Sprintf("$%.2f / $%.2f", totalAbonado, totalSubsidio)
		}

		first := groupEntregas[0]
		fechaStr := first.FechaEntrega.Format("02/01/2006 15:04")
		if first.Operador == "Importador Lote" {
			fechaStr = first.FechaEntrega.Format("02/01/2006") + " (entre las 07:00am a 13:00pm)"
		}

		grouped = append(grouped, GroupedItem{
			FechaStr:    fechaStr,
			Articulos:   itemsText,
			Categorias:  cats,
			Cantidad:    totalCant,
			Transaccion: transaccionStr,
			RetiradoPor: first.RetiradoPor,
			Operador:    first.Operador,
			IDs:         strings.Join(ids, ","),
		})
	}

	// Limit to latest 10 grouped transactions for preview layout
	if len(grouped) > 10 {
		grouped = grouped[:10]
	}

	area := getAreaFromContext(c)

	var citaciones []models.Citacion
	db.Where("persona_dni = ?", persona.DNI).Order("fecha_hora DESC").Find(&citaciones)

	// Check for address-based family group matches (Usted convive con...)
	var coincidenciaGrupoID uint
	var coincidenciaIntegrantes string
	var coincidenciaDireccion string
	if persona.GrupoFamiliarID == nil && strings.TrimSpace(persona.Direccion) != "" {
		normAddr := NormalizarDireccion(persona.Direccion)
		
		// First try matching other personas with matching normalized address
		var candidates []models.Persona
		db.Where("grupo_familiar_id IS NOT NULL AND dni != ?", persona.DNI).Find(&candidates)
		for _, cand := range candidates {
			if NormalizarDireccion(cand.Direccion) == normAddr {
				coincidenciaGrupoID = *cand.GrupoFamiliarID
				coincidenciaDireccion = cand.Direccion
				break
			}
		}

		// Alternatively, if no match yet, match a GrupoFamiliar directly
		if coincidenciaGrupoID == 0 {
			var groups []models.GrupoFamiliar
			db.Find(&groups)
			for _, g := range groups {
				if NormalizarDireccion(g.Direccion) == normAddr {
					coincidenciaGrupoID = g.ID
					coincidenciaDireccion = g.Direccion
					break
				}
			}
		}

		if coincidenciaGrupoID > 0 {
			// Get other members of that family group to list their names
			var groupMembers []models.Persona
			db.Where("grupo_familiar_id = ?", coincidenciaGrupoID).Find(&groupMembers)
			var names []string
			for _, m := range groupMembers {
				names = append(names, fmt.Sprintf("%s %s", m.Nombre, m.Apellido))
			}
			if len(names) > 0 {
				coincidenciaIntegrantes = strings.Join(names, ", ")
			} else {
				coincidenciaIntegrantes = "Sin integrantes aún"
			}
		}
	}

	// Check for duplicate bolson alert (cross-reference family group)
	var alertaBolson string
	if persona.GrupoFamiliarID != nil {
		now := time.Now()
		startOfMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		var count int64
		db.Model(&models.Entrega{}).
			Joins("JOIN personas ON personas.dni = entregas.persona_dni").
			Where("personas.grupo_familiar_id = ? AND entregas.fecha_entrega >= ? AND entregas.persona_dni != ?",
				*persona.GrupoFamiliarID, startOfMonth, persona.DNI).
			Count(&count)

		if count > 0 {
			var entregas []models.Entrega
			db.Preload("Persona").Preload("Articulo").
				Joins("JOIN personas ON personas.dni = entregas.persona_dni").
				Where("personas.grupo_familiar_id = ? AND entregas.fecha_entrega >= ? AND entregas.persona_dni != ?",
					*persona.GrupoFamiliarID, startOfMonth, persona.DNI).
				Find(&entregas)

			var detalles strings.Builder
			for _, e := range entregas {
				detalles.WriteString(fmt.Sprintf("<div class='text-xs'>• %s %s retiró %s el %s</div>",
					e.Persona.Nombre, e.Persona.Apellido, e.Articulo.Nombre, e.FechaEntrega.Format("02/01/2006")))
			}

			alertaBolson = fmt.Sprintf(`<div class="bg-amber-50 border-2 border-amber-300 text-amber-900 p-4 rounded-xl text-sm mb-4 space-y-2">
				<div class="flex items-center space-x-2 font-bold">
					<svg class="h-5 w-5 text-amber-600" fill="none" viewBox="0 0 24 24" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z" /></svg>
					<span>⚠️ ATENCIÓN: Otro integrante del grupo familiar ya retiró este mes</span>
				</div>
				%s
				<p class="text-[11px] text-amber-700 italic">Nota: Las entregas no están bloqueadas. Puede registrar la entrega de todas formas si es necesario.</p>
			</div>`, detalles.String())
		}
	}

	var otroHabilitado *models.Persona
	var jefeFamilia *models.Persona
	var gf *models.GrupoFamiliar
	var habilitadosGrupo []models.Persona
	var countHabilitados int

	if persona.GrupoFamiliarID != nil {
		db.Where("grupo_familiar_id = ? AND habilitado_asistencia = ?", *persona.GrupoFamiliarID, true).Find(&habilitadosGrupo)
		countHabilitados = len(habilitadosGrupo)

		var oHab models.Persona
		errOH := db.Where("grupo_familiar_id = ? AND habilitado_asistencia = ? AND dni != ?", *persona.GrupoFamiliarID, true, persona.DNI).First(&oHab).Error
		if errOH == nil {
			otroHabilitado = &oHab
		}

		var jFam models.Persona
		errJF := db.Where("grupo_familiar_id = ? AND parentesco LIKE ?", *persona.GrupoFamiliarID, "JEFE_HOGAR%").First(&jFam).Error
		if errJF == nil {
			jefeFamilia = &jFam
		} else {
			db.Where("grupo_familiar_id = ?", *persona.GrupoFamiliarID).Order("dni ASC").First(&jFam)
			jefeFamilia = &jFam
		}

		var group models.GrupoFamiliar
		errG := db.First(&group, *persona.GrupoFamiliarID).Error
		if errG == nil {
			gf = &group
		}
	}

	docs := documentosVisiblesPara(c, db, persona.DNI)

	return c.Render("components/ficha_socio", fiber.Map{
		"Persona":                 persona,
		"Articulos":               articulos,
		"GroupedEntregas":         grouped,
		"Autorizaciones":          autorizadosView,
		"CalidadLabel":            calidadLabel,
		"BadgeColor":              badgeColor,
		"TelefonoFormateado":      FormatPhoneForWhatsApp(persona.Telefono),
		"HasFichaGenero":          hasFichaGenero,
		"FichaGenero":             fichaGenero,
		"Area":                    area,
		"Citaciones":              citaciones,
		"AlertaBolson":            htmlTemplate.HTML(alertaBolson),
		"CoincidenciaGrupoID":     coincidenciaGrupoID,
		"CoincidenciaIntegrantes": coincidenciaIntegrantes,
		"CoincidenciaDireccion":   coincidenciaDireccion,
		"OtroHabilitado":          otroHabilitado,
		"JefeFamilia":             jefeFamilia,
		"GrupoFamiliar":           gf,
		"HabilitadosGrupo":        habilitadosGrupo,
		"CountHabilitados":        countHabilitados,
		"Documentos":              buildDocumentosView(docs),
	})
}

// renderListaResultados prints a clean selection list for multi-match queries.
func renderListaResultados(c *fiber.Ctx, personas []models.Persona, electores []models.PadronElectoral, term string) error {
	var b strings.Builder
	totalFound := len(personas) + len(electores)
	b.WriteString(fmt.Sprintf(`<div class="bg-white rounded-xl shadow-sm border border-slate-200 p-6 space-y-4">
		<div class="border-b border-slate-100 pb-3 flex justify-between items-center">
			<h4 class="text-md font-bold text-slate-800">Resultados de búsqueda para "%s"</h4>
			<span class="px-2.5 py-0.5 text-xs bg-primary-50 text-primary-700 rounded-full font-bold">%d encontrados</span>
		</div>
		<div class="space-y-4 max-h-[500px] overflow-y-auto pr-1">`, term, totalFound))

	if len(personas) > 0 {
		b.WriteString(`<div class="space-y-2">
			<h5 class="text-xs font-bold text-slate-400 uppercase tracking-wider mb-2">Beneficiarios Registrados</h5>`)
		for _, p := range personas {
			label := string(p.CalidadPersona)
			if l, ok := calidadLabels[p.CalidadPersona]; ok {
				label = l
			}
			if label == "" {
				label = "Sin clasificar"
			}
			badgeClass := "bg-slate-100 text-slate-800"
			if strings.HasPrefix(string(p.CalidadPersona), "CRITICA_") {
				badgeClass = "bg-red-100 text-red-800 font-semibold"
			} else if p.CalidadPersona == models.CalidadSituacionMedia {
				badgeClass = "bg-amber-100 text-amber-800 font-semibold"
			} else if p.CalidadPersona == models.CalidadNoRequiere {
				badgeClass = "bg-green-100 text-green-800 font-semibold"
			}

			habilitadoBadge := ""
			if !p.HabilitadoAsistencia {
				habilitadoBadge = ` <span class="ml-2 text-[10px] font-bold text-red-650 bg-red-50 border border-red-200 px-2 py-0.5 rounded-md inline-block align-middle">No habilitado (entrar para habilitar)</span>`
			}

			b.WriteString(fmt.Sprintf(`
			<div class="flex items-center justify-between p-3.5 bg-slate-50 hover:bg-slate-100/80 rounded-lg border border-slate-100 transition-colors duration-150 cursor-pointer"
				 hx-post="/api/socios/buscar"
				 hx-vals='{"dni": "%s"}'
				 hx-target="#panel-resultado"
				 hx-indicator="#buscando-spinner"
				 onclick="document.getElementById('main-content').scrollTo({ top: 0, behavior: 'smooth' });">
				<div>
					<div class="font-bold text-slate-900 text-base">%s, %s%s</div>
					<div class="text-xs text-slate-500 font-mono mt-0.5">DNI: %s</div>
				</div>
				<div class="flex items-center space-x-3">
					<span class="px-2.5 py-1 rounded text-xs %s">%s</span>
					<svg class="h-5 w-5 text-slate-400" fill="none" viewBox="0 0 24 24" stroke="currentColor">
						<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 5l7 7-7 7" />
					</svg>
				</div>
			</div>`, p.DNI, p.Apellido, p.Nombre, habilitadoBadge, p.DNI, badgeClass, label))
		}
		b.WriteString(`</div>`)
	}

	if len(electores) > 0 {
		b.WriteString(`<div class="space-y-2 pt-2 border-t border-slate-100">
			<h5 class="text-xs font-bold text-blue-500 uppercase tracking-wider mb-2">Localizados en Padrón Electoral (No Habilitados)</h5>`)
		for _, e := range electores {
			b.WriteString(fmt.Sprintf(`
			<div class="flex items-center justify-between p-3.5 bg-blue-50/20 hover:bg-blue-50/40 rounded-lg border border-blue-100 transition-colors duration-150 cursor-pointer"
				 hx-post="/api/socios/buscar"
				 hx-vals='{"dni": "%s"}'
				 hx-target="#panel-resultado"
				 hx-indicator="#buscando-spinner"
				 onclick="document.getElementById('main-content').scrollTo({ top: 0, behavior: 'smooth' });">
				<div>
					<div class="font-bold text-slate-900 text-base">%s, %s <span class="ml-2 text-[10px] font-bold text-blue-650 bg-blue-50 border border-blue-200 px-2 py-0.5 rounded-md inline-block align-middle">✓ Padrón Electoral</span></div>
					<div class="text-xs text-slate-500 font-mono mt-0.5">DNI: %s</div>
				</div>
				<div class="flex items-center space-x-3" onclick="event.stopPropagation();">
					<button hx-post="/api/v1/personas/desde-padron"
							hx-vals='{"dni": "%s"}'
							hx-target="#panel-resultado"
							class="px-3.5 py-1.5 rounded-lg text-xs font-bold text-white bg-blue-600 hover:bg-blue-700 shadow-sm transition-colors duration-150">
						Dar de Alta
					</button>
					<svg class="h-5 w-5 text-slate-400" fill="none" viewBox="0 0 24 24" stroke="currentColor">
						<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 5l7 7-7 7" />
					</svg>
				</div>
			</div>`, e.DNI, e.Apellido, e.Nombre, e.DNI, e.DNI))
		}
		b.WriteString(`</div>`)
	}

	b.WriteString(`</div></div>`)
	c.Set("Content-Type", "text/html; charset=utf-8")
	return c.SendString(b.String())
}
