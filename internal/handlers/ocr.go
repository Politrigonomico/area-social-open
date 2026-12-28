package handlers

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"area-social-fighiera/internal/config"
	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PersonaFuzzy represents a similar person suggested by fuzzy matching.
type PersonaFuzzy struct {
	DNI      string `json:"dni"`
	Nombre   string `json:"nombre"`
	Apellido string `json:"apellido"`
}

// OCREntry represents a parsed entry from the Gemini OCR service.
type OCREntry struct {
	DNI         string `json:"dni"`
	Nombre      string `json:"nombre"`
	Apellido    string `json:"apellido"`
	Articulo    string `json:"articulo"`
	Cantidad    int    `json:"cantidad"`
	RetiradoPor string `json:"retirado_por"`
	Fecha       string `json:"fecha"` // DD/MM/YYYY

	// DB Status Flags
	PersonaExiste         bool           `json:"persona_existe"`
	EncontradoEnElectoral bool           `json:"encontrado_en_electoral"`
	YaRegistrada          bool           `json:"ya_registrada"` // existe una entrega igual (DNI+artículo+fecha)
	ArticuloID            uint           `json:"articulo_id"`
	ArticuloNombre        string         `json:"articulo_nombre"`
	StatusClass           string         `json:"status_class"`
	Sugerencias           []PersonaFuzzy `json:"sugerencias"`
}

// Gemini Request/Response definitions
type GeminiInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type GeminiPart struct {
	Text       string            `json:"text,omitempty"`
	InlineData *GeminiInlineData `json:"inlineData,omitempty"`
}

type GeminiContent struct {
	Parts []GeminiPart `json:"parts"`
}

type GeminiGenerationConfig struct {
	ResponseMimeType string `json:"responseMimeType"`
}

type GeminiRequest struct {
	Contents         []GeminiContent        `json:"contents"`
	GenerationConfig GeminiGenerationConfig `json:"generationConfig"`
}

type GeminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
}

// RenderCargaFoto renders the HTML page for uploading photos of paper reports.
func RenderCargaFoto(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		return c.Render("carga_foto", fiber.Map{
			"Title": "Carga Histórica por Foto",
		}, "layout")
	}
}

