package handlers

import (
	"fmt"
	"strconv"
	"time"

	"area-social-fighiera/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// ---------- Response DTOs ----------

// InformeMensualResponse is the top-level response for the monthly report.
type InformeMensualResponse struct {
	Periodo            string                   `json:"periodo"`
	TotalPersonas      int                      `json:"total_personas"`
	TotalEntregas      int                      `json:"total_entregas"`
	TotalUnidades      int                      `json:"total_unidades"`
	PorCalidad         []GrupoCalidad           `json:"por_calidad"`
}

// GrupoCalidad groups assisted persons by their CalidadPersona classification.
type GrupoCalidad struct {
	Calidad       string                `json:"calidad"`
	CantPersonas  int                   `json:"cant_personas"`
	CantEntregas  int                   `json:"cant_entregas"`
	CantUnidades  int                   `json:"cant_unidades"`
	Personas      []PersonaResumen      `json:"personas"`
}

// PersonaResumen is a lightweight representation of a person inside the report.
type PersonaResumen struct {
	DNI      string            `json:"dni"`
	Nombre   string            `json:"nombre"`
	Apellido string            `json:"apellido"`
	Entregas []EntregaResumen  `json:"entregas"`
}

// EntregaResumen is a lightweight representation of a single delivery.
type EntregaResumen struct {
	ArticuloNombre   string `json:"articulo_nombre"`
	ArticuloCategoria string `json:"articulo_categoria"`
	Cantidad         int    `json:"cantidad"`
	FechaEntrega     string `json:"fecha_entrega"`
	Operador         string `json:"operador"`
}

// ---------- Handler ----------

// GetInformeMensual generates a monthly report of all deliveries grouped by
// CalidadPersona.
//
// Query params:
//   - mes  (required, 1-12)
//   - anio (required, e.g. 2026)
//
// Route: GET /api/v1/informes/mensual?mes=XX&anio=XXXX
//
// The query uses GORM Preload to fetch all deliveries + articulos in a single
// batch, avoiding N+1 issues. Grouping is done in-memory to keep the SQL
// straightforward and maintain compatibility across PostgreSQL versions.
func GetInformeMensual(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// --- Parse & validate params ---
		mesStr := c.Query("mes")
		anioStr := c.Query("anio")

		if mesStr == "" || anioStr == "" {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "Los parámetros 'mes' y 'anio' son obligatorios",
			})
		}

		mes, err := strconv.Atoi(mesStr)
		if err != nil || mes < 1 || mes > 12 {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "El parámetro 'mes' debe ser un número entre 1 y 12",
			})
		}

		anio, err := strconv.Atoi(anioStr)
		if err != nil || anio < 2000 {
			return c.Status(fiber.StatusBadRequest).JSON(APIResponse{
				Success: false,
				Message: "El parámetro 'anio' debe ser un año válido (>= 2000)",
			})
		}

		// Build date range for the requested month
		loc, _ := time.LoadLocation("America/Argentina/Buenos_Aires")
		desde := time.Date(anio, time.Month(mes), 1, 0, 0, 0, 0, loc)
		hasta := desde.AddDate(0, 1, 0) // first instant of next month

		// --- Single efficient query: all deliveries in the month ---
		var entregas []models.Entrega
		if err := db.
			Preload("Persona").
			Preload("Articulo").
			Where("fecha_entrega >= ? AND fecha_entrega < ?", desde, hasta).
			Order("fecha_entrega ASC").
			Find(&entregas).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(APIResponse{
				Success: false,
				Message: "Error al consultar entregas: " + err.Error(),
			})
		}

		// --- Group in-memory by CalidadPersona ---
		// Map: CalidadPersona -> DNI -> persona + entregas
		type personaData struct {
			persona  models.Persona
			entregas []models.Entrega
		}

		gruposMap := make(map[models.CalidadPersona]map[string]*personaData)

		for i := range entregas {
			e := entregas[i]
			calidad := e.Persona.CalidadPersona
			if calidad == "" {
				calidad = "SIN_CLASIFICAR"
			}

			if gruposMap[calidad] == nil {
				gruposMap[calidad] = make(map[string]*personaData)
			}

			pd, exists := gruposMap[calidad][e.PersonaDNI]
			if !exists {
				pd = &personaData{persona: e.Persona}
				gruposMap[calidad][e.PersonaDNI] = pd
			}
			pd.entregas = append(pd.entregas, e)
		}

		// --- Build response ---
		totalPersonas := 0
		totalEntregas := len(entregas)
		totalUnidades := 0
		for _, e := range entregas {
			totalUnidades += e.Cantidad
		}

		// Track unique DNIs for total count
		uniqueDNIs := make(map[string]bool)
		for _, e := range entregas {
			uniqueDNIs[e.PersonaDNI] = true
		}
		totalPersonas = len(uniqueDNIs)

		var grupos []GrupoCalidad
		for calidad, personasMap := range gruposMap {
			gc := GrupoCalidad{
				Calidad:      string(calidad),
				CantPersonas: len(personasMap),
			}

			for _, pd := range personasMap {
				pr := PersonaResumen{
					DNI:      pd.persona.DNI,
					Nombre:   pd.persona.Nombre,
					Apellido: pd.persona.Apellido,
				}

				for _, e := range pd.entregas {
					gc.CantEntregas++
					gc.CantUnidades += e.Cantidad

					pr.Entregas = append(pr.Entregas, EntregaResumen{
						ArticuloNombre:    e.Articulo.Nombre,
						ArticuloCategoria: e.Articulo.Categoria,
						Cantidad:          e.Cantidad,
						FechaEntrega:      e.FechaEntrega.Format("2006-01-02 15:04"),
						Operador:          e.Operador,
					})
				}

				gc.Personas = append(gc.Personas, pr)
			}

			grupos = append(grupos, gc)
		}

		periodo := fmt.Sprintf("%02d/%d", mes, anio)

		return c.JSON(APIResponse{
			Success: true,
			Data: InformeMensualResponse{
				Periodo:       periodo,
				TotalPersonas: totalPersonas,
				TotalEntregas: totalEntregas,
				TotalUnidades: totalUnidades,
				PorCalidad:    grupos,
			},
		})
	}
}
