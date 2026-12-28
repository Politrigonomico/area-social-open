package handlers

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// dniRegex validates that a DNI contains only digits.
var dniRegex = regexp.MustCompile(`^\d+$`)

// emailRegex valida un formato básico de email (usuario@dominio.tld).
var emailRegex = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// normalizarTelefono limpia un teléfono dejando sólo dígitos y un + inicial
// (quita espacios, guiones, paréntesis y puntos).
func normalizarTelefono(raw string) string {
	raw = strings.TrimSpace(raw)
	var b strings.Builder
	for i, r := range raw {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if r == '+' && i == 0 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// GetPersonas returns all personas with optional filtering by estado,
// calidad_persona, and free-text search across nombre, apellido, and DNI.
func GetPersonas(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		query := db.Model(&models.Persona{})

		// Filtro por estado (Completo / Incompleto)
		if estado := c.Query("estado"); estado != "" {
			query = query.Where("estado = ?", estado)
		}

		// Filtro por calidad de persona (vulnerabilidad)
		if calidad := c.Query("calidad_persona"); calidad != "" {
			query = query.Where("calidad_persona = ?", calidad)
		}

		// Búsqueda libre por nombre, apellido o DNI
		if buscar := c.Query("buscar"); buscar != "" {
			like := "%" + buscar + "%"
			query = query.Where(
				"nombre ILIKE ? OR apellido ILIKE ? OR dni ILIKE ?",
				like, like, like,
			)
		}

		var personas []models.Persona
		if err := query.Order("apellido ASC, nombre ASC").Find(&personas).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al obtener personas: " + err.Error(),
			})
		}

		return c.JSON(APIResponse{
			Success: true,
			Data:    personas,
		})
	}
}

// GetPersona returns a single persona identified by DNI.
func GetPersona(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return c.Status(fiber.StatusNotFound).JSON(APIResponse{
					Success: false,
					Message: "Persona no encontrada",
				})
			}
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al buscar persona: " + err.Error(),
			})
		}

		return c.JSON(APIResponse{
			Success: true,
			Data:    persona,
		})
	}
}

