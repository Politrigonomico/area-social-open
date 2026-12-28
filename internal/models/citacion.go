package models

import (
	"time"
)

// Citacion represents a formal appointment/citation for a beneficiary to visit the social area.
type Citacion struct {
	ID         uint      `json:"id" gorm:"primaryKey"`
	PersonaDNI string    `json:"persona_dni" gorm:"type:varchar(20);index;not null"`
	Motivo     string    `json:"motivo" gorm:"type:text;not null"`
	FechaHora  time.Time `json:"fecha_hora" gorm:"not null"`
	Estado     string    `json:"estado" gorm:"type:varchar(20);default:'PENDIENTE'"` // "PENDIENTE", "NOTIFICADO", "ASISTIO", "AUSENTE"
	CreadoPor  string    `json:"creado_por" gorm:"type:varchar(100);not null"`       // The area/operator who created it
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
