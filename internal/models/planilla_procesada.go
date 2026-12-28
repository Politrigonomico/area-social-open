package models

import (
	"time"
)

// PlanillaProcesada tracks already saved/uploaded OCR photos to prevent duplicate processing.
type PlanillaProcesada struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	Hash      string    `json:"hash" gorm:"type:varchar(64);uniqueIndex;not null"`
	Nombre    string    `json:"nombre" gorm:"type:varchar(255)"`
	CreatedAt time.Time `json:"created_at"`
}
