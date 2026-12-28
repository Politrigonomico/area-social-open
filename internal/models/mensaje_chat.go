package models

import (
	"time"
)

// MensajeChat represents a shared communication message between social work areas.
type MensajeChat struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	Area      string    `json:"area" gorm:"type:varchar(50);not null"`      // "genero", "ninez", "discapacidad", "especial", "asistencia", "admin", "sistema"
	Remitente string    `json:"remitente" gorm:"type:varchar(150);not null"` // user email or operator name
	Mensaje   string    `json:"mensaje" gorm:"type:text;not null"`
	CreatedAt time.Time `json:"created_at"`
}