// AnalyzePhotoOCR receives a photo, sends it to Gemini for table parsing, and returns an interactive preview.
func AnalyzePhotoOCR(db *gorm.DB, cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {

		// 1. Check Gemini Key
		if cfg.GeminiAPIKey == "" {
			return c.Status(fiber.StatusOK).SendString(
				"<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'>" +
					"<strong>Error de Configuración:</strong> No se ha definido la variable GEMINI_API_KEY en el archivo .env." +
					"</div>",
			)
		}

		// Check if Gemini is blocked due to quota exhaustion
		if IsGeminiBlocked() {
			return c.Status(fiber.StatusOK).SendString(
				`<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'>
					<strong>⚠️ Servicio de IA Inactivo:</strong> El procesamiento por IA de planillas está deshabilitado temporalmente por falta de créditos. Pruebe en unas horas.
				</div>
				<form id="ocr-form" hx-swap-oob="true" class="space-y-4">
					<div class="mb-4 p-4 bg-red-50 border border-red-200 text-red-800 rounded-xl text-sm flex items-center justify-center gap-2 max-w-xl mx-auto animate-pulse">
						<svg class="h-5 w-5 text-red-600 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z" />
						</svg>
						<span class="font-semibold text-center">Procesamiento por IA deshabilitado temporalmente. Pruebe en unas horas.</span>
					</div>
					
					<div class="flex flex-col items-center justify-center border-2 border-dashed border-slate-200 rounded-xl p-8 bg-slate-100 text-slate-400 cursor-not-allowed relative">
						<svg class="h-16 w-16 text-slate-300 mb-4" fill="none" viewBox="0 0 24 24" stroke="currentColor">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M18.364 18.364A9 9 0 005.636 5.636m12.728 12.728A9 9 0 015.636 5.636m12.728 12.728L5.636 5.636" />
						</svg>
						<span class="text-sm font-medium">Servicio de IA Inactivo</span>
						<span class="text-xs text-slate-400 mt-1">Límite de créditos excedido temporalmente</span>
					</div>
					
					<div class="flex justify-center space-x-4">
						<button type="submit" id="submit-ocr-btn" disabled
								class="px-6 py-3 border border-transparent rounded-lg text-sm font-medium text-white bg-primary-300 cursor-not-allowed shadow-sm focus:outline-none transition-all duration-150">
							Procesar Planilla con Gemini
						</button>
						<button type="button"
								hx-get="/api/v1/mercaderia/entregas/manual-lote"
								hx-target="#ocr-preview-container"
								hx-indicator="#ocr-spinner"
								class="px-6 py-3 border border-slate-300 rounded-lg text-sm font-medium text-slate-700 bg-white hover:bg-slate-50 shadow-sm focus:outline-none transition-all duration-150">
							Crear Lote Manual (Sin Foto)
						</button>
					</div>
				</form>`,
			)
		}

		// 2. Read Uploaded Image File
		fileHeader, err := c.FormFile("foto")
		if err != nil {
			return c.Status(fiber.StatusOK).SendString(
				"<div class='bg-amber-50 border border-amber-200 text-amber-800 p-4 rounded-lg text-sm mb-4'>" +
					"<strong>Archivo requerido:</strong> Por favor, selecciona o toma una foto válida." +
					"</div>",
			)
		}

		file, err := fileHeader.Open()
		if err != nil {
			return c.Status(fiber.StatusOK).SendString(
				"<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'>Error al abrir la imagen.</div>",
			)
		}
		defer file.Close()

		// Read file bytes
		fileBytes, err := io.ReadAll(file)
		if err != nil {
			return c.Status(fiber.StatusOK).SendString(
				"<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'>Error al leer los bytes de la imagen.</div>",
			)
		}

		// Calculate SHA-256 hash of the image
		h := sha256.New()
		h.Write(fileBytes)
		hashStr := fmt.Sprintf("%x", h.Sum(nil))

		// Check for duplicate upload (if force is not true)
		if c.FormValue("force") != "true" {
			var existing models.PlanillaProcesada
			if errDb := db.Where("hash = ?", hashStr).First(&existing).Error; errDb == nil {
				return c.Status(fiber.StatusOK).SendString(fmt.Sprintf(`
				<div class="bg-amber-50 border border-amber-200 text-amber-950 rounded-xl p-6 shadow-sm max-w-2xl mx-auto space-y-4 text-left">
					<div class="flex items-center space-x-2 text-amber-700">
						<svg class="h-6 w-6" fill="none" viewBox="0 0 24 24" stroke="currentColor">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z" />
						</svg>
						<h4 class="text-md font-bold">⚠️ Planilla ya cargada anteriormente</h4>
					</div>
					<p class="text-sm">
						Esta imagen exacta ya fue procesada e importada el <strong>%s</strong>.
					</p>
					<p class="text-xs text-slate-500">
						Si deseas volver a procesarla o forzar la carga, haz clic a continuación. Esto forzará el análisis nuevamente de la misma imagen.
					</p>
					<div class="flex justify-start space-x-3 pt-2">
						<button type="button" 
								onclick="reSubmitWithForce()" 
								class="px-5 py-2.5 bg-amber-600 hover:bg-amber-700 text-white rounded-lg text-xs font-bold transition-all shadow-sm">
							Forzar Procesamiento
						</button>
						<a href="/asistencia/carga-foto" class="px-5 py-2.5 bg-slate-150 hover:bg-slate-200 text-slate-700 rounded-lg text-xs font-bold transition-all border border-slate-300">
							Cancelar
						</a>
					</div>
				</div>

				<script>
				function reSubmitWithForce() {
					const form = document.getElementById('ocr-form');
					if (form) {
						let forceInput = document.getElementById('ocr-force-input');
						if (!forceInput) {
							forceInput = document.createElement('input');
							forceInput.type = 'hidden';
							forceInput.name = 'force';
							forceInput.id = 'ocr-force-input';
							form.appendChild(forceInput);
						}
						forceInput.value = 'true';
						htmx.trigger(form, 'submit');
					}
				}
				</script>
				`, existing.CreatedAt.Format("02/01/2006 15:04")))
			}
		}

		// Base64 encode the image
		base64Img := base64.StdEncoding.EncodeToString(fileBytes)
		mimeType := fileHeader.Header.Get("Content-Type")
		if mimeType == "" {
			mimeType = "image/jpeg"
		}

		// 3. Prepare Gemini API Request
		prompt := `Analiza la imagen adjunta que es una planilla de papel con entregas de mercadería/bolsones a beneficiarios. 
Extrae todos los registros de la planilla. 
Devuelve estrictamente un arreglo JSON de objetos sin bloques de código markdown ni texto adicional.
Cada objeto debe tener estas claves exactas en español:
- "dni": el número de documento como texto (ej: "34988772"). Quita cualquier punto o espacio. Si falta o está ilegible, déjalo vacío "".
- "nombre": el nombre de pila del beneficiario. Si falta, déjalo vacío "".
- "apellido": el apellido. Si falta, déjalo vacío "".
- "articulo": el nombre del insumo/artículo entregado (ej: "Bolsón de Comida", "Frazada", "Zapatillas").
- "cantidad": el número entero entregado (normalmente 1 o 2). Si no se especifica, por defecto es 1.
- "retirado_por": quién retiró el insumo. Si figura que retiró un tercero, extrae el nombre (ej: "Tercero: Perez Gomez"). Si retiró el titular, escribe "Titular".
- "fecha": la fecha de entrega en formato DD/MM/YYYY si figura en la hoja. Si no figura, déjala vacía "".

Esfuérzate al máximo leyendo la letra escrita a mano. Asegúrate de devolver un JSON válido.`

		geminiReq := GeminiRequest{
			Contents: []GeminiContent{
				{
					Parts: []GeminiPart{
						{Text: prompt},
						{
							InlineData: &GeminiInlineData{
								MimeType: mimeType,
								Data:     base64Img,
							},
						},
					},
				},
			},
			GenerationConfig: GeminiGenerationConfig{
				ResponseMimeType: "application/json",
			},
		}

		reqJson, err := json.Marshal(geminiReq)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al empaquetar JSON de petición.")
		}

		// Call Gemini API (using gemini-3.1-flash-lite model)
		url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/gemini-3.1-flash-lite:generateContent?key=%s", cfg.GeminiAPIKey)
		resp, err := http.Post(url, "application/json", bytes.NewBuffer(reqJson))
		if err != nil {
			return c.Status(fiber.StatusOK).SendString("<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'><strong>Error de conexión:</strong> " + err.Error() + "</div>")
		}
		defer resp.Body.Close()

		respBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			return c.Status(fiber.StatusOK).SendString("<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'>Error al leer respuesta de Gemini.</div>")
		}

		if CheckAndBlockGemini(resp.StatusCode, respBytes) {
			return c.Status(fiber.StatusOK).SendString(
				`<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'>
					<strong>⚠️ Límite de Créditos Alcanzado:</strong> El procesamiento por IA de planillas se ha deshabilitado temporalmente por falta de créditos. Pruebe en unas horas.
				</div>
				<form id="ocr-form" hx-swap-oob="true" class="space-y-4">
					<div class="mb-4 p-4 bg-red-50 border border-red-200 text-red-800 rounded-xl text-sm flex items-center justify-center gap-2 max-w-xl mx-auto animate-pulse">
						<svg class="h-5 w-5 text-red-600 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z" />
						</svg>
						<span class="font-semibold text-center">Procesamiento por IA deshabilitado temporalmente. Pruebe en unas horas.</span>
					</div>
					
					<div class="flex flex-col items-center justify-center border-2 border-dashed border-slate-200 rounded-xl p-8 bg-slate-100 text-slate-400 cursor-not-allowed relative">
						<svg class="h-16 w-16 text-slate-300 mb-4" fill="none" viewBox="0 0 24 24" stroke="currentColor">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M18.364 18.364A9 9 0 005.636 5.636m12.728 12.728A9 9 0 015.636 5.636m12.728 12.728L5.636 5.636" />
						</svg>
						<span class="text-sm font-medium">Servicio de IA Inactivo</span>
						<span class="text-xs text-slate-400 mt-1">Límite de créditos excedido temporalmente</span>
					</div>
					
					<div class="flex justify-center space-x-4">
						<button type="submit" id="submit-ocr-btn" disabled
								class="px-6 py-3 border border-transparent rounded-lg text-sm font-medium text-white bg-primary-300 cursor-not-allowed shadow-sm focus:outline-none transition-all duration-150">
							Procesar Planilla con Gemini
						</button>
						<button type="button"
								hx-get="/api/v1/mercaderia/entregas/manual-lote"
								hx-target="#ocr-preview-container"
								hx-indicator="#ocr-spinner"
								class="px-6 py-3 border border-slate-300 rounded-lg text-sm font-medium text-slate-700 bg-white hover:bg-slate-50 shadow-sm focus:outline-none transition-all duration-150">
							Crear Lote Manual (Sin Foto)
						</button>
					</div>
				</form>`,
			)
		}

		if resp.StatusCode != http.StatusOK {
			return c.Status(fiber.StatusOK).SendString(
				fmt.Sprintf("<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'><strong>Error de API Gemini:</strong> Código %d - %s</div>", resp.StatusCode, string(respBytes)),
			)
		}

		var geminiResp GeminiResponse
		if err := json.Unmarshal(respBytes, &geminiResp); err != nil {
			return c.Status(fiber.StatusOK).SendString("<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'>Error al desempaquetar respuesta de Gemini.</div>")
		}

		if len(geminiResp.Candidates) == 0 || len(geminiResp.Candidates[0].Content.Parts) == 0 {
			return c.Status(fiber.StatusOK).SendString("<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'>La API de Gemini no devolvió ningún candidato de texto.</div>")
		}

		rawJsonText := geminiResp.Candidates[0].Content.Parts[0].Text

		// 4. Parse Extracted JSON Array
		var entries []OCREntry
		if err := json.Unmarshal([]byte(rawJsonText), &entries); err != nil {
			// If JSON is wrapped in code blocks, strip them
			cleaned := strings.TrimPrefix(rawJsonText, "```json")
			cleaned = strings.TrimPrefix(cleaned, "```")
			cleaned = strings.TrimSuffix(cleaned, "```")
			cleaned = strings.TrimSpace(cleaned)
			if err := json.Unmarshal([]byte(cleaned), &entries); err != nil {
				return c.Status(fiber.StatusOK).SendString(
					fmt.Sprintf("<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'><strong>Error al decodificar tabla JSON devuelta por IA:</strong> %s <pre class='text-xs mt-2 overflow-auto bg-slate-800 text-white p-2 rounded'>%s</pre></div>", err.Error(), rawJsonText),
				)
			}
		}

		// Clean and split names if one of them is empty
		for i := range entries {
			e := &entries[i]
			e.Nombre = strings.TrimSpace(e.Nombre)
			e.Apellido = strings.TrimSpace(e.Apellido)

			if e.Nombre == "" && e.Apellido != "" {
				parts := strings.Fields(e.Apellido)
				if len(parts) >= 2 {
					e.Nombre = parts[len(parts)-1]
					e.Apellido = strings.Join(parts[:len(parts)-1], " ")
				} else if len(parts) == 1 {
					e.Nombre = "S/N"
				}
			} else if e.Apellido == "" && e.Nombre != "" {
				parts := strings.Fields(e.Nombre)
				if len(parts) >= 2 {
					e.Apellido = parts[0]
					e.Nombre = strings.Join(parts[1:], " ")
				} else if len(parts) == 1 {
					e.Apellido = parts[0]
					e.Nombre = "S/N"
				}
			}

			if e.Nombre == "" {
				e.Nombre = "S/N"
			}
			if e.Apellido == "" {
				e.Apellido = "S/A"
			}
		}

		// 5. Cross-reference with Local Database
		var canonicalArticles []models.Articulo
		db.Find(&canonicalArticles)

		// Sólo las columnas de identidad: la tabla personas guarda las fotos del
		// DNI en base64 y un Find completo las arrastraría a memoria.
		var allPersonas []models.Persona
		db.Select("dni", "nombre", "apellido").Find(&allPersonas)

		var padronElectoral []models.PadronElectoral
		db.Find(&padronElectoral)

		for i := range entries {
			e := &entries[i]
			// Format DNI to standard
			e.DNI = strings.ReplaceAll(e.DNI, ".", "")
			e.DNI = strings.ReplaceAll(e.DNI, " ", "")
			e.DNI = strings.TrimSpace(e.DNI)

			var persona models.Persona
			found := false

			// A. First try exact DNI match in memory (active padron)
			if e.DNI != "" {
				for _, p := range allPersonas {
					if p.DNI == e.DNI {
						persona = p
						found = true
						break
					}
				}
			}

			// B. Try exact normalized full name match in memory (active padron)
			if !found && (e.Nombre != "" || e.Apellido != "") {
				extNorm1 := normalizeName(e.Nombre + " " + e.Apellido)
				extNorm2 := normalizeName(e.Apellido + " " + e.Nombre)

				for _, p := range allPersonas {
					dbNorm1 := normalizeName(p.Nombre + " " + p.Apellido)
					dbNorm2 := normalizeName(p.Apellido + " " + p.Nombre)

					if extNorm1 == dbNorm1 || extNorm1 == dbNorm2 || extNorm2 == dbNorm1 || extNorm2 == dbNorm2 {
						persona = p
						found = true
						break
					}
				}
			}

			// C. Try close fuzzy name match in memory (active padron).
			// Sólo distancia <= 1 asigna identidad automáticamente: una distancia
			// mayor puede confundir hermanos o apellidos parecidos y adjudicar la
			// entrega a la persona equivocada; esos casos van como sugerencia.
			if !found && (e.Nombre != "" || e.Apellido != "") {
				extNorm1 := strings.ReplaceAll(normalizeName(e.Nombre+e.Apellido), " ", "")
				extNorm2 := strings.ReplaceAll(normalizeName(e.Apellido+e.Nombre), " ", "")

				for _, p := range allPersonas {
					dbNorm1 := strings.ReplaceAll(normalizeName(p.Nombre+p.Apellido), " ", "")
					dbNorm2 := strings.ReplaceAll(normalizeName(p.Apellido+p.Nombre), " ", "")

					d1 := levenshtein(extNorm1, dbNorm1)
					d2 := levenshtein(extNorm2, dbNorm1)
					d3 := levenshtein(extNorm1, dbNorm2)
					d4 := levenshtein(extNorm2, dbNorm2)

					minD := d1
					if d2 < minD { minD = d2 }
					if d3 < minD { minD = d3 }
					if d4 < minD { minD = d4 }

					if minD <= 1 {
						persona = p
						found = true
						break
					}
				}
			}

			if found {
				e.PersonaExiste = true
				e.EncontradoEnElectoral = false
				e.DNI = persona.DNI // Fill valid DNI from database
				e.Nombre = persona.Nombre
				e.Apellido = persona.Apellido
			} else {
				// D. Try matching against reference voter registration database (padron_electoral)
				var elector models.PadronElectoral
				foundInPadron := false

				// D1. Try DNI match in voter registry
				if e.DNI != "" {
					for _, pe := range padronElectoral {
						if pe.DNI == e.DNI {
							elector = pe
							foundInPadron = true
							break
						}
					}
				}

				// D2. Try exact normalized name match in voter registry
				if !foundInPadron && (e.Nombre != "" || e.Apellido != "") {
					extNorm1 := normalizeName(e.Nombre + " " + e.Apellido)
					extNorm2 := normalizeName(e.Apellido + " " + e.Nombre)

					for _, pe := range padronElectoral {
						dbNorm1 := normalizeName(pe.Nombre + " " + pe.Apellido)
						dbNorm2 := normalizeName(pe.Apellido + " " + pe.Nombre)

						if extNorm1 == dbNorm1 || extNorm1 == dbNorm2 || extNorm2 == dbNorm1 || extNorm2 == dbNorm2 {
							elector = pe
							foundInPadron = true
							break
						}
					}
				}

				// D3. Try close fuzzy name match in voter registry (distancia <= 1,
				// mismo criterio conservador que el cruce contra beneficiarios).
				if !foundInPadron && (e.Nombre != "" || e.Apellido != "") {
					extNorm1 := strings.ReplaceAll(normalizeName(e.Nombre+e.Apellido), " ", "")
					extNorm2 := strings.ReplaceAll(normalizeName(e.Apellido+e.Nombre), " ", "")

					for _, pe := range padronElectoral {
						dbNorm1 := strings.ReplaceAll(normalizeName(pe.Nombre+pe.Apellido), " ", "")
						dbNorm2 := strings.ReplaceAll(normalizeName(pe.Apellido+pe.Nombre), " ", "")

						d1 := levenshtein(extNorm1, dbNorm1)
						d2 := levenshtein(extNorm2, dbNorm1)
						d3 := levenshtein(extNorm1, dbNorm2)
						d4 := levenshtein(extNorm2, dbNorm2)

						minD := d1
						if d2 < minD { minD = d2 }
						if d3 < minD { minD = d3 }
						if d4 < minD { minD = d4 }

						if minD <= 1 {
							elector = pe
							foundInPadron = true
							break
						}
					}
				}

				if foundInPadron {
					e.PersonaExiste = false
					e.EncontradoEnElectoral = true
					e.DNI = elector.DNI
					e.Nombre = elector.Nombre
					e.Apellido = elector.Apellido
				} else {
					e.PersonaExiste = false
					e.EncontradoEnElectoral = false

					// Populate fuzzy search suggestions if not found (Levenshtein distance <= 4)
					extNorm1 := strings.ReplaceAll(normalizeName(e.Nombre+e.Apellido), " ", "")
					extNorm2 := strings.ReplaceAll(normalizeName(e.Apellido+e.Nombre), " ", "")

					for _, p := range allPersonas {
						dbNorm1 := strings.ReplaceAll(normalizeName(p.Nombre+p.Apellido), " ", "")
						dbNorm2 := strings.ReplaceAll(normalizeName(p.Apellido+p.Nombre), " ", "")

						d1 := levenshtein(extNorm1, dbNorm1)
						d2 := levenshtein(extNorm2, dbNorm1)
						d3 := levenshtein(extNorm1, dbNorm2)
						d4 := levenshtein(extNorm2, dbNorm2)

						minD := d1
						if d2 < minD { minD = d2 }
						if d3 < minD { minD = d3 }
						if d4 < minD { minD = d4 }

						if minD <= 4 {
							e.Sugerencias = append(e.Sugerencias, PersonaFuzzy{
								DNI:      p.DNI,
								Nombre:   p.Nombre,
								Apellido: p.Apellido,
							})
						}
					}
					// Limit suggestions to 3
					if len(e.Sugerencias) > 3 {
						e.Sugerencias = e.Sugerencias[:3]
					}
				}
			}

			// Find article match (fuzzy search against local stock articles)
			normExtracted := normalizeStr(e.Articulo)
			
			// Map variations of food packages to the canonical food package article name
			if (strings.Contains(normExtracted, "bolsa") || 
			    strings.Contains(normExtracted, "bolson") || 
			    strings.Contains(normExtracted, "comida") || 
			    strings.Contains(normExtracted, "alimento") || 
			    normExtracted == "mercaderia") && 
			   !strings.Contains(normExtracted, "panal") && 
			   !strings.Contains(normExtracted, "higiene") {
				for _, art := range canonicalArticles {
					normArt := normalizeStr(art.Nombre)
					if strings.Contains(normArt, "alimento") || strings.Contains(normArt, "comida") {
						normExtracted = normArt
						break
					}
				}
			}
			
			var matched models.Articulo
			bestMatchScore := 0 // Match confidence score

			// 1. Exact match (normalized)
			for _, art := range canonicalArticles {
				normArt := normalizeStr(art.Nombre)
				if normExtracted == normArt {
					matched = art
					bestMatchScore = 3
					break
				}
			}

			// 2. Contains match (normalized)
			if bestMatchScore == 0 {
				for _, art := range canonicalArticles {
					normArt := normalizeStr(art.Nombre)
					if strings.Contains(normExtracted, normArt) || strings.Contains(normArt, normExtracted) {
						matched = art
						bestMatchScore = 2
						break
					}
				}
			}

			// 3. Word-by-word intersection match (normalized)
			if bestMatchScore == 0 {
				extractedWords := strings.Fields(normExtracted)
				for _, art := range canonicalArticles {
					artWords := strings.Fields(normalizeStr(art.Nombre))
					wordMatchCount := 0
					for _, ew := range extractedWords {
						if len(ew) <= 2 { // ignore short words like "de", "la"
							continue
						}
						for _, aw := range artWords {
							if ew == aw || levenshtein(ew, aw) <= 1 {
								wordMatchCount++
							}
						}
					}
					if wordMatchCount > 0 {
						matched = art
						bestMatchScore = 1
						break
					}
				}
			}

			// 4. Default fallback: if there is only 1 article in the database, and we parsed something non-empty, default to it
			if bestMatchScore == 0 && len(canonicalArticles) == 1 && normExtracted != "" {
				matched = canonicalArticles[0]
				bestMatchScore = 1
			}

			if bestMatchScore > 0 {
				e.ArticuloID = matched.ID
				e.ArticuloNombre = matched.Nombre
			} else {
				// Don't default to the first article if there are multiple; set it to 0 so the operator can review or ignore it
				e.ArticuloID = 0
				e.ArticuloNombre = e.Articulo // Store raw name to show in template if needed
			}

			// Define styling classes depending on validation status
			if e.ArticuloID == 0 {
				if !e.PersonaExiste && !e.EncontradoEnElectoral {
					e.StatusClass = "bg-amber-50 text-amber-700 border-amber-200" // Set aside because person doesn't exist
				} else {
					e.StatusClass = "bg-slate-100 text-slate-500 border-slate-200" // Unrecognized / Ignored
				}
			} else if e.PersonaExiste && e.ArticuloID > 0 {
				e.StatusClass = "bg-green-50 text-green-700 border-green-200"
			} else if e.EncontradoEnElectoral && e.ArticuloID > 0 {
				e.StatusClass = "bg-indigo-50 text-indigo-700 border-indigo-200" // Found in voter registry (Carga nueva)
			} else if !e.PersonaExiste && e.DNI != "" {
				e.StatusClass = "bg-amber-50 text-amber-700 border-amber-200" // Persona missing but DNI is set
			} else {
				e.StatusClass = "bg-red-50 text-red-700 border-red-200" // Missing critical fields
			}
		}

		// Detección de duplicados por fila: marca cada entrada que ya tiene una
		// entrega idéntica registrada (mismo DNI, artículo y fecha). El guardado
		// del lote omite automáticamente las filas marcadas.
		var candidatesCount int
		var duplicateCount int

		for i := range entries {
			e := &entries[i]
			// Only validate entries with a valid DNI and registered article
			if e.DNI == "" || e.ArticuloID == 0 {
				continue
			}

			// Parse date or use default
			dateVal := time.Now()
			if e.Fecha != "" {
				if t, err := time.Parse("02/01/2006", e.Fecha); err == nil {
					dateVal = t
				}
			}

			candidatesCount++

			// Check if this delivery already exists in the database (matching DNI, ArticuloID, and same date)
			var countExisting int64
			errCheck := db.Model(&models.Entrega{}).
				Where("persona_dni = ? AND articulo_id = ? AND date(fecha_entrega) = date(?)", e.DNI, e.ArticuloID, dateVal).
				Count(&countExisting).Error
			if errCheck == nil && countExisting > 0 {
				duplicateCount++
				e.YaRegistrada = true
				e.StatusClass = "bg-rose-50 text-rose-700 border-rose-200"
			}
		}

		// Check for duplicate content (if force is not true)
		if c.FormValue("force") != "true" {
			// If we have at least 3 candidates and >= 70% are duplicates, warn the user
			if candidatesCount >= 3 {
				ratio := float64(duplicateCount) / float64(candidatesCount)
				if ratio >= 0.70 {
					return c.Status(fiber.StatusOK).SendString(fmt.Sprintf(`
					<div class="bg-amber-50 border border-amber-200 text-amber-950 rounded-xl p-6 shadow-sm max-w-2xl mx-auto space-y-4 text-left">
						<div class="flex items-center space-x-2 text-amber-700">
							<svg class="h-6 w-6" fill="none" viewBox="0 0 24 24" stroke="currentColor">
								<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z" />
							</svg>
							<h4 class="text-md font-bold">⚠️ Posible planilla duplicada por contenido</h4>
						</div>
						<p class="text-sm">
							Se ha detectado un solapamiento del <strong>%.0f%%</strong> de las entregas leídas por la IA con registros ya existentes en el sistema para las mismas personas, artículos y fechas.
						</p>
						<p class="text-xs text-slate-500">
							Es probable que esta planilla ya haya sido cargada anteriormente (o parte de ella). ¿Deseas ignorar esta advertencia e importar de todos modos?
						</p>
						<div class="flex justify-start space-x-3 pt-2">
							<button type="button" 
									onclick="reSubmitWithForce()" 
									class="px-5 py-2.5 bg-amber-600 hover:bg-amber-700 text-white rounded-lg text-xs font-bold transition-all shadow-sm">
								Forzar Procesamiento
							</button>
							<a href="/asistencia/carga-foto" class="px-5 py-2.5 bg-slate-150 hover:bg-slate-200 text-slate-700 rounded-lg text-xs font-bold transition-all border border-slate-300">
								Cancelar
							</a>
						</div>
					</div>

					<script>
					function reSubmitWithForce() {
						const form = document.getElementById('ocr-form');
						if (form) {
							let forceInput = document.getElementById('ocr-force-input');
							if (!forceInput) {
								forceInput = document.createElement('input');
								forceInput.type = 'hidden';
								forceInput.name = 'force';
								forceInput.id = 'ocr-force-input';
								form.appendChild(forceInput);
							}
							forceInput.value = 'true';
							htmx.trigger(form, 'submit');
						}
					}
					</script>
					`, ratio*100))
				}
			}
		}

		return c.Render("components/lote_ocr_preview", fiber.Map{
			"Entries":        entries,
			"Articulos":      canonicalArticles,
			"DefaultFecha":   time.Now().Format("02/01/2006"),
			"PlanillaHash":   hashStr,
			"PlanillaNombre": fileHeader.Filename,
		})
	}
}

