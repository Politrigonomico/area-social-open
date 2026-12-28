package models

import (
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Roles del sistema (esquema unificado).
//   - ADMIN:    Dirección General. Acceso irrestricto a todo el sistema.
//   - OPERADOR: Personal del Área Social. Acceso restringido a sus áreas asignadas.
const (
	RolAdmin    = "ADMIN"
	RolOperador = "OPERADOR"
)

// Áreas asignables a un usuario.
const (
	AreaGenero       = "GENERO"
	AreaNinez        = "NINEZ"
	AreaDiscapacidad = "DISCAPACIDAD"
	AreaAsistencia   = "ASISTENCIA"
	AreaEspecial     = "ESPECIAL"
)

// Usuario representa a un operador/profesional registrado en el sistema.
// El alta es autónoma (auto-registro) pero el usuario permanece inactivo
// (Aprobado=false) hasta que la Dirección General lo habilita.
type Usuario struct {
	ID           uint   `json:"id" gorm:"primaryKey"`
	Username     string `json:"username" gorm:"type:varchar(50);uniqueIndex;not null"`
	Password     string `json:"-" gorm:"not null"` // Hash Bcrypt
	Nombre       string `json:"nombre" gorm:"type:varchar(100);not null"`
	Apellido     string `json:"apellido" gorm:"type:varchar(100);not null"`
	DNI          string `json:"dni" gorm:"type:varchar(20);uniqueIndex;not null"`
	Email        string `json:"email" gorm:"type:varchar(150)"`
	AreaAsignada string `json:"area_asignada" gorm:"type:varchar(50);not null"` // GENERO, NINEZ, DISCAPACIDAD, ASISTENCIA, ESPECIAL (separadas por coma si son varias)
	Rol          string `json:"rol" gorm:"type:varchar(30);not null"`           // ADMIN, OPERADOR
	Aprobado          bool   `json:"aprobado" gorm:"default:false"`                  // Bloquea el login si es false
	Activo            bool   `json:"activo" gorm:"default:true"`
	EsProfesional     bool         `json:"es_profesional" gorm:"default:false"`
	TituloProfesional string       `json:"titulo_profesional" gorm:"type:varchar(100)"`
	Profesional       *Profesional `json:"profesional,omitempty" gorm:"foreignKey:UsuarioID"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SetPassword hashea y actualiza la contraseña del usuario.
func (u *Usuario) SetPassword(password string) error {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	u.Password = string(bytes)
	return nil
}

// CheckPassword compara una contraseña en texto plano con el hash almacenado.
func (u *Usuario) CheckPassword(password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(password)) == nil
}

// NombreCompleto retorna "Nombre Apellido" para mostrar en vistas y documentos.
func (u Usuario) NombreCompleto() string {
	return strings.TrimSpace(u.Nombre + " " + u.Apellido)
}

// EsAdmin indica si el usuario tiene rol de Dirección General.
func (u Usuario) EsAdmin() bool { return u.Rol == RolAdmin }

// TieneArea verifica si el usuario tiene el área indicada (soporta comas).
func (u Usuario) TieneArea(area string) bool {
	areas := strings.Split(u.AreaAsignada, ",")
	for _, a := range areas {
		if strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(area)) {
			return true
		}
	}
	return false
}

// Areas devuelve la lista de áreas asignadas, normalizadas en MAYÚSCULAS y sin
// espacios ni entradas vacías.
func (u Usuario) Areas() []string {
	var out []string
	for _, a := range strings.Split(u.AreaAsignada, ",") {
		a = strings.ToUpper(strings.TrimSpace(a))
		if a != "" {
			out = append(out, a)
		}
	}
	return out
}

// PuedeAsistencia habilita el acceso al módulo de Asistencia Directa / Mercadería.
// Lo tienen ADMIN y cualquier usuario cuya área asignada sea ASISTENCIA.
func (u Usuario) PuedeAsistencia() bool {
	return u.Rol == RolAdmin || u.TieneArea(AreaAsistencia)
}

// PuedeGestionarFamilia indica si el usuario puede editar estructuras de grupo familiar.
// Cualquier usuario autenticado y válido del sistema puede hacerlo.
func (u Usuario) PuedeGestionarFamilia() bool {
	return u.Rol == RolAdmin || u.Rol == RolOperador
}

// PuedeFirmar indica si el usuario pertenece a algún área técnica de intervención
// o si es administrador, lo cual lo habilita a poseer firma y título profesional.
func (u Usuario) PuedeFirmar() bool {
	return u.Rol == RolAdmin || u.TieneArea(AreaGenero) || u.TieneArea(AreaNinez) || u.TieneArea(AreaDiscapacidad) || u.TieneArea(AreaEspecial)
}