// CreatePersona creates a new persona. DNI must be non-empty and numeric.
// If CalidadPersona is provided it must be one of the allowed enum values.
// Returns 409 if a persona with the same DNI already exists.
func CreatePersona(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var persona models.Persona
		if err := c.BodyParser(&persona); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "Cuerpo de la solicitud inválido: " + err.Error(),
			})
		}

		// Validar que el DNI no esté vacío
		if persona.DNI == "" {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "El DNI es obligatorio",
			})
		}

		// Validar que el DNI contenga solo dígitos
		if !dniRegex.MatchString(persona.DNI) {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "El DNI debe contener solo dígitos",
			})
		}

		// Validar CalidadPersona si fue proporcionada
		if persona.CalidadPersona != "" {
			if !models.CalidadesValidas[persona.CalidadPersona] {
				return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
					Success: false,
					Message: "CalidadPersona inválida. Valores permitidos: CRITICA_POBREZA, CRITICA_LABORAL, CRITICA_CATASTROFE, CRITICA_VIOLENCIA, CRITICA_NINEZ, SITUACION_MEDIA, NO_REQUIERE_ASISTENCIA",
				})
			}
		}

		// Verificar duplicado
		redirectArea := c.FormValue("redirect_area")
		var existing models.Persona
		if err := db.First(&existing, "dni = ?", persona.DNI).Error; err == nil {
			if redirectArea != "" {
				// Crear la ficha correspondiente en base al área si no existe
				switch redirectArea {
				case "genero":
					var ficha models.FichaGenero
					if errFicha := db.Where("persona_dni = ?", existing.DNI).First(&ficha).Error; errFicha == gorm.ErrRecordNotFound {
						ficha = models.FichaGenero{
							PersonaDNI:  existing.DNI,
							EstadoCaso:  "Activo",
							NivelRiesgo: "No Definido",
						}
						_ = db.Create(&ficha).Error
					}
				case "ninez":
					var ficha models.FichaNinez
					if errFicha := db.Where("persona_dni = ?", existing.DNI).First(&ficha).Error; errFicha == gorm.ErrRecordNotFound {
						ficha = models.FichaNinez{
							PersonaDNI:     existing.DNI,
							EstadoCaso:     "Activo",
						}
						_ = db.Create(&ficha).Error
					}
				case "discapacidad":
					var ficha models.FichaDiscapacidad
					if errFicha := db.Where("persona_dni = ?", existing.DNI).First(&ficha).Error; errFicha == gorm.ErrRecordNotFound {
						ficha = models.FichaDiscapacidad{
							PersonaDNI: existing.DNI,
							EstadoCaso: "Activo",
						}
						_ = db.Create(&ficha).Error
					}
				case "especial":
					var ficha models.FichaEspecial
					if errFicha := db.Where("persona_dni = ?", existing.DNI).First(&ficha).Error; errFicha == gorm.ErrRecordNotFound {
						ficha = models.FichaEspecial{
							PersonaDNI: existing.DNI,
							EstadoCaso: "Activo",
						}
						_ = db.Create(&ficha).Error
					}
				}

				// Retornar script de alerta y redirección
				c.Set("Content-Type", "text/html; charset=utf-8")
				return c.SendString(fmt.Sprintf(`
					<script>
						alert("Ya se encuentra en la base de datos. Se creará la ficha.");
						window.location.href = "/%s/ficha/%s";
					</script>
				`, redirectArea, existing.DNI))
			}

			return c.Status(fiber.StatusConflict).JSON(APIResponse{
				Success: false,
				Message: "Ya existe una persona con el DNI " + persona.DNI,
			})
		}

		// If created from Asistencia Directa (or no redirect area), enable by default
		area := c.Cookies("social_area")
		if redirectArea == "" && (area == "asistencia" || area == "" || area == "admin") {
			persona.HabilitadoAsistencia = true
			persona.Activo = true
			persona.HabilitadoPor = "Asistencia Directa"
			persona.MotivoHabilitacion = "Habilitado automáticamente al ser creado desde el módulo de Asistencia Directa"
		}

		if err := db.Create(&persona).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al crear persona: " + err.Error(),
			})
		}

		// Auto-merge temporary INC records with the exact same name
		var tempPersonas []models.Persona
		if err := db.Where("LOWER(nombre) = ? AND LOWER(apellido) = ? AND dni LIKE ?", 
			strings.ToLower(strings.TrimSpace(persona.Nombre)), 
			strings.ToLower(strings.TrimSpace(persona.Apellido)), 
			"INC%").Find(&tempPersonas).Error; err == nil {
			for _, temp := range tempPersonas {
				_ = db.Transaction(func(tx *gorm.DB) error {
					// 1. Move deliveries to new DNI
					tx.Model(&models.Entrega{}).Where("persona_dni = ?", temp.DNI).Update("persona_dni", persona.DNI)
					// 2. Move authorizations to new DNI
					tx.Model(&models.Autorizacion{}).Where("titular_dni = ?", temp.DNI).Update("titular_dni", persona.DNI)
					// 3. Delete old temporary persona record
					tx.Delete(&temp)
					return nil
				})
			}
		}

		// If HTMX requested this, re-render the card panel directly
		if c.Get("HX-Request") != "" {
			triggerRefreshRecentes(c)
			return renderFichaSocio(c, db, persona)
		}

		// Standard HTML form post redirection fallback
		if c.Get("Content-Type") == "application/x-www-form-urlencoded" || strings.Contains(c.Get("Content-Type"), "form") {
			if redirectArea != "" {
				return c.Redirect("/" + redirectArea + "/ficha/" + persona.DNI)
			}
			return c.Redirect("/asistencia/inicio")
		}

		return c.Status(fiber.StatusCreated).JSON(APIResponse{
			Success: true,
			Message: "Persona creada correctamente",
			Data:    persona,
		})
	}
}

