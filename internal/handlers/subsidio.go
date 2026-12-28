package handlers

import (
	"area-social-fighiera/internal/config"
	"area-social-fighiera/internal/models"
	"area-social-fighiera/internal/services"
	"bytes"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jung-kurt/gofpdf/v2"
	"gorm.io/gorm"
)

// CrearSubsidio handles generating a new subsidy voucher for a citizen.
func CrearSubsidio(db *gorm.DB, cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.FormValue("dni")
		tipo := c.FormValue("tipo") // "GARRAFA", "MEDICAMENTO"
		montoStr := c.FormValue("monto")
		observaciones := c.FormValue("observaciones")

		// 1. Validate DNI & Persona
		var persona models.Persona
		if err := db.Where("dni = ?", DNIFormateado(dni)).First(&persona).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString(
				"<div class='bg-red-50 border border-red-200 text-red-800 p-3 rounded-lg text-sm'>Beneficiario no encontrado.</div>",
			)
		}

		// Do NOT update persona.Telefono in database to preserve the primary contact number

		// 2. Validate Type: accept legacy types or any dynamic SUBSIDIO article
		// 2. Validate Type: accept legacy types, dynamic, or customized 'OTRO'
		if tipo == "OTRO" {
			tipo = strings.TrimSpace(c.FormValue("tipo_personalizado"))
			if tipo == "" {
				tipo = "PERSONALIZADO"
			}
		}

		tipoValido := tipo == "GARRAFA" || tipo == "MEDICAMENTO" || tipo == "PERSONALIZADO"
		if !tipoValido {
			var count int64
			db.Model(&models.Articulo{}).Where("categoria = ? AND nombre = ?", "SUBSIDIO", tipo).Count(&count)
			if count > 0 {
				tipoValido = true
			} else {
				// Permitir tipos dinámicos de texto libre ingresados en caliente
				tipoValido = true
			}
		}

		// 3. Parse Monto (Permitir strings/letras)
		var monto float64
		isOrdenDeCompra := false
		montoStrClean := strings.TrimSpace(montoStr)

		// Verificar si el monto ingresado tiene letras o no es un flotante directo
		if _, err := fmt.Sscanf(montoStrClean, "%f", &monto); err != nil || monto <= 0 {
			// Es un String (Ej: "orden de compra", "pañales", "pendiente contaduría")
			monto = 0.0
			isOrdenDeCompra = true
		}

		// Get active operator username
		operatorUsername := c.Locals("UserEmail").(string)

		// 4. Calculate correlative voucher number (MAX+1 in transaction, isolated ranges)
		var maxNum uint
		if persona.DNI == "99999999" || persona.DNI == "99999998" {
			db.Model(&models.Subsidio{}).
				Where("persona_dni IN ('99999999', '99999998')").
				Select("COALESCE(MAX(numero_voucher), 99000000)").
				Row().
				Scan(&maxNum)
		} else {
			db.Model(&models.Subsidio{}).
				Where("persona_dni NOT IN ('99999999', '99999998')").
				Select("COALESCE(MAX(numero_voucher), 0)").
				Row().
				Scan(&maxNum)
		}

		// 5. Create Subsidio
		obsClean := strings.TrimSpace(observaciones)
		if isOrdenDeCompra {
			extraObs := fmt.Sprintf("ORDEN DE COMPRA: %s.", montoStrClean)
			if obsClean == "" {
				obsClean = extraObs
			} else {
				obsClean = extraObs + " | " + obsClean
			}
		} else if obsClean == "" {
			obsClean = "Autorizado por Clarisa Moffa"
		}

		sub := models.Subsidio{
			UUID:           uuid.New().String(),
			NumeroVoucher:  maxNum + 1,
			Tipo:           strings.ToUpper(tipo),
			PersonaDNI:     persona.DNI,
			Monto:          monto,
			Estado:         "EMITIDO",
			FechaEmision:   time.Now(),
			OperadorEmisor: operatorUsername,
			Observaciones:  obsClean,
		}

		if err := db.Create(&sub).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString(
				"<div class='bg-red-50 border border-red-200 text-red-800 p-3 rounded-lg text-sm'>Error al guardar el subsidio en la base de datos.</div>",
			)
		}

		// Enviar notificación a la Caja de Cobranza con enlace a la planilla diaria
		planillaUrl := fmt.Sprintf("%s/subsidios/diarios", c.BaseURL())
		var subject string
		var body string
		if isOrdenDeCompra {
			subject = fmt.Sprintf("[ORDEN DE COMPRA] Solicitud de Liquidación - DNI %s", persona.DNI)
			body = fmt.Sprintf(`
<div style="font-family: Arial, sans-serif; max-width: 600px; margin: auto; border: 1px solid #e2e8f0; padding: 20px; border-radius: 8px;">
  <h2 style="color: #b45309; margin-top: 0; border-bottom: 2px solid #f59e0b; padding-bottom: 10px;">Solicitud de Orden de Compra</h2>
  <p style="color: #334155; font-size: 14px;">Se ha registrado una solicitud de <strong>Orden de Compra</strong> para ser procesada y valorizada por el departamento de Contaduría:</p>
  <div style="background-color: #fffbeb; border: 1px solid #fef3c7; padding: 15px; border-radius: 6px; margin: 20px 0;">
    <p style="margin: 5px 0; font-size: 14px; color: #1e293b;"><strong>• Beneficiario:</strong> %s, %s</p>
    <p style="margin: 5px 0; font-size: 14px; color: #1e293b;"><strong>• DNI:</strong> %s</p>
    <p style="margin: 5px 0; font-size: 14px; color: #1e293b;"><strong>• Detalle / Insumo:</strong> %s</p>
    <p style="margin: 5px 0; font-size: 14px; color: #1e293b;"><strong>• Especificación:</strong> %s</p>
    <p style="margin: 5px 0; font-size: 14px; color: #1e293b;"><strong>• Autorizado por:</strong> %s</p>
  </div>
  <p style="color: #475569; font-size: 13px;"><em>Nota: Contaduría deberá valorizar esta solicitud y emitir la orden correspondiente al beneficiario.</em></p>
  <p style="color: #64748b; font-size: 12px; margin-top: 20px; border-top: 1px solid #e2e8f0; padding-top: 10px;">Área Social - Comuna de Fighiera. Sistema de Gestión Automatizado.</p>
</div>
`, persona.Apellido, persona.Nombre, persona.DNI, sub.Tipo, obsClean, operatorUsername)
		} else {
			subject = fmt.Sprintf("[SUBSIDIO] Autorización de Retiro por Caja - DNI %s", persona.DNI)
			body = fmt.Sprintf(`
<div style="font-family: Arial, sans-serif; max-width: 600px; margin: auto; border: 1px solid #e2e8f0; padding: 20px; border-radius: 8px;">
  <h2 style="color: #0f172a; margin-top: 0; border-bottom: 2px solid #3b82f6; padding-bottom: 10px;">Autorización de Retiro por Caja</h2>
  <p style="color: #334155; font-size: 14px;">Se ha registrado una nueva orden de subsidio para ser cobrada por caja en la Comuna de Fighiera:</p>
  <div style="background-color: #f8fafc; border: 1px solid #e2e8f0; padding: 15px; border-radius: 6px; margin: 20px 0;">
    <p style="margin: 5px 0; font-size: 14px; color: #1e293b;"><strong>• Beneficiario:</strong> %s, %s</p>
    <p style="margin: 5px 0; font-size: 14px; color: #1e293b;"><strong>• DNI:</strong> %s</p>
    <p style="margin: 5px 0; font-size: 14px; color: #1e293b;"><strong>• Retira / Subsidio de:</strong> %s</p>
    <p style="margin: 5px 0; font-size: 14px; color: #1e293b;"><strong>• Monto Autorizado:</strong> $%.2f</p>
    <p style="margin: 5px 0; font-size: 14px; color: #1e293b;"><strong>• Aprobado por:</strong> %s</p>
  </div>
  <p style="text-align: center; margin-top: 25px; margin-bottom: 25px;">
    <a href="%s" style="background-color: #2563eb; color: white; padding: 12px 20px; border-radius: 8px; text-decoration: none; font-weight: bold; font-size: 13px; display: inline-block;">Ver Planilla de Retiros Diarios</a>
  </p>
  <p style="color: #64748b; font-size: 12px; margin-bottom: 0;">Área Social - Comuna de Fighiera. Sistema de Gestión Automatizado.</p>
</div>
`, persona.Apellido, persona.Nombre, persona.DNI, sub.Tipo, sub.Monto, obsClean, planillaUrl)
		}

		cobranzaEmail := "Contaduria-fighiera@hotmail.com"
		if persona.DNI == "99999999" || persona.DNI == "99999998" {
			cobranzaEmail = ""
		}
		errMail := services.SendEmail(cfg, cobranzaEmail, subject, body)
		var mailNotice string
		if errMail != nil {
			mailNotice = fmt.Sprintf(`
				<div class="mt-2 text-xs text-rose-700 font-bold bg-rose-50 border border-rose-100 p-2.5 rounded-lg">
					⚠️ Error al enviar email a Contaduría: %s. Por favor notifique manualmente.
				</div>
			`, errMail.Error())
		} else {
			mailNotice = fmt.Sprintf(`
				<div class="mt-2 text-xs text-emerald-800 font-bold bg-emerald-100/50 border border-emerald-200 p-2.5 rounded-lg flex items-center gap-1.5">
					<svg class="h-4 w-4 shrink-0 text-emerald-600" fill="none" viewBox="0 0 24 24" stroke="currentColor">
						<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M3 19v-8.93a2 2 0 01.89-1.664l8-4.75a2 2 0 012.22 0l8 4.75A2 2 0 0121 10.07V19M3 19a2 2 0 002 2h14a2 2 0 002-2M3 19l6.75-4.5M21 19l-6.75-4.5M3 10l6.75 4.5M21 10l-6.75 4.5m0 0l-2.25-1.5a2 2 0 00-2.22 0l-2.25 1.5" />
					</svg>
					Documentación enviada con éxito por email a Contaduría (%s).
				</div>
			`, cobranzaEmail)
		}

		// Direct print button
		printBtnHtml := fmt.Sprintf(`
			<div class="mt-3 p-3.5 bg-slate-100 border border-slate-200 rounded-xl space-y-2 text-left">
				<div class="text-xs text-slate-800 font-bold">
					¿Imprimir o Guardar en A4?
					<span class="block text-[10px] text-slate-500 font-medium mt-0.5">Abrir comprobante para imprimir o descargar en PDF:</span>
				</div>
				<a href="/subsidios/comprobante/%s" target="_blank" class="w-full justify-center px-4 py-2.5 bg-slate-800 hover:bg-slate-900 text-white font-bold rounded-lg text-xs transition-colors shadow-sm inline-flex items-center gap-1.5">
					<svg class="h-5 w-5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor">
						<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M17 17h2a2 2 0 002-2v-4a2 2 0 00-2-2H5a2 2 0 00-2 2v4a2 2 0 002 2h2m2 4h10a2 2 0 002-2v-4a2 2 0 00-2-2H9a2 2 0 00-2 2v4a2 2 0 002 2zm8-12V5a2 2 0 00-2-2H9a2 2 0 00-2 2v4h8z" />
					</svg>
					Imprimir / Guardar PDF
				</a>
			</div>
		`, sub.UUID)

		// Return success, reload the list, and trigger reloading the UI list
		return c.SendString(fmt.Sprintf(`
			<div class="bg-emerald-50 border border-emerald-200 text-emerald-800 p-4 rounded-xl text-sm mb-4">
				<div class="flex items-center gap-2 mb-1">
					<span class="inline-flex items-center px-2.5 py-1 rounded-lg bg-emerald-600 text-white text-xs font-black">VALE #%d</span>
					<span class="font-bold">¡Subsidio emitido con éxito!</span>
				</div>
				%s
				%s
				<script>
					setTimeout(() => {
						const listBtn = document.getElementById('btn-reload-subsidios');
						if(listBtn) listBtn.click();
					}, 500);
				</script>
			</div>
		`, sub.NumeroVoucher, mailNotice, printBtnHtml))
	}
}

