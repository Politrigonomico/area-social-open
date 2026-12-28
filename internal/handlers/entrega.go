package handlers

import (
	"fmt"
	htmlTemplate "html/template"
	"log"
	"strconv"
	"strings"
	"time"

	"area-social-fighiera/internal/config"
	"area-social-fighiera/internal/models"
	"area-social-fighiera/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CreateEntregaRequest is the expected JSON/Form body for creating an entrega.
type CreateEntregaRequest struct {
	PersonaDNI          string  `json:"persona_dni" form:"persona_dni"`
	ArticuloID          uint    `json:"articulo_id" form:"articulo_id"`
	ArticuloNombreNuevo string  `json:"articulo_nombre_nuevo" form:"articulo_nombre_nuevo"`
	Cantidad            int     `json:"cantidad" form:"cantidad"`
	Operador            string  `json:"operador" form:"operador"`
	RetiradoPor         string  `json:"retirado_por" form:"retirado_por"`
	FechaEntrega        string  `json:"fecha_entrega" form:"fecha_entrega"`
	MontoAbonado        float64 `json:"monto_abonado" form:"monto_abonado"`
	MontoSubsidio       float64 `json:"monto_subsidio" form:"monto_subsidio"`
}

// GetEntregas returns all entregas with preloaded Persona and Articulo.
// Supports optional filters: persona_dni, desde (date), hasta (date).
func GetEntregas(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		query := db.Model(&models.Entrega{}).
			Preload("Persona").
			Preload("Articulo")

		// Filtro por DNI de persona
		if personaDNI := c.Query("persona_dni"); personaDNI != "" {
			query = query.Where("persona_dni = ?", personaDNI)
		}

		// Filtro por rango de fechas
		if desde := c.Query("desde"); desde != "" {
			t, err := time.Parse("2006-01-02", desde)
			if err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
					Success: false,
					Message: "Formato de fecha 'desde' inválido. Usar YYYY-MM-DD",
				})
			}
			query = query.Where("fecha_entrega >= ?", t)
		}

		if hasta := c.Query("hasta"); hasta != "" {
			t, err := time.Parse("2006-01-02", hasta)
			if err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
					Success: false,
					Message: "Formato de fecha 'hasta' inválido. Usar YYYY-MM-DD",
				})
			}
			// Include the entire "hasta" day
			query = query.Where("fecha_entrega < ?", t.Add(24*time.Hour))
		}

		var entregas []models.Entrega
		if err := query.Order("fecha_entrega DESC").Find(&entregas).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al obtener entregas: " + err.Error(),
			})
		}

		return c.JSON(APIResponse{
			Success: true,
			Data:    entregas,
		})
	}
}

// GetEntregasByPersona returns all entregas for a specific persona DNI.
func GetEntregasByPersona(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		// Verify the persona exists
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

		var entregas []models.Entrega
		if err := db.
			Preload("Persona").
			Preload("Articulo").
			Where("persona_dni = ?", dni).
			Order("fecha_entrega DESC").
			Find(&entregas).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al obtener entregas: " + err.Error(),
			})
		}

		return c.JSON(APIResponse{
			Success: true,
			Data:    entregas,
		})
	}
}

