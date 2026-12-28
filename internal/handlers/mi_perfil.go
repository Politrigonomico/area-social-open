package handlers

import (
	"encoding/base64"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// RenderMiPerfil renders the current user's profile edit page.
// Route: GET /mi-perfil
func RenderMiPerfil(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		user, ok := c.Locals("User").(models.Usuario)
		if !ok {
			return c.Redirect("/login")
		}

		// Preload professional profile if they can sign
		var prof models.Profesional
		hasProf := false
		if user.PuedeFirmar() {
			if err := db.Where("usuario_id = ? AND activo = ?", user.ID, true).First(&prof).Error; err == nil {
				hasProf = true
			}
		}

		return c.Render("mi_perfil", fiber.Map{
			"User":        user,
			"Profesional": prof,
			"HasProf":     hasProf,
		}, "layout")
	}
}

// ActualizarMiPerfilPassword handles user password change.
// Route: POST /mi-perfil/actualizar-password
func ActualizarMiPerfilPassword(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		user, ok := c.Locals("User").(models.Usuario)
		if !ok {
			return c.Status(fiber.StatusUnauthorized).SendString("No autorizado")
		}

		contrasenaNueva := strings.TrimSpace(c.FormValue("contrasena_nueva"))
		if contrasenaNueva == "" {
			return c.Status(fiber.StatusBadRequest).SendString(`
				<div class="bg-red-50 border border-red-200 text-red-800 p-3.5 rounded-xl text-sm font-semibold flex items-center gap-2">
					<svg class="h-4.5 w-4.5 text-red-600 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor">
						<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z"/>
					</svg>
					La nueva contraseña no puede estar vacía.
				</div>`)
		}

		if len(contrasenaNueva) < 6 {
			return c.Status(fiber.StatusBadRequest).SendString(`
				<div class="bg-red-50 border border-red-200 text-red-800 p-3.5 rounded-xl text-sm font-semibold flex items-center gap-2">
					<svg class="h-4.5 w-4.5 text-red-650 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor">
						<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z"/>
					</svg>
					La contraseña debe tener al menos 6 caracteres.
				</div>`)
		}

		if err := user.SetPassword(contrasenaNueva); err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString(`
				<div class="bg-red-50 border border-red-200 text-red-800 p-3.5 rounded-xl text-sm font-semibold flex items-center gap-2">
					Error al cifrar la contraseña.
				</div>`)
		}

		if err := db.Save(&user).Error; err != nil {
			log.Printf("❌ [Perfil] Error guardando contraseña: %v", err)
			return c.Status(fiber.StatusInternalServerError).SendString(`
				<div class="bg-red-50 border border-red-200 text-red-800 p-3.5 rounded-xl text-sm font-semibold flex items-center gap-2">
					Error al guardar la contraseña en base de datos.
				</div>`)
		}

		invalidateCachedUser(user.Username)

		return c.SendString(`
			<div class="bg-emerald-50 border border-emerald-200 text-emerald-800 p-3.5 rounded-xl text-sm font-bold flex items-center gap-2">
				<svg class="h-4.5 w-4.5 text-emerald-650 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2.5" d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z"/>
				</svg>
				Contraseña actualizada correctamente.
			</div>`)
	}
}

