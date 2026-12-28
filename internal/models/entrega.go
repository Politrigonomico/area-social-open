package models

import "time"

// Entrega represents an immutable delivery record.
type Entrega struct {
	ID             uint          `json:"id" form:"id" gorm:"primaryKey"`
	PersonaDNI     string        `json:"persona_dni" form:"persona_dni" gorm:"type:varchar(20);not null;index"`
	Persona        Persona       `json:"persona" gorm:"foreignKey:PersonaDNI;references:DNI"`
	ArticuloID     uint          `json:"articulo_id" form:"articulo_id" gorm:"not null;index"`
	Articulo       Articulo      `json:"articulo" gorm:"foreignKey:ArticuloID"`
	Cantidad       int           `json:"cantidad" form:"cantidad" gorm:"not null"`
	FechaEntrega   time.Time     `json:"fecha_entrega" gorm:"not null;index"`
	Operador       string        `json:"operador" form:"operador" gorm:"type:varchar(100);not null"`
	RetiradoPor    string        `json:"retirado_por" form:"retirado_por" gorm:"type:varchar(200);default:'Titular'"` // "Titular" or Authorised person name
	MontoAbonado   float64       `json:"monto_abonado" form:"monto_abonado" gorm:"type:decimal(10,2);default:0.00"`
	MontoSubsidio  float64       `json:"monto_subsidio" form:"monto_subsidio" gorm:"type:decimal(10,2);default:0.00"`
	AutorizacionID *uint         `json:"autorizacion_id,omitempty" form:"autorizacion_id" gorm:"index"`
	Autorizacion   *Autorizacion `json:"autorizacion,omitempty" gorm:"foreignKey:AutorizacionID"`
}
