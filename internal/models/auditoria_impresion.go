package models

import "time"

// AuditoriaImpresion registra cada extracción (impresión/descarga) de un informe
// técnico confidencial, a fin de garantizar la trazabilidad probatoria exigida por
// la Ley 25.326 (Protección de Datos Personales) y dotar de validez procesal a los
// documentos presentados ante requisitorias judiciales.
//
// Cada registro es inmutable: constituye una constancia de quién extrajo qué
// información, cuándo y con qué finalidad declarada (Destino).
type AuditoriaImpresion struct {
	ID uint `json:"id" gorm:"primaryKey"`

	// Identidad del operador que ejecutó la extracción (tomada de la sesión activa)
	OperadorEmail  string `json:"operador_email" gorm:"type:varchar(150);index;not null"`
	OperadorNombre string `json:"operador_nombre" gorm:"type:varchar(150)"`
	OperadorRol    string `json:"operador_rol" gorm:"type:varchar(50)"`

	// Datos del informe extraído
	PersonaDNI  string `json:"persona_dni" gorm:"type:varchar(20);index"`
	AreaInforme string `json:"area_informe" gorm:"type:varchar(50);index"` // genero, ninez, discapacidad, especial
	InformeID   uint   `json:"informe_id" gorm:"index"`

	// Finalidad declarada de la extracción
	Destino string `json:"destino" gorm:"type:varchar(100);default:'Consulta Interna'"` // "Oficio Judicial" | "Consulta Interna"

	// TokenVerificacion: hash SHA-256 único que sella esta extracción. Se imprime en
	// el pie del documento para permitir el cotejo posterior de autenticidad.
	TokenVerificacion string `json:"token_verificacion" gorm:"type:varchar(64);uniqueIndex"`

	// Metadatos de origen
	IPOrigen       string    `json:"ip_origen" gorm:"type:varchar(64)"`
	FechaImpresion time.Time `json:"fecha_impresion" gorm:"index"`
	CreatedAt      time.Time `json:"created_at"`
}