// ActualizarMiPerfilProfesional updates professional title and signature.
// Route: POST /mi-perfil/actualizar-profesional
func ActualizarMiPerfilProfesional(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		user, ok := c.Locals("User").(models.Usuario)
		if !ok {
			return c.Status(fiber.StatusUnauthorized).SendString("No autorizado")
		}

		if !user.PuedeFirmar() {
			return c.Status(fiber.StatusForbidden).SendString("Tu rol o áreas asignadas no permiten poseer firma profesional.")
		}

		titulo := strings.TrimSpace(c.FormValue("titulo"))
		firmaBase64 := strings.TrimSpace(c.FormValue("firma_base64"))

		if titulo == "" {
			return c.Status(fiber.StatusBadRequest).SendString(`
				<div class="bg-red-50 border border-red-200 text-red-800 p-3.5 rounded-xl text-sm font-semibold flex items-center gap-2 mb-3">
					El título profesional es obligatorio.
				</div>`)
		}

		txErr := db.Transaction(func(tx *gorm.DB) error {
			// Find or create models.Profesional
			var prof models.Profesional
			errProf := tx.Where("usuario_id = ?", user.ID).First(&prof).Error
			isNew := false
			if errProf != nil {
				isNew = true
				prof = models.Profesional{
					UsuarioID: &user.ID,
					Activo:    true,
				}
			}

			prof.Nombre = user.NombreCompleto()
			prof.Titulo = titulo
			prof.Activo = true

			if isNew {
				if err := tx.Create(&prof).Error; err != nil {
					return err
				}
			}

			// If canvas signature drawn
			if firmaBase64 != "" {
				// Remove old file if exists
				if prof.FirmaProfRuta != "" {
					oldPath := "." + prof.FirmaProfRuta
					_ = os.Remove(oldPath)
				}

				dir := "./storage/firmas-profesionales/"
				if err := os.MkdirAll(dir, 0755); err != nil {
					return fmt.Errorf("error al crear directorio: %w", err)
				}

				b64 := firmaBase64
				if idx := strings.Index(b64, ","); idx != -1 {
					b64 = b64[idx+1:]
				}

				imgData, err := base64.StdEncoding.DecodeString(b64)
				if err != nil {
					return fmt.Errorf("base64 inválido: %w", err)
				}

				fileName := fmt.Sprintf("firma_prof_%d_%d.png", prof.ID, time.Now().UnixNano())
				filePath := dir + fileName
				if err := os.WriteFile(filePath, imgData, 0644); err != nil {
					return fmt.Errorf("error al guardar firma: %w", err)
				}

				prof.FirmaProfRuta = "/storage/firmas-profesionales/" + fileName
				now := time.Now()
				prof.FirmaProfFecha = &now
			}

			if err := tx.Save(&prof).Error; err != nil {
				return err
			}

			// Update user profile properties
			user.EsProfesional = true
			user.TituloProfesional = titulo
			if err := tx.Save(&user).Error; err != nil {
				return err
			}

			return nil
		})

		if txErr != nil {
			log.Printf("❌ [Perfil] Error en transacción: %v", txErr)
			return c.Status(fiber.StatusInternalServerError).SendString(`
				<div class="bg-red-50 border border-red-200 text-red-800 p-3.5 rounded-xl text-sm font-semibold flex items-center gap-2 mb-3">
					Error al guardar los datos profesionales.
				</div>`)
		}

		invalidateCachedUser(user.Username)

		// Fetch updated professional info to display
		var updatedProf models.Profesional
		db.Where("usuario_id = ? AND activo = ?", user.ID, true).First(&updatedProf)

		firmaHtml := ""
		if updatedProf.FirmaProfRuta != "" {
			firmaHtml = fmt.Sprintf(`
			<div class="border border-slate-200 rounded-xl p-3 bg-white max-w-xs mt-2">
				<img src="%s?t=%d" alt="Firma" class="max-h-20 object-contain border border-slate-100 rounded-lg bg-slate-50 p-2">
			</div>`, updatedProf.FirmaProfRuta, time.Now().UnixNano())
		}

		return c.SendString(fmt.Sprintf(`
			<div class="bg-emerald-50 border border-emerald-200 text-emerald-800 p-3.5 rounded-xl text-sm font-bold flex items-center gap-2 mb-3">
				<svg class="h-4.5 w-4.5 text-emerald-650 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor">
					<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2.5" d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z"/>
				</svg>
				Datos y firma registrados correctamente.
			</div>
			<div id="container-firma-actual" hx-swap-oob="innerHTML">
				%s
			</div>
			<script>
				if (typeof limpiarFirmaMiPerfil === 'function') {
					limpiarFirmaMiPerfil();
				}
			</script>`, firmaHtml))
	}
}
