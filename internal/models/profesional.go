package models

import "time"

// Profesional represents a registered professional who can conduct interviews.
// Multiple interviews can reference the same professional.
type Profesional struct {
	ID           uint       `json:"id" gorm:"primaryKey"`
	Nombre       string     `json:"nombre" gorm:"type:varchar(150);not null;index"` // e.g. "Ever Robledo"
	Titulo       string     `json:"titulo" gorm:"type:varchar(100)"`                // e.g. "Lic. en Trabajo Social", "T.S."
	FirmaProfRuta string    `json:"firma_prof_ruta" gorm:"type:varchar(255)"`       // Path to signature PNG
	FirmaProfFecha *time.Time `json:"firma_prof_fecha"`                             // When signature was registered
	Activo       bool       `json:"activo" gorm:"type:boolean;default:true;index"` // Soft-delete via activo=false
	UsuarioID    *uint      `json:"usuario_id" gorm:"index;uniqueIndex;constraint:OnDelete:SET NULL"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}
