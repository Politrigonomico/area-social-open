package database

import (
	"fmt"
	"time"

	"area-social-fighiera/internal/config"
	"area-social-fighiera/internal/models"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// seedPassword devuelve la contraseña inicial para una cuenta semilla, tomada de
// una variable de entorno; si no está definida, usa el valor por defecto (sólo
// apto para desarrollo). Permite configurar credenciales fuertes en producción.

// Connect builds a database connection (SQLite or PostgreSQL) depending on the configuration.
func Connect(cfg *config.Config) (*gorm.DB, error) {
	var dialector gorm.Dialector

	if cfg.DBType == "sqlite" {
		// Enable WAL mode, busy_timeout (5000ms), and foreign keys via query parameters
		dsn := cfg.DBName + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
		dialector = sqlite.Open(dsn)
	} else {
		dsn := fmt.Sprintf(
			"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s TimeZone=%s",
			cfg.DBHost,
			cfg.DBPort,
			cfg.DBUser,
			cfg.DBPassword,
			cfg.DBName,
			cfg.DBSSLMode,
			cfg.DBTimezone,
		)
		dialector = postgres.Open(dsn)
	}

	db, err := gorm.Open(dialector, &gorm.Config{})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	sqlDB, err := db.DB()
	if err == nil {
		if cfg.DBType == "sqlite" {
			// Limit to 1 open connection to prevent SQLite busy / lock conflicts.
			// Under WAL mode + busy_timeout, serialization via a single connection is extremely stable.
			sqlDB.SetMaxOpenConns(1)
			sqlDB.SetMaxIdleConns(1)
		} else {
			sqlDB.SetMaxOpenConns(25)
			sqlDB.SetMaxIdleConns(5)
		}
		sqlDB.SetConnMaxLifetime(time.Hour)
	}

	return db, nil
}

// Migrate runs GORM AutoMigrate for all domain models.
func Migrate(db *gorm.DB) error {
	// El modelo Usuario migró de identidad por Email a identidad por Username.
	// Si existe una tabla 'usuarios' con el esquema anterior (sin columna username),
	// se descarta antes de migrar para permitir el alta limpia (decisión de reseed).
	// Las filas legacy son irrecuperables bajo el nuevo flujo (sin username/password).
	if db.Migrator().HasTable("usuarios") && !db.Migrator().HasColumn(&models.Usuario{}, "username") {
		if dropErr := db.Migrator().DropTable("usuarios"); dropErr != nil {
			return fmt.Errorf("failed to drop legacy usuarios table: %w", dropErr)
		}
		fmt.Println("♻️  Tabla 'usuarios' legacy descartada para migración al nuevo esquema de identidad.")
	}

	err := db.AutoMigrate(
		&models.ConfigGlobal{},
		&models.PadronElectoral{},
		&models.GrupoFamiliar{},
		&models.HistorialGF{},
		&models.Persona{},
		&models.Articulo{},
		&models.Entrega{},
		&models.Autorizacion{},
		&models.Usuario{},
		&models.PlantillaMensaje{},
		&models.FichaGenero{},
		&models.EntrevistaGenero{},
		&models.FichaNinez{},
		&models.EntrevistaNinez{},
		&models.FichaDiscapacidad{},
		&models.EntrevistaDiscapacidad{},
		&models.FichaEspecial{},
		&models.EntrevistaEspecial{},
		&models.Turno{},
		&models.Oficina{},
		&models.MensajeChat{},
		&models.MensajePrivado{},
		&models.IncidenteError{},
		&models.Citacion{},
		&models.Profesional{},
		&models.AuditoriaImpresion{},
		&models.PlanillaProcesada{},
		&models.DocumentoExpediente{},
		&models.Subsidio{},
	)
	if err != nil {
		return err
	}

	// Índices para las búsquedas con LIKE sobre el Padrón Electoral (autocompletado
	// y sugerencias). Sin ellos cada búsqueda hace un full table scan.
	db.Exec("CREATE INDEX IF NOT EXISTS idx_padron_apellido ON padron_electoral(apellido)")
	db.Exec("CREATE INDEX IF NOT EXISTS idx_padron_nombre ON padron_electoral(nombre)")

	// Manual ALTER TABLE to ensure SQLite table has the new columns if they don't already exist
	if !db.Migrator().HasColumn("personas", "foto_dni") {
		_ = db.Exec("ALTER TABLE personas ADD COLUMN foto_dni TEXT").Error
	}
	if !db.Migrator().HasColumn("personas", "foto_dni_dorso") {
		_ = db.Exec("ALTER TABLE personas ADD COLUMN foto_dni_dorso TEXT").Error
	}
	// No se crean ni restablecen cuentas privilegiadas automáticamente.
	plantillasDefault := []models.PlantillaMensaje{
		{
			Clave:  "RETIRO_BOLSON",
			Nombre: "Retiro de Bolsón de Alimentos",
			Asunto: "Convocatoria para Retiro de Bolsón de Alimentos",
			Cuerpo: "Le comunicamos que ya se encuentra disponible el bolsón de alimentos mensual correspondiente.\nPuede pasar a retirarlo en las oficinas del Área Social en el horario habitual de 8 a 12 hs.\nRecuerde presentarse con su DNI original.",
		},
		{
			Clave:  "ACTUALIZACION_DATOS",
			Nombre: "Actualización obligatoria de Datos",
			Asunto: "Actualización Obligatoria de Datos de Asistencia Social",
			Cuerpo: "Con el fin de mantener actualizada su ficha social y asegurar la continuidad de la asistencia comarcal, le solicitamos que se acerque a la brevedad a nuestras oficinas para verificar sus datos de contacto y nivel de vulnerabilidad.\nPor favor, traiga consigo los comprobantes de ingresos y DNI de todo el grupo familiar.",
		},
	}
	for _, p := range plantillasDefault {
		var count int64
		db.Model(&models.PlantillaMensaje{}).Where("clave = ?", p.Clave).Count(&count)
		if count == 0 {
			if err := db.Create(&p).Error; err != nil {
				return fmt.Errorf("failed to seed plantilla '%s': %w", p.Clave, err)
			}
			fmt.Printf("📝 Plantilla de mensaje sembrada: %s\n", p.Nombre)
		}
	}

	// Seed default Offices (Exactly two physical offices, dynamic allocation)
	db.Where("numero = ?", "Oficina 3").Delete(&models.Oficina{})

	oficinasDefault := []models.Oficina{
		{Numero: "Oficina 1", AreaResponsable: "", Estado: "LIBRE", UltimaActualizacion: time.Now()},
		{Numero: "Oficina 2", AreaResponsable: "", Estado: "LIBRE", UltimaActualizacion: time.Now()},
	}
	for _, of := range oficinasDefault {
		var existing models.Oficina
		err := db.Where("numero = ?", of.Numero).First(&existing).Error
		if err == gorm.ErrRecordNotFound {
			if err := db.Create(&of).Error; err != nil {
				return fmt.Errorf("failed to seed oficina '%s': %w", of.Numero, err)
			}
			fmt.Printf("🏢 Oficina sembrada: %s\n", of.Numero)
		} else if err == nil {
			// Ensure it doesn't have a hardcoded AreaResponsable if it was previously seeded
			if existing.Estado == "LIBRE" && existing.AreaResponsable != "" {
				existing.AreaResponsable = ""
				db.Save(&existing)
			}
		}
	}

	// Seed custom test family groups requested by the user
	var countGomez int64
	db.Model(&models.Persona{}).Where("dni = ?", "88000001").Count(&countGomez)
	if false && countGomez == 0 {
		// 1. Gomez Family (Case files + Enabled for delivery)
		g1 := models.GrupoFamiliar{ViviendaTipo: "Casa", Tenencia: "Propio", Observaciones: "Familia Gómez - Caso de Género Activo"}
		db.Create(&g1)

		p1_1 := models.Persona{
			DNI: "88000001", Nombre: "Juan", Apellido: "Gómez", Direccion: "Rivadavia 123", Activo: true,
			HabilitadoAsistencia: true, MotivoHabilitacion: "Vulnerabilidad extrema", HabilitadoPor: "admin",
			GrupoFamiliarID: &g1.ID, Parentesco: "JEFE_HOGAR_PADRE", NivelInstruccion: "Primario Completo", Ocupacion: "Changarín",
			IngresosFormales: 0, IngresosInformales: 80000,
		}
		p1_2 := models.Persona{
			DNI: "88000002", Nombre: "María", Apellido: "Gómez", Direccion: "Rivadavia 123", Activo: true,
			HabilitadoAsistencia: false, GrupoFamiliarID: &g1.ID, Parentesco: "CONYUGE", NivelInstruccion: "Secundario Incompleto",
			Ocupacion: "Ama de casa", IngresosFormales: 0, IngresosInformales: 0,
		}
		p1_3 := models.Persona{
			DNI: "88000003", Nombre: "Luis", Apellido: "Gómez", Direccion: "Rivadavia 123", Activo: true,
			HabilitadoAsistencia: false, GrupoFamiliarID: &g1.ID, Parentesco: "HIJO", NivelInstruccion: "Primario Incompleto",
			Ocupacion: "Estudiante", IngresosFormales: 0, IngresosInformales: 0,
		}
		db.Create(&p1_1)
		db.Create(&p1_2)
		db.Create(&p1_3)

		// Create a FichaGenero for Juan Gómez
		fg1 := models.FichaGenero{
			PersonaDNI: "88000001", EstadoCaso: "Activo", NivelRiesgo: "Alto", TieneDenuncia: true,
			JuzgadoInterviniente: "Tribunal de Familia Nro 3", NroExpediente: "EXP-7721-2026", MedidasCautelares: "Restricción de acercamiento",
			ObservacionesRiesgo: "Violencia intrafamiliar reportada por vecinos", CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}
		db.Create(&fg1)

		// 2. Perez Family (No case files + Enabled for delivery)
		g2 := models.GrupoFamiliar{ViviendaTipo: "Departamento", Tenencia: "Alquiler", Observaciones: "Familia Pérez - Sin Fichas Especiales"}
		db.Create(&g2)

		p2_1 := models.Persona{
			DNI: "88000011", Nombre: "Raúl", Apellido: "Pérez", Direccion: "Belgrano 456", Activo: true,
			HabilitadoAsistencia: true, MotivoHabilitacion: "Bajos recursos", HabilitadoPor: "admin",
			GrupoFamiliarID: &g2.ID, Parentesco: "JEFE_HOGAR", NivelInstruccion: "Secundario Completo", Ocupacion: "Albañil",
			IngresosFormales: 50000, IngresosInformales: 70000,
		}
		p2_2 := models.Persona{
			DNI: "88000012", Nombre: "Ana", Apellido: "Pérez", Direccion: "Belgrano 456", Activo: true,
			HabilitadoAsistencia: false, GrupoFamiliarID: &g2.ID, Parentesco: "CONYUGE", NivelInstruccion: "Secundario Completo",
			Ocupacion: "Costurera", IngresosFormales: 0, IngresosInformales: 30000,
		}
		db.Create(&p2_1)
		db.Create(&p2_2)

		// 3. Rodriguez Family (Case files + NOT enabled for delivery)
		g3 := models.GrupoFamiliar{ViviendaTipo: "Casa", Tenencia: "Propio", Observaciones: "Familia Rodríguez - Con Ficha de Discapacidad"}
		db.Create(&g3)

		p3_1 := models.Persona{
			DNI: "88000021", Nombre: "Carlos", Apellido: "Rodríguez", Direccion: "Moreno 789", Activo: true,
			HabilitadoAsistencia: false, GrupoFamiliarID: &g3.ID, Parentesco: "JEFE_HOGAR_PADRE", NivelInstruccion: "Secundario Completo",
			Ocupacion: "Jubilado", IngresosFormales: 120000, IngresosInformales: 0,
		}
		p3_2 := models.Persona{
			DNI: "88000022", Nombre: "Silvia", Apellido: "Rodríguez", Direccion: "Moreno 789", Activo: true,
			HabilitadoAsistencia: false, GrupoFamiliarID: &g3.ID, Parentesco: "CONYUGE", NivelInstruccion: "Secundario Completo",
			Ocupacion: "Jubilada", IngresosFormales: 110000, IngresosInformales: 0,
		}
		db.Create(&p3_1)
		db.Create(&p3_2)

		// Create FichaDiscapacidad for Carlos Rodríguez
		fd3 := models.FichaDiscapacidad{
			PersonaDNI: "88000021", EstadoCaso: "Activo", TieneCUD: true, NroCUD: "CUD-99887766", VencimientoCUD: "2030-12-31",
			TipoDiscapacidad: "Motriz", Pension: "Nacional", ObservacionesDiscapacidad: "Movilidad reducida por secuelas de ACV",
			CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}
		db.Create(&fd3)

		// 4. Martinez Family (Normal, No case files, NOT enabled for delivery due to good income)
		g4 := models.GrupoFamiliar{ViviendaTipo: "Casa", Tenencia: "Propio", Observaciones: "Familia Martínez - Buenos ingresos"}
		db.Create(&g4)

		p4_1 := models.Persona{
			DNI: "88000031", Nombre: "Pedro", Apellido: "Martínez", Direccion: "San Martín 999", Activo: true,
			HabilitadoAsistencia: false, MotivoHabilitacion: "No requiere (buenos ingresos)", HabilitadoPor: "admin",
			GrupoFamiliarID: &g4.ID, Parentesco: "JEFE_HOGAR_PADRE", NivelInstruccion: "Terciario/Universitario Completo", Ocupacion: "Ingeniero",
			IngresosFormales: 950000, IngresosInformales: 200000, CalidadPersona: "NO_REQUIERE",
		}
		p4_2 := models.Persona{
			DNI: "88000032", Nombre: "Laura", Apellido: "Martínez", Direccion: "San Martín 999", Activo: true,
			HabilitadoAsistencia: false, GrupoFamiliarID: &g4.ID, Parentesco: "CONYUGE", NivelInstruccion: "Terciario/Universitario Completo",
			Ocupacion: "Docente", IngresosFormales: 650000, IngresosInformales: 0, CalidadPersona: "NO_REQUIERE",
		}
		db.Create(&p4_1)
		db.Create(&p4_2)

		fmt.Println("🌱 Grupos Familiares de Prueba Sembrados con Éxito")
	}

	// Seed test user DNI 99999999 if not present
	var countTest int64
	db.Model(&models.Persona{}).Where("dni = ?", "99999999").Count(&countTest)
	if countTest == 0 {
		// Create test group family
		gfTest := models.GrupoFamiliar{
			ViviendaTipo:  "Casa",
			Tenencia:      "Propio",
			Observaciones: "Grupo Familiar del Sujeto de Prueba Comunal",
		}
		db.Create(&gfTest)

		// Create test persona
		pTest := models.Persona{
			DNI:                  "99999999",
			Nombre:               "Sujeto",
			Apellido:             "De Prueba",
			Telefono:             "3400-999999",
			Direccion:            "Calle de Pruebas 999",
			Estado:               models.EstadoCompleto,
			CalidadPersona:       models.CalidadSituacionMedia,
			Activo:               true,
			HabilitadoAsistencia: true,
			MotivoHabilitacion:   "Sujeto de prueba para evaluación de módulos del sistema",
			HabilitadoPor:        "ADMIN",
			GrupoFamiliarID:      &gfTest.ID,
			Parentesco:           "JEFE_HOGAR",
			NivelInstruccion:     "Secundario Completo",
			Ocupacion:            "Ninguna (Entorno de Test)",
		}
		db.Create(&pTest)

		// Create test familiar
		pFamiliar := models.Persona{
			DNI:                  "99999998",
			Nombre:               "Familiar",
			Apellido:             "De Prueba",
			Telefono:             "3400-999999",
			Direccion:            "Calle de Pruebas 999",
			Estado:               models.EstadoCompleto,
			CalidadPersona:       models.CalidadSituacionMedia,
			Activo:               true,
			HabilitadoAsistencia: false,
			GrupoFamiliarID:      &gfTest.ID,
			Parentesco:           "CONYUGE",
			NivelInstruccion:     "Secundario Completo",
			Ocupacion:            "Ninguna (Entorno de Test)",
		}
		db.Create(&pFamiliar)

		// Create case files for all 4 technical areas
		fg := models.FichaGenero{
			PersonaDNI:           "99999999",
			EstadoCaso:           "Activo",
			NivelRiesgo:          "Medio",
			TieneDenuncia:        true,
			JuzgadoInterviniente: "Juzgado de Test",
			NroExpediente:        "EXP-TEST-999",
			MedidasCautelares:    "Ninguna",
			ObservacionesRiesgo:  "Abordaje de prueba en el sistema social",
		}
		db.Create(&fg)

		fn := models.FichaNinez{
			PersonaDNI:             "99999999",
			EstadoCaso:             "Activo",
			Escolaridad:            "Primaria",
			InstitucionEducativa:   "Escuela Local",
			TieneMedidaExcepcional: false,
			OrganoAdministrativo:   "Dirección de Niñez Fighiera",
			ObservacionesNinez:     "Caso de prueba para el módulo de niñez",
		}
		db.Create(&fn)

		fd := models.FichaDiscapacidad{
			PersonaDNI:                "99999999",
			EstadoCaso:                "Activo",
			TieneCUD:                  true,
			NroCUD:                    "CUD-TEST-999",
			VencimientoCUD:            "2030-12-31",
			TipoDiscapacidad:          "Cognitiva/Intelectual",
			Pension:                   "Nacional",
			ObservacionesDiscapacidad: "Caso de prueba para el módulo de discapacidad",
		}
		db.Create(&fd)

		fe := models.FichaEspecial{
			PersonaDNI:            "99999999",
			EstadoCaso:            "Activo",
			TipoProblematica:      "Vulnerabilidad socioeconómica compleja",
			AbordajePropuesto:     "Seguimiento periódico y ayuda alimentaria",
			AyudaAsignada:         "Asistencia Social Crítica",
			ObservacionesEspecial: "Caso especial de prueba",
		}
		db.Create(&fe)

		// Create default test interviews in each area
		now := time.Now()
		db.Create(&models.EntrevistaGenero{
			PersonaDNI:   "99999999",
			Fecha:        now.AddDate(0, 0, -2),
			Relato:       "Entrevista de prueba para el módulo de Género. El sistema registra correctamente el relato técnico.",
			Intervencion: "Se asesora y coordina contención psicológica.",
			Profesional:  "Operador de Prueba",
		})
		db.Create(&models.EntrevistaNinez{
			PersonaDNI:   "99999999",
			Fecha:        now.AddDate(0, 0, -3),
			Relato:       "Entrevista de prueba para el módulo de Niñez y Adolescencia. Se realiza el seguimiento escolar de los menores.",
			Intervencion: "Se tramita beca de transporte escolar.",
			Profesional:  "Operador de Prueba",
		})
		db.Create(&models.EntrevistaDiscapacidad{
			PersonaDNI:   "99999999",
			Fecha:        now.AddDate(0, 0, -4),
			Relato:       "Entrevista de prueba para el módulo de Discapacidad. Se constata la vigencia del CUD.",
			Intervencion: "Se facilita la gestión de pases de transporte gratuito.",
			Profesional:  "Operador de Prueba",
		})
		db.Create(&models.EntrevistaEspecial{
			PersonaDNI:   "99999999",
			Fecha:        now.AddDate(0, 0, -5),
			Relato:       "Entrevista de prueba para el módulo de Casos Especiales. Abordaje interdisciplinario por subsidio habitacional.",
			Intervencion: "Se eleva informe a la Dirección de Vivienda.",
			Profesional:  "Operador de Prueba",
		})

		// Create a test inventory item and a test delivery if there are none
		var countArt int64
		db.Model(&models.Articulo{}).Count(&countArt)
		var artID uint
		if countArt == 0 {
			art := models.Articulo{
				Nombre:        "Bolsón Alimentario (Prueba)",
				Categoria:     "Alimentos",
				StockActual:   100,
				MontoAbonado:  0,
				MontoSubsidio: 0,
			}
			db.Create(&art)
			artID = art.ID
		} else {
			var firstArt models.Articulo
			db.First(&firstArt)
			artID = firstArt.ID
		}

		db.Create(&models.Entrega{
			PersonaDNI:   "99999999",
			ArticuloID:   artID,
			Cantidad:     1,
			FechaEntrega: now.AddDate(0, 0, -1),
			Operador:     "Operador de Prueba",
			RetiradoPor:  "Titular",
		})

		fmt.Println("🌱 Sujeto de Prueba Comunal (DNI 99999999) Creado con Éxito")
	}

	return nil
}
