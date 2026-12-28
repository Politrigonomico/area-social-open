package models

import "time"

// Autorizacion represents a third-party pickup authorization.
type Autorizacion struct {
	ID                 uint      `json:"id" form:"id" gorm:"primaryKey"`
	TitularDNI         string    `json:"titular_dni" form:"titular_dni" gorm:"type:varchar(20);not null;index"`
	Titular            Persona   `json:"titular" gorm:"foreignKey:TitularDNI;references:DNI"`
	AutorizadoDNI      string    `json:"autorizado_dni" form:"autorizado_dni" gorm:"type:varchar(20);not null"`
	AutorizadoNombre   string    `json:"autorizado_nombre" form:"autorizado_nombre" gorm:"type:varchar(200);not null"`
	ParentescoRelacion string    `json:"parentesco_relacion" form:"parentesco_relacion" gorm:"type:varchar(100)"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}
