package handlers

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"strconv"
	"strings"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"github.com/jung-kurt/gofpdf/v2"
	"golang.org/x/image/webp"
	"gorm.io/gorm"
)

// Helper to convert WebP base64 string to PNG bytes in memory for FPDF
func convertWebpBase64ToPng(base64Str string) (*bytes.Buffer, error) {
	if !strings.HasPrefix(base64Str, "data:image/webp;base64,") {
		return nil, fmt.Errorf("no webp prefix")
	}
	rawB64 := strings.TrimPrefix(base64Str, "data:image/webp;base64,")
	decoded, err := base64.StdEncoding.DecodeString(rawB64)
	if err != nil {
		return nil, err
	}
	
	img, err := webp.Decode(bytes.NewReader(decoded))
	if err != nil {
		return nil, err
	}

	// Normalise decoded image into a standard 8-bit RGBA model to prevent 16-bit depth errors in gofpdf
	bounds := img.Bounds()
	rgbaImg := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgbaImg, rgbaImg.Bounds(), img, bounds.Min, draw.Src)
	
	outBuf := new(bytes.Buffer)
	err = png.Encode(outBuf, rgbaImg)
	if err != nil {
		return nil, err
	}
	
	return outBuf, nil
}


// ExportSocioPDF generates a beautiful, clean PDF sheet for a single person.
// Route: GET /api/socios/:dni/pdf
func ExportSocioPDF(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		var p models.Persona
		if err := db.First(&p, "dni = ?", dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Beneficiario no encontrado")
		}

		var entregas []models.Entrega
		db.Preload("Articulo").Where("persona_dni = ?", dni).Order("fecha_entrega DESC").Limit(20).Find(&entregas)

		var autorizaciones []models.Autorizacion
		db.Where("titular_dni = ?", dni).Order("created_at DESC").Find(&autorizaciones)

		// 1. Initialize PDF (A4 Portrait, Unit: mm)
		pdf := gofpdf.New("P", "mm", "A4", "")
		tr := pdf.UnicodeTranslatorFromDescriptor("") // UTF-8 to Win-1252/ISO-8859-1 translator
		pdf.SetMargins(15, 15, 15)
		pdf.AddPage()

		// Title
		pdf.SetFillColor(240, 244, 248)
		pdf.Rect(15, 15, 180, 20, "F")

		pdf.SetFont("Arial", "B", 16)
		pdf.SetTextColor(12, 74, 110)
		pdf.Text(20, 29, tr("FICHA TERRITORIAL - ÁREA SOCIAL"))

		logoPath := "./logos/Logo_Sin_Fondo.png"
		if _, errLogo := os.Stat(logoPath); errLogo == nil {
			pdf.ImageOptions(logoPath, 160, 16.5, 30, 17, false, gofpdf.ImageOptions{ImageType: "PNG"}, 0, "")
		} else {
			pdf.SetFont("Arial", "B", 10)
			pdf.SetTextColor(100, 116, 139)
			pdf.Text(140, 27, tr("COMUNA DE FIGHIERA"))
		}

		pdf.Ln(25)

		// Personal Info Box
		pdf.SetFillColor(255, 255, 255)
		pdf.SetDrawColor(226, 232, 240)
		pdf.Rect(15, 40, 180, 50, "DF")

		pdf.SetFont("Arial", "B", 12)
		pdf.SetTextColor(15, 23, 42)
		pdf.Text(20, 48, tr(fmt.Sprintf("%s, %s", p.Apellido, p.Nombre)))

		// Badge for Calidad
		label := string(p.CalidadPersona)
		if l, ok := calidadLabels[p.CalidadPersona]; ok {
			label = l
		}
		pdf.SetFont("Arial", "B", 9)
		pdf.SetTextColor(220, 38, 38) // default red
		if p.CalidadPersona == models.CalidadNoRequiere {
			pdf.SetTextColor(22, 163, 74)
		} else if p.CalidadPersona == models.CalidadSituacionMedia {
			pdf.SetTextColor(245, 158, 11)
		}
		pdf.Text(130, 48, tr("Riesgo: "+label))

		pdf.SetFont("Arial", "", 10)
		pdf.SetTextColor(51, 65, 85)
		pdf.Text(20, 58, tr("DNI: "+p.DNI))
		pdf.Text(20, 66, tr("Dirección: "+valueOrDash(p.Direccion)))
		pdf.Text(20, 74, tr("Teléfono: "+valueOrDash(p.Telefono)))

		emailStr := "—"
		if p.Email != nil && *p.Email != "" {
			emailStr = *p.Email
		}
		pdf.Text(100, 58, tr("Email: "+emailStr))
		pdf.Text(100, 66, tr("Estado Ficha: "+string(p.Estado)))

		// Observaciones box
		pdf.Ln(55)
		pdf.SetFont("Arial", "B", 11)
		pdf.SetTextColor(12, 74, 110)
		pdf.Cell(0, 10, tr("Observaciones Técnicas"))
		pdf.Ln(8)
		pdf.SetFont("Arial", "", 9)
		pdf.SetTextColor(71, 85, 105)
		pdf.MultiCell(180, 5, tr(valueOrDash(p.ObservacionesTecnicas)), "1", "", false)

		// Deliveries list
		pdf.Ln(5)
		pdf.SetFont("Arial", "B", 11)
		pdf.SetTextColor(12, 74, 110)
		pdf.Cell(0, 10, tr("Historial de Entregas (Últimas 20)"))
		pdf.Ln(8)

		pdf.SetFont("Arial", "B", 9)
		pdf.SetFillColor(241, 245, 249)
		pdf.SetTextColor(15, 23, 42)
		pdf.CellFormat(30, 7, tr("Fecha"), "1", 0, "L", true, 0, "")
		pdf.CellFormat(45, 7, tr("Artículo"), "1", 0, "L", true, 0, "")
		pdf.CellFormat(15, 7, tr("Cant."), "1", 0, "R", true, 0, "")
		pdf.CellFormat(60, 7, tr("Retirado Por"), "1", 0, "L", true, 0, "")
		pdf.CellFormat(30, 7, tr("Operador"), "1", 1, "L", true, 0, "")

		pdf.SetFont("Arial", "", 8)
		pdf.SetTextColor(51, 65, 85)
		for _, e := range entregas {
			retBy := e.RetiradoPor
			if retBy == "" {
				retBy = "Titular"
			}
			
			// Dynamically split retBy into lines of max 26 characters
			var retByLines []string
			if len(retBy) > 28 {
				splitIdx := 28
				for i := 28; i > 10; i-- {
					if i < len(retBy) && (retBy[i] == ' ' || retBy[i] == '(') {
						splitIdx = i
						break
					}
				}
				part1 := strings.TrimSpace(retBy[:splitIdx])
				part2 := ""
				if splitIdx < len(retBy) {
					part2 = strings.TrimSpace(retBy[splitIdx:])
				}
				retByLines = append(retByLines, part1)
				if part2 != "" {
					retByLines = append(retByLines, part2)
				}
			} else {
				retByLines = append(retByLines, retBy)
			}

			opName := e.Operador
			if len(opName) > 16 {
				opName = opName[:14] + ".."
			}

			rowHeight := 6.0
			if len(retByLines) > 1 {
				rowHeight = 11.0
			}

			startX := pdf.GetX()
			startY := pdf.GetY()

			// Column 1 (Fecha)
			pdf.Rect(startX, startY, 30, rowHeight, "D")
			pdf.SetXY(startX, startY + (rowHeight - 6)/2)
			pdf.CellFormat(30, 6, tr(e.FechaEntrega.Format("02/01/2006 15:04")), "", 0, "L", false, 0, "")

			// Column 2 (Artículo)
			pdf.SetXY(startX + 30, startY)
			pdf.Rect(startX + 30, startY, 45, rowHeight, "D")
			pdf.SetXY(startX + 30, startY + (rowHeight - 6)/2)
			pdf.CellFormat(45, 6, tr(e.Articulo.Nombre), "", 0, "L", false, 0, "")

			// Column 3 (Cant.)
			pdf.SetXY(startX + 75, startY)
			pdf.Rect(startX + 75, startY, 15, rowHeight, "D")
			pdf.SetXY(startX + 75, startY + (rowHeight - 6)/2)
			pdf.CellFormat(15, 6, tr(fmt.Sprintf("%d", e.Cantidad)), "", 0, "R", false, 0, "")

			// Column 4 (Retirado Por) - Multi line!
			pdf.SetXY(startX + 90, startY)
			pdf.Rect(startX + 90, startY, 60, rowHeight, "D")
			if len(retByLines) > 1 {
				pdf.SetXY(startX + 90, startY + 1)
				pdf.CellFormat(60, 4.5, tr(retByLines[0]), "", 2, "L", false, 0, "")
				pdf.CellFormat(60, 4.5, tr(retByLines[1]), "", 0, "L", false, 0, "")
			} else {
				pdf.SetXY(startX + 90, startY + (rowHeight - 6)/2)
				pdf.CellFormat(60, 6, tr(retByLines[0]), "", 0, "L", false, 0, "")
			}

			// Column 5 (Operador)
			pdf.SetXY(startX + 150, startY)
			pdf.Rect(startX + 150, startY, 30, rowHeight, "D")
			pdf.SetXY(startX + 150, startY + (rowHeight - 6)/2)
			pdf.CellFormat(30, 6, tr(opName), "", 0, "L", false, 0, "")

			// Next row position
			pdf.SetXY(startX, startY + rowHeight)
		}

		// Signature footer at bottom (check page size to avoid overflow)
		pdf.SetY(250)
		pdf.SetDrawColor(0, 0, 0)
		pdf.Line(20, 260, 80, 260)
		pdf.Line(120, 260, 180, 260)

		pdf.SetFont("Arial", "B", 8)
		pdf.SetTextColor(15, 23, 42)
		pdf.Text(30, 265, "Firma Asistente Social")
		pdf.Text(130, 265, "Firma del Beneficiario")

		// If DNI photos exist, add them on a separate page
		if p.FotoDNI != "" || p.FotoDNIDorso != "" {
			pdf.AddPage()
			
			// Header for DNI page
			pdf.SetFillColor(240, 244, 248)
			pdf.Rect(15, 15, 180, 15, "F")
			pdf.SetFont("Arial", "B", 12)
			pdf.SetTextColor(12, 74, 110)
			pdf.Text(20, 25, tr("DOCUMENTACION - FOTOS DE DNI GUARDADAS"))
			
			pdf.SetFont("Arial", "B", 10)
			pdf.SetTextColor(100, 116, 139)
			pdf.Text(140, 24, tr("DNI: "+p.DNI))
			
			yPos := 40.0
			
			// Render Front DNI
			if p.FotoDNI != "" {
				pngBuf, err := convertWebpBase64ToPng(p.FotoDNI)
				if err == nil {
					imgName := fmt.Sprintf("foto_dni_frente_%s", p.DNI)
					pdf.RegisterImageOptionsReader(imgName, gofpdf.ImageOptions{ImageType: "PNG"}, pngBuf)
					
					pdf.SetFont("Arial", "B", 10)
					pdf.SetTextColor(51, 65, 85)
					pdf.Text(20, yPos, tr("Frente del DNI:"))
					
					pdf.ImageOptions(imgName, 20, yPos+4, 75, 48, false, gofpdf.ImageOptions{ImageType: "PNG"}, 0, "")
				}
			}
			
			// Render Back DNI
			if p.FotoDNIDorso != "" {
				pngBuf, err := convertWebpBase64ToPng(p.FotoDNIDorso)
				if err == nil {
					imgName := fmt.Sprintf("foto_dni_dorso_%s", p.DNI)
					pdf.RegisterImageOptionsReader(imgName, gofpdf.ImageOptions{ImageType: "PNG"}, pngBuf)
					
					pdf.SetFont("Arial", "B", 10)
					pdf.SetTextColor(51, 65, 85)
					
					xPos := 110.0
					if p.FotoDNI == "" {
						xPos = 20.0
					}
					pdf.Text(xPos, yPos, tr("Dorso del DNI:"))
					pdf.ImageOptions(imgName, xPos, yPos+4, 75, 48, false, gofpdf.ImageOptions{ImageType: "PNG"}, 0, "")
				}
			}
		}

		c.Set("Content-Type", "application/pdf")
		c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=Ficha_%s.pdf", p.DNI))
		return pdf.Output(c.Response().BodyWriter())
	}
}

