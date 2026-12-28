package models

import (
	"time"

	"gorm.io/gorm"
)

// EstadoPersona represents the registration status of a person.
type EstadoPersona string

const (
	EstadoCompleto   EstadoPersona = "Completo"
	EstadoIncompleto EstadoPersona = "Incompleto"
)

// CalidadPersona represents the vulnerability classification assigned by
// social workers. Only the values defined below are valid.
type CalidadPersona string

const (
	CalidadCriticaPobreza    CalidadPersona = "CRITICA_POBREZA"
	CalidadCriticaLaboral    CalidadPersona = "CRITICA_LABORAL"
	CalidadCriticaCatastrofe CalidadPersona = "CRITICA_CATASTROFE"
	CalidadCriticaViolencia  CalidadPersona = "CRITICA_VIOLENCIA"
	CalidadCriticaNinez      CalidadPersona = "CRITICA_NINEZ"
	CalidadSituacionMedia    CalidadPersona = "SITUACION_MEDIA"
	CalidadNoRequiere        CalidadPersona = "NO_REQUIERE_ASISTENCIA"
)

// CalidadesValidas is the authoritative set used for input validation.
var CalidadesValidas = map[CalidadPersona]bool{
	CalidadCriticaPobreza:    true,
	CalidadCriticaLaboral:    true,
	CalidadCriticaCatastrofe: true,
	CalidadCriticaViolencia:  true,
	CalidadCriticaNinez:      true,
	CalidadSituacionMedia:    true,
	CalidadNoRequiere:        true,
}

// Persona represents a person identified by their DNI.
type Persona struct {
	DNI                  string         `json:"dni" form:"dni" gorm:"type:varchar(20);primaryKey;index"`
	Nombre               string         `json:"nombre" form:"nombre" gorm:"type:varchar(100);not null;index"`
	Apellido             string         `json:"apellido" form:"apellido" gorm:"type:varchar(100);not null;index"`
	Telefono             string         `json:"telefono" form:"telefono" gorm:"type:varchar(30)"`
	Direccion            string         `json:"direccion" form:"direccion" gorm:"type:varchar(255)"`
	Barrio               string         `json:"barrio" form:"barrio" gorm:"type:varchar(50);index"`
	Email                *string        `json:"email" form:"email" gorm:"type:varchar(150)"`
	Estado               EstadoPersona  `json:"estado" form:"estado" gorm:"type:varchar(20);default:'Incompleto'"`
	CalidadPersona       CalidadPersona `json:"calidad_persona" form:"calidad_persona" gorm:"type:varchar(50);index"`
	Observaciones        string         `json:"observaciones" form:"observaciones" gorm:"type:text"`
	ObservacionesTecnicas string        `json:"observaciones_tecnicas" form:"observaciones_tecnicas" gorm:"type:text"`
	UltimaNotificacion   *time.Time     `json:"ultima_notificacion"`
	Activo               bool           `json:"activo" form:"activo" gorm:"type:boolean;default:true;index"`
	HabilitadoAsistencia bool           `json:"habilitado_asistencia" form:"habilitado_asistencia" gorm:"type:boolean;default:false;index"`
	MotivoHabilitacion   string         `json:"motivo_habilitacion" form:"motivo_habilitacion" gorm:"type:text"`
	HabilitadoPor        string         `form:"habilitado_por" json:"habilitado_por" gorm:"type:varchar(100)"`
	FotoDNI              string         `form:"foto_dni" json:"foto_dni" gorm:"type:text"`
	FotoDNIDorso         string         `form:"foto_dni_dorso" json:"foto_dni_dorso" gorm:"type:text"`
	GrupoFamiliarID    *uint   `json:"grupo_familiar_id" form:"grupo_familiar_id" gorm:"index"`
	Parentesco         string  `json:"parentesco" form:"parentesco" gorm:"type:varchar(50)"`
	NivelInstruccion   string  `json:"nivel_instruccion" form:"nivel_instruccion" gorm:"type:varchar(100)"`
	Ocupacion          string  `json:"ocupacion" form:"ocupacion" gorm:"type:varchar(100)"`
	IngresosFormales   float64 `json:"ingresos_formales" form:"ingresos_formales" gorm:"type:decimal(10,2);default:0"`
	IngresosInformales float64 `json:"ingresos_informales" form:"ingresos_informales" gorm:"type:decimal(10,2);default:0"`
	Entregas           []Entrega      `json:"entregas,omitempty" gorm:"foreignKey:PersonaDNI;references:DNI"`
	SugerenciasPadron  []PadronElectoral `json:"sugerencias_padron,omitempty" gorm:"-"`
	CreatedAt            time.Time      `json:"created_at"`
	UpdatedAt            time.Time      `json:"updated_at"`
	DeletedAt            gorm.DeletedAt `json:"-" gorm:"index"`
}