// SaveLote handles the bulk insertion of OCR-verified deliveries.
func SaveLote(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dniSlice := getFormValuesSlice(c, "persona_dni")
		artSlice := getFormValuesSlice(c, "articulo_id")
		cantSlice := getFormValuesSlice(c, "cantidad")
		retSlice := getFormValuesSlice(c, "retirado_por")
		fechaSlice := getFormValuesSlice(c, "fecha")
		nombreSlice := getFormValuesSlice(c, "persona_nombre")
		apellidoSlice := getFormValuesSlice(c, "persona_apellido")

		planillaHash := strings.TrimSpace(c.FormValue("planilla_hash"))
		planillaNombre := strings.TrimSpace(c.FormValue("planilla_nombre"))

		count := len(dniSlice)
		if count == 0 {
			return c.Status(fiber.StatusBadRequest).SendString(
				"<div class='bg-red-50 border border-red-200 text-red-800 p-4 rounded-lg text-sm mb-4'>Lote vacío o inválido.</div>",
			)
		}

		type resolvedRow struct {
			DNI         string
			Nombre      string
			Apellido    string
			ArticuloID  uint
			Cantidad    int
			RetiradoPor string
			Fecha       time.Time
		}

		// Identidad del operador que confirma el lote (para auditoría de entregas).
		operadorNombre := "Importador Lote"
		if op, ok := usuarioActual(c); ok {
			operadorNombre = "Importador Lote (" + op.NombreCompleto() + ")"
		}

		// Descuento de stock opcional: las planillas históricas no deben tocar el
		// stock actual, pero una planilla del día sí puede descontarlo.
		descontarStock := c.FormValue("descontar_stock") == "true"

		// Personas precargadas una sola vez para resolver DNI faltantes por nombre.
		var personasIdentidad []models.Persona
		db.Select("dni", "nombre", "apellido").Find(&personasIdentidad)

		var resolvedRows []resolvedRow
		newPersonDNIMap := make(map[string]string)
		tempIncCounter := 0
		var baseINCDNI string

		for i := 0; i < count; i++ {
			dni := strings.TrimSpace(dniSlice[i])
			artIdVal, _ := strconv.ParseUint(strings.TrimSpace(artSlice[i]), 10, 64)
			if artIdVal == 0 {
				// Ignored article option (ID 0)
				continue
			}

			cantVal, _ := strconv.Atoi(strings.TrimSpace(cantSlice[i]))
			if cantVal <= 0 {
				cantVal = 1
			}

			ret := strings.TrimSpace(retSlice[i])
			if ret == "" {
				ret = "Titular"
			}

			dateVal := time.Now()
			if i < len(fechaSlice) && strings.TrimSpace(fechaSlice[i]) != "" {
				fRaw := strings.TrimSpace(fechaSlice[i])
				if parsed, err := time.Parse("2006-01-02", fRaw); err == nil {
					dateVal = parsed
				} else if parsed, err := time.Parse("02/01/2006", fRaw); err == nil {
					dateVal = parsed
				}
			}

			// Read edited/written names
			nombreVal := ""
			if i < len(nombreSlice) {
				nombreVal = strings.TrimSpace(nombreSlice[i])
			}
			apellidoVal := ""
			if i < len(apellidoSlice) {
				apellidoVal = strings.TrimSpace(apellidoSlice[i])
			}

			// Clean and split name if one is empty
			if nombreVal == "" && apellidoVal != "" {
				parts := strings.Fields(apellidoVal)
				if len(parts) >= 2 {
					nombreVal = parts[len(parts)-1]
					apellidoVal = strings.Join(parts[:len(parts)-1], " ")
				} else if len(parts) == 1 {
					nombreVal = "S/N"
				}
			} else if apellidoVal == "" && nombreVal != "" {
				parts := strings.Fields(nombreVal)
				if len(parts) >= 2 {
					apellidoVal = parts[0]
					nombreVal = strings.Join(parts[1:], " ")
				} else if len(parts) == 1 {
					apellidoVal = parts[0]
					nombreVal = "S/N"
				}
			}

			if nombreVal == "" {
				nombreVal = "S/N"
			}
			if apellidoVal == "" {
				apellidoVal = "S/A"
			}

			// If DNI is missing, check if there's already a matching person by name to reuse their DNI
			if dni == "" {
				var matchedDNI string
				normN := normalizeName(nombreVal)
				normA := normalizeName(apellidoVal)
				if normN != "" || normA != "" {
					for _, p := range personasIdentidad {
						dbNorm1 := normalizeName(p.Nombre + " " + p.Apellido)
						dbNorm2 := normalizeName(p.Apellido + " " + p.Nombre)
						extNorm1 := normalizeName(nombreVal + " " + apellidoVal)
						extNorm2 := normalizeName(apellidoVal + " " + nombreVal)
						
						if extNorm1 == dbNorm1 || extNorm1 == dbNorm2 || extNorm2 == dbNorm1 || extNorm2 == dbNorm2 {
							matchedDNI = p.DNI
							break
						}
					}
				}
				if matchedDNI != "" {
					dni = matchedDNI
				}
			}

			// If still missing, we create a temporary INCxxxxx identifier
			if dni == "" {
				nameKey := strings.ToLower(strings.TrimSpace(apellidoVal + " " + nombreVal))
				if genDNI, exists := newPersonDNIMap[nameKey]; exists {
					dni = genDNI
				} else {
					if baseINCDNI == "" {
						baseINCDNI = generateNextINCDNI(db)
					}
					prefix := "INC"
					numStr := strings.TrimPrefix(baseINCDNI, prefix)
					num, _ := strconv.Atoi(numStr)
					dni = fmt.Sprintf("INC%d", num+tempIncCounter)
					tempIncCounter++
					newPersonDNIMap[nameKey] = dni
				}
			}

			resolvedRows = append(resolvedRows, resolvedRow{
				DNI:         dni,
				Nombre:      nombreVal,
				Apellido:    apellidoVal,
				ArticuloID:  uint(artIdVal),
				Cantidad:    cantVal,
				RetiradoPor: ret,
				Fecha:       dateVal,
			})
		}

		// Group identical deliveries on the same day by DNI + ArticuloID + Fecha + RetiradoPor
		type groupKey struct {
			DNI         string
			ArticuloID  uint
			FechaStr    string
			RetiradoPor string
		}

		groupedMap := make(map[groupKey]*resolvedRow)
		var groupedKeys []groupKey

		for _, row := range resolvedRows {
			key := groupKey{
				DNI:         row.DNI,
				ArticuloID:  row.ArticuloID,
				FechaStr:    row.Fecha.Format("2006-01-02"),
				RetiradoPor: row.RetiradoPor,
			}

			if existing, exists := groupedMap[key]; exists {
				existing.Cantidad += row.Cantidad
			} else {
				rowCopy := row
				groupedMap[key] = &rowCopy
				groupedKeys = append(groupedKeys, key)
			}
		}

		successCount := 0
		skippedCount := 0
		var errors []string

		// Sentinel para distinguir "fila omitida por duplicado" de un error real.
		errDuplicada := fmt.Errorf("entrega duplicada")

		// Best-effort import: one transaction per row so partial failures don't roll back successful ones.
		for _, key := range groupedKeys {
			row := groupedMap[key]
			if err := db.Transaction(func(tx *gorm.DB) error {
				// 0. Idempotencia: si ya existe una entrega idéntica (DNI + artículo
				// + fecha), la fila se omite. Esto hace seguro reenviar el formulario
				// o re-procesar una planilla parcialmente cargada.
				var yaExiste int64
				tx.Model(&models.Entrega{}).
					Where("persona_dni = ? AND articulo_id = ? AND date(fecha_entrega) = date(?)", row.DNI, row.ArticuloID, row.Fecha).
					Count(&yaExiste)
				if yaExiste > 0 {
					return errDuplicada
				}

				// 1. Verify / Auto-create Persona in DB as Incompleto
				var persona models.Persona
				if err := tx.First(&persona, "dni = ?", row.DNI).Error; err != nil {
					persona = models.Persona{
						DNI:                   row.DNI,
						Nombre:                row.Nombre,
						Apellido:              row.Apellido,
						Estado:                models.EstadoIncompleto,
						CalidadPersona:        models.CalidadSituacionMedia,
						ObservacionesTecnicas: "Creado automáticamente mediante importador OCR/Lote.",
						Activo:                true,
					}
					if err := tx.Create(&persona).Error; err != nil {
						return fmt.Errorf("persona %s (DNI %s) no se pudo registrar: %w", row.Nombre, row.DNI, err)
					}
				}

				// 2. Verify Article exists (con bloqueo si se descuenta stock,
				// mismo patrón que CreateEntrega)
				var articulo models.Articulo
				artQuery := tx
				if descontarStock {
					artQuery = tx.Clauses(clause.Locking{Strength: "UPDATE"})
				}
				if err := artQuery.First(&articulo, row.ArticuloID).Error; err != nil {
					return fmt.Errorf("insumo ID %d no existe", row.ArticuloID)
				}

				if descontarStock {
					if articulo.StockActual < row.Cantidad {
						return fmt.Errorf("stock insuficiente de %s para %s %s (stock: %d, pedido: %d)",
							articulo.Nombre, row.Nombre, row.Apellido, articulo.StockActual, row.Cantidad)
					}
					articulo.StockActual -= row.Cantidad
					if err := tx.Save(&articulo).Error; err != nil {
						return err
					}
				}

				// 3. Create Delivery record
				return tx.Create(&models.Entrega{
					PersonaDNI:   row.DNI,
					ArticuloID:   row.ArticuloID,
					Cantidad:     row.Cantidad,
					FechaEntrega: row.Fecha,
					Operador:     operadorNombre,
					RetiradoPor:  row.RetiradoPor,
				}).Error
			}); err != nil {
				if err == errDuplicada {
					skippedCount++
				} else {
					errors = append(errors, err.Error())
				}
			} else {
				successCount++
			}
		}

		// Save hash to DB if there was at least one successful delivery insertion
		if successCount > 0 && planillaHash != "" {
			var hashExists int64
			db.Model(&models.PlanillaProcesada{}).Where("hash = ?", planillaHash).Count(&hashExists)
			if hashExists == 0 {
				db.Create(&models.PlanillaProcesada{
					Hash:      planillaHash,
					Nombre:    planillaNombre,
					CreatedAt: time.Now(),
				})
			}
		}

		// Result output
		htmlResult := fmt.Sprintf(
			"<div class='bg-green-50 border border-green-200 text-green-800 p-4 rounded-lg text-sm mb-4'>"+
				"<strong>¡Carga Completada!</strong> Se registraron %d entregas correctamente en la base de datos."+
				"</div>", successCount,
		)

		if skippedCount > 0 {
			htmlResult += fmt.Sprintf(
				"<div class='bg-sky-50 border border-sky-200 text-sky-800 p-4 rounded-lg text-xs mt-3'>"+
					"<strong>%d filas omitidas:</strong> ya existía una entrega idéntica (misma persona, insumo y fecha). "+
					"Si alguna de esas entregas es legítima y debe duplicarse, registrala manualmente desde la ficha del beneficiario."+
					"</div>", skippedCount,
			)
		}

		if len(errors) > 0 {
			htmlResult += "<div class='bg-amber-50 border border-amber-200 text-amber-800 p-4 rounded-lg text-xs mt-3 space-y-1'>" +
				"<strong>Advertencias durante la carga:</strong>"
			for _, errStr := range errors {
				htmlResult += fmt.Sprintf("<div>• %s</div>", errStr)
			}
			htmlResult += "</div>"
		}

		// Provide a success screen and a reload button
		htmlResult += "<div class='mt-6 flex justify-center'><a href='/asistencia/carga-foto' class='px-6 py-2.5 bg-primary-600 hover:bg-primary-700 text-white rounded-lg font-medium text-sm transition-colors shadow-sm'>Procesar otra Planilla</a></div>"

		triggerRefreshRecentes(c)
		return c.SendString(htmlResult)
	}
}