// UpdatePersona updates allowed fields for a persona identified by its DNI
// path param. Supports partial updates for: nombre, apellido, telefono,
// direccion, email, estado, calidad_persona, observaciones, and
// observaciones_tecnicas.
func UpdatePersona(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return c.Status(fiber.StatusNotFound).JSON(APIResponse{
					Success: false,
					Message: "Persona no encontrada",
				})
			}
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al buscar persona: " + err.Error(),
			})
		}

		var body struct {
			DNI                   *string                `json:"dni" form:"dni"`
			Nombre                *string                `json:"nombre" form:"nombre"`
			Apellido              *string                `json:"apellido" form:"apellido"`
			Telefono              *string                `json:"telefono" form:"telefono"`
			Direccion             *string                `json:"direccion" form:"direccion"`
			Barrio                *string                `json:"barrio" form:"barrio"`
			Email                 *string                `json:"email" form:"email"`
			Estado                *models.EstadoPersona  `json:"estado" form:"estado"`
			CalidadPersona        *models.CalidadPersona `json:"calidad_persona" form:"calidad_persona"`
			Observaciones         *string                `json:"observaciones" form:"observaciones"`
			ObservacionesTecnicas *string                `json:"observaciones_tecnicas" form:"observaciones_tecnicas"`
			FotoDNI               *string                `json:"foto_dni" form:"foto_dni"`
			FotoDNIDorso          *string                `json:"foto_dni_dorso" form:"foto_dni_dorso"`
		}
		if err := c.BodyParser(&body); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "Cuerpo de la solicitud inválido: " + err.Error(),
			})
		}

		// Validar CalidadPersona si fue proporcionada
		if body.CalidadPersona != nil && *body.CalidadPersona != "" {
			if !models.CalidadesValidas[*body.CalidadPersona] {
				return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
					Success: false,
					Message: "CalidadPersona inválida. Valores permitidos: CRITICA_POBREZA, CRITICA_LABORAL, CRITICA_CATASTROFE, CRITICA_VIOLENCIA, CRITICA_NINEZ, SITUACION_MEDIA, NO_REQUIERE_ASISTENCIA",
				})
			}
		}

		// DNI change detection
		var newDNI string
		if body.DNI != nil && *body.DNI != "" && *body.DNI != dni {
			newDNI = strings.TrimSpace(*body.DNI)
			// Validate new DNI contains only digits
			if !dniRegex.MatchString(newDNI) {
				return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
					Success: false,
					Message: "El DNI corregido debe contener solo dígitos",
				})
			}
			// Check if new DNI already exists to prevent duplicate overwrite
			var dup models.Persona
			if err := db.First(&dup, "dni = ?", newDNI).Error; err == nil {
				// If current persona is temporary (starts with INC or is Incompleto), merge records!
				if strings.HasPrefix(persona.DNI, "INC") || persona.Estado == models.EstadoIncompleto {
					err := db.Transaction(func(tx *gorm.DB) error {
						// 1. Move deliveries to existing DNI
						if err := tx.Model(&models.Entrega{}).Where("persona_dni = ?", persona.DNI).Update("persona_dni", newDNI).Error; err != nil {
							return err
						}
						// 2. Move authorizations to existing DNI
						if err := tx.Model(&models.Autorizacion{}).Where("titular_dni = ?", persona.DNI).Update("titular_dni", newDNI).Error; err != nil {
							return err
						}
						// 3. Delete old temporary persona record
						if err := tx.Delete(&persona).Error; err != nil {
							return err
						}
						return nil
					})
					if err != nil {
						return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
							Success: false,
							Message: "Error al fusionar datos históricos: " + err.Error(),
						})
					}

					triggerRefreshRecentes(c)
					if c.Get("HX-Request") != "" {
						if c.Query("row") == "true" {
							return c.SendString("<td colspan='6' class='px-4 py-3 text-center text-green-600 bg-green-50 font-semibold'>✓ Registro histórico fusionado con éxito en el DNI " + newDNI + "</td>")
						}
					var merged models.Persona
						db.First(&merged, "dni = ?", newDNI)
						return renderFichaSocio(c, db, merged)
					}
					return c.JSON(APIResponse{
						Success: true,
						Message: "Datos históricos fusionados con el DNI existente " + newDNI,
					})
				}

				return c.Status(fiber.StatusConflict).JSON(APIResponse{
					Success: false,
					Message: "Ya existe un beneficiario con el DNI " + newDNI,
				})
			}
		}

		// Only update the allowed fields that were provided.
		updates := map[string]interface{}{}
		if body.Nombre != nil {
			updates["nombre"] = strings.TrimSpace(*body.Nombre)
		}
		if body.Apellido != nil {
			updates["apellido"] = strings.TrimSpace(*body.Apellido)
		}
		if body.Telefono != nil {
			updates["telefono"] = normalizarTelefono(*body.Telefono)
		}
		if body.Direccion != nil {
			updates["direccion"] = strings.TrimSpace(*body.Direccion)
		}
		if body.Barrio != nil {
			updates["barrio"] = strings.TrimSpace(*body.Barrio)
		}
		if body.Email != nil {
			email := strings.TrimSpace(strings.ToLower(*body.Email))
			if email != "" && !emailRegex.MatchString(email) {
				return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
					Success: false,
					Message: "El email ingresado no tiene un formato válido",
				})
			}
			updates["email"] = email
		}
		if body.Estado != nil {
			updates["estado"] = *body.Estado
		}
		if body.CalidadPersona != nil {
			updates["calidad_persona"] = *body.CalidadPersona
		}
		if body.Observaciones != nil {
			updates["observaciones"] = *body.Observaciones
		}
		if body.ObservacionesTecnicas != nil {
			updates["observaciones_tecnicas"] = *body.ObservacionesTecnicas
		}
		if body.FotoDNI != nil {
			updates["foto_dni"] = *body.FotoDNI
		}
		if body.FotoDNIDorso != nil {
			updates["foto_dni_dorso"] = *body.FotoDNIDorso
		}

		if len(updates) == 0 && newDNI == "" {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "No se proporcionaron campos para actualizar",
			})
		}

		err := db.Transaction(func(tx *gorm.DB) error {
			if newDNI != "" {
				// 1. Cascade update deliveries
				if err := tx.Model(&models.Entrega{}).Where("persona_dni = ?", dni).Update("persona_dni", newDNI).Error; err != nil {
					return err
				}
				// 2. Cascade update authorizations
				if err := tx.Model(&models.Autorizacion{}).Where("titular_dni = ?", dni).Update("titular_dni", newDNI).Error; err != nil {
					return err
				}
				// 3. Update the DNI value in the Persona table
				if err := tx.Exec("UPDATE personas SET dni = ? WHERE dni = ?", newDNI, dni).Error; err != nil {
					return err
				}
				dni = newDNI
			}

			if len(updates) > 0 {
				if err := tx.Model(&models.Persona{}).Where("dni = ?", dni).Updates(updates).Error; err != nil {
					return err
				}
			}
			return nil
		})

		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al actualizar los datos del beneficiario: " + err.Error(),
			})
		}

		// Reload to return fresh data
		db.First(&persona, "dni = ?", dni)

		// HTMX inline updates rendering support
		if c.Get("HX-Request") != "" {
			if c.Query("row") == "true" {
				triggerRefreshRecentes(c)
				
				// Search suggestions
				var sugs []models.PadronElectoral
				pQuery := db.Model(&models.PadronElectoral{})
				words := strings.Fields(persona.Nombre + " " + persona.Apellido)
				for _, w := range words {
					if len(w) > 2 {
						pQuery = pQuery.Where("nombre LIKE ? OR apellido LIKE ?", "%"+w+"%", "%"+w+"%")
					}
				}
				var temp []models.PadronElectoral
				if errS := pQuery.Limit(5).Find(&temp).Error; errS == nil {
					for _, e := range temp {
						if e.DNI != persona.DNI {
							sugs = append(sugs, e)
						}
					}
					persona.SugerenciasPadron = sugs
				}

				tab := c.Query("tab")
				if tab == "sincontacto" {
					return c.Render("components/row_auditoria_sincontacto", persona)
				} else if tab == "historicos" {
					db.Preload("Entregas.Articulo").First(&persona, "dni = ?", persona.DNI)
					return c.Render("components/row_auditoria_historico", persona)
				} else if tab == "sospechosos" {
					return c.Render("components/row_auditoria", persona)
				}
				return c.Render("components/row_auditoria", persona)
			}
			triggerRefreshRecentes(c)
			return renderFichaSocio(c, db, persona)
		}

		return c.JSON(APIResponse{
			Success: true,
			Message: "Persona actualizada correctamente",
			Data:    persona,
		})
	}
}

