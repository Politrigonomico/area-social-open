package handlers

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// Helper to convert size to human-readable string
func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

// expedientesDir es el directorio de almacenamiento de documentos de expediente.
// IMPORTANTE: está FUERA del root servido estáticamente (./storage) para que los
// archivos sensibles (denuncias judiciales, informes médicos, DNI) NO sean
// descargables sin autenticación. El acceso ocurre sólo vía el handler protegido.
const expedientesDir = "./expedientes_seguros/"

// extensionesPermitidas restringe los tipos de archivo que pueden adjuntarse.
// Se excluyen formatos activos/ejecutables (html, svg, js, etc.) para evitar XSS.
var extensionesPermitidas = map[string]bool{
	".pdf": true, ".jpg": true, ".jpeg": true, ".png": true, ".gif": true,
	".webp": true, ".bmp": true, ".tiff": true, ".tif": true, ".heic": true,
	".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".odt": true,
	".txt": true,
}

// mimesInline son los tipos que pueden mostrarse embebidos de forma segura en el
// navegador. El resto se fuerza a descarga (attachment) para evitar ejecución.
var mimesInline = map[string]bool{
	"application/pdf": true,
	"image/png":       true,
	"image/jpeg":      true,
	"image/gif":       true,
	"image/webp":      true,
	"image/bmp":       true,
}

// documentosVisiblesPara devuelve los documentos del expediente de una persona
// aplicando el aislamiento por área. ADMIN ve todos; el resto sólo ve los
// documentos de sus áreas asignadas (más los legados sin área, por compatibilidad).
func documentosVisiblesPara(c *fiber.Ctx, db *gorm.DB, dni string) []models.DocumentoExpediente {
	var docs []models.DocumentoExpediente
	q := db.Where("persona_dni = ?", dni)

	if user, ok := c.Locals("User").(models.Usuario); ok && user.Rol != models.RolAdmin {
		areas := user.Areas()
		if len(areas) == 0 {
			q = q.Where("area = '' OR area IS NULL")
		} else {
			q = q.Where("area = '' OR area IS NULL OR UPPER(area) IN ?", areas)
		}
	}

	q.Order("created_at DESC").Find(&docs)
	return docs
}

// puedeAccederDocumento determina si el usuario actual puede ver/operar un
// documento concreto, según su rol y áreas (aislamiento Ley 25.326).
func puedeAccederDocumento(c *fiber.Ctx, doc models.DocumentoExpediente) bool {
	user, ok := c.Locals("User").(models.Usuario)
	if !ok {
		return false
	}
	if user.Rol == models.RolAdmin {
		return true
	}
	if strings.TrimSpace(doc.Area) == "" {
		return true // documento legado sin área asignada
	}
	return user.TieneArea(doc.Area)
}

// Struct for view representation
type DocumentoView struct {
	ID           uint
	Nombre       string
	OriginalName string
	TamanoOrig   string
	TamanoComp   string
	Operador     string
	FechaStr     string
}

// Convert model to view representation
func buildDocumentosView(docs []models.DocumentoExpediente) []DocumentoView {
	views := make([]DocumentoView, 0, len(docs))
	for _, d := range docs {
		views = append(views, DocumentoView{
			ID:           d.ID,
			Nombre:       d.Nombre,
			OriginalName: d.OriginalName,
			TamanoOrig:   formatBytes(d.TamanoOrig),
			TamanoComp:   formatBytes(d.TamanoComp),
			Operador:     d.Operador,
			FechaStr:     d.CreatedAt.Format("02/01/2006 15:04"),
		})
	}
	return views
}

// renderDocumentosList is a helper to render the partial template components/documentos_list
func renderDocumentosList(c *fiber.Ctx, db *gorm.DB, dni string) error {
	docs := documentosVisiblesPara(c, db, dni)

	var persona models.Persona
	if err := db.First(&persona, "dni = ?", dni).Error; err != nil {
		return c.Status(fiber.StatusNotFound).SendString("Persona no encontrada")
	}

	user, _ := c.Locals("User").(models.Usuario)

	return c.Render("components/documentos_list", fiber.Map{
		"Documentos": buildDocumentosView(docs),
		"Persona":    persona,
		"User":       user,
	})
}

