// Package config carga la configuración del servicio desde variables de entorno.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr        string
	DatabaseURL string
	// Orígenes permitidos por CORS (el frontend).
	CORSOrigins []string
	// URL base del frontend usada para construir los enlaces de los correos (con «#» si usa router hash).
	URLFrontend string

	SesionInactividad time.Duration
	MaxJSONBytes      int64
	MaxArchivoBytes   int64

	// Notificaciones.
	NotificacionesSimuladas bool // expone la bandeja simulada (solo desarrollo)
	SMTPHost                string
	SMTPPort                string
	SMTPUsuario             string
	SMTPContrasena          string
	SMTPRemitente           string

	// Cuenta administradora inicial (se crea solo si no existe ningún usuario).
	AdminCorreo     string
	AdminContrasena string
	AdminNombre     string
	AdminTelefono   string
	// Crea las cuentas de demostración del prototipo (solo desarrollo).
	SembrarDemo bool

	Produccion bool
}

func env(clave, porDefecto string) string {
	if v := strings.TrimSpace(os.Getenv(clave)); v != "" {
		return v
	}
	return porDefecto
}

func envBool(clave string, porDefecto bool) bool {
	v, err := strconv.ParseBool(env(clave, ""))
	if err != nil {
		return porDefecto
	}
	return v
}

func envInt(clave string, porDefecto int) int {
	v, err := strconv.Atoi(env(clave, ""))
	if err != nil {
		return porDefecto
	}
	return v
}

func Cargar() (*Config, error) {
	c := &Config{
		Addr:                    env("ADDR", ":8080"),
		DatabaseURL:             env("DATABASE_URL", ""),
		URLFrontend:             strings.TrimRight(env("URL_FRONTEND", "http://localhost:5173/#"), "/"),
		SesionInactividad:       time.Duration(envInt("SESION_INACTIVIDAD_MIN", 15)) * time.Minute,
		MaxJSONBytes:            int64(envInt("MAX_JSON_MB", 64)) << 20,
		MaxArchivoBytes:         int64(envInt("LIMITE_ARCHIVO_MB", 25)) << 20,
		NotificacionesSimuladas: envBool("NOTIFICACIONES_SIMULADAS", false),
		SMTPHost:                env("SMTP_HOST", ""),
		SMTPPort:                env("SMTP_PORT", "587"),
		SMTPUsuario:             env("SMTP_USUARIO", ""),
		SMTPContrasena:          env("SMTP_CONTRASENA", ""),
		SMTPRemitente:           env("SMTP_REMITENTE", "no-responder@skinlaser.cl"),
		AdminCorreo:             env("ADMIN_CORREO", ""),
		AdminContrasena:         env("ADMIN_CONTRASENA", ""),
		AdminNombre:             env("ADMIN_NOMBRE", "Administrador"),
		AdminTelefono:           env("ADMIN_TELEFONO", "+56900000000"),
		SembrarDemo:             envBool("SEMBRAR_DEMO", false),
		Produccion:              env("ENTORNO", "desarrollo") == "produccion",
	}
	for _, o := range strings.Split(env("CORS_ORIGENES", "http://localhost:5173"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			c.CORSOrigins = append(c.CORSOrigins, o)
		}
	}
	if c.DatabaseURL == "" {
		return nil, fmt.Errorf("falta DATABASE_URL (p. ej. postgres://usuario:clave@localhost:5432/centraliza?sslmode=disable)")
	}
	if c.Produccion && (c.SembrarDemo || c.NotificacionesSimuladas) {
		return nil, fmt.Errorf("SEMBRAR_DEMO y NOTIFICACIONES_SIMULADAS no se permiten con ENTORNO=produccion")
	}
	return c, nil
}