// DeletePersona soft-deletes a persona by DNI.
// Route: DELETE /api/socios/:dni
func DeletePersona(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return c.Status(fiber.StatusNotFound).JSON(APIResponse{
					Success: false,
					Message: "Persona no encontrada",
				})
			}
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al buscar persona: " + err.Error(),
			})
		}

		// Perform soft delete on the persona (GORM does this automatically when model has DeletedAt)
		if err := db.Delete(&persona).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al dar de baja al beneficiario: " + err.Error(),
			})
		}

		if c.Get("HX-Request") != "" {
			triggerRefreshRecentes(c)
			if c.Query("row") == "true" {
				return c.SendString("")
			}
			return c.SendString(`<div class="bg-red-50 border border-dashed border-red-200 rounded-xl p-12 text-center text-red-500">
				<svg class="mx-auto h-12 w-12 text-red-400" fill="none" viewBox="0 0 24 24" stroke="currentColor">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16" />
				</svg>
				<h3 class="mt-2 text-sm font-medium text-red-900">Beneficiario Eliminado</h3>
				<p class="mt-1 text-xs text-red-500">La ficha y los datos de contacto han sido dados de baja de la oficina comunitaria.</p>
			</div>`)
		}

		return c.JSON(APIResponse{
			Success: true,
			Message: "Persona eliminada correctamente",
		})
	}
}