// GetManualLote returns an empty preview table with one single empty row.
func GetManualLote(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var canonicalArticles []models.Articulo
		db.Find(&canonicalArticles)

		// Create a single empty entry
		entries := []OCREntry{
			{
				DNI:         "",
				Nombre:      "",
				Apellido:    "",
				Articulo:    "",
				Cantidad:    1,
				RetiradoPor: "Titular",
				Fecha:       time.Now().Format("02/01/2006"),
				StatusClass: "bg-slate-100 text-slate-500 border-slate-200",
			},
		}

		return c.Render("components/lote_ocr_preview", fiber.Map{
			"Entries":      entries,
			"Articulos":    canonicalArticles,
			"DefaultFecha": time.Now().Format("02/01/2006"),
		})
	}
}

// generateNextINCDNI finds the highest INC DNI in the database and returns the next one.
func generateNextINCDNI(db *gorm.DB) string {
	var dnis []string
	db.Model(&models.Persona{}).Where("dni LIKE ?", "INC%").Pluck("dni", &dnis)
	
	maxNum := 100000 // default starting offset
	for _, d := range dnis {
		numStr := strings.TrimPrefix(d, "INC")
		if num, err := strconv.Atoi(numStr); err == nil {
			if num > maxNum {
				maxNum = num
			}
		}
	}
	return fmt.Sprintf("INC%d", maxNum+1)
}

