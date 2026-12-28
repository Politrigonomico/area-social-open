package models

import (
	"time"
)

// FichaEspecial represents a social case file for standalone/special/complex cases.
type FichaEspecial struct {
	PersonaDNI          string    `json:"persona_dni" gorm:"type:varchar(20);primaryKey;index"`
	Persona             Persona   `json:"persona" gorm:"foreignKey:PersonaDNI;references:DNI;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	EstadoCaso          string    `json:"estado_caso" gorm:"type:varchar(50);default:'Activo'"` // "Activo", "En Seguimiento", "Cerrado"
	TipoProblematica    string    `json:"tipo_problematica" gorm:"type:varchar(255)"`
	AbordajePropuesto   string    `json:"abordaje_propuesto" gorm:"type:text"`
	AyudaAsignada       string    `json:"ayuda_asignada" gorm:"type:varchar(255)"`
	ObservacionesEspecial string  `json:"observaciones_especial" gorm:"type:text"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// EntrevistaEspecial represents an intervention log or session report for a special case.
type EntrevistaEspecial struct {
	ID             uint       `json:"id" gorm:"primaryKey;autoIncrement"`
	PersonaDNI     string     `json:"persona_dni" gorm:"type:varchar(20);index;not null"`
	Fecha          time.Time  `json:"fecha" gorm:"not null"`
	Profesional    string     `json:"profesional" gorm:"type:varchar(100);not null"`
	Relato         string     `json:"relato" gorm:"type:text;not null"`
	Intervencion   string     `json:"intervencion" gorm:"type:text"`
	CreatedAt      time.Time  `json:"created_at"`
	RequiereFirma bool        `json:"requiere_firma" gorm:"type:boolean;default:false"`
	FirmaRuta     string      `json:"firma_ruta" gorm:"type:varchar(255)"`
	FirmaFecha    *time.Time  `json:"firma_fecha"`
	HashIntegridad string     `json:"hash_integridad" gorm:"type:varchar(64)"`
	ProfesionalID  *uint       `json:"profesional_id" gorm:"index"`
	ProfesionalObj *Profesional `json:"profesional_obj" gorm:"foreignKey:ProfesionalID;constraint:OnUpdate:CASCADE,OnDelete:SET NULL"`
}
