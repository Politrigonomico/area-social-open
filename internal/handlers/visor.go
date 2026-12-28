package handlers

import (
	"fmt"
	"sort"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// ActividadReciente representa un evento de actividad consolidada
type ActividadReciente struct {
	Fecha       time.Time `json:"fecha"`
	FechaForm   string    `json:"fecha_form"`
	Tipo        string    `json:"tipo"`        // "Mercadería", "Género", "Niñez", "Discapacidad", "Especial"
	Descripcion string    `json:"descripcion"` // Detalle de la acción
	Operador    string    `json:"operador"`    // Nombre de quien la realizó
}

// RenderVisorDashboard renders the comunal visor dashboard.
// Route: GET /visor/dashboard
func RenderVisorDashboard(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// 1. Conteo de entidades (excluyendo usuario de prueba 99999999 y 99999998)
		var totalPersonas int64
		db.Model(&models.Persona{}).Where("dni NOT IN ('99999999', '99999998')").Count(&totalPersonas)

		var totalGrupos int64
		db.Model(&models.GrupoFamiliar{}).Where("id NOT IN (select grupo_familiar_id from personas where dni in ('99999999', '99999998') and grupo_familiar_id is not null)").Count(&totalGrupos)

		var totalOperadores int64
		db.Model(&models.Usuario{}).Where("activo = ? AND aprobado = ?", true, true).Count(&totalOperadores)

		var totalEntregas int64
		db.Model(&models.Entrega{}).Where("persona_dni NOT IN ('99999999', '99999998')").Count(&totalEntregas)

		// 2. Conteo de abordajes de gabinetes técnicos (excluyendo al usuario de prueba)
		var totalAbordajes int64
		var count int64
		db.Model(&models.EntrevistaGenero{}).Where("persona_dni NOT IN ('99999999', '99999998')").Count(&count)
		totalAbordajes += count
		db.Model(&models.EntrevistaNinez{}).Where("persona_dni NOT IN ('99999999', '99999998')").Count(&count)
		totalAbordajes += count
		db.Model(&models.EntrevistaDiscapacidad{}).Where("persona_dni NOT IN ('99999999', '99999998')").Count(&count)
		totalAbordajes += count
		db.Model(&models.EntrevistaEspecial{}).Where("persona_dni NOT IN ('99999999', '99999998')").Count(&count)
		totalAbordajes += count

		// 3. Estado de Turnos
		var turnosPendientes, turnosAtendidos int64
		db.Model(&models.Turno{}).Where("estado = ?", "PENDIENTE").Count(&turnosPendientes)
		db.Model(&models.Turno{}).Where("estado = ?", "ATENDIDO").Count(&turnosAtendidos)

		// 4. Obtener stock de artículos
		var articulos []models.Articulo
		db.Where("categoria != ?", "TEST").Order("stock_actual ASC, nombre ASC").Find(&articulos)

		// 5. Compilar feed de actividad reciente
		var actividades []ActividadReciente

		// 5.1 Entregas (excluyendo al usuario de prueba)
		var entregas []models.Entrega
		db.Preload("Persona").Preload("Articulo").Where("persona_dni NOT IN ('99999999', '99999998')").Order("fecha_entrega DESC").Limit(6).Find(&entregas)
		for _, e := range entregas {
			nombreBeneficiario := "Beneficiario"
			if e.Persona.Nombre != "" {
				nombreBeneficiario = e.Persona.Nombre + " " + e.Persona.Apellido
			}
			actividades = append(actividades, ActividadReciente{
				Fecha:       e.FechaEntrega,
				FechaForm:   e.FechaEntrega.Format("02/01/2006 15:04"),
				Tipo:        "Mercadería",
				Descripcion: fmt.Sprintf("Entrega de %d unid. de %s a %s", e.Cantidad, e.Articulo.Nombre, nombreBeneficiario),
				Operador:    e.Operador,
			})
		}

		// 5.2 Género (excluyendo al usuario de prueba)
		var entGen []models.EntrevistaGenero
		db.Where("persona_dni NOT IN ('99999999', '99999998')").Order("fecha DESC").Limit(5).Find(&entGen)
		for _, e := range entGen {
			nombreBeneficiario := "Beneficiario"
			var pers models.Persona
			if db.Select("nombre, apellido").First(&pers, "dni = ?", e.PersonaDNI).Error == nil {
				nombreBeneficiario = pers.Nombre + " " + pers.Apellido
			}
			actividades = append(actividades, ActividadReciente{
				Fecha:       e.Fecha,
				FechaForm:   e.Fecha.Format("02/01/2006"),
				Tipo:        "Género",
				Descripcion: fmt.Sprintf("Abordaje técnico / Entrevista de seguimiento a %s", nombreBeneficiario),
				Operador:    e.Profesional,
			})
		}

		// 5.3 Niñez (excluyendo al usuario de prueba)
		var entNin []models.EntrevistaNinez
		db.Where("persona_dni NOT IN ('99999999', '99999998')").Order("fecha DESC").Limit(5).Find(&entNin)
		for _, e := range entNin {
			nombreBeneficiario := "Beneficiario"
			var pers models.Persona
			if db.Select("nombre, apellido").First(&pers, "dni = ?", e.PersonaDNI).Error == nil {
				nombreBeneficiario = pers.Nombre + " " + pers.Apellido
			}
			actividades = append(actividades, ActividadReciente{
				Fecha:       e.Fecha,
				FechaForm:   e.Fecha.Format("02/01/2006"),
				Tipo:        "Niñez",
				Descripcion: fmt.Sprintf("Intervención del gabinete / Entrevista de seguimiento a %s", nombreBeneficiario),
				Operador:    e.Profesional,
			})
		}

		// 5.4 Discapacidad (excluyendo al usuario de prueba)
		var entDisc []models.EntrevistaDiscapacidad
		db.Where("persona_dni NOT IN ('99999999', '99999998')").Order("fecha DESC").Limit(5).Find(&entDisc)
		for _, e := range entDisc {
			nombreBeneficiario := "Beneficiario"
			var pers models.Persona
			if db.Select("nombre, apellido").First(&pers, "dni = ?", e.PersonaDNI).Error == nil {
				nombreBeneficiario = pers.Nombre + " " + pers.Apellido
			}
			actividades = append(actividades, ActividadReciente{
				Fecha:       e.Fecha,
				FechaForm:   e.Fecha.Format("02/01/2006"),
				Tipo:        "Discapacidad",
				Descripcion: fmt.Sprintf("Consulta de seguimiento técnico / Entrevista a %s", nombreBeneficiario),
				Operador:    e.Profesional,
			})
		}

		// 5.5 Especiales (excluyendo al usuario de prueba)
		var entEsp []models.EntrevistaEspecial
		db.Where("persona_dni NOT IN ('99999999', '99999998')").Order("fecha DESC").Limit(5).Find(&entEsp)
		for _, e := range entEsp {
			nombreBeneficiario := "Beneficiario"
			var pers models.Persona
			if db.Select("nombre, apellido").First(&pers, "dni = ?", e.PersonaDNI).Error == nil {
				nombreBeneficiario = pers.Nombre + " " + pers.Apellido
			}
			actividades = append(actividades, ActividadReciente{
				Fecha:       e.Fecha,
				FechaForm:   e.Fecha.Format("02/01/2006"),
				Tipo:        "Especial",
				Descripcion: fmt.Sprintf("Abordaje por caso especial / Entrevista a %s", nombreBeneficiario),
				Operador:    e.Profesional,
			})
		}

		// Ordenar consolidado de actividad por fecha descendente
		sort.Slice(actividades, func(i, j int) bool {
			return actividades[i].Fecha.After(actividades[j].Fecha)
		})

		// Limitar a las 10 actividades más recientes
		if len(actividades) > 10 {
			actividades = actividades[:10]
		}

		// Pasamos la variable Area = "visor" para pintar el layout correctamente
		c.Locals("Area", "visor")

		return c.Render("visor_dashboard", fiber.Map{
			"TotalPersonas":       totalPersonas,
			"TotalGrupos":         totalGrupos,
			"TotalOperadores":     totalOperadores,
			"TotalEntregas":       totalEntregas,
			"TotalAbordajes":      totalAbordajes,
			"TurnosPendientes":    turnosPendientes,
			"TurnosAtendidos":     turnosAtendidos,
			"Articulos":           articulos,
			"ActividadReciente":   actividades,
			"Area":                "visor",
		}, "layout")
	}
}

