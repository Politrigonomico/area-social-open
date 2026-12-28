package models

import (
	"time"
)

// IncidenteError represents a persistent error trace captured by the system.
type IncidenteError struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	Nombre    string    `json:"nombre" gorm:"type:varchar(100);not null"` // "Error 1", "Error 2", etc.
	Mensaje   string    `json:"mensaje" gorm:"type:text;not null"`         // Error message
	Detalle   string    `json:"detalle" gorm:"type:text;not null"`         // JSON array of devlogger.LogSequenceItem
	CreatedAt time.Time `json:"created_at"`
}
