package models

import "time"

// ConfigGlobal almacena ajustes globales persistentes del sistema
type ConfigGlobal struct {
	Clave     string    `gorm:"primaryKey;type:varchar(100)"`
	Valor     string    `gorm:"type:text"`
	UpdatedAt time.Time
}

// TableName define el nombre de la tabla
func (ConfigGlobal) TableName() string {
	return "config_global"
}