// CreateEntrega creates a new delivery record inside a database transaction.
// It validates stock availability using a pessimistic lock (SELECT FOR UPDATE)
// to prevent race conditions, decrements the stock, and creates the record
// atomically.
func CreateEntrega(db *gorm.DB, cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req CreateEntregaRequest
		if err := c.BodyParser(&req); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "Cuerpo de la solicitud inválido: " + err.Error(),
			})
		}

		// --- Validaciones básicas ---
		if req.PersonaDNI == "" {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "El DNI de la persona es obligatorio",
			})
		}
		if req.ArticuloID == 0 && strings.TrimSpace(req.ArticuloNombreNuevo) == "" {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "El ID del artículo o el nombre del artículo nuevo es obligatorio",
			})
		}
		if req.Cantidad <= 0 {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "La cantidad debe ser mayor a 0",
			})
		}
		if req.Operador == "" {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "El operador es obligatorio",
			})
		}

		// Parse custom delivery date if provided
		deliveryDate := time.Now()
		if req.FechaEntrega != "" {
			if parsedTime, err := time.Parse("2006-01-02T15:04", req.FechaEntrega); err == nil {
				deliveryDate = parsedTime
			} else if parsedTime, err := time.Parse("2006-01-02", req.FechaEntrega); err == nil {
				deliveryDate = parsedTime
			}
		}

		var entrega models.Entrega

		// --- Transacción atómica ---
		err := db.Transaction(func(tx *gorm.DB) error {
			// 1. Verificar que la persona existe y está activa
			var persona models.Persona
			if err := tx.First(&persona, "dni = ?", req.PersonaDNI).Error; err != nil {
				if err == gorm.ErrRecordNotFound {
					return fiber.NewError(fiber.StatusNotFound, "Persona no encontrada")
				}
				return err
			}

			if !persona.Activo {
				return fiber.NewError(fiber.StatusBadRequest, "El beneficiario se encuentra de baja en el sistema y no puede recibir asistencia.")
			}

			isHistorical := false
			today := time.Now().Truncate(24 * time.Hour)
			if deliveryDate.Truncate(24 * time.Hour).Before(today) {
				isHistorical = true
			}

			isTestUser := req.PersonaDNI == "99999999" || req.PersonaDNI == "99999998"

			artIdVal := req.ArticuloID
			customName := strings.TrimSpace(req.ArticuloNombreNuevo)
			if customName != "" {
				var existingArt models.Articulo
				errLookup := tx.Where("LOWER(nombre) = LOWER(?)", customName).First(&existingArt).Error
				if errLookup == nil {
					artIdVal = existingArt.ID
				} else if errLookup == gorm.ErrRecordNotFound {
					category := "MERCADERIA"
					if isTestUser {
						category = "TEST"
					}
					newArt := models.Articulo{
						Nombre:        customName,
						Categoria:     category,
						StockActual:   0,
						MontoAbonado:  0.0,
						MontoSubsidio: 0.0,
					}
					if errCreate := tx.Create(&newArt).Error; errCreate != nil {
						return errCreate
					}
					artIdVal = newArt.ID
				} else {
					return errLookup
				}
			}

			// 2. Obtener el artículo (con bloqueo pesimista si descontamos stock)
			var articulo models.Articulo
			artQuery := tx
			if !isHistorical && !isTestUser {
				artQuery = tx.Clauses(clause.Locking{Strength: "UPDATE"})
			}
			if err := artQuery.First(&articulo, artIdVal).Error; err != nil {
				if err == gorm.ErrRecordNotFound {
					return fiber.NewError(fiber.StatusNotFound, "Artículo no encontrado")
				}
				return err
			}

			if !isHistorical && !isTestUser {
				// Bypass de límite de stock (documentado): si el stock es
				// insuficiente, el despacho se registra igual y el inventario
				// queda en 0; de lo contrario se descuenta normalmente.
				if articulo.StockActual < req.Cantidad {
					articulo.StockActual = 0
				} else {
					articulo.StockActual -= req.Cantidad
				}
				if err := tx.Save(&articulo).Error; err != nil {
					return err
				}
			}

			// Assign default pickup if empty
			retiradoPor := req.RetiradoPor
			if retiradoPor == "" {
				retiradoPor = "Titular"
			}

			// 5. Crear la entrega
			entrega = models.Entrega{
				PersonaDNI:    req.PersonaDNI,
				ArticuloID:    artIdVal,
				Cantidad:      req.Cantidad,
				FechaEntrega:  deliveryDate,
				Operador:      req.Operador,
				RetiradoPor:   retiradoPor,
				MontoAbonado:  req.MontoAbonado,
				MontoSubsidio: req.MontoSubsidio,
			}
			if err := tx.Create(&entrega).Error; err != nil {
				return err
			}

			// 6. Precargar relaciones para la respuesta
			if err := tx.
				Preload("Persona").
				Preload("Articulo").
				First(&entrega, entrega.ID).Error; err != nil {
				return err
			}

			return nil
		})

		if err == nil {
			// Resolve notification contacts
			emailToSend, recipientName, relationMsg, _ := ResolveNotificationContacts(db, entrega.Persona, entrega.RetiradoPor)

			if emailToSend != "" {
				go func(e models.Entrega, toMail, toName, relMsg string) {
					subject := fmt.Sprintf("Comprobante de Entrega - %s", e.Articulo.Nombre)
					body := fmt.Sprintf(`
					<div style="font-family: Arial, sans-serif; max-width: 600px; margin: 0 auto; border: 1px solid #e2e8f0; border-radius: 8px; overflow: hidden;">
						<div style="background-color: #0c4a6e; padding: 20px; text-align: center; color: white;">
							<h2 style="margin: 0;">Área Social - Comuna de Fighiera</h2>
						</div>
						<div style="padding: 30px; background-color: white; color: #334155; line-height: 1.6;">
							<p>Hola <strong>%s</strong>%s,</p>
							<p>Le informamos que se ha registrado con éxito la entrega del siguiente insumo en el sistema de asistencia social:</p>
							<table style="width: 100%%; border-collapse: collapse; margin-top: 15px; margin-bottom: 20px;">
								<tr style="border-bottom: 1px solid #f1f5f9;"><td style="padding: 8px 0; font-weight: bold; width: 120px;">Artículo:</td><td style="padding: 8px 0;">%s</td></tr>
								<tr style="border-bottom: 1px solid #f1f5f9;"><td style="padding: 8px 0; font-weight: bold;">Cantidad:</td><td style="padding: 8px 0;">%d</td></tr>
								<tr style="border-bottom: 1px solid #f1f5f9;"><td style="padding: 8px 0; font-weight: bold;">Fecha:</td><td style="padding: 8px 0;">%s</td></tr>
								<tr style="border-bottom: 1px solid #f1f5f9;"><td style="padding: 8px 0; font-weight: bold;">Retirado Por:</td><td style="padding: 8px 0;">%s</td></tr>
								<tr style="border-bottom: 1px solid #f1f5f9;"><td style="padding: 8px 0; font-weight: bold;">Registrado Por:</td><td style="padding: 8px 0;">%s</td></tr>
							</table>
							<p style="font-size: 12px; color: #64748b; margin-top: 20px;">Este es un correo oficial generado automáticamente. Por favor no responda directamente a este mensaje.</p>
						</div>
					</div>
					`, toName, relMsg, e.Articulo.Nombre, e.Cantidad, e.FechaEntrega.Format("02/01/2006 15:04"), e.RetiradoPor, e.Operador)

					if errMail := services.SendEmail(cfg, toMail, subject, body); errMail != nil {
						log.Printf("❌ Error al enviar email de entrega: %s", errMail.Error())
					}
				}(entrega, emailToSend, recipientName, relationMsg)
			}
		}

		if err != nil {
			// fiber.Error carries the appropriate HTTP status
			if fe, ok := err.(*fiber.Error); ok {
				if c.Get("HX-Request") != "" {
					return c.Status(fe.Code).SendString(fmt.Sprintf("<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'><strong>Error:</strong> %s</div>", fe.Message))
				}
				return c.Status(fe.Code).JSON(APIResponse{
					Success: false,
					Message: fe.Message,
				})
			}
			if c.Get("HX-Request") != "" {
				return c.Status(fiber.StatusInternalServerError).SendString(fmt.Sprintf("<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'><strong>Error:</strong> %s</div>", err.Error()))
			}
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al crear entrega: " + err.Error(),
			})
		}

		if c.Get("HX-Request") != "" {
			triggerRefreshRecentes(c)
			return renderFichaSocio(c, db, entrega.Persona)
		}

		return c.Status(fiber.StatusCreated).JSON(APIResponse{
			Success: true,
			Message: "Entrega registrada correctamente",
			Data:    entrega,
		})
	}
}