// ExportInformeMensualPDF generates an executive monthly report in PDF.
// Route: GET /api/informes/mensual/pdf
func ExportInformeMensualPDF(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		now := time.Now()
		
		// Parse query parameters
		mesVal := c.Query("mes")
		anioVal := c.Query("anio")
		
		mes := int(now.Month())
		anio := now.Year()
		
		if m, err := strconv.Atoi(mesVal); err == nil && m >= 1 && m <= 12 {
			mes = m
		}
		if a, err := strconv.Atoi(anioVal); err == nil && a > 2000 {
			anio = a
		}

		// Enforce no future dates: if requested is in the future, fallback to current time
		if anio > now.Year() || (anio == now.Year() && mes > int(now.Month())) {
			mes = int(now.Month())
			anio = now.Year()
		}

		firstOfMonth := time.Date(anio, time.Month(mes), 1, 0, 0, 0, 0, now.Location())
		lastOfMonth := firstOfMonth.AddDate(0, 1, 0).Add(-time.Nanosecond)

		// Stats (excluding test users)
		var totalEntregas int64
		db.Model(&models.Entrega{}).Where("fecha_entrega >= ? AND fecha_entrega <= ? AND persona_dni NOT IN ('99999999', '99999998')", firstOfMonth, lastOfMonth).Count(&totalEntregas)

		var totalUnidades int
		db.Model(&models.Entrega{}).Where("fecha_entrega >= ? AND fecha_entrega <= ? AND persona_dni NOT IN ('99999999', '99999998')", firstOfMonth, lastOfMonth).Select("COALESCE(SUM(cantidad), 0)").Row().Scan(&totalUnidades)

		var totalPersonas int64
		db.Model(&models.Entrega{}).Where("fecha_entrega >= ? AND fecha_entrega <= ? AND persona_dni NOT IN ('99999999', '99999998')", firstOfMonth, lastOfMonth).Distinct("persona_dni").Count(&totalPersonas)

		var calidadStats []struct {
			CalidadPersona models.CalidadPersona
			TotalEntregas  int
			TotalUnidades  int
		}
		db.Model(&models.Entrega{}).
			Select("personas.calidad_persona, COUNT(entregas.id) as total_entregas, SUM(entregas.cantidad) as total_unidades").
			Joins("JOIN personas ON personas.dni = entregas.persona_dni").
			Where("entregas.fecha_entrega >= ? AND entregas.fecha_entrega <= ? AND entregas.persona_dni NOT IN ('99999999', '99999998')", firstOfMonth, lastOfMonth).
			Group("personas.calidad_persona").
			Scan(&calidadStats)

		// Fetch detailed list of assisted people during the period (excluding test users)
		var entregasDetalladas []models.Entrega
		db.Preload("Persona").Preload("Articulo").
			Where("fecha_entrega >= ? AND fecha_entrega <= ? AND persona_dni NOT IN ('99999999', '99999998')", firstOfMonth, lastOfMonth).
			Order("fecha_entrega ASC").
			Find(&entregasDetalladas)

		// 1. Initialize PDF
		pdf := gofpdf.New("P", "mm", "A4", "")
		tr := pdf.UnicodeTranslatorFromDescriptor("") // UTF-8 to Win-1252/ISO-8859-1 translator
		pdf.SetMargins(15, 15, 15)
		pdf.AddPage()

		// Title block
		pdf.SetFillColor(241, 245, 249)
		pdf.Rect(15, 15, 180, 25, "F")

		pdf.SetFont("Arial", "B", 16)
		pdf.SetTextColor(12, 74, 110)
		pdf.Text(20, 27, tr("REPORTE EJECUTIVO MENSUAL"))
		
		pdf.SetFont("Arial", "B", 9)
		pdf.SetTextColor(100, 116, 139)
		pdf.Text(20, 34, tr(fmt.Sprintf("ÁREA SOCIAL FIGHIERA - PERÍODO: %02d/%d", mes, anio)))

		logoPath := "./logos/Logo_Sin_Fondo.png"
		if _, errLogo := os.Stat(logoPath); errLogo == nil {
			pdf.ImageOptions(logoPath, 160, 17.5, 30, 20, false, gofpdf.ImageOptions{ImageType: "PNG"}, 0, "")
		}

		pdf.Ln(30)

		// Highlight stats
		pdf.SetFont("Arial", "B", 11)
		pdf.SetTextColor(15, 23, 42)
		pdf.Cell(0, 10, tr("Resumen General de Asistencia"))
		pdf.Ln(7)

		pdf.SetFont("Arial", "", 9)
		pdf.Cell(0, 5, tr(fmt.Sprintf("- Total de entregas registradas en el mes: %d", totalEntregas)))
		pdf.Ln(5)
		pdf.Cell(0, 5, tr(fmt.Sprintf("- Total de unidades/insumos entregados: %d", totalUnidades)))
		pdf.Ln(5)
		pdf.Cell(0, 5, tr(fmt.Sprintf("- Total de beneficiarios únicos asistidos: %d", totalPersonas)))
		pdf.Ln(7)

		// Breakdowns by Vulnerability
		pdf.SetFont("Arial", "B", 11)
		pdf.SetTextColor(12, 74, 110)
		pdf.Cell(0, 10, tr("Distribución por Nivel de Vulnerabilidad"))
		pdf.Ln(7)

		pdf.SetFont("Arial", "B", 8)
		pdf.SetFillColor(226, 232, 240)
		pdf.CellFormat(100, 6, tr("Vulnerabilidad / Riesgo"), "1", 0, "L", true, 0, "")
		pdf.CellFormat(40, 6, tr("Total Entregas"), "1", 0, "R", true, 0, "")
		pdf.CellFormat(40, 6, tr("Insumos Entregados"), "1", 1, "R", true, 0, "")

		pdf.SetFont("Arial", "", 8)
		pdf.SetTextColor(51, 65, 85)
		for _, s := range calidadStats {
			label := string(s.CalidadPersona)
			if l, ok := calidadLabels[s.CalidadPersona]; ok {
				label = l
			}
			pdf.CellFormat(100, 5, tr(label), "1", 0, "L", false, 0, "")
			pdf.CellFormat(40, 5, tr(fmt.Sprintf("%d", s.TotalEntregas)), "1", 0, "R", false, 0, "")
			pdf.CellFormat(40, 5, tr(fmt.Sprintf("%d", s.TotalUnidades)), "1", 1, "R", false, 0, "")
		}

		// Beneficiarios Assistidos Detailed Table
		pdf.Ln(5)
		pdf.SetFont("Arial", "B", 11)
		pdf.SetTextColor(12, 74, 110)
		pdf.Cell(0, 10, tr("Detalle de Insumos Entregados por Beneficiario"))
		pdf.Ln(7)

		pdf.SetFont("Arial", "B", 8)
		pdf.SetFillColor(226, 232, 240)
		pdf.SetTextColor(15, 23, 42)
		pdf.CellFormat(25, 6, tr("Fecha"), "1", 0, "L", true, 0, "")
		pdf.CellFormat(25, 6, tr("DNI"), "1", 0, "L", true, 0, "")
		pdf.CellFormat(60, 6, tr("Nombre y Apellido"), "1", 0, "L", true, 0, "")
		pdf.CellFormat(45, 6, tr("Insumo / Artículo"), "1", 0, "L", true, 0, "")
		pdf.CellFormat(15, 6, tr("Cant."), "1", 0, "R", true, 0, "")
		pdf.CellFormat(10, 6, tr("Rec."), "1", 1, "C", true, 0, "") // "Rec" is third-party indicator

		pdf.SetFont("Arial", "", 7)
		pdf.SetTextColor(51, 65, 85)
		for _, e := range entregasDetalladas {
			thirdParty := "T"
			if e.RetiradoPor == "Titular" || e.RetiradoPor == "" {
				thirdParty = "—"
			}
			fullName := fmt.Sprintf("%s, %s", e.Persona.Apellido, e.Persona.Nombre)
			if len(fullName) > 35 {
				fullName = fullName[:33] + ".."
			}
			artName := e.Articulo.Nombre
			if len(artName) > 25 {
				artName = artName[:23] + ".."
			}

			pdf.CellFormat(25, 5, tr(e.FechaEntrega.Format("02/01/06 15:04")), "1", 0, "L", false, 0, "")
			pdf.CellFormat(25, 5, tr(e.PersonaDNI), "1", 0, "L", false, 0, "")
			pdf.CellFormat(60, 5, tr(fullName), "1", 0, "L", false, 0, "")
			pdf.CellFormat(45, 5, tr(artName), "1", 0, "L", false, 0, "")
			pdf.CellFormat(15, 5, tr(fmt.Sprintf("%d", e.Cantidad)), "1", 0, "R", false, 0, "")
			pdf.CellFormat(10, 5, tr(thirdParty), "1", 1, "C", false, 0, "")
		}

		// Policy note
		pdf.Ln(5)
		pdf.SetFillColor(254, 243, 199)
		pdf.SetDrawColor(251, 191, 36)
		pdf.Rect(15, pdf.GetY(), 180, 12, "DF")
		pdf.SetFont("Arial", "B", 7)
		pdf.SetTextColor(146, 64, 14)
		pdf.Text(18, pdf.GetY()+5, tr("Nota de Auditoría: "))
		pdf.SetFont("Arial", "", 7)
		pdf.Text(42, pdf.GetY()+5, tr("Reporte mensual parametrizado. Los retiros marcados con 'T' indican retiro por terceros autorizados."))
		pdf.Text(18, pdf.GetY()+9, tr("Todos los registros de stock y beneficiarios están encriptados en base local SQLite."))

		// Footer signatures
		pdf.SetY(260)
		pdf.SetDrawColor(0, 0, 0)
		pdf.Line(20, 268, 80, 268)
		pdf.Line(120, 268, 180, 268)

		pdf.SetFont("Arial", "B", 8)
		pdf.SetTextColor(15, 23, 42)
		pdf.Text(30, 273, tr("Responsable de Área Social"))
		pdf.Text(130, 273, tr("Secretaría de Comuna de Fighiera"))

		c.Set("Content-Type", "application/pdf")
		c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=Reporte_Mensual_%02d_%d.pdf", mes, anio))
		return pdf.Output(c.Response().BodyWriter())
	}
}

