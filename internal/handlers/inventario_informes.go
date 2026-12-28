package handlers

import (
	"strconv"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// RenderInventario queries active articles and loads stock level status view.
// Route: GET /mercaderia/inventario
func RenderInventario(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var articulos []models.Articulo
		db.Where("categoria != ?", "TEST").Order("nombre ASC").Find(&articulos)

		return c.Render("inventario", fiber.Map{
			"Articulos": articulos,
		}, "layout")
	}
}

// CargarStock handles stock loading manually (both adding and subtracting for corrections).
// Route: POST /api/inventario/cargar
func CargarStock(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, _ := strconv.ParseUint(c.FormValue("id"), 10, 64)
		cantidad, _ := strconv.Atoi(c.FormValue("cantidad"))
		operacion := c.FormValue("operacion") // "sumar" or "restar"

		if id > 0 && cantidad > 0 {
			if operacion == "restar" {
				// Prevent negative stock
				var art models.Articulo
				if err := db.First(&art, id).Error; err == nil {
					newStock := art.StockActual - cantidad
					if newStock < 0 {
						newStock = 0
					}
					db.Model(&models.Articulo{}).Where("id = ?", id).UpdateColumn("stock_actual", newStock)
				}
			} else {
				db.Model(&models.Articulo{}).Where("id = ?", id).UpdateColumn("stock_actual", gorm.Expr("stock_actual + ?", cantidad))
			}
		}

		return c.Redirect("/asistencia/inventario")
	}
}

// CrearInsumoNuevo handles registering new articles in inventory.
// Route: POST /api/inventario/nuevo
func CrearInsumoNuevo(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var art models.Articulo
		if err := c.BodyParser(&art); err == nil && art.Nombre != "" {
			db.Create(&art)
		}

		return c.Redirect("/asistencia/inventario")
	}
}

