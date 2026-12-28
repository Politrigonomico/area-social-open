package handlers

import (
	"fmt"
	"strings"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// calidadLabels maps the internal enum values to human-readable Spanish labels
// used in the printable card.
var calidadLabels = map[models.CalidadPersona]string{
	models.CalidadCriticaPobreza:    "Crítica - Pobreza",
	models.CalidadCriticaLaboral:    "Crítica - Laboral",
	models.CalidadCriticaCatastrofe: "Crítica - Catástrofe",
	models.CalidadCriticaViolencia:  "Crítica - Violencia",
	models.CalidadCriticaNinez:      "Crítica - Niñez",
	models.CalidadSituacionMedia:    "Situación Media",
	models.CalidadNoRequiere:        "No Requiere Asistencia",
}

// GetFichaImprimible returns a print-optimized HTML card for a persona
// identified by its DNI. It preloads recent delivery history and active
// authorizations so the social worker can carry a complete snapshot to the
// field.
//
// Route: GET /api/v1/personas/:dni/ficha-imprimible
func GetFichaImprimible(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")

		// 1. Fetch persona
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

		// 2. Last 20 deliveries (most recent first)
		var entregas []models.Entrega
		db.Preload("Articulo").
			Where("persona_dni = ?", dni).
			Order("fecha_entrega DESC").
			Limit(20).
			Find(&entregas)

		// 3. Active authorizations
		var autorizaciones []models.Autorizacion
		db.Where("titular_dni = ?", dni).
			Order("created_at DESC").
			Find(&autorizaciones)

		// 4. Build and return HTML
		html := buildFichaHTML(persona, entregas, autorizaciones)

		c.Set("Content-Type", "text/html; charset=utf-8")
		return c.SendString(html)
	}
}