// levenshtein calculates the edit distance between two strings.
func levenshtein(s1, s2 string) int {
	s1R := []rune(strings.ToLower(s1))
	s2R := []rune(strings.ToLower(s2))
	d := make([][]int, len(s1R)+1)
	for i := range d {
		d[i] = make([]int, len(s2R)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(s1R); i++ {
		for j := 1; j <= len(s2R); j++ {
			cost := 1
			if s1R[i-1] == s2R[j-1] {
				cost = 0
			}
			d[i][j] = minVal(
				d[i-1][j]+1,
				d[i][j-1]+1,
				d[i-1][j-1]+cost,
			)
		}
	}
	return d[len(s1R)][len(s2R)]
}

func minVal(a, b, c int) int {
	if a < b {
		if a < c {
			return a
		}
		return c
	}
	if b < c {
		return b
	}
	return c
}

// getFormValuesSlice safely retrieves multiple form parameters for the same key.
func getFormValuesSlice(c *fiber.Ctx, key string) []string {
	var vals []string
	if form, err := c.MultipartForm(); err == nil && form != nil {
		if fileValues, ok := form.Value[key]; ok {
			return fileValues
		}
	}
	postArgs := c.Request().PostArgs()
	args := postArgs.PeekMulti(key)
	for _, arg := range args {
		vals = append(vals, string(arg))
	}
	return vals
}

// BuscarSocioJSON searches for a socio by name, surname, or DNI in both current beneficiaries and padron_electoral, and returns a JSON list of matches.
func BuscarSocioJSON(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		term := strings.TrimSpace(c.Query("term"))
		if len(term) < 2 {
			return c.JSON([]interface{}{})
		}

		isNumeric := true
		for _, char := range term {
			if (char < '0' || char > '9') && char != '.' && char != ',' && char != ' ' {
				isNumeric = false
				break
			}
		}

		type match struct {
			DNI      string `json:"dni"`
			Nombre   string `json:"nombre"`
			Apellido string `json:"apellido"`
			Origen   string `json:"origen,omitempty"` // "Socio" o "Padrón Electoral"
		}
		var results []match
		seen := make(map[string]bool)

		// 1. Search in current beneficiaries (Persona)
		var personas []models.Persona
		query := db.Model(&models.Persona{})
		if isNumeric {
			query = query.Where("dni LIKE ?", "%"+CleanDNI(term)+"%")
		} else {
			words := strings.Fields(term)
			for _, word := range words {
				likeWord := "%" + word + "%"
				query = query.Where("nombre LIKE ? OR apellido LIKE ?", likeWord, likeWord)
			}
		}

		if err := query.Limit(10).Order("apellido ASC, nombre ASC").Find(&personas).Error; err == nil {
			for _, p := range personas {
				results = append(results, match{
					DNI:      p.DNI,
					Nombre:   p.Nombre,
					Apellido: p.Apellido,
					Origen:   "Socio",
				})
				seen[p.DNI] = true
			}
		}

		// 2. If results are less than 10, search in PadronElectoral
		if len(results) < 10 {
			var padron []models.PadronElectoral
			pQuery := db.Model(&models.PadronElectoral{})
			if isNumeric {
				pQuery = pQuery.Where("dni LIKE ?", "%"+CleanDNI(term)+"%")
			} else {
				words := strings.Fields(term)
				for _, word := range words {
					likeWord := "%" + word + "%"
					pQuery = pQuery.Where("nombre LIKE ? OR apellido LIKE ?", likeWord, likeWord)
				}
			}

			limitLeft := 10 - len(results)
			if err := pQuery.Limit(limitLeft).Order("apellido ASC, nombre ASC").Find(&padron).Error; err == nil {
				for _, pe := range padron {
					if !seen[pe.DNI] {
						results = append(results, match{
							DNI:      pe.DNI,
							Nombre:   pe.Nombre,
							Apellido: pe.Apellido,
							Origen:   "Padrón Electoral",
						})
						seen[pe.DNI] = true
					}
				}
			}
		}

		return c.JSON(results)
	}
}

// normalizeName strips accents, replaces formatting characters with spaces, and returns unified words.
func normalizeName(s string) string {
	s = normalizeStr(s)
	replacer := strings.NewReplacer(
		",", " ", ".", " ", "-", " ",
	)
	s = replacer.Replace(s)
	words := strings.Fields(s)
	return strings.Join(words, " ")
}


