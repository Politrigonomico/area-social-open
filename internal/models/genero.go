package models

import (
	"time"
)

// FichaGenero represents a social assessment and judicial case file for gender assistance.
type FichaGenero struct {
	PersonaDNI          string    `json:"persona_dni" gorm:"type:varchar(20);primaryKey;index"`
	Persona             Persona   `json:"persona" gorm:"foreignKey:PersonaDNI;references:DNI;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	EstadoCaso          string    `json:"estado_caso" gorm:"type:varchar(50);default:'Activo'"` // "Activo", "En Seguimiento", "Cerrado"
	NivelRiesgo         string    `json:"nivel_riesgo" gorm:"type:varchar(50);default:'Bajo'"`  // "Alto", "Medio", "Bajo", "No Identificado"
	TieneDenuncia       bool      `json:"tiene_denuncia" gorm:"type:boolean;default:false"`

	// Tipificación jurídica de la violencia detectada conforme al Art. 5 de la
	// Ley 26.485 de Protección Integral a las Mujeres. La estandarización por tipo
	// permite que la matriz de riesgo sea consignada formalmente ante la justicia.
	ViolenciaFisica       bool `json:"violencia_fisica" gorm:"type:boolean;default:false"`
	ViolenciaPsicologica  bool `json:"violencia_psicologica" gorm:"type:boolean;default:false"`
	ViolenciaEconomica    bool `json:"violencia_economica" gorm:"type:boolean;default:false"` // Económica y patrimonial
	ViolenciaSexual       bool `json:"violencia_sexual" gorm:"type:boolean;default:false"`
	ViolenciaDigital      bool `json:"violencia_digital" gorm:"type:boolean;default:false"` // Ley 27.736 (Ley Olimpia)

	JuzgadoInterviniente string    `json:"juzgado_interviniente" gorm:"type:varchar(255)"`
	NroExpediente       string    `json:"nro_expediente" gorm:"type:varchar(100)"`
	MedidasCautelares   string    `json:"medidas_cautelares" gorm:"type:text"`
	ObservacionesRiesgo string    `json:"observaciones_riesgo" gorm:"type:text"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// EntrevistaGenero represents an intervention interview/session logged for a case.
type EntrevistaGenero struct {
	ID             uint       `json:"id" gorm:"primaryKey;autoIncrement"`
	PersonaDNI     string     `json:"persona_dni" gorm:"type:varchar(20);index;not null"`
	Fecha          time.Time  `json:"fecha" gorm:"not null"`
	Profesional    string     `json:"profesional" gorm:"type:varchar(100);not null"`
	Relato         string     `json:"relato" gorm:"type:text;not null"`
	Intervencion   string     `json:"intervencion" gorm:"type:text"`
	CreatedAt      time.Time  `json:"created_at"`
	RequiereFirma  bool       `json:"requiere_firma" gorm:"type:boolean;default:false"`
	FirmaRuta      string     `json:"firma_ruta" gorm:"type:varchar(255)"`
	FirmaFecha     *time.Time `json:"firma_fecha"`
	HashIntegridad string     `json:"hash_integridad" gorm:"type:varchar(64)"`
	// ProfesionalID links to the registered professional (immutable snapshot at creation time)
	ProfesionalID  *uint        `json:"profesional_id" gorm:"index"`
	ProfesionalObj *Profesional `json:"profesional_obj" gorm:"foreignKey:ProfesionalID;constraint:OnUpdate:CASCADE,OnDelete:SET NULL"`
}
