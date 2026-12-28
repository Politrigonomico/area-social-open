package handlers

import (
	"fmt"
	"log"
	"strconv"
	"strings"

	"area-social-fighiera/internal/config"
	"area-social-fighiera/internal/models"
	"area-social-fighiera/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// Helper to parse name and surname from full name
func parseNombreApellido(fullName string) (string, string) {
	fullName = strings.TrimSpace(fullName)
	if strings.Contains(fullName, ",") {
		parts := strings.SplitN(fullName, ",", 2)
		return strings.ToUpper(strings.TrimSpace(parts[1])), strings.ToUpper(strings.TrimSpace(parts[0])) // nombre, apellido
	}
	parts := strings.Fields(fullName)
	if len(parts) >= 2 {
		return strings.ToUpper(strings.Join(parts[1:], " ")), strings.ToUpper(parts[0]) // nombre, apellido
	}
	if len(parts) == 1 {
		return strings.ToUpper(parts[0]), "S/A"
	}
	return "S/N", "S/A"
}

// GetAutorizaciones returns all authorizations with preloaded Titular.
// Supports optional titular_dni filter.
func GetAutorizaciones(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		query := db.Model(&models.Autorizacion{}).Preload("Titular")

		// Filtro por DNI del titular
		if titularDNI := c.Query("titular_dni"); titularDNI != "" {
			query = query.Where("titular_dni = ?", titularDNI)
		}

		var autorizaciones []models.Autorizacion
		if err := query.Order("created_at DESC").Find(&autorizaciones).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al obtener autorizaciones: " + err.Error(),
			})
		}

		return c.JSON(APIResponse{
			Success: true,
			Data:    autorizaciones,
		})
	}
}

// GetAutorizacionesByTitular returns all authorizations for a specific titular DNI.
func GetAutorizacionesByTitular(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		// Verify the titular persona exists
		var persona models.Persona
		if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return c.Status(fiber.StatusNotFound).JSON(APIResponse{
					Success: false,
					Message: "Titular no encontrado",
				})
			}
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al buscar titular: " + err.Error(),
			})
		}

		var autorizaciones []models.Autorizacion
		if err := db.
			Preload("Titular").
			Where("titular_dni = ?", dni).
			Order("created_at DESC").
			Find(&autorizaciones).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al obtener autorizaciones: " + err.Error(),
			})
		}

		return c.JSON(APIResponse{
			Success: true,
			Data:    autorizaciones,
		})
	}
}

