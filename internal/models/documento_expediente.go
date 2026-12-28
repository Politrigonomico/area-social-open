package models

import (
	"time"
)

// DocumentoExpediente representa un archivo adjunto al expediente de un ciudadano.
type DocumentoExpediente struct {
	ID           uint      `json:"id" gorm:"primaryKey;autoIncrement"`
	PersonaDNI   string    `json:"persona_dni" gorm:"type:varchar(20);not null;index"`
	Persona      Persona   `json:"-" gorm:"foreignKey:PersonaDNI;references:DNI;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	Nombre       string    `json:"nombre" gorm:"type:varchar(255);not null"`
	OriginalName string    `json:"original_name" gorm:"type:varchar(255);not null"`
	Ruta         string    `json:"ruta" gorm:"type:varchar(255);not null"`
	// Area registra el gabinete técnico desde el que se cargó el documento
	// (GENERO, NINEZ, DISCAPACIDAD, ESPECIAL, ASISTENCIA). Habilita el
	// aislamiento por área (Ley 25.326): un operador sólo ve los documentos
	// de las áreas que tiene asignadas. Vacío = documento legado (visible a todos).
	Area         string    `json:"area" gorm:"type:varchar(50);index"`
	MimeType     string    `json:"mime_type" gorm:"type:varchar(100)"`
	TamanoOrig   int64     `json:"tamano_orig"`
	TamanoComp   int64     `json:"tamano_comp"`
	Operador     string    `json:"operador" gorm:"type:varchar(150)"`
	CreatedAt    time.Time `json:"created_at"`
}
