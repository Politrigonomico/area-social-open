package models

import (
	"time"
)

// FichaNinez represents a social case file for child protection/assistance.
type FichaNinez struct {
	PersonaDNI             string    `json:"persona_dni" gorm:"type:varchar(20);primaryKey;index"`
	Persona                Persona   `json:"persona" gorm:"foreignKey:PersonaDNI;references:DNI;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	EstadoCaso             string    `json:"estado_caso" gorm:"type:varchar(50);default:'Activo'"` // "Activo", "En Seguimiento", "Cerrado"
	Escolaridad            string    `json:"escolaridad" gorm:"type:varchar(100)"`
	InstitucionEducativa   string    `json:"institucion_educativa" gorm:"type:varchar(255)"`
	TieneMedidaExcepcional bool      `json:"tiene_medida_excepcional" gorm:"type:boolean;default:false"`
	OrganoAdministrativo   string    `json:"organo_administrativo" gorm:"type:varchar(255)"`
	ObservacionesNinez     string    `json:"observaciones_ninez" gorm:"type:text"`
	CreatedAt              time.Time `json:"created_at"`
	UpdatedAt              time.Time `json:"updated_at"`
}

// EntrevistaNinez represents an intervention log or session report for a child case.
type EntrevistaNinez struct {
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