// CreateAutorizacion creates a new authorization. Validates that TitularDNI
// references an existing Persona.
func CreateAutorizacion(db *gorm.DB, cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var autorizacion models.Autorizacion
		if err := c.BodyParser(&autorizacion); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "Cuerpo de la solicitud inválido: " + err.Error(),
			})
		}

		if autorizacion.TitularDNI == "" {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "El DNI del titular es obligatorio",
			})
		}

		if autorizacion.AutorizadoDNI == "" {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "El DNI del autorizado es obligatorio",
			})
		}

		if autorizacion.AutorizadoNombre == "" {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "El nombre del autorizado es obligatorio",
			})
		}

		// Verificar que el titular existe como Persona
		var titular models.Persona
		if err := db.First(&titular, "dni = ?", autorizacion.TitularDNI).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return c.Status(fiber.StatusNotFound).JSON(APIResponse{
					Success: false,
					Message: "Titular no encontrado. El DNI debe corresponder a una persona registrada",
				})
			}
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al verificar titular: " + err.Error(),
			})
		}

		// Extra parameters for linking to family group
		vincularParentesco := c.FormValue("vincular_parentesco") // e.g. "MADRE", "PADRE", "HIJO", "CONYUGE", "ABUELO", "OTRO"
		autorizadoDireccion := strings.TrimSpace(c.FormValue("autorizado_direccion"))

		// Check if authorized person exists in DB
		var autorizado models.Persona
		errAuth := db.First(&autorizado, "dni = ?", autorizacion.AutorizadoDNI).Error

		nombre, apellido := parseNombreApellido(autorizacion.AutorizadoNombre)

		// Set default address if empty and linking
		finalDireccion := autorizadoDireccion
		if finalDireccion == "" && vincularParentesco != "" {
			finalDireccion = titular.Direccion
		}

		if errAuth == gorm.ErrRecordNotFound {
			// Create new Persona
			autorizado = models.Persona{
				DNI:                  autorizacion.AutorizadoDNI,
				Nombre:               nombre,
				Apellido:             apellido,
				Direccion:            finalDireccion,
				Estado:               models.EstadoIncompleto,
				CalidadPersona:       models.CalidadSituacionMedia,
				ObservacionesTecnicas: "Creado automáticamente al registrar como tercero autorizado.",
				Activo:                true,
				HabilitadoAsistencia: false,
			}
			if err := db.Create(&autorizado).Error; err != nil {
				return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
					Success: false,
					Message: "Error al registrar la persona autorizada: " + err.Error(),
				})
			}
		} else if errAuth == nil {
			// Update existing persona's address if provided
			if autorizadoDireccion != "" {
				autorizado.Direccion = autorizadoDireccion
				db.Model(&autorizado).Update("direccion", autorizadoDireccion)
			}
		}

		// Link to GrupoFamiliar if parentesco is selected
		if vincularParentesco != "" {
			// Ensure titular has a GrupoFamiliarID
			if titular.GrupoFamiliarID == nil {
				// Create new GrupoFamiliar
				gf := models.GrupoFamiliar{
					Direccion:     titular.Direccion,
					ViviendaTipo:  "",
					Tenencia:      "",
					Observaciones: "Creado automáticamente desde la sección de autorizaciones.",
				}
				if err := db.Create(&gf).Error; err != nil {
					return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
						Success: false,
						Message: "Error al crear el Grupo Familiar: " + err.Error(),
					})
				}
				// Set titular as Jefe de Hogar
				titular.GrupoFamiliarID = &gf.ID
				titular.Parentesco = models.ParentescoJefeHogar
				db.Model(&titular).Updates(map[string]interface{}{
					"grupo_familiar_id": gf.ID,
					"parentesco":        models.ParentescoJefeHogar,
				})

				areaVal := "asistencia"
				if area, ok := c.Locals("Area").(string); ok {
					areaVal = area
				}
				emailVal := "operador"
				if email, ok := c.Locals("UserEmail").(string); ok {
					emailVal = email
				}

				// Log to HistorialGF
				hist := models.HistorialGF{
					GrupoFamiliarID: gf.ID,
					Area:            areaVal,
					UsuarioEmail:    emailVal,
					Accion:          "CREACION",
					Detalle:         fmt.Sprintf("Grupo familiar creado. Jefe de Hogar: %s %s (DNI: %s)", titular.Nombre, titular.Apellido, titular.DNI),
				}
				db.Create(&hist)
			}

			// Link authorized person to titular's GrupoFamiliar
			db.Model(&autorizado).Updates(map[string]interface{}{
				"grupo_familiar_id": *titular.GrupoFamiliarID,
				"parentesco":        vincularParentesco,
			})

			// If the authorized person didn't have an address, set it to the group's address
			if autorizado.Direccion == "" {
				db.Model(&autorizado).Update("direccion", titular.Direccion)
			}

			areaVal := "asistencia"
			if area, ok := c.Locals("Area").(string); ok {
				areaVal = area
			}
			emailVal := "operador"
			if email, ok := c.Locals("UserEmail").(string); ok {
				emailVal = email
			}

			// Log to HistorialGF
			hist := models.HistorialGF{
				GrupoFamiliarID: *titular.GrupoFamiliarID,
				Area:            areaVal,
				UsuarioEmail:    emailVal,
				Accion:          "VINCULACION",
				Detalle:         fmt.Sprintf("Vinculado integrante %s %s (DNI: %s) con parentesco %s desde la sección de autorizaciones.", autorizado.Nombre, autorizado.Apellido, autorizado.DNI, vincularParentesco),
			}
			db.Create(&hist)
		}

		if err := db.Create(&autorizacion).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al crear autorización: " + err.Error(),
			})
		}

		// Trigger email notification in background if titular has a registered email
		if titular.Email != nil && *titular.Email != "" {
			go func(t models.Persona, a models.Autorizacion) {
				subject := "Nueva Autorización de Retiro Registrada"
				body := fmt.Sprintf(`
				<div style="font-family: Arial, sans-serif; max-width: 600px; margin: 0 auto; border: 1px solid #e2e8f0; border-radius: 8px; overflow: hidden;">
					<div style="background-color: #0c4a6e; padding: 20px; text-align: center; color: white;">
						<h2 style="margin: 0;">Área Social - Comuna de Fighiera</h2>
					</div>
					<div style="padding: 30px; background-color: white; color: #334155; line-height: 1.6;">
						<p>Hola <strong>%s %s</strong>,</p>
						<p>Le informamos que se ha registrado una nueva autorización de retiro para un tercero en su perfil de asistencia social:</p>
						<table style="width: 100%%; border-collapse: collapse; margin-top: 15px; margin-bottom: 20px;">
							<tr style="border-bottom: 1px solid #f1f5f9;"><td style="padding: 8px 0; font-weight: bold; width: 150px;">Nombre Autorizado:</td><td style="padding: 8px 0;">%s</td></tr>
							<tr style="border-bottom: 1px solid #f1f5f9;"><td style="padding: 8px 0; font-weight: bold;">DNI Autorizado:</td><td style="padding: 8px 0;">%s</td></tr>
							<tr style="border-bottom: 1px solid #f1f5f9;"><td style="padding: 8px 0; font-weight: bold;">Relación/Vínculo:</td><td style="padding: 8px 0;">%s</td></tr>
						</table>
						<p style="font-size: 13px; color: #dc2626; font-weight: bold;">Si usted no solicitó o no autorizó este registro, por favor comuníquese de inmediato con el Área Social al teléfono %s para darlo de baja y prevenir fraudes.</p>
						<p style="font-size: 12px; color: #64748b; margin-top: 20px;">Este es un correo oficial generado automáticamente. Por favor no responda directamente a este mensaje.</p>
					</div>
				</div>
				`, t.Nombre, t.Apellido, a.AutorizadoNombre, a.AutorizadoDNI, a.ParentescoRelacion, config.OFICIAL_TELEFONO)

				if errMail := services.SendEmail(cfg, *t.Email, subject, body); errMail != nil {
					log.Printf("❌ Error al enviar email de autorización: %s", errMail.Error())
				}
			}(titular, autorizacion)
		}

		// Trigger email notification to the authorized person if they exist as a persona in database and have an email
		if errAuth == nil {
			if autorizado.Email != nil && *autorizado.Email != "" {
				go func(aut models.Persona, t models.Persona, a models.Autorizacion) {
					subject := "Asociación como Tercero Autorizado"
					body := fmt.Sprintf(`
					<div style="font-family: Arial, sans-serif; max-width: 600px; margin: 0 auto; border: 1px solid #e2e8f0; border-radius: 8px; overflow: hidden;">
						<div style="background-color: #0c4a6e; padding: 20px; text-align: center; color: white;">
							<h2 style="margin: 0;">Área Social - Comuna de Fighiera</h2>
						</div>
						<div style="padding: 30px; background-color: white; color: #334155; line-height: 1.6;">
							<p>Hola <strong>%s %s</strong>,</p>
							<p>Le informamos que ha sido registrado/a como tercero autorizado para el retiro de mercadería de <strong>%s %s</strong> (DNI: %s) en su perfil de asistencia social.</p>
							<p>A partir de este momento, está facultado/a para retirar insumos/asistencias en nombre de dicha persona presentando su DNI.</p>
							<p style="font-size: 12px; color: #64748b; margin-top: 20px;">Este es un correo oficial generado automáticamente. Por favor no responda directamente a este mensaje.</p>
						</div>
					</div>
					`, aut.Nombre, aut.Apellido, t.Nombre, t.Apellido, t.DNI)

					if errMail := services.SendEmail(cfg, *aut.Email, subject, body); errMail != nil {
						log.Printf("❌ Error al enviar email de notificación a tercero autorizado: %s", errMail.Error())
					}
				}(autorizado, titular, autorizacion)
			}
		}

		if c.Get("HX-Request") != "" {
			var persona models.Persona
			if err := db.First(&persona, "dni = ?", autorizacion.TitularDNI).Error; err == nil {
				return renderFichaSocio(c, db, persona)
			}
		}

		// Preload Titular for the response
		db.Preload("Titular").First(&autorizacion, autorizacion.ID)

		return c.Status(fiber.StatusCreated).JSON(APIResponse{
			Success: true,
			Message: "Autorización creada correctamente",
			Data:    autorizacion,
		})
	}
}