// GetSubsidios lists and filters all active/redeemed subsidies for the admin panel.
func GetSubsidios(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		queryDni := c.Query("dni")
		queryTipo := c.Query("tipo")
		queryEstado := c.Query("estado")
		queryNumero := c.Query("numero")

		var subsidios []models.Subsidio
		tx := db.Preload("Persona").Order("fecha_emision desc")

		if queryDni != "" {
			tx = tx.Where("persona_dni = ?", DNIFormateado(queryDni))
		}
		if queryTipo != "" {
			tx = tx.Where("tipo = ?", queryTipo)
		}
		if queryEstado != "" {
			tx = tx.Where("estado = ?", queryEstado)
		}
		if queryNumero != "" {
			tx = tx.Where("numero_voucher = ?", queryNumero)
		}

		if err := tx.Find(&subsidios).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al consultar subsidios.")
		}

		// Load dynamic subsidy types from inventory for filter dropdown
		var tiposSubsidio []models.Articulo
		db.Where("categoria = ?", "SUBSIDIO").Order("nombre ASC").Find(&tiposSubsidio)

		// Render the view
		return c.Render("admin_subsidios", fiber.Map{
			"Subsidios":     subsidios,
			"TiposSubsidio": tiposSubsidio,
			"QueryDni":      queryDni,
			"QueryTipo":     queryTipo,
			"QueryEstado":   queryEstado,
			"QueryNumero":   queryNumero,
			"Area":          "asistencia",
		})
	}
}

