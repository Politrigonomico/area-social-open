package models

import "time"

// PlantillaMensaje represents a reusable notification message template stored in the database.
type PlantillaMensaje struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Clave     string    `gorm:"uniqueIndex;not null;size:100" json:"clave"`   // e.g. "RETIRO_BOLSON"
	Nombre    string    `gorm:"not null;size:200" json:"nombre"`              // Human-readable name for the dropdown
	Asunto    string    `gorm:"not null;size:500" json:"asunto"`              // Email subject line
	Cuerpo    string    `gorm:"not null;type:text" json:"cuerpo"`             // Plain-text body (used for preview & WhatsApp)
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