// DeleteAutorizacion removes an authorization by its ID.
func DeleteAutorizacion(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := strconv.ParseUint(c.Params("id"), 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "ID inválido",
			})
		}

		var autorizacion models.Autorizacion
		if err := db.First(&autorizacion, id).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return c.Status(fiber.StatusNotFound).JSON(APIResponse{
					Success: false,
					Message: "Autorización no encontrada",
				})
			}
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al buscar autorización: " + err.Error(),
			})
		}

		titularDNI := autorizacion.TitularDNI

		if err := db.Delete(&autorizacion).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al eliminar autorización: " + err.Error(),
			})
		}

		if c.Get("HX-Request") != "" {
			var persona models.Persona
			if err := db.First(&persona, "dni = ?", titularDNI).Error; err == nil {
				return renderFichaSocio(c, db, persona)
			}
		}

		return c.JSON(APIResponse{
			Success: true,
			Message: "Autorización eliminada correctamente",
		})
	}
}

// LinkAutorizacionDNI merges/links a provisional authorized third-party's DNI with a real DNI.
// Route: POST /api/v1/mercaderia/autorizaciones/:id/link
func LinkAutorizacionDNI(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := strconv.ParseUint(c.Params("id"), 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("<div class='text-red-500 font-bold p-2'>ID inválido</div>")
		}

		targetDNI := strings.TrimSpace(c.FormValue("target_dni"))
		if targetDNI == "" {
			return c.Status(fiber.StatusBadRequest).SendString("<div class='text-red-500 font-bold p-2'>El DNI de destino es obligatorio</div>")
		}

		var aut models.Autorizacion
		if err := db.First(&aut, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("<div class='text-red-500 font-bold p-2'>Autorización no encontrada</div>")
		}

		oldProvisionalDNI := aut.AutorizadoDNI
		titularDNI := aut.TitularDNI

		errTx := db.Transaction(func(tx *gorm.DB) error {
			// 1. Check if the target persona already exists in the database.
			var targetPersona models.Persona
			errExist := tx.First(&targetPersona, "dni = ?", targetDNI).Error
			if errExist == gorm.ErrRecordNotFound {
				// Search in PadronElectoral to seed the target persona
				var padron models.PadronElectoral
				errPadron := tx.First(&padron, "dni = ?", targetDNI).Error
				if errPadron == nil {
					targetPersona = models.Persona{
						DNI:                  padron.DNI,
						Nombre:               padron.Nombre,
						Apellido:             padron.Apellido,
						Estado:               models.EstadoCompleto,
						CalidadPersona:       models.CalidadSituacionMedia,
						Activo:               true,
						HabilitadoAsistencia: false,
						ObservacionesTecnicas: "Creado automáticamente al vincular DNI correcto desde autorizaciones.",
					}
					if errCreate := tx.Create(&targetPersona).Error; errCreate != nil {
						return errCreate
					}
				} else {
					return fmt.Errorf("el DNI %s no existe en la base de datos ni en el padrón electoral", targetDNI)
				}
			} else if errExist != nil {
				return errExist
			}

			// Update the name of the authorized in case it differs slightly
			aut.AutorizadoNombre = fmt.Sprintf("%s %s", targetPersona.Nombre, targetPersona.Apellido)
			aut.AutorizadoDNI = targetDNI
			if errSave := tx.Save(&aut).Error; errSave != nil {
				return errSave
			}

			// If old provisional persona was a temporary INC/AUTINC profile, remove it if it has no other dependencies
			if strings.HasPrefix(oldProvisionalDNI, "AUTINC") || strings.HasPrefix(oldProvisionalDNI, "INC") {
				var otherAuts int64
				tx.Model(&models.Autorizacion{}).Where("autorizado_dni = ?", oldProvisionalDNI).Count(&otherAuts)
				var otherEntregas int64
				tx.Model(&models.Entrega{}).Where("persona_dni = ?", oldProvisionalDNI).Count(&otherEntregas)
				
				if otherAuts == 0 && otherEntregas == 0 {
					tx.Exec("DELETE FROM personas WHERE dni = ?", oldProvisionalDNI)
				}
			}

			return nil
		})

		if errTx != nil {
			return c.Status(fiber.StatusInternalServerError).SendString(fmt.Sprintf("<div class='text-red-500 font-bold p-2'>Error al vincular: %s</div>", errTx.Error()))
		}

		// Re-render the socio profile
		var titular models.Persona
		if err := db.First(&titular, "dni = ?", titularDNI).Error; err == nil {
			return renderFichaSocio(c, db, titular)
		}
		
		return c.SendString("<div class='text-green-600 font-bold p-2'>✓ Vinculado con éxito. Por favor recargue la página.</div>")
	}
}