// GetComprobanteSubsidio renders the printable double-coupon layout page.
func GetComprobanteSubsidio(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		uuidParam := c.Params("uuid")

		var sub models.Subsidio
		if err := db.Preload("Persona").Where("uuid = ?", uuidParam).First(&sub).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Comprobante de subsidio no encontrado.")
		}

		// Build verification URL for QR code
		verifyUrl := fmt.Sprintf("%s/subsidios/verificar/%s", c.BaseURL(), sub.UUID)
		qrUrl := fmt.Sprintf("https://api.qrserver.com/v1/create-qr-code/?size=150x150&data=%s", url.QueryEscape(verifyUrl))

		// Build WhatsApp share URL
		var msgText string
		if sub.Tipo == "GARRAFA" {
			msgText = fmt.Sprintf("Hola %s %s, el Área Social de la Comuna de Fighiera ha emitido su vale de Garrafa Social. Puede ver y presentar su comprobante/código QR desde el siguiente enlace: %s", sub.Persona.Nombre, sub.Persona.Apellido, verifyUrl)
		} else {
			msgText = fmt.Sprintf("Hola %s %s, el Área Social de la Comuna de Fighiera ha emitido su subsidio de %s por un monto de $%.2f. Puede ver y presentar su comprobante/código QR desde el siguiente enlace: %s", sub.Persona.Nombre, sub.Persona.Apellido, sub.Tipo, sub.Monto, verifyUrl)
		}

		waUrl := ""
		if sub.Persona.Telefono != "" {
			telClean := FormatPhoneForWhatsApp(sub.Persona.Telefono)
			waUrl = "https://wa.me/" + telClean + "?text=" + FormatMessageForURL(msgText)
		} else {
			waUrl = "https://api.whatsapp.com/send?text=" + FormatMessageForURL(msgText)
		}

		emisorDisplay := obtenerNombreMostrarOperador(db, sub.OperadorEmisor)

		return c.Render("components/comprobante_subsidio", fiber.Map{
			"Subsidio":              sub,
			"QrUrl":                 qrUrl,
			"VerifyUrl":             verifyUrl,
			"FechaForm":             sub.FechaEmision.Format("02/01/2006"),
			"WaUrl":                 waUrl,
			"OperadorEmisorDisplay": emisorDisplay,
			"Layout":                "", // Raw render without main sidebar layout wrapper
		})
	}
}