// ToggleActivoPersona toggles the Activo state of a persona.
// Route: POST /api/socios/:dni/toggle-activo
func ToggleActivoPersona(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return c.Status(fiber.StatusNotFound).JSON(APIResponse{
					Success: false,
					Message: "Persona no encontrada",
				})
			}
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al buscar persona: " + err.Error(),
			})
		}

		// Toggle state
		persona.Activo = !persona.Activo
		if err := db.Model(&persona).Update("activo", persona.Activo).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al actualizar estado del beneficiario: " + err.Error(),
			})
		}

		// Return updated details card view if HTMX request
		if c.Get("HX-Request") != "" {
			triggerRefreshRecentes(c)
			return renderFichaSocio(c, db, persona)
		}

		return c.JSON(APIResponse{
			Success: true,
			Message: "Estado actualizado correctamente",
			Data:    persona,
		})
	}
}

// HabilitarPersonaAsistencia enables a persona to receive direct food/supply assistance.
// It also posts an automated message in the shared communication board.
// Route: POST /api/v1/personas/:dni/habilitar
func HabilitarPersonaAsistencia(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")
		motivo := strings.TrimSpace(c.FormValue("motivo"))
		if motivo == "" {
			return c.Status(fiber.StatusBadRequest).SendString("<div class='text-red-500 text-xs font-bold'>El motivo es obligatorio.</div>")
		}

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("<div class='text-red-500 text-xs font-bold'>Socio no encontrado.</div>")
		}

		// Verify if another member in the same family group is already enabled
		if persona.GrupoFamiliarID != nil && c.FormValue("bypass_grupo") != "1" {
			var alreadyEnabled models.Persona
			if err := db.Where("grupo_familiar_id = ? AND habilitado_asistencia = ? AND dni != ?", *persona.GrupoFamiliarID, true, persona.DNI).First(&alreadyEnabled).Error; err == nil {
				return c.Status(fiber.StatusBadRequest).SendString(fmt.Sprintf(
					`<div class="bg-red-50 border border-red-200 text-red-800 p-4 rounded-xl shadow-sm text-xs space-y-1">
						<div class="font-bold flex items-center space-x-1">
							<svg class="h-4 w-4 text-red-600" fill="none" viewBox="0 0 24 24" stroke="currentColor">
								<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2.5" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z" />
							</svg>
							<span>Error de Habilitación</span>
						</div>
						<p>Ya hay un integrante del grupo familiar habilitado para recibir mercadería: <strong>%s %s</strong> (DNI: %s).</p>
					</div>`, alreadyEnabled.Nombre, alreadyEnabled.Apellido, alreadyEnabled.DNI))
			}
		}

		// Detect enabling area/operator using shared helper
		areaName := areaNombre(getAreaFromContext(c))
		if areaName == "" {
			areaName = "Área Técnica"
		}

		// Update persona
		persona.HabilitadoAsistencia = true
		persona.MotivoHabilitacion = motivo
		persona.HabilitadoPor = areaName
		persona.Activo = true
		if err := db.Model(&persona).Updates(map[string]interface{}{
			"habilitado_asistencia": true,
			"motivo_habilitacion":   motivo,
			"habilitado_por":        areaName,
			"activo":                true,
		}).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("<div class='text-red-500 text-xs font-bold'>Error al guardar habilitación: " + err.Error() + "</div>")
		}

		// Send system notification to the shared chat board
		systemMsg := models.MensajeChat{
			Area:      "sistema",
			Remitente: "P.I.G.S.",
			Mensaje:   "El área de " + areaName + " habilitó a " + persona.Nombre + " " + persona.Apellido + " (DNI: " + persona.DNI + ") para recibir mercadería / asistencia directa.\nMotivo: " + motivo,
			CreatedAt: time.Now(),
		}
		_ = db.Create(&systemMsg).Error

		// Return fresh HTMX template view showing the success badge (values are escaped to prevent XSS)
		return c.SendString(`
		<div class="bg-green-50 border border-green-200 text-green-800 p-4 rounded-xl shadow-sm space-y-1">
			<div class="flex items-center space-x-2">
				<svg class="h-5 w-5 text-green-600" fill="none" viewBox="0 0 24 24" stroke="currentColor">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z" />
				</svg>
				<span class="font-bold text-sm">✓ Habilitado para Asistencia Directa</span>
			</div>
			<p class="text-xs"><strong>Motivo:</strong> ` + html.EscapeString(motivo) + `</p>
			<p class="text-[10px] text-slate-400">Habilitado por ` + html.EscapeString(areaName) + ` el ` + time.Now().Format("02/01/2006 15:04") + `</p>
		</div>`)
	}
}

