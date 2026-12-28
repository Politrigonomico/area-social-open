package handlers

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// getAreaFromContext returns the active area from context locals, falling back to the session cookie.
func getAreaFromContext(c *fiber.Ctx) string {
	if area, ok := c.Locals("Area").(string); ok && area != "" {
		return area
	}
	return c.Cookies("social_area")
}

// findNotificationEmail returns the best email address, recipient name, and relation message
// for notifying a persona. It checks the persona's own email first, then falls back to a
// family group member's email to ensure delivery.
func findNotificationEmail(db *gorm.DB, persona models.Persona) (emailAddr, recipientName, relationMsg string) {
	if persona.Email != nil && *persona.Email != "" {
		return *persona.Email,
			fmt.Sprintf("%s %s", persona.Nombre, persona.Apellido),
			""
	}
	if persona.GrupoFamiliarID != nil {
		var fm models.Persona
		if err := db.Select("nombre", "apellido", "email").
			Where("grupo_familiar_id = ? AND email IS NOT NULL AND email != '' AND dni != ?",
				*persona.GrupoFamiliarID, persona.DNI).
			First(&fm).Error; err == nil && fm.Email != nil {
			return *fm.Email,
				fmt.Sprintf("%s %s", fm.Nombre, fm.Apellido),
				fmt.Sprintf(" (en representación de %s %s)", persona.Nombre, persona.Apellido)
		}
	}
	return "", "", ""
}

// ResolveNotificationContacts returns resolved email and phone contacts based on the retirante/authorized person.
// It falls back to family group members if the retirante lacks a phone or email.
func ResolveNotificationContacts(db *gorm.DB, titular models.Persona, retiradoPor string) (emailStr, emailName, emailRel, phoneStr string) {
	var retirante models.Persona
	retirante = titular

	// Extract DNI of third party if format is "Tercero: ... (DNI: ...)" or "Autorizado: ... (DNI: ...)"
	if strings.Contains(retiradoPor, "DNI:") {
		parts := strings.Split(retiradoPor, "DNI:")
		if len(parts) > 1 {
			dniPart := strings.TrimRight(strings.TrimSpace(parts[1]), ")")
			var p models.Persona
			if err := db.First(&p, "dni = ?", dniPart).Error; err == nil {
				retirante = p
			}
		}
	}

	findFamilyPhone := func(gfID uint) string {
		var members []models.Persona
		if err := db.Select("telefono").Where("grupo_familiar_id = ? AND telefono IS NOT NULL AND telefono != ''", gfID).Order("parentesco = 'JEFE_HOGAR' DESC").Find(&members).Error; err == nil {
			for _, m := range members {
				if m.Telefono != "" {
					return m.Telefono
				}
			}
		}
		return ""
	}

	findFamilyEmail := func(gfID uint) (string, string, string) {
		var members []models.Persona
		if err := db.Select("nombre", "apellido", "email").Where("grupo_familiar_id = ? AND email IS NOT NULL AND email != ''", gfID).Order("parentesco = 'JEFE_HOGAR' DESC").Find(&members).Error; err == nil {
			for _, m := range members {
				if m.Email != nil && *m.Email != "" {
					return *m.Email, 
						fmt.Sprintf("%s %s", m.Nombre, m.Apellido),
						fmt.Sprintf(" (en representación de %s %s)", titular.Nombre, titular.Apellido)
				}
			}
		}
		return "", "", ""
	}

	// 1. Resolve phone
	phoneStr = retirante.Telefono
	if phoneStr == "" {
		if retirante.GrupoFamiliarID != nil {
			phoneStr = findFamilyPhone(*retirante.GrupoFamiliarID)
		}
		if phoneStr == "" && titular.GrupoFamiliarID != nil && (retirante.GrupoFamiliarID == nil || *retirante.GrupoFamiliarID != *titular.GrupoFamiliarID) {
			phoneStr = findFamilyPhone(*titular.GrupoFamiliarID)
		}
	}

	// 2. Resolve email
	if retirante.Email != nil && *retirante.Email != "" {
		emailStr = *retirante.Email
		emailName = fmt.Sprintf("%s %s", retirante.Nombre, retirante.Apellido)
		emailRel = ""
	} else {
		if retirante.GrupoFamiliarID != nil {
			emailStr, emailName, emailRel = findFamilyEmail(*retirante.GrupoFamiliarID)
		}
		if emailStr == "" && titular.GrupoFamiliarID != nil && (retirante.GrupoFamiliarID == nil || *retirante.GrupoFamiliarID != *titular.GrupoFamiliarID) {
			emailStr, emailName, emailRel = findFamilyEmail(*titular.GrupoFamiliarID)
		}
	}

	return emailStr, emailName, emailRel, phoneStr
}


