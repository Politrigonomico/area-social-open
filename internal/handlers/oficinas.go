package handlers

import (
	"strconv"
	"strings"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// GetOficinasEstado renders the offices monitoring grid component.
// Route: GET /api/oficinas/estado
func GetOficinasEstado(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var oficinas []models.Oficina
		if err := db.Order("numero ASC").Find(&oficinas).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al cargar oficinas")
		}

		return c.Render("components/oficinas_cards", fiber.Map{
			"Oficinas": oficinas,
		})
	}
}

// ToggleOficinaEstado toggles the status of an office manually.
// Route: POST /api/oficinas/:id/toggle
func ToggleOficinaEstado(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		idStr := c.Params("id")
		id, err := strconv.Atoi(idStr)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID de oficina inválido")
		}

		// Read area from request
		area := strings.ToUpper(strings.TrimSpace(c.FormValue("area")))
		if area == "" {
			if val := c.Locals("Area"); val != nil {
				area = strings.ToUpper(val.(string))
			}
		}
		if area == "" {
			area = strings.ToUpper(GetCurrentArea(c))
		}

		var oficina models.Oficina
		if err := db.First(&oficina, id).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Oficina no encontrada")
		}

		// Toggle state
		if oficina.Estado == "LIBRE" {
			oficina.Estado = "OCUPADA"
			oficina.AreaResponsable = area
			
			dni := c.FormValue("dni_atendido")
			nombre := c.FormValue("nombre_atendido")
			if dni != "" && nombre != "" {
				oficina.DniAtendido = dni
				oficina.NombreAtendido = nombre
			} else {
				oficina.DniAtendido = ""
				oficina.NombreAtendido = "Atención General"
			}
		} else {
			// Only allow freeing if it belongs to the same area (or if no area specified/admin override)
			if oficina.AreaResponsable == area || area == "ADMIN" || area == "" {
				oficina.Estado = "LIBRE"
				oficina.AreaResponsable = ""
				oficina.DniAtendido = ""
				oficina.NombreAtendido = ""
			}
		}
		oficina.UltimaActualizacion = time.Now()

		if err := db.Save(&oficina).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al guardar estado de oficina")
		}

		// Trigger global state update for clients listening via HTMX
		c.Set("HX-Trigger", "refreshOficinas")

		// Return the updated dashboard office panel for this specific area
		return c.SendString(GetOfficeControlHTML(db, strings.ToLower(area)))
	}
}

// GetOfficeControlHTML returns the control block HTML for rendering during initial page load.
func GetOfficeControlHTML(db *gorm.DB, area string) string {
	var oficinas []models.Oficina
	if err := db.Order("numero ASC").Find(&oficinas).Error; err != nil {
		return `<div class="text-red-500 font-bold p-3">Error al cargar control de oficinas.</div>`
	}

	areaUpper := strings.ToUpper(area)
	
	html := `<div id="office-control-panel" class="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5 gap-3">`
	
	for _, of := range oficinas {
		isFree := of.Estado == "LIBRE"
		isMyOffice := of.Estado == "OCUPADA" && of.AreaResponsable == areaUpper
		isOtherOffice := of.Estado == "OCUPADA" && of.AreaResponsable != areaUpper

		borderColor := "border-slate-200 bg-slate-50/50"
		badgeBg := "bg-slate-400"
		statusText := "DESCONOCIDO"
		actionBtn := ""

		if isFree {
			borderColor = "border-emerald-500 bg-emerald-50/20"
			badgeBg = "bg-emerald-500"
			statusText = "DISPONIBLE"
			actionBtn = `
				<form hx-post="/api/oficinas/` + strconv.Itoa(int(of.ID)) + `/toggle" hx-target="#office-control-panel" hx-swap="outerHTML" class="w-full">
					<input type="hidden" name="area" value="` + area + `">
					<button type="submit" class="w-full inline-flex justify-center items-center px-3 py-1.5 rounded-lg text-[11px] font-bold shadow-sm bg-emerald-600 hover:bg-emerald-700 text-white transition-all duration-150 cursor-pointer">
						Ocupar
					</button>
				</form>`
		} else if isMyOffice {
			borderColor = "border-rose-500 bg-rose-50/20 animate-pulse"
			badgeBg = "bg-rose-500"
			statusText = "EN ATENCIÓN"
			actionBtn = `
				<form hx-post="/api/oficinas/` + strconv.Itoa(int(of.ID)) + `/toggle" hx-target="#office-control-panel" hx-swap="outerHTML" class="w-full">
					<input type="hidden" name="area" value="` + area + `">
					<button type="submit" class="w-full inline-flex justify-center items-center px-3 py-1.5 rounded-lg text-[11px] font-bold shadow-sm bg-rose-600 hover:bg-rose-700 text-white transition-all duration-150 cursor-pointer">
						Liberar
					</button>
				</form>`
		} else if isOtherOffice {
			borderColor = "border-amber-200 bg-amber-50/20 opacity-75"
			badgeBg = "bg-amber-500"
			statusText = "OCUPADA: " + of.AreaResponsable
			actionBtn = `
				<button disabled class="w-full inline-flex justify-center items-center px-3 py-1.5 rounded-lg text-[11px] font-bold bg-slate-200 text-slate-400 cursor-not-allowed">
					En Uso
				</button>`
		}

		html += `
		<div class="border rounded-xl p-3 ` + borderColor + ` transition-all duration-300 shadow-xs flex flex-col justify-between">
			<div class="space-y-1">
				<div class="flex justify-between items-start gap-1">
					<span class="text-xs font-bold text-slate-700">` + of.Numero + `</span>
					<span class="inline-flex items-center gap-0.5 px-2 py-0.5 rounded text-[8px] font-extrabold text-white ` + badgeBg + ` uppercase tracking-wider">
						` + statusText + `
					</span>
				</div>`
		
		if !isFree {
			html += `
				<div class="mt-1">
					<div class="text-slate-900 font-extrabold text-xs truncate">` + of.NombreAtendido + `</div>`
			if of.DniAtendido != "" {
				html += `<div class="text-[9px] text-slate-500 font-mono">DNI: ` + of.DniAtendido + `</div>`
			}
			html += `</div>`
		} else {
			html += `
				<div class="mt-1">
					<div class="text-slate-400 italic text-[10px]">Libre</div>
				</div>`
		}
		
		html += `
			</div>
			<div class="mt-2.5">
				` + actionBtn + `
			</div>
		</div>`
	}
	
	html += `</div>`
	return html
}