// CheckDNI returns the input field for the beneficiary's name pre-filled if the DNI is found.
// Route: GET /api/personas/check-dni
func CheckDNI(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := strings.TrimSpace(c.Query("dni_beneficiario"))
		if dni == "" {
			return c.SendString(`
				<label class="block text-xs font-bold text-slate-500 uppercase tracking-wider mb-1.5">Nombre Completo</label>
				<input type="text" name="nombre_beneficiario" required placeholder="Ej: Pérez Juan"
				       class="block w-full border border-slate-300 rounded-xl px-4 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-primary-500 focus:border-primary-500 text-slate-800 font-semibold shadow-sm">
			`)
		}

		var persona models.Persona
		err := db.First(&persona, "dni = ?", dni).Error
		if err == nil {
			val := persona.Apellido + ", " + persona.Nombre
			if persona.Nombre == "—" {
				val = persona.Apellido
			}
			return c.SendString(`
				<label class="block text-xs font-bold text-slate-500 uppercase tracking-wider mb-1.5">Nombre Completo</label>
				<input type="text" name="nombre_beneficiario" id="nombre_beneficiario_input" required placeholder="Ej: Pérez Juan"
				       value="` + val + `"
				       hx-get="/api/personas/check-nombre"
				       hx-trigger="keyup changed delay:400ms, change"
				       hx-target="#dni-beneficiario-container"
				       hx-swap="innerHTML"
				       class="block w-full border border-slate-300 rounded-xl px-4 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-primary-500 focus:border-primary-500 text-slate-800 font-semibold shadow-sm">
			`)
		}

		return c.SendString(`
			<label class="block text-xs font-bold text-slate-500 uppercase tracking-wider mb-1.5">Nombre Completo</label>
			<input type="text" name="nombre_beneficiario" id="nombre_beneficiario_input" required placeholder="Ej: Pérez Juan"
			       hx-get="/api/personas/check-nombre"
			       hx-trigger="keyup changed delay:400ms, change"
			       hx-target="#dni-beneficiario-container"
			       hx-swap="innerHTML"
			       class="block w-full border border-slate-300 rounded-xl px-4 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-primary-500 focus:border-primary-500 text-slate-800 font-semibold shadow-sm">
		`)
	}
}

// CheckNombre returns suggestions/DNI prefilled input when looking up by name.
// Route: GET /api/personas/check-nombre
func CheckNombre(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		term := strings.TrimSpace(c.Query("nombre_beneficiario"))
		if term == "" {
			return c.SendString(`
				<label class="block text-xs font-bold text-slate-500 uppercase tracking-wider mb-1.5">DNI de la Persona</label>
				<input type="text" name="dni_beneficiario" required placeholder="Ej: 30123456"
				       hx-get="/api/personas/check-dni"
				       hx-trigger="keyup changed delay:400ms, change"
				       hx-target="#nombre-beneficiario-container"
				       hx-swap="innerHTML"
				       class="block w-full border border-slate-300 rounded-xl px-4 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-primary-500 focus:border-primary-500 text-slate-800 font-semibold shadow-sm">
			`)
		}

		// Search in database by name
		var persona models.Persona
		words := strings.Fields(term)
		query := db.Model(&models.Persona{})
		for _, w := range words {
			likeWord := "%" + w + "%"
			query = query.Where("nombre LIKE ? OR apellido LIKE ?", likeWord, likeWord)
		}

		err := query.First(&persona).Error
		if err == nil {
			return c.SendString(`
				<label class="block text-xs font-bold text-slate-500 uppercase tracking-wider mb-1.5">DNI de la Persona</label>
				<input type="text" name="dni_beneficiario" id="dni_beneficiario_input" required placeholder="Ej: 30123456"
				       value="` + persona.DNI + `"
				       hx-get="/api/personas/check-dni"
				       hx-trigger="keyup changed delay:400ms, change"
				       hx-target="#nombre-beneficiario-container"
				       hx-swap="innerHTML"
				       class="block w-full border border-slate-300 rounded-xl px-4 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-primary-500 focus:border-primary-500 text-slate-800 font-semibold shadow-sm">
			`)
		}

		return c.SendString(`
			<label class="block text-xs font-bold text-slate-500 uppercase tracking-wider mb-1.5">DNI de la Persona</label>
			<input type="text" name="dni_beneficiario" id="dni_beneficiario_input" required placeholder="Ej: 30123456"
			       hx-get="/api/personas/check-dni"
			       hx-trigger="keyup changed delay:400ms, change"
			       hx-target="#nombre-beneficiario-container"
			       hx-swap="innerHTML"
			       class="block w-full border border-slate-300 rounded-xl px-4 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-primary-500 focus:border-primary-500 text-slate-800 font-semibold shadow-sm">
		`)
	}
}

