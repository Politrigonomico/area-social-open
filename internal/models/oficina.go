package models

import (
	"time"

	"gorm.io/gorm"
)

// Oficina represents a physical work cubicle/office in the commune.
type Oficina struct {
	gorm.Model
	Numero              string    `json:"numero" gorm:"type:varchar(50);not null"` // Ej: "Oficina 1"
	AreaResponsable     string    `json:"area_responsable" gorm:"type:varchar(50);not null"` // GENERO, NINEZ, DISCAPACIDAD, ESPECIAL
	Estado              string    `json:"estado" gorm:"type:varchar(50);not null;default:'LIBRE'"` // LIBRE, OCUPADA
	DniAtendido         string    `json:"dni_atendido" gorm:"type:varchar(50)"`
	NombreAtendido      string    `json:"nombre_atendido" gorm:"type:varchar(200)"`
	UltimaActualizacion time.Time `json:"ultima_actualizacion"`
}