// RenderInformes renders metrics regarding deliveries and people without pickups.
// Route: GET /informes
func RenderInformes(db *gorm.DB) fiber.Handler {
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

		// 1. Basic Stats for the selected month (excluding test users)
		var totalEntregas int64
		db.Model(&models.Entrega{}).Where("fecha_entrega >= ? AND fecha_entrega < ? AND persona_dni NOT IN ('99999999', '99999998')", desde, hasta).Count(&totalEntregas)

		var totalUnidades int
		db.Model(&models.Entrega{}).Where("fecha_entrega >= ? AND fecha_entrega < ? AND persona_dni NOT IN ('99999999', '99999998')", desde, hasta).Select("COALESCE(SUM(cantidad), 0)").Row().Scan(&totalUnidades)

		var totalPersonas int64
		db.Model(&models.Entrega{}).Where("fecha_entrega >= ? AND fecha_entrega < ? AND persona_dni NOT IN ('99999999', '99999998')", desde, hasta).Distinct("persona_dni").Count(&totalPersonas)

		// 2. Metrics broken down by CalidadPersona (excluding test users)
		var calidadStats []struct {
			CalidadPersona models.CalidadPersona
			TotalEntregas  int
			TotalUnidades  int
		}
		db.Model(&models.Entrega{}).
			Select("personas.calidad_persona, COUNT(entregas.id) as total_entregas, SUM(entregas.cantidad) as total_unidades").
			Joins("JOIN personas ON personas.dni = entregas.persona_dni").
			Where("entregas.fecha_entrega >= ? AND entregas.fecha_entrega < ? AND entregas.persona_dni NOT IN ('99999999', '99999998')", desde, hasta).
			Group("personas.calidad_persona").
			Scan(&calidadStats)

		// Format Quality list
		var statsFormatted []map[string]interface{}
		maxUnidades := 1
		for _, s := range calidadStats {
			if s.TotalUnidades > maxUnidades {
				maxUnidades = s.TotalUnidades
			}
		}

		for _, s := range calidadStats {
			label := string(s.CalidadPersona)
			if l, ok := calidadLabels[s.CalidadPersona]; ok {
				label = l
			}
			porcentaje := (s.TotalUnidades * 100) / maxUnidades

			statsFormatted = append(statsFormatted, map[string]interface{}{
				"CalidadLabel":  label,
				"TotalEntregas": s.TotalEntregas,
				"TotalUnidades": s.TotalUnidades,
				"Porcentaje":    porcentaje,
			})
		}

		// 3. Barrio stats for the selected month (excluding test users)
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

		var statsBarrio []map[string]interface{}
		keys := []string{"Barrio Nista", "Barrio Costa", "Fighiera", ""}
		for _, k := range keys {
			statsBarrio = append(statsBarrio, barrioMap[k])
		}

		// 4. Beneficiarios without deliveries this month (excluding soft-deleted ones and test users)
		var sinRetiro []models.Persona
		db.Where("dni NOT IN ('99999999', '99999998') AND dni NOT IN (SELECT DISTINCT persona_dni FROM entregas WHERE fecha_entrega >= ? AND fecha_entrega < ?)", desde, hasta).
			Order("apellido ASC, nombre ASC").
			Limit(11).
			Find(&sinRetiro)

		hasMore := false
		if len(sinRetiro) > 10 {
			hasMore = true
			sinRetiro = sinRetiro[:10]
		}

		var sinRetiroFormatted []map[string]interface{}
		for _, p := range sinRetiro {
			label := string(p.CalidadPersona)
			if l, ok := calidadLabels[p.CalidadPersona]; ok {
				label = l
			}
			sinRetiroFormatted = append(sinRetiroFormatted, map[string]interface{}{
				"DNI":          p.DNI,
				"Nombre":       p.Nombre,
				"Apellido":     p.Apellido,
				"CalidadLabel": label,
				"Direccion":    p.Direccion,
				"Telefono":     p.Telefono,
			})
		}

		return c.Render("informes", fiber.Map{
			"Mes":           mes,
			"Anio":          anio,
			"TotalEntregas": totalEntregas,
			"TotalUnidades": totalUnidades,
			"TotalPersonas": totalPersonas,
			"PorCalidad":    statsFormatted,
			"PorBarrio":     statsBarrio,
			"SinRetiro":     sinRetiroFormatted,
			"HasMore":       hasMore,
		}, "layout")
	}
}

// RenderSinRetiroCompleto queries and returns the complete list of beneficiaries without deliveries in the current month.
// Route: GET /asistencia/informes/sin-retiro/completo
func RenderSinRetiroCompleto(db *gorm.DB) fiber.Handler {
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

		var sinRetiro []models.Persona
		db.Where("dni NOT IN ('99999999', '99999998') AND dni NOT IN (SELECT DISTINCT persona_dni FROM entregas WHERE fecha_entrega >= ? AND fecha_entrega < ?)", desde, hasta).
			Order("apellido ASC, nombre ASC").
			Find(&sinRetiro)

		var sinRetiroFormatted []map[string]interface{}
		for _, p := range sinRetiro {
			label := string(p.CalidadPersona)
			if l, ok := calidadLabels[p.CalidadPersona]; ok {
				label = l
			}
			sinRetiroFormatted = append(sinRetiroFormatted, map[string]interface{}{
				"DNI":          p.DNI,
				"Nombre":       p.Nombre,
				"Apellido":     p.Apellido,
				"CalidadLabel": label,
				"Direccion":    p.Direccion,
				"Telefono":     p.Telefono,
			})
		}

		if err := c.Render("partials/sin_retiro_rows", fiber.Map{
			"SinRetiro": sinRetiroFormatted,
		}); err != nil {
			return err
		}

		// Append the HTMX OOB swap to delete the "Mostrar todos" button
		_, _ = c.Write([]byte(`<div id="div-mostrar-todos" hx-swap-oob="delete"></div>`))
		return nil
	}
}