// MonthData representa las estadísticas consolidadas mensuales
type MonthData struct {
	Mes          string `json:"mes"`
	Entregas     int    `json:"entregas"`
	Genero       int    `json:"genero"`
	Ninez        int    `json:"ninez"`
	Discapacidad int    `json:"discapacidad"`
	Especial     int    `json:"especial"`
}

// GetVisorStatsAPI returns historical stats for visual charts.
// Route: GET /api/visor/stats
func GetVisorStatsAPI(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
		if err != nil {
			loc = time.FixedZone("ART", -3*60*60)
		}
		now := time.Now().In(loc)

		var datosMensuales []MonthData

		// Loop de los últimos 6 meses (de atrás hacia adelante)
		for i := 5; i >= 0; i-- {
			t := now.AddDate(0, -i, 0)
			startOfMonth := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
			endOfMonth := startOfMonth.AddDate(0, 1, 0).Add(-time.Nanosecond)

			var countEntregas int64
			db.Model(&models.Entrega{}).Where("fecha_entrega >= ? AND fecha_entrega <= ? AND persona_dni NOT IN ('99999999', '99999998')", startOfMonth, endOfMonth).Count(&countEntregas)

			var countGenero int64
			db.Model(&models.EntrevistaGenero{}).Where("fecha >= ? AND fecha <= ? AND persona_dni NOT IN ('99999999', '99999998')", startOfMonth, endOfMonth).Count(&countGenero)

			var countNinez int64
			db.Model(&models.EntrevistaNinez{}).Where("fecha >= ? AND fecha <= ? AND persona_dni NOT IN ('99999999', '99999998')", startOfMonth, endOfMonth).Count(&countNinez)

			var countDiscapacidad int64
			db.Model(&models.EntrevistaDiscapacidad{}).Where("fecha >= ? AND fecha <= ? AND persona_dni NOT IN ('99999999', '99999998')", startOfMonth, endOfMonth).Count(&countDiscapacidad)

			var countEspecial int64
			db.Model(&models.EntrevistaEspecial{}).Where("fecha >= ? AND fecha <= ? AND persona_dni NOT IN ('99999999', '99999998')", startOfMonth, endOfMonth).Count(&countEspecial)

			// Formatear nombre del mes en español
			mesesStr := []string{"", "Ene", "Feb", "Mar", "Abr", "May", "Jun", "Jul", "Ago", "Sep", "Oct", "Nov", "Dic"}
			mesNombre := fmt.Sprintf("%s %d", mesesStr[t.Month()], t.Year())

			datosMensuales = append(datosMensuales, MonthData{
				Mes:          mesNombre,
				Entregas:     int(countEntregas),
				Genero:       int(countGenero),
				Ninez:        int(countNinez),
				Discapacidad: int(countDiscapacidad),
				Especial:     int(countEspecial),
			})
		}

		return c.JSON(datosMensuales)
	}
}