// ExportGrupoPDF generates a full PDF summary for a family group.
// Includes: group info, active alerts, members with income breakdown, delivery history.
// Route: GET /api/v1/grupos-familiares/:id/pdf
func ExportGrupoPDF(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := strconv.ParseUint(c.Params("id"), 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID inválido")
		}

		var grupo models.GrupoFamiliar
		if err := db.Preload("Integrantes").First(&grupo, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Grupo no encontrado")
		}

		// Build DNI index and income totals in one pass
		dnis := make([]string, 0, len(grupo.Integrantes))
		nombreMap := make(map[string]string, len(grupo.Integrantes))
		var ingresoTotal, ingresoFormal, ingresoInformal float64
		for _, p := range grupo.Integrantes {
			dnis = append(dnis, p.DNI)
			nombreMap[p.DNI] = p.Nombre + " " + p.Apellido
			ingresoFormal += p.IngresosFormales
			ingresoInformal += p.IngresosInformales
			ingresoTotal += p.IngresosFormales + p.IngresosInformales
		}

		// Batch-load alerts (3 queries)
		var alertLines []string
		if len(dnis) > 0 {
			var fichasGen []models.FichaGenero
			db.Select("persona_dni", "nivel_riesgo", "tiene_denuncia").
				Where("persona_dni IN ?", dnis).Find(&fichasGen)
			for _, fg := range fichasGen {
				n := nombreMap[fg.PersonaDNI]
				if fg.NivelRiesgo == "Alto" {
					alertLines = append(alertLines, "Riesgo Alto (Genero): "+n)
				}
				if fg.TieneDenuncia {
					alertLines = append(alertLines, "Denuncia en Curso: "+n)
				}
			}

			var fichasDisc []models.FichaDiscapacidad
			db.Select("persona_dni", "tiene_cud", "vencimiento_cud").
				Where("persona_dni IN ?", dnis).Find(&fichasDisc)
			for _, fd := range fichasDisc {
				if fd.TieneCUD && fd.VencimientoCUD != "" {
					if vDate, errP := time.Parse("2006-01-02", fd.VencimientoCUD); errP == nil && vDate.Before(time.Now()) {
						alertLines = append(alertLines, "CUD Vencido: "+nombreMap[fd.PersonaDNI])
					}
				}
			}

			var fichasNin []models.FichaNinez
			db.Select("persona_dni", "tiene_medida_excepcional").
				Where("persona_dni IN ?", dnis).Find(&fichasNin)
			for _, fn := range fichasNin {
				if fn.TieneMedidaExcepcional {
					alertLines = append(alertLines, "Medida Excepcional (Ninhez): "+nombreMap[fn.PersonaDNI])
				}
			}
		}

		// Last 15 deliveries across all members
		var entregas []models.Entrega
		if len(dnis) > 0 {
			db.Preload("Persona").Preload("Articulo").
				Where("persona_dni IN ?", dnis).
				Order("fecha_entrega DESC").
				Limit(15).
				Find(&entregas)
		}

		// --- Build PDF ---
		pdf := gofpdf.New("P", "mm", "A4", "")
		tr := pdf.UnicodeTranslatorFromDescriptor("")
		pdf.SetMargins(15, 15, 15)
		pdf.AddPage()

		moneyStr := func(v float64) string {
			if v == 0 {
				return "—"
			}
			return fmt.Sprintf("$%d", int64(v))
		}
		truncate := func(s string, max int) string {
			if len(s) > max {
				return s[:max-2] + ".."
			}
			return s
		}

		// ── Header ──────────────────────────────────────────────
		pdf.SetFillColor(240, 244, 248)
		pdf.Rect(15, 15, 180, 20, "F")
		pdf.SetFont("Arial", "B", 14)
		pdf.SetTextColor(12, 74, 110)
		pdf.Text(20, 29, tr(fmt.Sprintf("FICHA GRUPAL #%d  —  AREA SOCIAL", grupo.ID)))
		logoPath := "./logos/Logo_Sin_Fondo.png"
		if _, errL := os.Stat(logoPath); errL == nil {
			pdf.ImageOptions(logoPath, 160, 16.5, 30, 17, false, gofpdf.ImageOptions{ImageType: "PNG"}, 0, "")
		} else {
			pdf.SetFont("Arial", "B", 9)
			pdf.SetTextColor(100, 116, 139)
			pdf.Text(142, 27, tr("COMUNA DE FIGHIERA"))
		}
		pdf.SetFont("Arial", "", 8)
		pdf.SetTextColor(100, 116, 139)
		pdf.Text(20, 36, tr("Emision: "+time.Now().Format("02/01/2006 15:04")))

		// ── Group info ──────────────────────────────────────────
		pdf.SetFillColor(255, 255, 255)
		pdf.SetDrawColor(226, 232, 240)
		pdf.Rect(15, 42, 180, 20, "DF")
		pdf.SetFont("Arial", "", 9)
		pdf.SetTextColor(51, 65, 85)
		pdf.Text(20, 50, tr("Vivienda: "+valueOrDash(grupo.ViviendaTipo)))
		pdf.Text(80, 50, tr("Tenencia: "+valueOrDash(grupo.Tenencia)))
		if grupo.Observaciones != "" {
			obs := grupo.Observaciones
			if len(obs) > 80 {
				obs = obs[:78] + ".."
			}
			pdf.Text(20, 58, tr("Obs: "+obs))
		}

		currentY := 68.0

		// ── Alerts (if any) ─────────────────────────────────────
		if len(alertLines) > 0 {
			pdf.SetY(currentY)
			pdf.SetFont("Arial", "B", 9)
			pdf.SetTextColor(153, 27, 27)
			pdf.Cell(0, 6, tr("Alertas Activas"))
			pdf.Ln(5.5)
			pdf.SetFont("Arial", "", 8)
			pdf.SetTextColor(127, 29, 29)
			for _, a := range alertLines {
				pdf.Cell(5, 4.5, "")
				pdf.Cell(0, 4.5, tr("* "+a))
				pdf.Ln(4.5)
			}
			currentY = pdf.GetY() + 3
		}

		// ── Members table ────────────────────────────────────────
		pdf.SetY(currentY)
		pdf.SetFont("Arial", "B", 10)
		pdf.SetTextColor(12, 74, 110)
		pdf.Cell(0, 7, tr(fmt.Sprintf("Integrantes (%d)", len(grupo.Integrantes))))
		pdf.Ln(6)

		pdf.SetFont("Arial", "B", 7)
		pdf.SetFillColor(226, 232, 240)
		pdf.SetTextColor(15, 23, 42)
		pdf.CellFormat(32, 5.5, tr("Parentesco"), "1", 0, "L", true, 0, "")
		pdf.CellFormat(50, 5.5, tr("Nombre y Apellido"), "1", 0, "L", true, 0, "")
		pdf.CellFormat(22, 5.5, tr("DNI"), "1", 0, "L", true, 0, "")
		pdf.CellFormat(34, 5.5, tr("Ocupacion"), "1", 0, "L", true, 0, "")
		pdf.CellFormat(14, 5.5, tr("Formal"), "1", 0, "R", true, 0, "")
		pdf.CellFormat(14, 5.5, tr("Informal"), "1", 0, "R", true, 0, "")
		pdf.CellFormat(14, 5.5, tr("Total"), "1", 1, "R", true, 0, "")

		pdf.SetFont("Arial", "", 7)
		pdf.SetTextColor(51, 65, 85)
		altRow := false
		for _, p := range grupo.Integrantes {
			if altRow {
				pdf.SetFillColor(248, 250, 252)
			} else {
				pdf.SetFillColor(255, 255, 255)
			}
			parentTag := models.ParentescoLabel(p.Parentesco)
			if p.HabilitadoAsistencia {
				parentTag = "[HAB] " + parentTag
			}
			rowTotal := p.IngresosFormales + p.IngresosInformales
			pdf.CellFormat(32, 5, tr(truncate(parentTag, 20)), "1", 0, "L", true, 0, "")
			pdf.CellFormat(50, 5, tr(truncate(p.Apellido+", "+p.Nombre, 30)), "1", 0, "L", true, 0, "")
			pdf.CellFormat(22, 5, tr(p.DNI), "1", 0, "L", true, 0, "")
			pdf.CellFormat(34, 5, tr(truncate(valueOrDash(p.Ocupacion), 22)), "1", 0, "L", true, 0, "")
			pdf.CellFormat(14, 5, tr(moneyStr(p.IngresosFormales)), "1", 0, "R", true, 0, "")
			pdf.CellFormat(14, 5, tr(moneyStr(p.IngresosInformales)), "1", 0, "R", true, 0, "")
			pdf.CellFormat(14, 5, tr(moneyStr(rowTotal)), "1", 1, "R", true, 0, "")
			altRow = !altRow
		}

		// Total row
		pdf.SetFont("Arial", "B", 7)
		pdf.SetFillColor(236, 253, 245)
		pdf.SetTextColor(5, 150, 105)
		pdf.CellFormat(138, 5, tr("TOTAL GRUPAL"), "1", 0, "R", true, 0, "")
		pdf.CellFormat(14, 5, tr(moneyStr(ingresoFormal)), "1", 0, "R", true, 0, "")
		pdf.CellFormat(14, 5, tr(moneyStr(ingresoInformal)), "1", 0, "R", true, 0, "")
		pdf.CellFormat(14, 5, tr(moneyStr(ingresoTotal)), "1", 1, "R", true, 0, "")

		pdf.Ln(4)

		// ── Delivery history ─────────────────────────────────────
		pdf.SetFont("Arial", "B", 10)
		pdf.SetTextColor(12, 74, 110)
		pdf.Cell(0, 7, tr("Historial de Entregas del Grupo (ultimas 15)"))
		pdf.Ln(6)

		if len(entregas) == 0 {
			pdf.SetFont("Arial", "I", 8)
			pdf.SetTextColor(100, 116, 139)
			pdf.Cell(0, 5, tr("Sin entregas registradas para este grupo."))
			pdf.Ln(5)
		} else {
			pdf.SetFont("Arial", "B", 7)
			pdf.SetFillColor(226, 232, 240)
			pdf.SetTextColor(15, 23, 42)
			pdf.CellFormat(22, 5.5, tr("Fecha"), "1", 0, "L", true, 0, "")
			pdf.CellFormat(50, 5.5, tr("Integrante"), "1", 0, "L", true, 0, "")
			pdf.CellFormat(58, 5.5, tr("Articulo"), "1", 0, "L", true, 0, "")
			pdf.CellFormat(15, 5.5, tr("Cant."), "1", 0, "C", true, 0, "")
			pdf.CellFormat(35, 5.5, tr("Retirado Por"), "1", 1, "L", true, 0, "")

			pdf.SetFont("Arial", "", 7)
			pdf.SetTextColor(51, 65, 85)
			altRow = false
			for _, e := range entregas {
				if altRow {
					pdf.SetFillColor(248, 250, 252)
				} else {
					pdf.SetFillColor(255, 255, 255)
				}
				retPor := e.RetiradoPor
				if retPor == "" {
					retPor = "Titular"
				}
				pdf.CellFormat(22, 5, tr(e.FechaEntrega.Format("02/01/2006")), "1", 0, "L", true, 0, "")
				pdf.CellFormat(50, 5, tr(truncate(e.Persona.Nombre+" "+e.Persona.Apellido, 30)), "1", 0, "L", true, 0, "")
				pdf.CellFormat(58, 5, tr(truncate(e.Articulo.Nombre, 36)), "1", 0, "L", true, 0, "")
				pdf.CellFormat(15, 5, tr(fmt.Sprintf("%d", e.Cantidad)), "1", 0, "C", true, 0, "")
				pdf.CellFormat(35, 5, tr(truncate(retPor, 22)), "1", 1, "L", true, 0, "")
				altRow = !altRow
			}
		}

		// Legend
		pdf.Ln(2)
		pdf.SetFont("Arial", "I", 6.5)
		pdf.SetTextColor(100, 116, 139)
		pdf.Cell(0, 4, tr("[HAB] = Integrante habilitado para recibir mercaderia / asistencia directa."))
		pdf.Ln(4)

		// ── Signatures ───────────────────────────────────────────
		pdf.SetY(255)
		pdf.SetDrawColor(0, 0, 0)
		pdf.Line(20, 262, 80, 262)
		pdf.Line(120, 262, 180, 262)
		pdf.SetFont("Arial", "B", 8)
		pdf.SetTextColor(15, 23, 42)
		pdf.Text(24, 267, tr("Responsable de Area Social"))
		pdf.Text(124, 267, tr("Secretaria de la Comuna"))

		c.Set("Content-Type", "application/pdf")
		c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=Grupo_Familiar_%d.pdf", grupo.ID))
		return pdf.Output(c.Response().BodyWriter())
	}
}