// SubirDocumentoExpediente handles uploading a document, compressing it, and saving metadata
func SubirDocumentoExpediente(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		dni := c.Params("dni")
		if dni == "" {
			return c.Status(fiber.StatusBadRequest).SendString("DNI requerido")
		}

		nombre := strings.TrimSpace(c.FormValue("nombre"))
		
		// 1. Read Uploaded File
		fileHeader, err := c.FormFile("archivo")
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString(
				`<div class="bg-amber-50 border border-amber-200 text-amber-800 p-4 rounded-xl text-sm mb-4"><strong>Archivo requerido:</strong> Por favor, selecciona un archivo válido.</div>`)
		}

		if nombre == "" {
			nombre = fileHeader.Filename
		}

		// Validar la extensión contra una allowlist. Bloquea formatos activos
		// (html, svg, js…) que podrían ejecutar scripts al visualizarse.
		ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
		if !extensionesPermitidas[ext] {
			return c.Status(fiber.StatusBadRequest).SendString(
				`<div class="bg-amber-50 border border-amber-200 text-amber-800 p-4 rounded-xl text-sm mb-4"><strong>Tipo de archivo no permitido.</strong> Adjunte PDF, imágenes (jpg, png, webp…) o documentos de ofimática (doc, xls, txt).</div>`)
		}

		file, err := fileHeader.Open()
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al abrir el archivo adjunto.")
		}
		defer file.Close()

		fileBytes, err := io.ReadAll(file)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al leer los bytes del archivo.")
		}

		// 2. Compress using Gzip
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		if _, err := zw.Write(fileBytes); err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al comprimir el archivo.")
		}
		if err := zw.Close(); err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al cerrar el compresor.")
		}
		compressedBytes := buf.Bytes()

		// 3. Ensure target directory exists (fuera del root estático público)
		if err := os.MkdirAll(expedientesDir, 0755); err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al crear la carpeta de almacenamiento de expedientes.")
		}

		// 4. Generate unique file path
		fileName := fmt.Sprintf("doc_%d_%s.gz", time.Now().UnixNano(), dni)
		filePath := expedientesDir + fileName

		// 5. Write compressed file to disk
		if err := os.WriteFile(filePath, compressedBytes, 0644); err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al escribir el archivo comprimido a disco.")
		}

		// 6. Save metadata to Database
		userEmail, _ := c.Locals("UserEmail").(string)
		if userEmail == "" {
			userEmail = "operador"
		}

		// Área de origen (gabinete técnico) para aislamiento Ley 25.326.
		area := strings.ToUpper(GetCurrentArea(c))

		doc := models.DocumentoExpediente{
			PersonaDNI:   dni,
			Nombre:       nombre,
			OriginalName: fileHeader.Filename,
			Ruta:         filePath,
			MimeType:     fileHeader.Header.Get("Content-Type"),
			TamanoOrig:   int64(len(fileBytes)),
			TamanoComp:   int64(len(compressedBytes)),
			Operador:     userEmail,
			Area:         area,
		}

		if err := db.Create(&doc).Error; err != nil {
			// Try to clean up file if DB fails
			_ = os.Remove(filePath)
			return c.Status(fiber.StatusInternalServerError).SendString("Error al guardar registro del documento: " + err.Error())
		}

		// Return the updated list view directly (HTMX)
		return renderDocumentosList(c, db, dni)
	}
}

// DescargarDocumentoExpediente de-compresses a document on the fly and streams it
func DescargarDocumentoExpediente(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		idStr := c.Params("id")
		id, err := strconv.ParseUint(idStr, 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID inválido")
		}

		dni := c.Params("dni")

		var doc models.DocumentoExpediente
		if err := db.First(&doc, "id = ? AND persona_dni = ?", id, dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Documento no encontrado.")
		}

		// Aislamiento por área: sólo el área de origen (o ADMIN) puede acceder.
		if !puedeAccederDocumento(c, doc) {
			return c.Status(fiber.StatusNotFound).SendString("Documento no encontrado.")
		}

		// Read compressed file. Fallback: archivos legados que pudieron moverse al
		// nuevo directorio seguro conservan su nombre base.
		compBytes, err := os.ReadFile(doc.Ruta)
		if err != nil {
			if alt, errAlt := os.ReadFile(expedientesDir + filepath.Base(doc.Ruta)); errAlt == nil {
				compBytes = alt
			} else {
				return c.Status(fiber.StatusInternalServerError).SendString("Error al leer el archivo de almacenamiento: " + err.Error())
			}
		}

		// Decompress gzip
		zr, err := gzip.NewReader(bytes.NewReader(compBytes))
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al abrir lector de descompresión: " + err.Error())
		}
		defer zr.Close()

		decompBytes, err := io.ReadAll(zr)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al descomprimir datos del archivo: " + err.Error())
		}

		// Serve bytes with appropriate headers
		mimeType := doc.MimeType
		if mimeType == "" {
			mimeType = mime.TypeByExtension(filepath.Ext(doc.OriginalName))
			if mimeType == "" {
				mimeType = "application/octet-stream"
			}
		}

		c.Set("Content-Type", mimeType)
		// Evita que el navegador adivine (sniff) un tipo distinto al declarado.
		c.Set("X-Content-Type-Options", "nosniff")

		// Sólo se muestran embebidos (inline) los tipos seguros de la allowlist;
		// cualquier otro se fuerza a descarga (attachment) para evitar que un
		// archivo activo se ejecute en el origen de la aplicación (XSS almacenado).
		disposition := "attachment"
		if mimesInline[strings.ToLower(mimeType)] {
			disposition = "inline"
		}
		c.Set("Content-Disposition", fmt.Sprintf("%s; filename=%q", disposition, doc.OriginalName))

		return c.Send(decompBytes)
	}
}

// EliminarDocumentoExpediente removes the document file and database entry
func EliminarDocumentoExpediente(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		idStr := c.Params("id")
		id, err := strconv.ParseUint(idStr, 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).SendString("ID inválido")
		}

		dni := c.Params("dni")

		var doc models.DocumentoExpediente
		if err := db.First(&doc, "id = ? AND persona_dni = ?", id, dni).Error; err != nil {
			return c.Status(fiber.StatusNotFound).SendString("Documento no encontrado.")
		}

		// Aislamiento por área: sólo el área de origen (o ADMIN) puede eliminarlo.
		if !puedeAccederDocumento(c, doc) {
			return c.Status(fiber.StatusNotFound).SendString("Documento no encontrado.")
		}

		// Remove database entry first
		if err := db.Delete(&doc).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).SendString("Error al eliminar registro: " + err.Error())
		}

		// Remove physical file from disk
		_ = os.Remove(doc.Ruta)

		// Return the updated list view directly (HTMX)
		return renderDocumentosList(c, db, dni)
	}
}