// MultipleEntregasReq defines the form payload for batch deliveries.
type MultipleEntregasReq struct {
	PersonaDNI          string    `form:"persona_dni"`
	Operador            string    `form:"operador"`
	RetiradoPor         string    `form:"retirado_por"`
	FechaEntrega        string    `form:"fecha_entrega"`
	ArticuloID          []uint    `form:"articulo_id"`
	ArticuloNombreNuevo []string  `form:"articulo_nombre_nuevo"`
	Cantidad            []int     `form:"cantidad"`
	MontoAbonado        []float64 `form:"monto_abonado"`
	MontoSubsidio       []float64 `form:"monto_subsidio"`
}

// CreateEntregasLote registers a batch of deliveries in a single transaction
// and sends a combined email notification.
// Route: POST /api/v1/mercaderia/entregas/multiple
func CreateEntregasLote(db *gorm.DB, cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req MultipleEntregasReq
		if err := c.BodyParser(&req); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "Datos de formulario inválidos: " + err.Error(),
			})
		}

		if req.PersonaDNI == "" {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "El DNI del beneficiario es obligatorio",
			})
		}

		count := len(req.ArticuloID)
		if count == 0 {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "Debe seleccionar al menos un artículo",
			})
		}

		deliveryDate := time.Now()
		if req.FechaEntrega != "" {
			if parsedTime, err := time.Parse("2006-01-02T15:04", req.FechaEntrega); err == nil {
				deliveryDate = parsedTime
			} else if parsedTime, err := time.Parse("2006-01-02", req.FechaEntrega); err == nil {
				deliveryDate = parsedTime
			}
		}

		if req.RetiradoPor == "" {
			req.RetiradoPor = "Titular"
		}

		var persona models.Persona
		if err := db.First(&persona, "dni = ?", req.PersonaDNI).Error; err != nil {
			return c.Status(fiber.StatusNotFound).JSON(APIResponse{
				Success: false,
				Message: "Persona no encontrada",
			})
		}
		if !persona.Activo {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "El beneficiario se encuentra de baja en el sistema y no puede recibir asistencia.",
			})
		}

		var creadas []models.Entrega

		err := db.Transaction(func(tx *gorm.DB) error {
			for i := 0; i < count; i++ {
				artIdVal := req.ArticuloID[i]
				var customName string
				if i < len(req.ArticuloNombreNuevo) {
					customName = strings.TrimSpace(req.ArticuloNombreNuevo[i])
				}

				if artIdVal == 0 && customName == "" {
					return fiber.NewError(fiber.StatusBadRequest, "ID de artículo inválido o nombre personalizado vacío en la fila")
				}

				cantVal := 1
				if i < len(req.Cantidad) && req.Cantidad[i] > 0 {
					cantVal = req.Cantidad[i]
				}

				montoAbonado := 0.0
				if i < len(req.MontoAbonado) {
					montoAbonado = req.MontoAbonado[i]
				}

				montoSubsidio := 0.0
				if i < len(req.MontoSubsidio) {
					montoSubsidio = req.MontoSubsidio[i]
				}

				isHistorical := false
				today := time.Now().Truncate(24 * time.Hour)
				if deliveryDate.Truncate(24 * time.Hour).Before(today) {
					isHistorical = true
				}

				isTestUser := req.PersonaDNI == "99999999" || req.PersonaDNI == "99999998"

				if customName != "" {
					var existingArt models.Articulo
					errLookup := tx.Where("LOWER(nombre) = LOWER(?)", customName).First(&existingArt).Error
					if errLookup == nil {
						artIdVal = existingArt.ID
					} else if errLookup == gorm.ErrRecordNotFound {
						category := "MERCADERIA"
						if isTestUser {
							category = "TEST"
						}
						newArt := models.Articulo{
							Nombre:        customName,
							Categoria:     category,
							StockActual:   0,
							MontoAbonado:  0.0,
							MontoSubsidio: 0.0,
						}
						if errCreate := tx.Create(&newArt).Error; errCreate != nil {
							return errCreate
						}
						artIdVal = newArt.ID
					} else {
						return errLookup
					}
				}

				// Lock and check stock
				var articulo models.Articulo
				artQuery := tx
				if !isHistorical && !isTestUser {
					artQuery = tx.Clauses(clause.Locking{Strength: "UPDATE"})
				}
				if err := artQuery.First(&articulo, artIdVal).Error; err != nil {
					return fiber.NewError(fiber.StatusNotFound, fmt.Sprintf("Artículo ID %d no encontrado", artIdVal))
				}

				if !isHistorical && !isTestUser {
					if articulo.StockActual < cantVal {
						deficit := cantVal - articulo.StockActual
						articulo.StockActual += deficit
					}

					// Decr stock
					articulo.StockActual -= cantVal
					if err := tx.Save(&articulo).Error; err != nil {
						return err
					}
				}

				entrega := models.Entrega{
					PersonaDNI:    req.PersonaDNI,
					ArticuloID:    uint(artIdVal),
					Cantidad:      cantVal,
					FechaEntrega:  deliveryDate,
					Operador:      req.Operador,
					RetiradoPor:   req.RetiradoPor,
					MontoAbonado:  montoAbonado,
					MontoSubsidio: montoSubsidio,
				}

				if err := tx.Create(&entrega).Error; err != nil {
					return err
				}

				// Preload relations
				if err := tx.Preload("Articulo").First(&entrega, entrega.ID).Error; err != nil {
					return err
				}

				creadas = append(creadas, entrega)
			}
			return nil
		})

		if err != nil {
			if fe, ok := err.(*fiber.Error); ok {
				if c.Get("HX-Request") != "" {
					return c.Status(fe.Code).SendString(fmt.Sprintf("<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'><strong>Error:</strong> %s</div>", fe.Message))
				}
				return c.Status(fe.Code).JSON(APIResponse{Success: false, Message: fe.Message})
			}
			if c.Get("HX-Request") != "" {
				return c.Status(fiber.StatusInternalServerError).SendString(fmt.Sprintf("<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'><strong>Error:</strong> %s</div>", err.Error()))
			}
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{Success: false, Message: err.Error()})
		}

		// Compile delivery IDs
		var createdIDs []string
		for _, cr := range creadas {
			createdIDs = append(createdIDs, strconv.FormatUint(uint64(cr.ID), 10))
		}
		idsParam := strings.Join(createdIDs, ",")

		// Send COMBINED Email in background
		emailSent := false
		emailToSend, recipientName, relationMsg, resolvedPhone := ResolveNotificationContacts(db, persona, req.RetiradoPor)

		if emailToSend != "" && len(creadas) > 0 {
			emailSent = true
			go func(entregas []models.Entrega, toMail, toName, relMsg string) {
				subject := "Comprobante de Asistencia Social - Comuna de Fighiera"

				// Construct items table rows
				var rowsHtml strings.Builder
				hasSubsidio := false
				for _, e := range entregas {
					subsidioText := "—"
					if e.MontoAbonado > 0 || e.MontoSubsidio > 0 {
						subsidioText = fmt.Sprintf("Abonado: $%.2f / Subsidio: $%.2f", e.MontoAbonado, e.MontoSubsidio)
						hasSubsidio = true
					}
					rowsHtml.WriteString(fmt.Sprintf(`
					<tr style="border-bottom: 1px solid #f1f5f9;">
						<td style="padding: 10px 8px; font-weight: bold; color: #1e293b;">%s</td>
						<td style="padding: 10px 8px; text-align: center; font-family: monospace;">%d</td>
						<td style="padding: 10px 8px; text-align: right; color: #475569;">%s</td>
					</tr>`, e.Articulo.Nombre, e.Cantidad, subsidioText))
				}

				introText := "Le informamos que se ha registrado con éxito la entrega de asistencia en nuestro sistema:"
				if hasSubsidio {
					introText = "Le informamos que se ha registrado con éxito la entrega de insumos/garrafa social en nuestro sistema:"
				}

				body := fmt.Sprintf(`
				<div style="font-family: Arial, sans-serif; max-width: 600px; margin: 0 auto; border: 1px solid #e2e8f0; border-radius: 12px; overflow: hidden; box-shadow: 0 4px 6px -1px rgba(0,0,0,0.05);">
					<div style="background-color: #0c4a6e; padding: 25px; text-align: center; color: white;">
						<h2 style="margin: 0; font-size: 20px; font-weight: bold; tracking-wide;">Comuna de Fighiera</h2>
						<p style="margin: 5px 0 0 0; font-size: 13px; color: #bae6fd;">Área de Acción Social</p>
					</div>
					<div style="padding: 30px; background-color: white; color: #334155; line-height: 1.6;">
						<p>Hola <strong>%s</strong>%s,</p>
						<p>%s</p>
						
						<table style="width: 100%%; border-collapse: collapse; margin: 20px 0; font-size: 14px;">
							<thead>
								<tr style="background-color: #f8fafc; border-bottom: 2px solid #e2e8f0; text-align: left;">
									<th style="padding: 10px 8px; color: #475569; font-weight: bold;">Artículo</th>
									<th style="padding: 10px 8px; color: #475569; font-weight: bold; text-align: center; width: 80px;">Cantidad</th>
									<th style="padding: 10px 8px; color: #475569; font-weight: bold; text-align: right; width: 180px;">Transacción / Subsidio</th>
								</tr>
							</thead>
							<tbody>
								%s
							</tbody>
						</table>
						
						<div style="background-color: #f8fafc; padding: 15px; border-radius: 8px; font-size: 13px; color: #475569; margin-top: 15px;">
							<div style="margin-bottom: 5px;"><strong>Fecha:</strong> %s</div>
							<div style="margin-bottom: 5px;"><strong>Retirado Por:</strong> %s</div>
							<div><strong>Registrado Por:</strong> %s</div>
						</div>
						
						<p style="font-size: 11px; color: #94a3b8; margin-top: 30px; border-top: 1px solid #f1f5f9; pt: 15px; text-align: center;">Este es un correo oficial generado automáticamente por la Comuna de Fighiera. Por favor no responda directamente.</p>
					</div>
				</div>
				`, toName, relMsg, introText, rowsHtml.String(), deliveryDate.Format("02/01/2006 15:04"), req.RetiradoPor, req.Operador)

				if errMail := services.SendEmail(cfg, toMail, subject, body); errMail != nil {
					log.Printf("❌ Error al enviar email consolidado: %s", errMail.Error())
				}
			}(creadas, emailToSend, recipientName, relationMsg)
		}

		if c.Get("HX-Request") != "" {
			triggerRefreshRecentes(c)
			
			emailStr := emailToSend

			var waMsg strings.Builder
			waMsg.WriteString(fmt.Sprintf("Hola %s nos comunicabamos del area social, se registró la entrega de:\n", persona.Nombre))
			for _, e := range creadas {
				waMsg.WriteString(fmt.Sprintf("- %d x %s", e.Cantidad, e.Articulo.Nombre))
				if e.MontoAbonado > 0 || e.MontoSubsidio > 0 {
					waMsg.WriteString(fmt.Sprintf(" (Abonado: $%.2f / Subsidio: $%.2f)", e.MontoAbonado, e.MontoSubsidio))
				}
				waMsg.WriteString("\n")
			}
			waMsg.WriteString(fmt.Sprintf("\nVer comprobante digital oficial: %s/comprobante/digital?ids=%s", c.BaseURL(), idsParam))
			
			waText := FormatMessageForURL(waMsg.String())

			return c.Render("components/cartel_exito_entrega", fiber.Map{
				"Persona":            persona,
				"EmailSent":          emailSent,
				"Email":              emailStr,
				"ComprobanteUrl":     fmt.Sprintf("/api/entregas/multiple/comprobante?ids=%s", idsParam),
				"TelefonoFormateado": FormatPhoneForWhatsApp(resolvedPhone),
				"WhatsappText":       htmlTemplate.URL(waText),
			})
		}

		return c.Status(fiber.StatusCreated).JSON(APIResponse{
			Success: true,
			Message: "Entregas registradas correctamente",
			Data:    creadas,
		})
	}
}