// ExportInformeBarrioPDF generates a PDF report comparing deliveries and subsidies per barrio.
// Route: GET /api/informes/barrio/pdf
func ExportInformeBarrioPDF(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		now := time.Now()
		mes := int(now.Month())
		anio := now.Year()
		if m, err := strconv.Atoi(c.Query("mes")); err == nil && m >= 1 && m <= 12 {
			mes = m
		}
		if a, err := strconv.Atoi(c.Query("anio")); err == nil && a >= 2000 {
			anio = a
		}

		loc, _ := time.LoadLocation("America/Argentina/Buenos_Aires")
		desde := time.Date(anio, time.Month(mes), 1, 0, 0, 0, 0, loc)
		hasta := desde.AddDate(0, 1, 0)

		// Get Operator who generated the report
		operator := "sistema"
		if emailVal, ok := c.Locals("UserEmail").(string); ok {
			operator = emailVal
		}

		// Retrieve counts and sums of entregas per barrio (excluding test user DNI)
		var rawEntregas []struct {
			Barrio        string
			TotalEntregas int
			TotalUnidades int
		}
		db.Model(&models.Entrega{}).
			Select("COALESCE(personas.barrio, '') as barrio, COUNT(entregas.id) as total_entregas, SUM(entregas.cantidad) as total_unidades").
			Joins("JOIN personas ON personas.dni = entregas.persona_dni").
			Where("entregas.fecha_entrega >= ? AND entregas.fecha_entrega < ? AND entregas.persona_dni NOT IN ('99999999', '99999998')", desde, hasta).
			Group("personas.barrio").
			Scan(&rawEntregas)

		// Retrieve counts and sums of subsidios per barrio (excluding test user DNI & ANULADO status)
		var rawSubsidios []struct {
			Barrio     string
			TotalVales int
			MontoVales float64
		}
		db.Model(&models.Subsidio{}).
			Select("COALESCE(personas.barrio, '') as barrio, COUNT(subsidios.id) as total_vales, SUM(subsidios.monto) as monto_vales").
			Joins("JOIN personas ON personas.dni = subsidios.persona_dni").
			Where("subsidios.fecha_emision >= ? AND subsidios.fecha_emision < ? AND subsidios.estado != 'ANULADO' AND subsidios.persona_dni NOT IN ('99999999', '99999998')", desde, hasta).
			Group("personas.barrio").
			Scan(&rawSubsidios)

		barrioMap := map[string]map[string]interface{}{
			"Barrio Nista": {
				"Nombre": "Barrio Nista", "Entregas": 0, "Unidades": 0, "Vales": 0, "Monto": 0.0,
			},
			"Barrio Costa": {
				"Nombre": "Barrio Costa", "Entregas": 0, "Unidades": 0, "Vales": 0, "Monto": 0.0,
			},
			"Fighiera": {
				"Nombre": "Fighiera (Pueblo)", "Entregas": 0, "Unidades": 0, "Vales": 0, "Monto": 0.0,
			},
			"": {
				"Nombre": "No especificado / Otro", "Entregas": 0, "Unidades": 0, "Vales": 0, "Monto": 0.0,
			},
		}

		for _, item := range rawEntregas {
			bKey := item.Barrio
			if _, ok := barrioMap[bKey]; !ok {
				bKey = ""
			}
			barrioMap[bKey]["Entregas"] = barrioMap[bKey]["Entregas"].(int) + item.TotalEntregas
			barrioMap[bKey]["Unidades"] = barrioMap[bKey]["Unidades"].(int) + item.TotalUnidades
		}

		for _, item := range rawSubsidios {
			bKey := item.Barrio
			if _, ok := barrioMap[bKey]; !ok {
				bKey = ""
			}
			barrioMap[bKey]["Vales"] = barrioMap[bKey]["Vales"].(int) + item.TotalVales
			barrioMap[bKey]["Monto"] = barrioMap[bKey]["Monto"].(float64) + item.MontoVales
		}

		// Initialize PDF
		pdf := gofpdf.New("P", "mm", "A4", "")
		tr := pdf.UnicodeTranslatorFromDescriptor("")
		pdf.SetMargins(15, 15, 15)
		pdf.AddPage()

		// Header background
		pdf.SetFillColor(240, 244, 248)
		pdf.Rect(15, 15, 180, 22, "F")

		pdf.SetFont("Arial", "B", 13)
		pdf.SetTextColor(12, 74, 110)
		pdf.Text(20, 27, tr("INFORME DE ASISTENCIA Y SUBSIDIOS POR BARRIO"))
		pdf.SetFont("Arial", "", 9)
		pdf.SetTextColor(100, 116, 139)
		pdf.Text(20, 33, tr(fmt.Sprintf("Periodo: %02d/%d | Generado por: %s", mes, anio, operator)))

		logoPath := "./logos/Logo_Sin_Fondo.png"
		if _, errLogo := os.Stat(logoPath); errLogo == nil {
			pdf.ImageOptions(logoPath, 162, 17, 28, 16, false, gofpdf.ImageOptions{ImageType: "PNG"}, 0, "")
		}

		pdf.Ln(28)

		// Table header
		pdf.SetFont("Arial", "B", 9)
		pdf.SetFillColor(30, 41, 59)
		pdf.SetTextColor(255, 255, 255)
		
		colWidths := []float64{45, 30, 35, 30, 40}
		headers := []string{"Barrio / Zona", "Entregas (Donac.)", "Insumos (Unidades)", "Vales Emitidos", "Monto Subsidios"}
		for i, h := range headers {
			align := "L"
			if i > 0 {
				align = "R"
			}
			pdf.CellFormat(colWidths[i], 9, tr(h), "1", 0, align, true, 0, "")
		}
		pdf.Ln(-1)

		// Table rows
		pdf.SetFont("Arial", "", 9)
		pdf.SetTextColor(30, 41, 59)
		
		keys := []string{"Barrio Nista", "Barrio Costa", "Fighiera", ""}
		var totalEntregas, totalUnidades, totalVales int
		var totalMonto float64

		for i, k := range keys {
			if i%2 == 0 {
				pdf.SetFillColor(248, 250, 252)
			} else {
				pdf.SetFillColor(255, 255, 255)
			}
			
			data := barrioMap[k]
			name := data["Nombre"].(string)
			entregasCount := data["Entregas"].(int)
			unidadesCount := data["Unidades"].(int)
			valesCount := data["Vales"].(int)
			montoSum := data["Monto"].(float64)

			pdf.CellFormat(colWidths[0], 8, tr(name), "1", 0, "L", true, 0, "")
			pdf.CellFormat(colWidths[1], 8, tr(fmt.Sprintf("%d", entregasCount)), "1", 0, "R", true, 0, "")
			pdf.CellFormat(colWidths[2], 8, tr(fmt.Sprintf("%d", unidadesCount)), "1", 0, "R", true, 0, "")
			pdf.CellFormat(colWidths[3], 8, tr(fmt.Sprintf("%d", valesCount)), "1", 0, "R", true, 0, "")
			pdf.CellFormat(colWidths[4], 8, tr(fmt.Sprintf("$%.2f", montoSum)), "1", 0, "R", true, 0, "")
			pdf.Ln(-1)

			totalEntregas += entregasCount
			totalUnidades += unidadesCount
			totalVales += valesCount
			totalMonto += montoSum
		}

		// Totals Row
		pdf.SetFont("Arial", "B", 9)
		pdf.SetFillColor(241, 245, 249)
		pdf.CellFormat(colWidths[0], 8, tr("TOTAL GENERAL"), "1", 0, "L", true, 0, "")
		pdf.CellFormat(colWidths[1], 8, tr(fmt.Sprintf("%d", totalEntregas)), "1", 0, "R", true, 0, "")
		pdf.CellFormat(colWidths[2], 8, tr(fmt.Sprintf("%d", totalUnidades)), "1", 0, "R", true, 0, "")
		pdf.CellFormat(colWidths[3], 8, tr(fmt.Sprintf("%d", totalVales)), "1", 0, "R", true, 0, "")
		pdf.CellFormat(colWidths[4], 8, tr(fmt.Sprintf("$%.2f", totalMonto)), "1", 0, "R", true, 0, "")
		pdf.Ln(12)

		// Explanatory Section / Audit Info
		pdf.SetFont("Arial", "B", 10)
		pdf.SetTextColor(12, 74, 110)
		pdf.CellFormat(180, 6, tr("Analisis y Diagnostico de Vulnerabilidad Territorial"), "", 1, "L", false, 0, "")
		pdf.Ln(2)
		pdf.SetFont("Arial", "", 8.5)
		pdf.SetTextColor(71, 85, 105)
		pdf.MultiCell(180, 4.5, tr("Este informe consolida las donaciones (entregas directas de insumos) y subsidios (vales de garrafas y salud/medicamento) registradas durante el periodo seleccionado, organizadas segun el barrio de residencia del beneficiario declarado en su ficha social. Permite identificar de manera cuantificable las zonas con mayores demandas y vulnerabilidades relativas de la localidad, sirviendo de base para la planificacion estrategica y asignacion presupuestaria del Area Social de la Comuna."), "", "J", false)

		// Footer Line & Signatures
		pdf.SetY(255)
		pdf.SetDrawColor(203, 213, 225)
		pdf.Line(15, 252, 195, 252)
		pdf.SetY(257)
		pdf.SetFont("Arial", "I", 7)
		pdf.SetTextColor(148, 163, 184)
		pdf.CellFormat(180, 5, tr("P.I.G.S. - Plataforma Integral de Gestion Social - Comuna de Fighiera"), "", 1, "C", false, 0, "")

		filename := fmt.Sprintf("informe_barrios_%d_%02d.pdf", anio, mes)
		c.Set("Content-Type", "application/pdf")
		c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s", filename))
		return pdf.Output(c.Response().BodyWriter())
	}
}
