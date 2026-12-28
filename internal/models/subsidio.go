package models

import "time"

// Subsidio represents a digital voucher/subsidio issued to a citizen.
type Subsidio struct {
	ID               uint       `json:"id" gorm:"primaryKey"`
	UUID             string     `json:"uuid" gorm:"type:varchar(64);uniqueIndex;not null"`
	NumeroVoucher    uint       `json:"numero_voucher" gorm:"uniqueIndex"`
	Tipo             string     `json:"tipo" gorm:"type:varchar(50);not null;index"` // "GARRAFA", "MEDICAMENTO", or dynamic from inventory
	PersonaDNI       string     `json:"persona_dni" gorm:"type:varchar(20);not null;index"`
	Persona          Persona    `json:"persona" gorm:"foreignKey:PersonaDNI;references:DNI"`
	Monto            float64    `json:"monto" gorm:"type:decimal(10,2);default:0.00"`
	Estado           string     `json:"estado" gorm:"type:varchar(20);default:'EMITIDO';index"` // "EMITIDO", "COBRADO", "ANULADO"
	FechaEmision     time.Time  `json:"fecha_emision" gorm:"not null"`
	FechaCobro       *time.Time `json:"fecha_cobro,omitempty"`
	OperadorEmisor   string     `json:"operador_emisor" gorm:"type:varchar(100);not null"`
	OperadorCobrador *string    `json:"operador_cobrador,omitempty" gorm:"type:varchar(100)"`
	Observaciones    string     `json:"observaciones" gorm:"type:text"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}