// VerificarSubsidio checks and displays the current state of a subsidy voucher.
func VerificarSubsidio(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		uuidParam := c.Params("uuid")

		var sub models.Subsidio
		if err := db.Preload("Persona").Where("uuid = ?", uuidParam).First(&sub).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Vale de subsidio no encontrado o no válido.")
		}

		// Check if checking user is logged in
		isLoggedIn := false
		operator := ""
		if emailVal := c.Locals("UserEmail"); emailVal != nil {
			if emailStr, ok := emailVal.(string); ok {
				isLoggedIn = true
				operator = emailStr
			}
		}

		emisorDisplay := obtenerNombreMostrarOperador(db, sub.OperadorEmisor)

		return c.Render("verificar_subsidio", fiber.Map{
			"Subsidio":              sub,
			"IsLoggedIn":            isLoggedIn,
			"Operator":              operator,
			"FechaEmisionForm":      sub.FechaEmision.Format("02/01/2006 15:04"),
			"OperadorEmisorDisplay": emisorDisplay,
			"FechaCobroForm": func() string {
				if sub.FechaCobro != nil {
					return sub.FechaCobro.Format("02/01/2006 15:04")
				}
				return ""
			}(),
			"Layout": "", // raw template for mobile view scan
		})
	}
}

// CanjearSubsidio changes the state of the subsidy to COBRADO (redeemed).
func CanjearSubsidio(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		uuidParam := c.Params("uuid")

		operator := ""
		if emailVal, ok := c.Locals("UserEmail").(string); ok {
			operator = emailVal
		} else {
			operator = "sistema"
		}

		var sub models.Subsidio
		if err := db.Preload("Persona").Where("uuid = ?", uuidParam).First(&sub).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString(
				"<div class='bg-red-50 border border-red-200 text-red-800 p-3 rounded-lg text-sm'>Vale no encontrado.</div>",
			)
		}

		if sub.Estado != "EMITIDO" {
			return c.Status(fiber.StatusBadRequest).SendString(
				fmt.Sprintf("<div class='bg-red-50 border border-red-200 text-red-800 p-3 rounded-lg text-sm'>Este vale no está activo (Estado actual: %s).</div>", sub.Estado),
			)
		}

		now := time.Now()
		sub.Estado = "COBRADO"
		sub.FechaCobro = &now
		sub.OperadorCobrador = &operator

		if err := db.Save(&sub).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString(
				"<div class='bg-red-50 border border-red-200 text-red-800 p-3 rounded-lg text-sm'>Error al registrar el cobro en base de datos.</div>",
			)
		}

		// Re-render verification card dynamically inside the scanner
		return c.SendString(fmt.Sprintf(`
			<div class="bg-emerald-50 border border-emerald-200 text-emerald-800 p-4 rounded-xl text-center shadow-inner space-y-2 animate-fade-in">
				<svg class="h-12 w-12 text-emerald-600 mx-auto" fill="none" viewBox="0 0 24 24" stroke="currentColor">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2.5" d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z" />
				</svg>
				<h4 class="text-lg font-bold">¡Canje Registrado con Éxito!</h4>
				<p class="text-xs text-emerald-700">El vale de DNI %s por %s ha sido marcado como COBRADO.</p>
				<script>
					// Recargar la pagina de verificación en 2 segundos
					setTimeout(() => { window.location.reload(); }, 2000);
				</script>
			</div>
		`, sub.PersonaDNI, func() string {
			if sub.Tipo == "GARRAFA" {
				return "Garrafa Social"
			}
			return fmt.Sprintf("$%.2f (Medicamentos)", sub.Monto)
		}()))
	}
}

