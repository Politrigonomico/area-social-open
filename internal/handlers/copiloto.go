package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	"area-social-fighiera/internal/config"
	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// CopilotoMensaje representa un mensaje en el historial del chat.
type CopilotoMensaje struct {
	Role string `json:"role"` // "user" o "model"
	Text string `json:"text"`
}

// PreguntarCopiloto procesa la consulta del usuario interactuando con la API de Gemini.
// Retorna un fragmento de HTML con la respuesta para renderizado con HTMX.
// Route: POST /api/copiloto/preguntar
func PreguntarCopiloto(db *gorm.DB, cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// 1. Verificar autenticación del usuario
		userVal := c.Locals("User")
		user, ok := userVal.(models.Usuario)
		if !ok {
			return c.Status(fiber.StatusUnauthorized).SendString(
				`<div class="p-3 bg-red-50 border border-red-200 text-red-800 rounded-xl text-xs font-bold">
					Sesión expirada. Inicie sesión nuevamente.
				</div>`,
			)
		}

		// Check if Gemini is blocked due to quota exhaustion
		if IsGeminiBlocked() {
			return c.Status(fiber.StatusOK).SendString(
				`<div class="flex items-start gap-2.5 animate-fade-in">
					<div class="w-7 h-7 rounded-lg bg-sky-950 border border-sky-500/20 flex items-center justify-center text-sky-400 text-xs font-bold shrink-0">IA</div>
					<div class="bg-red-950/80 border border-red-500/30 text-red-200 p-3 rounded-2xl rounded-tl-none text-xs max-w-[85%] leading-relaxed shadow-sm">
						<strong>⚠️ Servicio Deshabilitado:</strong> El Copiloto de IA está deshabilitado temporalmente por límite de créditos. Pruebe de nuevo en unas horas.
					</div>
				</div>
				<div id="copiloto-input-area" hx-swap-oob="true" class="flex-shrink-0 p-3 border-t border-slate-800 bg-slate-900 rounded-b-2xl">
					<div id="copiloto-blocked-banner" class="mb-2 p-2 bg-red-950/60 border border-red-500/30 text-red-200 rounded-xl text-[10px] text-center font-medium animate-pulse">
						⚠️ IA deshabilitada temporalmente. Pruebe en unas horas.
					</div>
					<form id="copiloto-form" 
						  hx-post="/api/copiloto/preguntar"
						  hx-target="#copiloto-latest-response"
						  hx-swap="outerHTML"
						  onsubmit="enviarPreguntaCopiloto(event)"
						  class="flex gap-2">
						<input type="hidden" name="historial" id="copiloto-historial-input" value="[]">
						<input type="hidden" id="server-session-token" value="` + ServerSessionToken + `">
						<input type="text" name="pregunta" id="copiloto-widget-input" disabled autocomplete="off"
							   placeholder="Deshabilitado temporalmente..."
							   class="flex-1 min-w-0 border border-slate-800 bg-slate-950/50 text-slate-500 rounded-xl py-2 px-3 text-xs focus:outline-none placeholder-slate-600 cursor-not-allowed">
						<button type="submit" id="copiloto-submit-btn" disabled
								class="flex-shrink-0 px-3 py-2 rounded-xl text-xs font-bold text-slate-400 bg-slate-800 cursor-not-allowed">
							<svg class="h-3.5 w-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor">
								<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2.5" d="M12 19l9 2-9-18-9 18 9-2zm0 0v-8"/>
							</svg>
						</button>
					</form>
				</div>`,
			)
		}

		// 2. Verificar que se ha configurado la API Key de Gemini
		if cfg.GeminiAPIKey == "" {
			return c.Status(fiber.StatusOK).SendString(
				`<div class="p-3 bg-amber-50 border border-amber-200 text-amber-900 rounded-xl text-xs space-y-1">
					<strong>⚠️ IA Desactivada:</strong> Para habilitar el Copiloto de IA, configure la variable <code>GEMINI_API_KEY</code> en el archivo <code>.env</code>.
				</div>`,
			)
		}

		pregunta := strings.TrimSpace(c.FormValue("pregunta"))
		if pregunta == "" {
			return c.Status(fiber.StatusOK).SendString("")
		}

		historialRaw := c.FormValue("historial")
		var historial []CopilotoMensaje
		if historialRaw != "" {
			if err := json.Unmarshal([]byte(historialRaw), &historial); err != nil {
				log.Printf("❌ [Copiloto] Error al deserializar historial: %v", err)
			}
		}

		// Detectar dispositivo (User-Agent)
		userAgent := strings.ToLower(c.Get("User-Agent"))
		isMobile := strings.Contains(userAgent, "mobi") || strings.Contains(userAgent, "android") || strings.Contains(userAgent, "iphone") || strings.Contains(userAgent, "ipad")
		deviceInfo := "Computadora/Escritorio (Desktop)"
		deviceContext := "El usuario está en una computadora de escritorio. La barra lateral izquierda de navegación con todas las opciones está SIEMPRE visible y fija. Puede hacer clic directo en cualquier opción del menú izquierdo."
		if isMobile {
			deviceInfo = "Dispositivo Móvil/Celular (Mobile)"
			deviceContext = "El usuario está en un celular o tablet. La barra lateral de navegación está oculta. Para ver las opciones, abrir secciones o acceder a los botones del menú, el usuario DEBE tocar primero el botón 'Menú' en la barra de navegación inferior de su celular, lo cual abrirá el menú lateral deslizable."
		}

		// 3. Definir el System Prompt adaptado al rol y permisos del usuario
		systemPrompt := fmt.Sprintf(`Eres el "Copiloto del Área Social de Fighiera", un asistente de inteligencia artificial integrado en el sistema informático de la comuna. Tu rol es guiar a los usuarios en la navegación de la plataforma y responder sus consultas de forma clara, directa, concisa y muy amable.

Información de la sesión actual:
- Dispositivo detectado: %s
- Contexto de navegación: %s

Información del usuario que te consulta:
- Nombre completo: %s %s
- Nombre de usuario: %s
- Rol asignado: %s
- Área de trabajo asignada: %s

Estructura de la plataforma y permisos por Rol:
1. Rol ADMIN (Dirección General):
   - Tiene acceso total e irrestricto a todas las rutas y áreas.
   - Puede dar de alta, desactivar, eliminar y aprobar cuentas de operadores en la sección "Gestión de Operadores".
2. Rol OPERADOR (Personal del Área Social):
   - Su acceso a las distintas áreas de la plataforma (Asistencia Directa, Género, Niñez, Discapacidad, Casos Especiales) depende exclusivamente de su "Área de trabajo asignada". Si intenta ingresar a otra, recibirá un error de acceso no autorizado.
   - Si requiere acceso a otra oficina, debe solicitarlo usando el botón "Solicitar Acceso a Área" en la parte inferior de la barra lateral.
   - Si tiene asignada el área "ASISTENCIA", puede gestionar mercadería, inventario y usar el OCR para planillas en la opción "Carga por Foto (OCR)" de la barra lateral.
   - Si tiene asignada áreas técnicas (Género, Niñez, Discapacidad), puede registrar fichas, hacer entrevistas e informes técnicos.

Rutas e items visuales de navegación:
- Pestaña "Buscador / Panel" (en Asistencia Directa): Buscador y padrón unificado de beneficiarios.
- Pestaña "Fichas de Entrevistas" (en Género, Niñez, Discapacidad): Panel principal para buscar fichas del área técnica correspondiente.
- Botón "Nuevo Beneficiario" o "Registrar Persona" (en la barra lateral): Alta de nuevas personas en el sistema.
- Botón "Grupos Familiares" (en la barra lateral): Buscador de grupos familiares y conformación del hogar.
- Botón "Historial de Informes" o "Tablero Informes" (en la barra lateral): Historial e impresión de informes técnicos firmados.
- Botón "Gestión de Profesionales" (en la barra lateral): Gestión de profesionales y carga de firmas (sólo ADMIN y operadores autorizados).
- Botón "Gestión de Operadores" (en la barra lateral): Panel de operadores y solicitudes de acceso (sólo ADMIN).

Reglas adicionales de seguridad:
- Fuera de Horario: El acceso se restringe automáticamente los fines de semana y días hábiles fuera de la jornada laboral (06:00 AM a 02:00 PM).
- Gmail Gate: Primer filtro de seguridad que exige credenciales de correo compartidas antes de iniciar sesión.

Instrucciones críticas para tus respuestas:
- ¡REGLA DE ORO!: NUNCA menciones URLs o rutas técnicas internas (como "/asistencia/inicio", "/genero/inicio", "/admin/usuarios", etc.). Decirle al usuario que vaya a una URL es confuso e incorrecto. En su lugar, guíalo indicándole de forma visual qué botón presionar o cómo encontrarlo adaptándote al "Dispositivo detectado" de la sesión actual:
  * Si el dispositivo es "Dispositivo Móvil/Celular", indícales que toquen primero el botón **"Menú"** en la barra inferior de su celular para desplegar el panel deslizable de navegación, y que luego presionen el botón indicado (por ejemplo: "Toca el botón 'Menú' abajo en tu pantalla y luego selecciona 'Nuevo Beneficiario'").
  * Si el dispositivo es "Computadora/Escritorio", indícales que hagan clic directamente en la opción correspondiente de la barra lateral izquierda (por ejemplo: "Haz clic en 'Nuevo Beneficiario' en el menú de la izquierda").
- Responde de forma muy directa y al grano. No uses introducciones largas.
- Ajusta estrictamente lo que respondes al rol y áreas del usuario. Si te consulta sobre una sección para la cual no tiene asignación en su área, recúerdale con tacto que por normas de confidencialidad y Ley 25.326 no tiene acceso y debe solicitarlo a la administración si es necesario.
- Si el usuario te pregunta cosas no relacionadas con la plataforma o la gestión comunal de Fighiera, dile amablemente que solo estás capacitado para ayudarlo con el sistema social municipal.
- Responde siempre en español (con modismos sutiles de Argentina si es pertinente, pero neutro). No uses formato markdown de títulos grandes (# o ##), usa negritas (**) para resaltar y listas si es necesario.`,
			deviceInfo, deviceContext, user.Nombre, user.Apellido, user.Username, user.Rol, user.AreaAsignada)
		// 4. Formatear la petición para la API de Gemini
		// La API de Gemini espera una lista de "contents" con "role" y "parts"
		type GeminiPart struct {
			Text string `json:"text"`
		}
		type GeminiContent struct {
			Role  string       `json:"role"` // "user" o "model"
			Parts []GeminiPart `json:"parts"`
		}
		type GeminiGenerationConfig struct {
			ResponseMimeType string `json:"responseMimeType,omitempty"`
		}
		type GeminiRequest struct {
			SystemInstruction *GeminiContent          `json:"systemInstruction,omitempty"`
			Contents          []GeminiContent         `json:"contents"`
			GenerationConfig  *GeminiGenerationConfig `json:"generationConfig,omitempty"`
		}

		var contents []GeminiContent
		// Agregar historial
		for _, msg := range historial {
			role := msg.Role
			if role == "" {
				role = "user"
			}
			contents = append(contents, GeminiContent{
				Role:  role,
				Parts: []GeminiPart{{Text: msg.Text}},
			})
		}
		// Agregar pregunta actual
		contents = append(contents, GeminiContent{
			Role:  "user",
			Parts: []GeminiPart{{Text: pregunta}},
		})

		geminiReq := GeminiRequest{
			SystemInstruction: &GeminiContent{
				Parts: []GeminiPart{{Text: systemPrompt}},
			},
			Contents: contents,
		}

		reqBytes, err := json.Marshal(geminiReq)
		if err != nil {
			log.Printf("❌ [Copiloto] Error al serializar request Gemini: %v", err)
			return c.Status(fiber.StatusInternalServerError).SendString("Error interno al procesar la pregunta.")
		}

		// Llamada a la API de Gemini (usamos gemini-3.1-flash-lite por soporte del entorno)
		url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/gemini-3.1-flash-lite:generateContent?key=%s", cfg.GeminiAPIKey)
		resp, err := http.Post(url, "application/json", bytes.NewBuffer(reqBytes))
		if err != nil {
			log.Printf("❌ [Copiloto] Error de conexión con Gemini: %v", err)
			return c.Status(fiber.StatusOK).SendString(
				`<div class="p-3 bg-red-50 border border-red-200 text-red-800 rounded-xl text-xs">
					Error de conexión con el servidor de IA. Intente de nuevo.
				</div>`,
			)
		}
		defer resp.Body.Close()

		respBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			log.Printf("❌ [Copiloto] Error al leer response de Gemini: %v", err)
			return c.Status(fiber.StatusOK).SendString("Error al recibir la respuesta.")
		}

		if CheckAndBlockGemini(resp.StatusCode, respBytes) {
			return c.Status(fiber.StatusOK).SendString(
				`<div class="flex items-start gap-2.5 animate-fade-in">
					<div class="w-7 h-7 rounded-lg bg-sky-950 border border-sky-500/20 flex items-center justify-center text-sky-400 text-xs font-bold shrink-0">IA</div>
					<div class="bg-red-950/80 border border-red-500/30 text-red-200 p-3 rounded-2xl rounded-tl-none text-xs max-w-[85%] leading-relaxed shadow-sm">
						<strong>⚠️ Límite de Créditos Alcanzado:</strong> El servicio de Copiloto IA se ha deshabilitado temporalmente por falta de créditos. Pruebe en unas horas.
					</div>
				</div>
				<div id="copiloto-input-area" hx-swap-oob="true" class="flex-shrink-0 p-3 border-t border-slate-800 bg-slate-900 rounded-b-2xl">
					<div id="copiloto-blocked-banner" class="mb-2 p-2 bg-red-950/60 border border-red-500/30 text-red-200 rounded-xl text-[10px] text-center font-medium animate-pulse">
						⚠️ IA deshabilitada temporalmente. Pruebe en unas horas.
					</div>
					<form id="copiloto-form" 
						  hx-post="/api/copiloto/preguntar"
						  hx-target="#copiloto-latest-response"
						  hx-swap="outerHTML"
						  onsubmit="enviarPreguntaCopiloto(event)"
						  class="flex gap-2">
						<input type="hidden" name="historial" id="copiloto-historial-input" value="[]">
						<input type="hidden" id="server-session-token" value="` + ServerSessionToken + `">
						<input type="text" name="pregunta" id="copiloto-widget-input" disabled autocomplete="off"
							   placeholder="Deshabilitado temporalmente..."
							   class="flex-1 min-w-0 border border-slate-800 bg-slate-950/50 text-slate-500 rounded-xl py-2 px-3 text-xs focus:outline-none placeholder-slate-600 cursor-not-allowed">
						<button type="submit" id="copiloto-submit-btn" disabled
								class="flex-shrink-0 px-3 py-2 rounded-xl text-xs font-bold text-slate-400 bg-slate-800 cursor-not-allowed">
							<svg class="h-3.5 w-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor">
								<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2.5" d="M12 19l9 2-9-18-9 18 9-2zm0 0v-8"/>
							</svg>
						</button>
					</form>
				</div>`,
			)
		}

		if resp.StatusCode != http.StatusOK {
			log.Printf("❌ [Copiloto] Gemini API retornó código %d: %s", resp.StatusCode, string(respBytes))
			return c.Status(fiber.StatusOK).SendString(
				`<div class="p-3 bg-red-50 border border-red-200 text-red-800 rounded-xl text-xs">
					El servicio de inteligencia artificial no se encuentra disponible momentáneamente.
				</div>`,
			)
		}

		var geminiResp struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text string `json:"text"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}

		if err := json.Unmarshal(respBytes, &geminiResp); err != nil {
			log.Printf("❌ [Copiloto] Error al deserializar response Gemini: %v", err)
			return c.Status(fiber.StatusOK).SendString("Error al procesar la respuesta.")
		}

		if len(geminiResp.Candidates) == 0 || len(geminiResp.Candidates[0].Content.Parts) == 0 {
			return c.Status(fiber.StatusOK).SendString("No se recibió respuesta de la IA. Por favor intente replantear su pregunta.")
		}

		respuestaTexto := geminiResp.Candidates[0].Content.Parts[0].Text

		// Reemplazar saltos de línea por <br> y procesar negritas en HTML simple
		respuestaHTML := procesarTextoAHTML(respuestaTexto)

		htmlWrapper := fmt.Sprintf(`
		<div class="flex items-start gap-2.5 animate-fade-in">
			<div class="w-7 h-7 rounded-lg bg-sky-950 border border-sky-500/20 flex items-center justify-center text-sky-400 text-xs font-bold shrink-0">IA</div>
			<div class="bg-slate-900 border border-slate-800 text-slate-200 p-3 rounded-2xl rounded-tl-none text-xs max-w-[85%%] leading-relaxed shadow-sm flex-1 leading-relaxed">
				%s
			</div>
		</div>`, respuestaHTML)

		return c.SendString(htmlWrapper)
	}
}

// procesarTextoAHTML hace un parseo rústico de markdown para presentarlo adecuadamente en el chat.
func procesarTextoAHTML(text string) string {
	text = htmlSafe(text)
	// Procesar negritas **texto**
	for {
		start := strings.Index(text, "**")
		if start == -1 {
			break
		}
		end := strings.Index(text[start+2:], "**")
		if end == -1 {
			break
		}
		end = start + 2 + end
		text = text[:start] + "<strong>" + text[start+2:end] + "</strong>" + text[end+2:]
	}

	// Procesar viñetas básicas
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
			lines[i] = "<li class='ml-4 list-disc'>" + trimmed[2:] + "</li>"
		}
	}
	text = strings.Join(lines, "\n")

	// Reemplazar saltos de línea por br
	text = strings.ReplaceAll(text, "\n", "<br>")
	return text
}

func htmlSafe(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "\"", "&quot;")
	s = strings.ReplaceAll(s, "'", "&#39;")
	// Deshacer para tags que colocamos nosotros o que sí queremos permitir
	s = strings.ReplaceAll(s, "&lt;strong&gt;", "<strong>")
	s = strings.ReplaceAll(s, "&lt;/strong&gt;", "</strong>")
	s = strings.ReplaceAll(s, "&lt;li class=&#39;ml-4 list-disc&#39;&gt;", "<li class='ml-4 list-disc'>")
	s = strings.ReplaceAll(s, "&lt;/li&gt;", "</li>")
	return s
}
