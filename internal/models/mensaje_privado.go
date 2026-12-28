package models

import (
	"time"
)

// MensajePrivado represents a direct message between system users.
type MensajePrivado struct {
	ID             uint      `json:"id" gorm:"primaryKey"`
	RemitenteID    uint      `json:"remitente_id" gorm:"not null;index"`
	Remitente      Usuario   `json:"-" gorm:"foreignKey:RemitenteID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE"`
	DestinatarioID uint      `json:"destinatario_id" gorm:"not null;index"`
	Destinatario   Usuario   `json:"-" gorm:"foreignKey:DestinatarioID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE"`
	Mensaje        string    `json:"mensaje" gorm:"type:text;not null"`
	Leido          bool      `json:"leido" gorm:"default:false;index"`
	CreatedAt      time.Time `json:"created_at"`
}