// CanjearSubsidioPublico allows cashier validation via a passcode submitted in the form if the user is not authenticated.
func CanjearSubsidioPublico(db *gorm.DB, cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		uuidParam := c.Params("uuid")

		// 1. Check if logged in first
		isLoggedIn := false
		operator := ""
		if emailVal, ok := c.Locals("UserEmail").(string); ok && emailVal != "" {
			isLoggedIn = true
			operator = emailVal
		}

		// 2. If not logged in, verify the PIN
		if !isLoggedIn {
			submittedPin := c.FormValue("pin")
			correctPin := os.Getenv("PIN_CAJA")
			if correctPin == "" {
				correctPin = cfg.GatePassword
			}
			if correctPin == "" {
				correctPin = "fighiera2026"
			}

			if submittedPin == "" || submittedPin != correctPin {
				return c.Status(fiber.StatusUnauthorized).SendString(
					"<div class='bg-red-50 border border-red-200 text-red-800 p-3 rounded-lg text-sm text-center font-bold'>PIN de Caja incorrecto o vacío.</div>",
				)
			}
			operator = "Cajero Comuna (PIN)"
		}

		var sub models.Subsidio
		if err := db.Preload("Persona").Where("uuid = ?", uuidParam).First(&sub).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString(
				"<div class='bg-red-50 border border-red-200 text-red-800 p-3 rounded-lg text-sm text-center font-bold'>Vale no encontrado.</div>",
			)
		}

		if sub.Estado != "EMITIDO" {
			return c.Status(fiber.StatusBadRequest).SendString(
				fmt.Sprintf("<div class='bg-red-50 border border-red-200 text-red-800 p-3 rounded-lg text-sm text-center font-bold'>Este vale ya no está activo (Estado actual: %s).</div>", sub.Estado),
			)
		}

		now := time.Now()
		sub.Estado = "COBRADO"
		sub.FechaCobro = &now
		sub.OperadorCobrador = &operator

		if err := db.Save(&sub).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString(
				"<div class='bg-red-50 border border-red-200 text-red-800 p-3 rounded-lg text-sm text-center font-bold'>Error al registrar el cobro en base de datos.</div>",
			)
		}

		// Re-render verification card dynamically inside the scanner
		return c.SendString(fmt.Sprintf(`
			<div class="bg-emerald-50 border border-emerald-200 text-emerald-800 p-4 rounded-xl text-center shadow-inner space-y-2 animate-fade-in">
				<svg class="h-12 w-12 text-emerald-600 mx-auto" fill="none" viewBox="0 0 24 24" stroke="currentColor">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2.5" d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z" />
				</svg>
				<h4 class="text-lg font-bold">¡Canje Registrado con Éxito!</h4>
				<p class="text-xs text-emerald-700 font-medium">El vale de DNI %s por %s ha sido marcado como COBRADO por %s.</p>
				<script>
					// Recargar la pagina de verificación en 2 segundos
					setTimeout(() => { window.location.reload(); }, 2000);
				</script>
			</div>
		`, sub.PersonaDNI, func() string {
			if sub.Tipo == "GARRAFA" {
				return "Garrafa Social"
			}
			return fmt.Sprintf("$%.2f (Medicamentos)", sub.Monto)
		}(), operator))
	}
}

