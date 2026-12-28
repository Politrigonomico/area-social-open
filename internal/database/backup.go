package database

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"area-social-fighiera/internal/config"

	"gorm.io/gorm"
)

const (
	backupDir       = "backups"
	backupRetention = 7 // cantidad de copias diarias a conservar
)

// StartBackupScheduler lanza una goroutine que realiza un backup diario de la
// base SQLite usando VACUUM INTO (seguro bajo WAL, produce una copia consistente).
// Hace una copia al iniciar (si no existe la de hoy) y luego una por día.
// Solo aplica a SQLite; en PostgreSQL el backup se gestiona externamente.
func StartBackupScheduler(db *gorm.DB, cfg *config.Config) {
	if cfg.DBType != "sqlite" {
		return
	}
	go func() {
		for {
			if err := backupSQLite(db); err != nil {
				log.Printf("⚠️  Backup automático falló: %v", err)
			}
			time.Sleep(24 * time.Hour)
		}
	}()
}

// backupSQLite genera backups/area_social-YYYY-MM-DD.db si aún no existe y
// elimina las copias más viejas que la retención configurada.
func backupSQLite(db *gorm.DB) error {
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return fmt.Errorf("no se pudo crear el directorio de backups: %w", err)
	}

	destino := filepath.Join(backupDir, fmt.Sprintf("area_social-%s.db", time.Now().Format("2006-01-02")))
	if _, err := os.Stat(destino); err == nil {
		return nil // la copia de hoy ya existe
	}

	// VACUUM INTO exige que el archivo destino no exista; las barras se normalizan
	// porque SQLite interpreta la ruta como literal SQL.
	ruta := strings.ReplaceAll(destino, "\\", "/")
	if err := db.Exec(fmt.Sprintf("VACUUM INTO '%s'", ruta)).Error; err != nil {
		return fmt.Errorf("VACUUM INTO falló: %w", err)
	}
	log.Printf("💾 Backup diario de la base creado: %s", destino)

	rotarBackups()
	return nil
}

// rotarBackups conserva solo las últimas copias según backupRetention.
func rotarBackups() {
	matches, err := filepath.Glob(filepath.Join(backupDir, "area_social-*.db"))
	if err != nil || len(matches) <= backupRetention {
		return
	}
	sort.Strings(matches) // el nombre lleva fecha ISO: orden lexicográfico = cronológico
	for _, viejo := range matches[:len(matches)-backupRetention] {
		if err := os.Remove(viejo); err == nil {
			log.Printf("🧹 Backup antiguo eliminado: %s", viejo)
		}
	}
}
