package handlers

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"area-social-fighiera/internal/config"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// toTitleCase converts a string to title case (first letter of each word capitalized).
// Replaces the deprecated strings.Title.
func toTitleCase(s string) string {
	words := strings.Fields(strings.ToLower(strings.TrimSpace(s)))
	for i, w := range words {
		if len(w) > 0 {
			runes := []rune(w)
			runes[0] = []rune(strings.ToUpper(string(runes[0])))[0]
			words[i] = string(runes)
		}
	}
	return strings.Join(words, " ")
}

// DNIOCRExtract represents the structured response from Gemini OCR for a DNI.
type DNIOCRExtract struct {
	DNI       string `json:"dni"`
	Nombre    string `json:"nombre"`
	Apellido  string `json:"apellido"`
	Direccion string `json:"direccion"`
}

// OCRPersonaDNI handles extracting beneficiary information from DNI photos (front and/or back) using Gemini OCR.
func OCRPersonaDNI(db *gorm.DB, cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// 1. Check Gemini Key
		if cfg.GeminiAPIKey == "" {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "No se ha definido la variable GEMINI_API_KEY en el archivo de configuración.",
			})
		}

		// Check if Gemini is blocked due to quota exhaustion
		if IsGeminiBlocked() {
			return c.Status(fiber.StatusOK).JSON(APIResponse{
				Success: false,
				Message: "El escáner de DNI con IA está deshabilitado temporalmente. Por favor, intente de nuevo en unas horas.",
			})
		}

		var imageParts []GeminiPart

		// 2. Read Front Image (if provided)
		fileFrenteHeader, errFrente := c.FormFile("foto_frente")
		if errFrente == nil {
			fileFrente, err := fileFrenteHeader.Open()
			if err == nil {
				defer fileFrente.Close()
				fBytes, err := io.ReadAll(fileFrente)
				if err == nil {
					base64Frente := base64.StdEncoding.EncodeToString(fBytes)
					mime := fileFrenteHeader.Header.Get("Content-Type")
					if mime == "" {
						mime = "image/webp"
					}
					imageParts = append(imageParts, GeminiPart{
						InlineData: &GeminiInlineData{
							MimeType: mime,
							Data:     base64Frente,
						},
					})
				}
			}
		}

		// 3. Read Back Image (if provided)
		fileDorsoHeader, errDorso := c.FormFile("foto_dorso")
		if errDorso == nil {
			fileDorso, err := fileDorsoHeader.Open()
			if err == nil {
				defer fileDorso.Close()
				dBytes, err := io.ReadAll(fileDorso)
				if err == nil {
					base64Dorso := base64.StdEncoding.EncodeToString(dBytes)
					mime := fileDorsoHeader.Header.Get("Content-Type")
					if mime == "" {
						mime = "image/webp"
					}
					imageParts = append(imageParts, GeminiPart{
						InlineData: &GeminiInlineData{
							MimeType: mime,
							Data:     base64Dorso,
						},
					})
				}
			}
		}

		// 4. Validate at least one image is uploaded
		if len(imageParts) == 0 {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "Se requiere al menos una imagen (Frente o Dorso) para realizar el escaneo.",
			})
		}

		// 5. Prepare Gemini API Request
		prompt := `Analiza las imágenes adjuntas, que corresponden a fotos del Frente y/o el Dorso de un DNI (Documento Nacional de Identidad) de Argentina.
Si hay dos imágenes, una corresponde al frente y la otra al dorso. Si hay una sola, analiza lo que esté disponible.
IMPORTANTE: Las imágenes pueden estar rotadas de costado (girada 90, 180 o 270 grados, o de forma vertical). Por favor, analiza el texto en cualquier dirección u orientación para leerlo correctamente.
Extrae la siguiente información y responde exclusivamente en formato JSON sin formato markdown ni texto adicional. El JSON debe tener la siguiente estructura exacta:
{
  "dni": "número de dni sin puntos ni espacios (ej: 42533453)",
  "nombre": "nombre completo del frente (ej: EVER ADRIAN)",
  "apellido": "apellido completo del frente (ej: ROBLEDO)",
  "direccion": "domicilio/dirección del dorso conteniendo solo calle, número y localidad de Fighiera (ej: Moreno 339 - Fighiera). NO incluyas provincia, país ni departamento como Rosario, Santa Fe o Argentina"
}
Si algún dato no se puede leer o no existe en las imágenes, déjalo vacío "".`

		geminiParts := append([]GeminiPart{{Text: prompt}}, imageParts...)

		geminiReq := GeminiRequest{
			Contents: []GeminiContent{
				{
					Parts: geminiParts,
				},
			},
			GenerationConfig: GeminiGenerationConfig{
				ResponseMimeType: "application/json",
			},
		}

		reqJson, err := json.Marshal(geminiReq)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al empaquetar JSON de petición a la IA.",
			})
		}

		// Call Gemini API
		url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/gemini-3.1-flash-lite:generateContent?key=%s", cfg.GeminiAPIKey)
		resp, err := http.Post(url, "application/json", bytes.NewBuffer(reqJson))
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error de conexión con la IA de Gemini: " + err.Error(),
			})
		}
		defer resp.Body.Close()

		respBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al leer respuesta de Gemini.",
			})
		}

		if CheckAndBlockGemini(resp.StatusCode, respBytes) {
			return c.Status(fiber.StatusOK).JSON(APIResponse{
				Success: false,
				Message: "El escáner de DNI con IA está deshabilitado temporalmente por falta de créditos. Por favor, intente de nuevo en unas horas.",
			})
		}

		if resp.StatusCode != http.StatusOK {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: fmt.Sprintf("Error de API Gemini: Código %d - %s", resp.StatusCode, string(respBytes)),
			})
		}

		var geminiResp GeminiResponse
		if err := json.Unmarshal(respBytes, &geminiResp); err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al desempaquetar respuesta de la IA.",
			})
		}

		if len(geminiResp.Candidates) == 0 || len(geminiResp.Candidates[0].Content.Parts) == 0 {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "La IA de Gemini no devolvió ningún candidato de texto.",
			})
		}

		rawJsonText := geminiResp.Candidates[0].Content.Parts[0].Text

		// Helper to extract JSON substring from the response
		cleanJSONString := func(s string) string {
			start := strings.Index(s, "{")
			end := strings.LastIndex(s, "}")
			if start != -1 && end != -1 && end > start {
				return s[start : end+1]
			}
			return strings.TrimSpace(s)
		}

		cleaned := cleanJSONString(rawJsonText)

		// Parse JSON result from Gemini
		var extract DNIOCRExtract
		if err := json.Unmarshal([]byte(cleaned), &extract); err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al decodificar el formato de datos extraídos por la IA: " + err.Error(),
			})
		}

		// Normalize DNI
		extract.DNI = strings.ReplaceAll(extract.DNI, ".", "")
		extract.DNI = strings.ReplaceAll(extract.DNI, " ", "")
		extract.DNI = strings.ReplaceAll(extract.DNI, "-", "")
		extract.DNI = strings.TrimSpace(extract.DNI)
		extract.Nombre = toTitleCase(extract.Nombre)
		extract.Apellido = toTitleCase(extract.Apellido)
		extract.Direccion = strings.TrimSpace(extract.Direccion)

		return c.JSON(APIResponse{
			Success: true,
			Message: "DNI escaneado correctamente",
			Data:    extract,
		})
	}
}