// GuardarFirmaYCalcularHash processes base64 signature, saves it to storage/firmas/, and calculates a SHA-256 integrity hash.
func GuardarFirmaYCalcularHash(base64Str string, dni string, profesional string, relato string, fecha time.Time) (string, string, error) {
	// Import dependencies on top or handle inline. Standard packages like encoding/base64, crypto/sha256, os, strings, time are typically available.
	// 1. Remove base64 header if exists
	if idx := strings.Index(base64Str, ","); idx != -1 {
		base64Str = base64Str[idx+1:]
	}

	// 2. Decode the Base64 image
	decVal, err := base64.StdEncoding.DecodeString(base64Str)
	if err != nil {
		return "", "", fmt.Errorf("error al decodificar base64 de la firma: %w", err)
	}

	// 3. Ensure target directory exists
	dir := "./storage/firmas/"
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", "", fmt.Errorf("error al crear directorio de firmas: %w", err)
	}

	// 4. Generate unique file path
	fileName := fmt.Sprintf("firma_%d_%s.png", time.Now().UnixNano(), dni)
	filePath := dir + fileName

	// 5. Save the image to disk
	if err := os.WriteFile(filePath, decVal, 0644); err != nil {
		return "", "", fmt.Errorf("error al guardar archivo de firma: %w", err)
	}

	// 6. Generate SHA-256 check hash of critical report details + the signature image data
	// Payloads match: DNI, profesional, relato, fecha, and signature content
	payload := fmt.Sprintf("%s|%s|%s|%s|%x", dni, profesional, relato, fecha.Format(time.RFC3339), decVal)
	h := sha256.New()
	h.Write([]byte(payload))
	hashSum := fmt.Sprintf("%x", h.Sum(nil))

	// Return public accessible path (usually /storage/firmas/...) and the integrity hash
	return "/storage/firmas/" + fileName, hashSum, nil
}

// NormalizarDireccion normalizes address strings to allow matching ignoring formatting differences.
func NormalizarDireccion(raw string) string {
	s := strings.ToLower(raw)
	// Remove common local words, punctuation, and spaces
	s = strings.ReplaceAll(s, "fighiera", "")
	s = strings.ReplaceAll(s, "calle", "")
	s = strings.ReplaceAll(s, "av.", "")
	s = strings.ReplaceAll(s, "av", "")
	s = strings.ReplaceAll(s, "avenida", "")
	s = strings.ReplaceAll(s, "pasaje", "")
	s = strings.ReplaceAll(s, ",", "")
	s = strings.ReplaceAll(s, ".", "")
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "-", "")
	return strings.TrimSpace(s)
}

// normalizeStr converts a string to lowercase, trims it, and replaces Spanish accents/diacritics and ñ.
func normalizeStr(s string) string {
	s = strings.ToLower(s)
	replacer := strings.NewReplacer(
		"á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u",
		"ü", "u", "ñ", "n",
	)
	s = replacer.Replace(s)
	return strings.TrimSpace(s)
}

// DNIFormateado sanitiza una cadena de DNI quitando puntos, comas, espacios y guiones.
func DNIFormateado(raw string) string {
	s := strings.ReplaceAll(raw, ".", "")
	s = strings.ReplaceAll(s, ",", "")
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "-", "")
	return strings.TrimSpace(s)
}



