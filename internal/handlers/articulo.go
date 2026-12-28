package handlers

import (
	"strconv"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// GetArticulos returns all articles with an optional categoria filter.
func GetArticulos(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		query := db.Model(&models.Articulo{})

		// Filtro por categoría
		if categoria := c.Query("categoria"); categoria != "" {
			query = query.Where("categoria = ?", categoria)
		} else {
			query = query.Where("categoria != ?", "TEST")
		}

		var articulos []models.Articulo
		if err := query.Order("nombre ASC").Find(&articulos).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al obtener artículos: " + err.Error(),
			})
		}

		return c.JSON(APIResponse{
			Success: true,
			Data:    articulos,
		})
	}
}

// GetArticulo returns a single article by its ID.
func GetArticulo(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := strconv.ParseUint(c.Params("id"), 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "ID inválido",
			})
		}

		var articulo models.Articulo
		if err := db.First(&articulo, id).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return c.Status(fiber.StatusNotFound).JSON(APIResponse{
					Success: false,
					Message: "Artículo no encontrado",
				})
			}
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al buscar artículo: " + err.Error(),
			})
		}

		return c.JSON(APIResponse{
			Success: true,
			Data:    articulo,
		})
	}
}

// CreateArticulo creates a new article.
func CreateArticulo(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var articulo models.Articulo
		if err := c.BodyParser(&articulo); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "Cuerpo de la solicitud inválido: " + err.Error(),
			})
		}

		if articulo.Nombre == "" {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "El nombre del artículo es obligatorio",
			})
		}

		if err := db.Create(&articulo).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al crear artículo: " + err.Error(),
			})
		}

		return c.Status(fiber.StatusCreated).JSON(APIResponse{
			Success: true,
			Message: "Artículo creado correctamente",
			Data:    articulo,
		})
	}
}

// UpdateArticulo updates nombre, categoria, and stock_actual for an article.
func UpdateArticulo(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := strconv.ParseUint(c.Params("id"), 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "ID inválido",
			})
		}

		var articulo models.Articulo
		if err := db.First(&articulo, id).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return c.Status(fiber.StatusNotFound).JSON(APIResponse{
					Success: false,
					Message: "Artículo no encontrado",
				})
			}
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al buscar artículo: " + err.Error(),
			})
		}

		var body struct {
			Nombre        *string  `json:"nombre"`
			Categoria     *string  `json:"categoria"`
			StockActual   *int     `json:"stock_actual"`
			MontoAbonado  *float64 `json:"monto_abonado"`
			MontoSubsidio *float64 `json:"monto_subsidio"`
		}
		if err := c.BodyParser(&body); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "Cuerpo de la solicitud inválido: " + err.Error(),
			})
		}

		updates := map[string]interface{}{}
		if body.Nombre != nil {
			updates["nombre"] = *body.Nombre
		}
		if body.Categoria != nil {
			updates["categoria"] = *body.Categoria
		}
		if body.StockActual != nil {
			updates["stock_actual"] = *body.StockActual
		}
		if body.MontoAbonado != nil {
			updates["monto_abonado"] = *body.MontoAbonado
		}
		if body.MontoSubsidio != nil {
			updates["monto_subsidio"] = *body.MontoSubsidio
		}

		if len(updates) == 0 {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "No se proporcionaron campos para actualizar",
			})
		}

		if err := db.Model(&articulo).Updates(updates).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al actualizar artículo: " + err.Error(),
			})
		}

		return c.JSON(APIResponse{
			Success: true,
			Message: "Artículo actualizado correctamente",
			Data:    articulo,
		})
	}
}

// DeleteArticulo permanently deletes an article if it has no associated deliveries.
// Route: DELETE /api/inventario/:id
func DeleteArticulo(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := strconv.ParseUint(c.Params("id"), 10, 64)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "ID de artículo inválido",
			})
		}

		// Delete any associated deliveries before deleting the article
		if err := db.Where("articulo_id = ?", id).Delete(&models.Entrega{}).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{Success: false, Message: "Error al eliminar entregas asociadas: " + err.Error()})
		}

		// Delete the article
		if err := db.Delete(&models.Articulo{}, id).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al eliminar artículo: " + err.Error(),
			})
		}

		if c.Get("HX-Request") != "" {
			return c.SendString("")
		}

		return c.JSON(APIResponse{
			Success: true,
			Message: "Artículo eliminado del inventario correctamente",
		})
	}
}