// DeshabilitarPersonaAsistencia disables a persona from receiving direct food/supply assistance.
// Route: POST /api/v1/personas/:dni/deshabilitar
func DeshabilitarPersonaAsistencia(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Persona no encontrada")
		}

		// Detect area/operator using shared helper
		areaName := areaNombre(getAreaFromContext(c))
		if areaName == "" {
			areaName = "Área Técnica"
		}

		persona.HabilitadoAsistencia = false
		persona.MotivoHabilitacion = ""
		persona.HabilitadoPor = ""
		if err := db.Model(&persona).Updates(map[string]interface{}{
			"habilitado_asistencia": false,
			"motivo_habilitacion":   "",
			"habilitado_por":        "",
		}).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al guardar: " + err.Error())
		}

		// Send system notification to the shared chat board
		systemMsg := models.MensajeChat{
			Area:      "sistema",
			Remitente: "P.I.G.S.",
			Mensaje:   "El área de " + areaName + " quitó la habilitación de " + persona.Nombre + " " + persona.Apellido + " (DNI: " + persona.DNI + ") para recibir mercadería / asistencia directa.",
			CreatedAt: time.Now(),
		}
		_ = db.Create(&systemMsg).Error

		// Re-render the beneficiary card (targeted HTMX update, no full-page reload)
		triggerRefreshRecentes(c)
		if c.Get("HX-Request") != "" {
			// The deshabilitar button lives inside ficha_corta, so re-render that component
			db.First(&persona, "dni = ?", persona.DNI)
			return GetFichaCortaHTML(db)(c)
		}
		return c.SendString("Habilitación removida.")
	}
}

// UpdateSocioeconomico updates the socioeconomic fields of a persona.
// Route: POST /api/v1/personas/:dni/socioeconomico
func UpdateSocioeconomico(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")
		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Persona no encontrada")
		}

		nivelInstruccion := strings.TrimSpace(c.FormValue("nivel_instruccion"))
		ocupacion := strings.TrimSpace(c.FormValue("ocupacion"))
		ingresosFormales, _ := strconv.ParseFloat(c.FormValue("ingresos_formales"), 64)
		ingresosInformales, _ := strconv.ParseFloat(c.FormValue("ingresos_informales"), 64)

		if err := db.Model(&persona).Updates(map[string]interface{}{
			"nivel_instruccion":   nivelInstruccion,
			"ocupacion":           ocupacion,
			"ingresos_formales":   ingresosFormales,
			"ingresos_informales": ingresosInformales,
		}).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al guardar: " + err.Error())
		}

		// Log in history of the family group if they have one
		if persona.GrupoFamiliarID != nil {
			userEmail, _ := c.Locals("UserEmail").(string)
			area := getAreaFromContext(c)
			if area == "" {
				area = "admin"
			}
			msg := fmt.Sprintf("Se modificaron los datos socioeconómicos de %s %s.", persona.Nombre, persona.Apellido)
			historial := models.HistorialGF{
				GrupoFamiliarID: *persona.GrupoFamiliarID,
				Area:            area,
				UsuarioEmail:    userEmail,
				Accion:          "MODIFICACION_SOCIOECONOMICA",
				Detalle:         msg,
				CreatedAt:       time.Now(),
			}
			_ = db.Create(&historial).Error
		}

		// Return the updated Ficha Corta HTML fragment
		return GetFichaCortaHTML(db)(c)
	}
}