// buildFichaHTML generates a self-contained, print-optimized HTML document.
func buildFichaHTML(p models.Persona, entregas []models.Entrega, autorizaciones []models.Autorizacion) string {
	var b strings.Builder

	email := "—"
	if p.Email != nil && *p.Email != "" {
		email = *p.Email
	}

	calidad := string(p.CalidadPersona)
	if label, ok := calidadLabels[p.CalidadPersona]; ok {
		calidad = label
	}
	if calidad == "" {
		calidad = "Sin clasificar"
	}

	// Determine badge color based on severity
	badgeColor := "#6b7280" // gray default
	if strings.HasPrefix(string(p.CalidadPersona), "CRITICA_") {
		badgeColor = "#dc2626" // red for critical
	} else if p.CalidadPersona == models.CalidadSituacionMedia {
		badgeColor = "#f59e0b" // amber
	} else if p.CalidadPersona == models.CalidadNoRequiere {
		badgeColor = "#16a34a" // green
	}

	b.WriteString(`<!DOCTYPE html>
<html lang="es">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>Ficha - ` + p.Apellido + `, ` + p.Nombre + `</title>
<style>
  *, *::before, *::after { box-sizing: border-box; margin: 0; padding: 0; }
  body {
    font-family: 'Segoe UI', Arial, sans-serif;
    font-size: 11pt;
    color: #1a1a1a;
    padding: 20mm;
    background: #fff;
  }
  .header {
    display: flex;
    justify-content: space-between;
    align-items: flex-start;
    border-bottom: 3px solid #1e3a5f;
    padding-bottom: 12px;
    margin-bottom: 16px;
  }
  .header h1 { font-size: 18pt; color: #1e3a5f; }
  .header .subtitle { font-size: 9pt; color: #555; margin-top: 2px; }
  .header .badge {
    display: inline-block;
    padding: 4px 12px;
    border-radius: 4px;
    color: #fff;
    font-weight: bold;
    font-size: 9pt;
    text-transform: uppercase;
  }
  .section { margin-bottom: 14px; }
  .section-title {
    font-size: 11pt;
    font-weight: bold;
    color: #1e3a5f;
    border-bottom: 1px solid #cbd5e1;
    padding-bottom: 3px;
    margin-bottom: 8px;
  }
  .grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 4px 24px;
  }
  .field { display: flex; gap: 6px; }
  .field-label { font-weight: 600; min-width: 100px; color: #374151; }
  .field-value { color: #1a1a1a; }
  .obs-box {
    background: #f8fafc;
    border: 1px solid #e2e8f0;
    border-radius: 4px;
    padding: 8px;
    min-height: 40px;
    font-size: 10pt;
    white-space: pre-wrap;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 9pt;
  }
  th {
    background: #1e3a5f;
    color: #fff;
    padding: 5px 8px;
    text-align: left;
    font-weight: 600;
  }
  td { padding: 4px 8px; border-bottom: 1px solid #e5e7eb; }
  tr:nth-child(even) { background: #f9fafb; }
  .footer {
    margin-top: 24px;
    padding-top: 10px;
    border-top: 1px solid #cbd5e1;
    font-size: 8pt;
    color: #888;
    display: flex;
    justify-content: space-between;
  }
  .firma {
    margin-top: 40px;
    display: flex;
    justify-content: space-between;
  }
  .firma-line {
    width: 200px;
    border-top: 1px solid #333;
    text-align: center;
    padding-top: 4px;
    font-size: 9pt;
    color: #555;
  }
  @media print {
    body { padding: 10mm; }
    .no-print { display: none; }
    @page { size: A4; margin: 10mm; }
  }
</style>
</head>
<body>
`)

	// Header
	b.WriteString(`<div class="header">
  <div>
    <h1>` + p.Apellido + `, ` + p.Nombre + `</h1>
    <div class="subtitle">Área Social — Comuna de Fighiera</div>
  </div>
  <div style="text-align:right">
    <span class="badge" style="background:` + badgeColor + `">` + calidad + `</span>
    <div style="margin-top:4px;font-size:9pt;color:#555;">DNI: ` + p.DNI + `</div>
  </div>
</div>
`)

	// Personal data
	b.WriteString(`<div class="section">
  <div class="section-title">Datos Personales</div>
  <div class="grid">
    <div class="field"><span class="field-label">DNI:</span><span class="field-value">` + p.DNI + `</span></div>
    <div class="field"><span class="field-label">Estado:</span><span class="field-value">` + string(p.Estado) + `</span></div>
    <div class="field"><span class="field-label">Teléfono:</span><span class="field-value">` + valueOrDash(p.Telefono) + `</span></div>
    <div class="field"><span class="field-label">Dirección:</span><span class="field-value">` + valueOrDash(p.Direccion) + `</span></div>
    <div class="field"><span class="field-label">Email:</span><span class="field-value">` + email + `</span></div>
    <div class="field"><span class="field-label">Calidad:</span><span class="field-value">` + calidad + `</span></div>
  </div>
</div>
`)

	// Observations
	b.WriteString(`<div class="section">
  <div class="section-title">Observaciones Generales</div>
  <div class="obs-box">` + valueOrDash(p.Observaciones) + `</div>
</div>
<div class="section">
  <div class="section-title">Observaciones Técnicas</div>
  <div class="obs-box">` + valueOrDash(p.ObservacionesTecnicas) + `</div>
</div>
`)

	// Delivery history
	b.WriteString(`<div class="section">
  <div class="section-title">Historial de Entregas (últimas 20)</div>`)
	if len(entregas) == 0 {
		b.WriteString(`<p style="color:#888;font-size:10pt;">Sin entregas registradas.</p>`)
	} else {
		b.WriteString(`<table>
    <thead><tr><th>Fecha</th><th>Artículo</th><th>Categoría</th><th>Cant.</th><th>Retirado Por</th><th>Operador</th></tr></thead>
    <tbody>`)
		for _, e := range entregas {
			retBy := e.RetiradoPor
			if retBy == "" {
				retBy = "Titular"
			}
			b.WriteString(fmt.Sprintf(`<tr><td>%s</td><td>%s</td><td>%s</td><td>%d</td><td>%s</td><td>%s</td></tr>`,
				e.FechaEntrega.Format("02/01/2006 15:04"),
				e.Articulo.Nombre,
				e.Articulo.Categoria,
				e.Cantidad,
				retBy,
				e.Operador,
			))
		}
		b.WriteString(`</tbody></table>`)
	}
	b.WriteString(`</div>`)

	// Authorizations
	b.WriteString(`<div class="section">
  <div class="section-title">Autorizaciones Vigentes</div>`)
	if len(autorizaciones) == 0 {
		b.WriteString(`<p style="color:#888;font-size:10pt;">Sin autorizaciones registradas.</p>`)
	} else {
		b.WriteString(`<table>
    <thead><tr><th>DNI Autorizado</th><th>Nombre</th><th>Parentesco/Relación</th></tr></thead>
    <tbody>`)
		for _, a := range autorizaciones {
			b.WriteString(fmt.Sprintf(`<tr><td>%s</td><td>%s</td><td>%s</td></tr>`,
				a.AutorizadoDNI,
				a.AutorizadoNombre,
				valueOrDash(a.ParentescoRelacion),
			))
		}
		b.WriteString(`</tbody></table>`)
	}
	b.WriteString(`</div>`)

	// Signature lines + footer
	b.WriteString(`
<div class="firma">
  <div class="firma-line">Firma del Asistente Social</div>
  <div class="firma-line">Firma del Titular</div>
</div>
<div class="footer">
  <span>Generado automáticamente — Área Social, Comuna de Fighiera</span>
  <span>Fecha de impresión: ___/___/______</span>
</div>
</body>
</html>`)

	return b.String()
}

// valueOrDash returns the string value or "—" if empty.
func valueOrDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