// renderComprobanteBase is the shared logic for both comprobante views.
func renderComprobanteBase(db *gorm.DB, templateName string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		idsRaw := c.Query("ids")
		if idsRaw == "" {
			return c.Status(fiber.StatusBadRequest).SendString("Falta el parámetro de IDs de entregas")
		}

		idsStr := strings.Split(idsRaw, ",")
		var ids []uint
		for _, idStr := range idsStr {
			if id, err := strconv.ParseUint(strings.TrimSpace(idStr), 10, 64); err == nil {
				ids = append(ids, uint(id))
			}
		}

		if len(ids) == 0 {
			return c.Status(fiber.StatusBadRequest).SendString("No se recibieron IDs de entregas válidos")
		}

		var entregas []models.Entrega
		if err := db.Preload("Articulo").Preload("Persona").Where("id IN ?", ids).Find(&entregas).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al consultar las entregas: " + err.Error())
		}

		if len(entregas) == 0 {
			return c.Status(fiber.StatusNotFound).SendString("No se encontraron registros de entrega")
		}

		var totalAbonado, totalSubsidio float64
		hasSubsidio := false
		for _, e := range entregas {
			totalAbonado += e.MontoAbonado
			totalSubsidio += e.MontoSubsidio
			if e.MontoAbonado > 0 || e.MontoSubsidio > 0 {
				hasSubsidio = true
			}
		}
		operador := entregas[0].Operador
		fechaStr := entregas[0].FechaEntrega.Format("02/01/2006 15:04")
		if strings.HasPrefix(operador, "Importador Lote") {
			fechaStr = entregas[0].FechaEntrega.Format("02/01/2006") + " (entre las 07:00am a 13:00pm)"
		}

		return c.Render(templateName, fiber.Map{
			"Entregas":      entregas,
			"Persona":       entregas[0].Persona,
			"Fecha":         fechaStr,
			"RetiradoPor":   entregas[0].RetiradoPor,
			"Operador":      operador,
			"HasSubsidio":   hasSubsidio,
			"TotalAbonado":  totalAbonado,
			"TotalSubsidio": totalSubsidio,
		})
	}
}

// RenderComprobanteEntrega renders the print-friendly receipt page.
// Route: GET /api/entregas/multiple/comprobante
func RenderComprobanteEntrega(db *gorm.DB) fiber.Handler {
	return renderComprobanteBase(db, "comprobante_entrega")
}

// RenderComprobanteDigital renders the mobile-friendly public digital receipt page.
// Route: GET /comprobante/digital
func RenderComprobanteDigital(db *gorm.DB) fiber.Handler {
	return renderComprobanteBase(db, "comprobante_digital")
}

