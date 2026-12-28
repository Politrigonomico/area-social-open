package models

// PadronElectoral represents a reference voter registration record.
type PadronElectoral struct {
	DNI            string `json:"dni" gorm:"primaryKey;type:varchar(20)"`
	Apellido       string `json:"apellido" gorm:"type:varchar(150)"`
	Nombre         string `json:"nombre" gorm:"type:varchar(150)"`
	NombreCompleto string `json:"nombre_completo" gorm:"type:varchar(300)"`
}

// TableName overrides the table name for PadronElectoral.
func (PadronElectoral) TableName() string {
	return "padron_electoral"
}