// CrearPersonaDesdePadron creates a new persona using details from PadronElectoral.
// Route: POST /api/v1/personas/desde-padron
func CrearPersonaDesdePadron(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := strings.TrimSpace(c.FormValue("dni"))
		if dni == "" {
			return c.Status(fiber.StatusBadRequest).SendString("<div class='text-red-500'>El DNI es requerido.</div>")
		}

		var padron models.PadronElectoral
		if err := db.First(&padron, "dni = ?", dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("<div class='text-red-500'>DNI no encontrado en el Padrón Electoral.</div>")
		}

		// Check if already exists in personas
		var existing models.Persona
		if err := db.First(&existing, "dni = ?", dni).Error; err == nil {
			return renderFichaSocio(c, db, existing)
		}

		// Create new Persona record
		persona := models.Persona{
			DNI:                  padron.DNI,
			Nombre:               padron.Nombre,
			Apellido:             padron.Apellido,
			Estado:               models.EstadoCompleto,
			CalidadPersona:       models.CalidadSituacionMedia,
			Activo:               true,
			HabilitadoAsistencia: true,
			HabilitadoPor:        "Asistencia Directa (Padrón)",
			MotivoHabilitacion:   "Habilitado con un clic desde el buscador del Padrón Electoral",
		}

		if err := db.Create(&persona).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("<div class='text-red-500'>Error al dar de alta: " + err.Error() + "</div>")
		}

		// Send system notification
		systemMsg := models.MensajeChat{
			Area:      "sistema",
			Remitente: "P.I.G.S.",
			Mensaje:   fmt.Sprintf("Se dio de alta a %s %s (DNI: %s) desde el Padrón Electoral.", persona.Nombre, persona.Apellido, persona.DNI),
			CreatedAt: time.Now(),
		}
		_ = db.Create(&systemMsg).Error

		triggerRefreshRecentes(c)
		return renderFichaSocio(c, db, persona)
	}
}

// RenderAltaFormularioPrellenado renders the registration form with pre-filled details from PadronElectoral.
// Route: GET /api/socios/alta-formulario-prellenado
func RenderAltaFormularioPrellenado(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Query("dni")
		var padron models.PadronElectoral
		nombre := ""
		apellido := ""
		if err := db.First(&padron, "dni = ?", dni).Error; err == nil {
			nombre = padron.Nombre
			apellido = padron.Apellido
		}
		return c.Render("components/formulario_alta", fiber.Map{
			"DNI":      dni,
			"Nombre":   nombre,
			"Apellido": apellido,
		})
	}
}

// DesvincularPersonaGrupoIndependiente removes a person from a family group but keeps them active and enabled.
// Route: POST /api/v1/personas/:dni/desvincular-grupo
func DesvincularPersonaGrupoIndependiente(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")
		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Socio no encontrado")
		}

		oldGrupoID := persona.GrupoFamiliarID
		if oldGrupoID != nil {
			userEmail, _ := c.Locals("UserEmail").(string)
			area := c.Cookies("social_area")
			if area == "" {
				area = "asistencia"
			}

			if err := db.Model(&persona).Updates(map[string]interface{}{
				"grupo_familiar_id": nil,
				"parentesco":        "",
			}).Error; err != nil {
				return c.Status(fiber.StatusInternalServerError).SendString("Error al desvincular: " + err.Error())
			}

			// Register in family history log
			var gf models.GrupoFamiliar
			if db.First(&gf, *oldGrupoID).Error == nil {
				systemMsg := models.MensajeChat{
					Area:      "sistema",
					Remitente: "P.I.G.S.",
					Mensaje:   fmt.Sprintf("Se desvinculó a %s %s (DNI: %s) del grupo familiar (Dirección: %s) quedando como beneficiario independiente.", persona.Nombre, persona.Apellido, persona.DNI, gf.Direccion),
					CreatedAt: time.Now(),
				}
				_ = db.Create(&systemMsg).Error

				// Also register in the family group history log
				db.Create(&models.HistorialGF{
					GrupoFamiliarID: *oldGrupoID,
					Area:            area,
					UsuarioEmail:    userEmail,
					Accion:          fmt.Sprintf("Se desvinculó a %s %s (DNI: %s) quedando como independiente.", persona.Nombre, persona.Apellido, persona.DNI),
				})
			}
		}

		c.Set("HX-Refresh", "true")
		return c.SendString("Desvinculado correctamente")
	}
}

// GuardarObservacionConvivencia appends a coexistence note to the technical observations.
// Route: POST /api/v1/personas/:dni/observacion-convivencia
func GuardarObservacionConvivencia(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")
		observacion := strings.TrimSpace(c.FormValue("observacion"))
		if observacion == "" {
			return c.Status(fiber.StatusBadRequest).SendString("La observación no puede estar vacía.")
		}

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Socio no encontrado")
		}

		nuevaObs := strings.TrimSpace(persona.ObservacionesTecnicas + "\n• Observación de Convivencia: " + observacion)
		if err := db.Model(&persona).Update("observaciones_tecnicas", nuevaObs).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al guardar observación: " + err.Error())
		}

		c.Set("HX-Refresh", "true")
		return c.SendString("Observación guardada")
	}
}



