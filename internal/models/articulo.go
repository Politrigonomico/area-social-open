package models

import "time"

// Articulo represents an item in stock (e.g., food packages, blankets, gas cylinders).
type Articulo struct {
	ID          uint      `json:"id" form:"id" gorm:"primaryKey"`
	Nombre      string    `json:"nombre" form:"nombre" gorm:"type:varchar(150);not null"`
	Categoria   string    `json:"categoria" form:"categoria" gorm:"type:varchar(100);not null"`
	StockActual   int       `json:"stock_actual" form:"stock_actual" gorm:"not null;default:0"`
	MontoAbonado  float64   `json:"monto_abonado" form:"monto_abonado" gorm:"type:decimal(10,2);default:0.00"`
	MontoSubsidio float64   `json:"monto_subsidio" form:"monto_subsidio" gorm:"type:decimal(10,2);default:0.00"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}
