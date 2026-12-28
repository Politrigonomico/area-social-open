package models

import "time"

// ParentescoLabel returns a human-readable Spanish label for a parentesco constant.
func ParentescoLabel(parentesco string) string {
	switch parentesco {
	case ParentescoJefeHogar:
		return "Jefe de Hogar"
	case ParentescoJefeHogarMadre:
		return "Jefe de Hogar (Madre)"
	case ParentescoJefeHogarPadre:
		return "Jefe de Hogar (Padre)"
	case ParentescoMadre:
		return "Madre"
	case ParentescoPadre:
		return "Padre"
	case ParentescoConyuge:
		return "Cónyuge"
	case ParentescoHijo:
		return "Hijo/a"
	case ParentescoAbuelo:
		return "Abuelo/a"
	case ParentescoOtro:
		return "Otro"
	default:
		return parentesco
	}
}

const (
	ParentescoJefeHogar      = "JEFE_HOGAR"
	ParentescoJefeHogarMadre = "JEFE_HOGAR_MADRE"
	ParentescoJefeHogarPadre = "JEFE_HOGAR_PADRE"
	ParentescoMadre          = "MADRE"
	ParentescoPadre          = "PADRE"
	ParentescoConyuge        = "CONYUGE"
	ParentescoHijo           = "HIJO"
	ParentescoAbuelo         = "ABUELO"
	ParentescoOtro           = "OTRO"
)

type GrupoFamiliar struct {
	ID            uint          `json:"id" gorm:"primaryKey"`
	Direccion     string        `json:"direccion" gorm:"type:varchar(255)"`
	ViviendaTipo  string        `json:"vivienda_tipo" gorm:"type:varchar(50)"`
	Tenencia      string        `json:"tenencia" gorm:"type:varchar(50)"`
	Observaciones string        `json:"observaciones" gorm:"type:text"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
	Integrantes   []Persona     `json:"integrantes" gorm:"foreignKey:GrupoFamiliarID"`
	Historial     []HistorialGF `json:"historial" gorm:"foreignKey:GrupoFamiliarID;constraint:OnDelete:CASCADE;"`
}

type HistorialGF struct {
	ID              uint      `json:"id" gorm:"primaryKey"`
	GrupoFamiliarID uint      `json:"grupo_familiar_id" gorm:"index"`
	Area            string    `json:"area"`
	UsuarioEmail    string    `json:"usuario_email"`
	Accion          string    `json:"accion"`
	Detalle         string    `json:"detalle" gorm:"type:text"`
	CreatedAt       time.Time `json:"created_at"`
}