// GetSubsidiosFichaSocio returns the HTML partial table of subsidies for a citizen's profile.
func GetSubsidiosFichaSocio(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var subsidios []models.Subsidio
		if err := db.Where("persona_dni = ?", DNIFormateado(dni)).Order("fecha_emision desc").Find(&subsidios).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al consultar el historial de subsidios.")
		}

		// Render a simple partial rows or list
		html := ""
		if len(subsidios) == 0 {
			html = `<div class="text-center py-6 text-slate-400 text-xs">No se han emitido vales o subsidios para esta persona.</div>`
		} else {
			html += `<div class="overflow-x-auto"><table class="min-w-full divide-y divide-slate-100 text-xs text-left">
				<thead>
					<tr class="text-slate-400 font-semibold bg-slate-50/50">
						<th class="py-2.5 px-3">Nro.</th>
						<th class="py-2.5 px-3">Fecha</th>
						<th class="py-2.5 px-3">Tipo</th>
						<th class="py-2.5 px-3 text-right">Monto</th>
						<th class="py-2.5 px-3 text-center">Estado</th>
						<th class="py-2.5 px-3">Emisor</th>
						<th class="py-2.5 px-3 text-right">Acciones</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-slate-100 font-medium">`
			for _, s := range subsidios {
				tipoLabel := s.Tipo
				if s.Tipo == "GARRAFA" {
					tipoLabel = "Garrafa Social"
				} else if s.Tipo == "MEDICAMENTO" {
					tipoLabel = "Medicamento / Salud"
				}

				montoLabel := fmt.Sprintf("$%.2f", s.Monto)

				statusBadge := ""
				switch s.Estado {
				case "EMITIDO":
					statusBadge = `<span class="inline-flex items-center px-2 py-0.5 rounded-full text-[10px] font-bold bg-amber-50 text-amber-700 border border-amber-100">Emitido</span>`
				case "COBRADO":
					statusBadge = `<span class="inline-flex items-center px-2 py-0.5 rounded-full text-[10px] font-bold bg-emerald-50 text-emerald-700 border border-emerald-100">Cobrado</span>`
				case "ANULADO":
					statusBadge = `<span class="inline-flex items-center px-2 py-0.5 rounded-full text-[10px] font-bold bg-rose-50 text-rose-700 border border-rose-100">Anulado</span>`
				}

				nroLabel := "-"
				if s.NumeroVoucher > 0 {
					nroLabel = fmt.Sprintf("#%d", s.NumeroVoucher)
				}

				html += fmt.Sprintf(`
					<tr class="hover:bg-slate-50/50">
						<td class="py-2 px-3 font-mono font-black text-indigo-600">%s</td>
						<td class="py-2 px-3 text-slate-500">%s</td>
						<td class="py-2 px-3 text-slate-700 font-semibold">%s</td>
						<td class="py-2 px-3 text-right text-slate-900">%s</td>
						<td class="py-2 px-3 text-center">%s</td>
						<td class="py-2 px-3 text-slate-400">%s</td>
						<td class="py-2 px-3 text-right space-x-1.5">
							<a href="/subsidios/comprobante/%s" target="_blank" class="text-primary-600 hover:text-primary-700 inline-flex items-center gap-1 font-semibold">
								Reimprimir
							</a>
						</td>
					</tr>`,
					nroLabel,
					s.FechaEmision.Format("02/01/2006"),
					tipoLabel,
					montoLabel,
					statusBadge,
					obtenerNombreMostrarOperador(db, s.OperadorEmisor),
					s.UUID,
				)
			}
			html += `</tbody></table></div>`
		}

		return c.SendString(html)
	}
}

