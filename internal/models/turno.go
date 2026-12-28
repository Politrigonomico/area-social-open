package models

import (
	"gorm.io/gorm"
)

// Turno represents a referral/appointment from Mercadería to other technical areas.
type Turno struct {
	gorm.Model
	DniBeneficiario    string `json:"dni_beneficiario" gorm:"type:varchar(50);not null"`
	NombreBeneficiario string `json:"nombre_beneficiario" gorm:"type:varchar(200);not null"`
	AreaDestino        string `json:"area_destino" gorm:"type:varchar(50);not null"` // GENERO, NINEZ, DISCAPACIDAD, ESPECIAL
	Motivo             string `json:"motivo" gorm:"type:text;not null"`             // El porqué del turno (mensaje interno)
	FechaHora          string `json:"fecha_hora" gorm:"type:varchar(100);not null"`
	Estado             string `json:"estado" gorm:"type:varchar(50);not null;default:'PENDIENTE'"` // PENDIENTE, ATENDIDO
	CreadoPor          string `json:"creado_por" gorm:"type:varchar(100);not null"` // Área emisora
}