// AnularSubsidio cancels an active subsidy voucher, preventing it from being redeemed.
func AnularSubsidio(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		uuidParam := c.Params("uuid")

		var sub models.Subsidio
		if err := db.Where("uuid = ?", uuidParam).First(&sub).Error; err != nil {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"success": false,
				"message": "Subsidio no encontrado.",
			})
		}

		if sub.Estado != "EMITIDO" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"success": false,
				"message": fmt.Sprintf("No se puede anular un subsidio con estado: %s", sub.Estado),
			})
		}

		sub.Estado = "ANULADO"
		if err := db.Save(&sub).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"success": false,
				"message": "Error al guardar los cambios en la base de datos.",
			})
		}

		return c.JSON(fiber.Map{
			"success": true,
			"message": "Subsidio anulado correctamente.",
		})
	}
}

// ExportarInformeDiarioSubsidiosPDF generates a PDF report of all subsidies emitted today.
// Route: GET /api/v1/mercaderia/subsidios/informe-diario/pdf
func ExportarInformeDiarioSubsidiosPDF(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		loc, _ := time.LoadLocation("America/Argentina/Buenos_Aires")
		now := time.Now().In(loc)
		desde := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
		hasta := desde.AddDate(0, 0, 1)

		var subsidios []models.Subsidio
		db.Preload("Persona").
			Where("fecha_emision >= ? AND fecha_emision < ? AND persona_dni NOT IN ('99999999', '99999998')", desde, hasta).
			Order("numero_voucher ASC").
			Find(&subsidios)

		// Get operator who generated the report
		operator := "sistema"
		if emailVal, ok := c.Locals("UserEmail").(string); ok {
			operator = emailVal
		}

		// Initialize PDF
		pdf := gofpdf.New("P", "mm", "A4", "")
		tr := pdf.UnicodeTranslatorFromDescriptor("")
		pdf.SetMargins(15, 15, 15)
		pdf.AddPage()

		// Header background
		pdf.SetFillColor(240, 244, 248)
		pdf.Rect(15, 15, 180, 22, "F")

		pdf.SetFont("Arial", "B", 14)
		pdf.SetTextColor(12, 74, 110)
		pdf.Text(20, 27, tr("INFORME DIARIO DE SUBSIDIOS EMITIDOS"))
		pdf.SetFont("Arial", "", 9)
		pdf.SetTextColor(100, 116, 139)
		pdf.Text(20, 33, tr(fmt.Sprintf("Fecha: %s | Generado por: %s", now.Format("02/01/2006 15:04"), operator)))

		// Logo
		logoPath := "./logos/Logo_Sin_Fondo.png"
		if _, errLogo := os.Stat(logoPath); errLogo == nil {
			pdf.ImageOptions(logoPath, 162, 17, 28, 16, false, gofpdf.ImageOptions{ImageType: "PNG"}, 0, "")
		}

		pdf.Ln(28)

		if len(subsidios) == 0 {
			pdf.SetFont("Arial", "I", 11)
			pdf.SetTextColor(150, 150, 150)
			pdf.CellFormat(180, 20, tr("No se registraron subsidios emitidos en el dia de hoy."), "", 1, "C", false, 0, "")
		} else {
			// Table header
			pdf.SetFont("Arial", "B", 8)
			pdf.SetFillColor(30, 41, 59)
			pdf.SetTextColor(255, 255, 255)
			colWidths := []float64{15, 35, 45, 25, 22, 20, 18}
			headers := []string{"Nro.", "Tipo", "Beneficiario", "DNI", "Monto", "Emisor", "Estado"}
			for i, h := range headers {
				align := "L"
				if h == "Monto" || h == "Nro." {
					align = "R"
				} else if h == "Estado" {
					align = "C"
				}
				pdf.CellFormat(colWidths[i], 8, tr(h), "1", 0, align, true, 0, "")
			}
			pdf.Ln(-1)

			// Table rows
			pdf.SetFont("Arial", "", 7)
			pdf.SetTextColor(30, 41, 59)
			var totalMonto float64
			for i, s := range subsidios {
				if i%2 == 0 {
					pdf.SetFillColor(248, 250, 252)
				} else {
					pdf.SetFillColor(255, 255, 255)
				}

				nroStr := fmt.Sprintf("%d", s.NumeroVoucher)
				tipoLabel := s.Tipo
				if s.Tipo == "GARRAFA" {
					tipoLabel = "Garrafa Social"
				} else if s.Tipo == "MEDICAMENTO" {
					tipoLabel = "Medicamento/Salud"
				}
				nombre := fmt.Sprintf("%s, %s", s.Persona.Apellido, s.Persona.Nombre)
				if len(nombre) > 28 {
					nombre = nombre[:28] + "..."
				}
				montoStr := fmt.Sprintf("$%.2f", s.Monto)
				emisorStr := obtenerNombreMostrarOperador(db, s.OperadorEmisor)
				if len(emisorStr) > 16 {
					emisorStr = emisorStr[:14] + ".."
				}

				estadoStr := s.Estado
				if len(estadoStr) > 3 {
					estadoStr = strings.ToUpper(estadoStr[:3])
				}

				pdf.CellFormat(colWidths[0], 6, tr(nroStr), "1", 0, "R", true, 0, "")
				pdf.CellFormat(colWidths[1], 6, tr(tipoLabel), "1", 0, "L", true, 0, "")
				pdf.CellFormat(colWidths[2], 6, tr(nombre), "1", 0, "L", true, 0, "")
				pdf.CellFormat(colWidths[3], 6, tr(s.PersonaDNI), "1", 0, "L", true, 0, "")
				pdf.CellFormat(colWidths[4], 6, tr(montoStr), "1", 0, "R", true, 0, "")
				pdf.CellFormat(colWidths[5], 6, tr(emisorStr), "1", 0, "L", true, 0, "")
				pdf.CellFormat(colWidths[6], 6, tr(estadoStr), "1", 0, "C", true, 0, "")
				pdf.Ln(-1)

				totalMonto += s.Monto

				// Page break if needed
				if pdf.GetY() > 270 {
					pdf.AddPage()
					// Re-draw header
					pdf.SetFont("Arial", "B", 8)
					pdf.SetFillColor(30, 41, 59)
					pdf.SetTextColor(255, 255, 255)
					for j, h := range headers {
						align := "L"
						if h == "Monto" || h == "Nro." {
							align = "R"
						} else if h == "Estado" {
							align = "C"
						}
						pdf.CellFormat(colWidths[j], 8, tr(h), "1", 0, align, true, 0, "")
					}
					pdf.Ln(-1)
					pdf.SetFont("Arial", "", 7)
					pdf.SetTextColor(30, 41, 59)
				}
			}

			// Totals row
			pdf.Ln(3)
			pdf.SetFont("Arial", "B", 9)
			pdf.SetTextColor(12, 74, 110)
			pdf.CellFormat(95, 8, tr(fmt.Sprintf("Total Vouchers Emitidos: %d", len(subsidios))), "", 0, "L", false, 0, "")
			pdf.CellFormat(85, 8, tr(fmt.Sprintf("Monto Total: $%.2f", totalMonto)), "", 1, "R", false, 0, "")
		}

		// Footer line
		pdf.Ln(5)
		pdf.SetDrawColor(226, 232, 240)
		pdf.Line(15, pdf.GetY(), 195, pdf.GetY())
		pdf.Ln(3)
		pdf.SetFont("Arial", "I", 7)
		pdf.SetTextColor(150, 150, 150)
		pdf.CellFormat(180, 5, tr("P.I.G.S. - Plataforma Integral de Gestion Social - Comuna de Fighiera"), "", 1, "C", false, 0, "")

		// Output
		var buf bytes.Buffer
		if err := pdf.Output(&buf); err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al generar el PDF.")
		}

		filename := fmt.Sprintf("informe_subsidios_%s.pdf", now.Format("2006-01-02"))
		c.Set("Content-Type", "application/pdf")
		c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s", filename))
		c.Set("X-Content-Type-Options", "nosniff")
		return c.Send(buf.Bytes())
	}
}

// obtenerNombreMostrarOperador checks if the username belongs to Asistencia Directa/Mercadería area,
// and if so, returns "Asistencia Directa" instead of their personal username/name.
func obtenerNombreMostrarOperador(db *gorm.DB, username string) string {
	uLower := strings.ToLower(username)
	if uLower == "asistencia_op" || uLower == "asistencia" || uLower == "mercaderia" {
		return "Asistencia Directa"
	}
	var u models.Usuario
	if db.Where("username = ?", username).Limit(1).Find(&u).Error == nil && u.ID != 0 {
		if u.AreaAsignada == "ASISTENCIA" || u.AreaAsignada == "MERCADERIA" {
			return "Asistencia Directa"
		}
	}
	return username
}
