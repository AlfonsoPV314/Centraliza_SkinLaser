// Package notificaciones implementa el MS Notificaciones: gateway de correos y alertas.
// Punto de variación LPS: canales SMS y WhatsApp (requieren un proveedor externo); el correo va por SMTP.
package notificaciones

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/smtp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/skinlaser/centraliza/internal/config"
	"github.com/skinlaser/centraliza/internal/db"
	"github.com/skinlaser/centraliza/internal/httpx"
	"net/http"
)

type Mensaje struct {
	ID       string  `json:"id"`
	Canal    string  `json:"canal"` // correo | sms | whatsapp
	Destino  string  `json:"destino"`
	Asunto   string  `json:"asunto"`
	Cuerpo   string  `json:"cuerpo"`
	Enlace   *string `json:"enlace,omitempty"`
	Codigo   *string `json:"codigo,omitempty"`
	CreadoEn string  `json:"creadoEn"`
	Leido    bool    `json:"leido"`
}

// Proveedor envía un mensaje por un canal concreto.
type Proveedor interface {
	Enviar(ctx context.Context, m Mensaje) error
}

type Servicio struct {
	pool        *pgxpool.Pool
	cfg         *config.Config
	proveedores map[string]Proveedor
}

func Nuevo(pool *pgxpool.Pool, cfg *config.Config) *Servicio {
	s := &Servicio{pool: pool, cfg: cfg, proveedores: map[string]Proveedor{}}
	if cfg.SMTPHost != "" {
		s.proveedores["correo"] = &smtpProveedor{cfg}
	}
	return s
}

// RegistrarProveedor permite conectar SMS/WhatsApp (p. ej. Twilio) sin tocar el resto del sistema.
func (s *Servicio) RegistrarProveedor(canal string, p Proveedor) { s.proveedores[canal] = p }

// Enviar entrega el mensaje. En modo simulado queda además en la bandeja local (solo desarrollo);
// fuera de ese modo no se guarda nada: los enlaces y códigos son secretos.
func (s *Servicio) Enviar(ctx context.Context, m Mensaje) error {
	if strings.ContainsAny(m.Destino, "\r\n") || strings.ContainsAny(m.Asunto, "\r\n") {
		return errors.New("destino o asunto con saltos de línea")
	}
	m.ID = httpx.IDAleatorio("m-", 12)
	if s.cfg.NotificacionesSimuladas {
		_, err := s.pool.Exec(ctx, `INSERT INTO mensajes (id, canal, destino, asunto, cuerpo, enlace, codigo)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, m.ID, m.Canal, m.Destino, m.Asunto, m.Cuerpo, m.Enlace, m.Codigo)
		return err
	}
	p, ok := s.proveedores[m.Canal]
	if !ok {
		slog.Warn("canal de notificación sin proveedor configurado: el mensaje no se envió", "canal", m.Canal)
		return nil
	}
	return p.Enviar(ctx, m)
}

// EnviarAsync envía sin bloquear la respuesta HTTP (evita revelar por tiempos si una cuenta existe).
func (s *Servicio) EnviarAsync(m Mensaje) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.Enviar(ctx, m); err != nil {
			slog.Error("falló el envío de una notificación", "canal", m.Canal, "error", err)
		}
	}()
}

type smtpProveedor struct{ cfg *config.Config }

func (p *smtpProveedor) Enviar(_ context.Context, m Mensaje) error {
	cuerpo := m.Cuerpo
	if m.Enlace != nil {
		cuerpo += "\r\n\r\n" + *m.Enlace
	}
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n",
		p.cfg.SMTPRemitente, m.Destino, mime.QEncoding.Encode("utf-8", m.Asunto), cuerpo)
	var auth smtp.Auth
	if p.cfg.SMTPUsuario != "" {
		auth = smtp.PlainAuth("", p.cfg.SMTPUsuario, p.cfg.SMTPContrasena, p.cfg.SMTPHost)
	}
	return smtp.SendMail(p.cfg.SMTPHost+":"+p.cfg.SMTPPort, auth, p.cfg.SMTPRemitente, []string{m.Destino}, []byte(msg))
}

// ───────── Bandeja simulada (no existe en producción) ─────────

func (s *Servicio) ListarSimulados(ctx context.Context) ([]Mensaje, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, canal, destino, asunto, cuerpo, enlace, codigo, creado_en, leido
		FROM mensajes ORDER BY creado_en DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Mensaje{}
	for rows.Next() {
		var m Mensaje
		var ts time.Time
		if err := rows.Scan(&m.ID, &m.Canal, &m.Destino, &m.Asunto, &m.Cuerpo, &m.Enlace, &m.Codigo, &ts, &m.Leido); err != nil {
			return nil, err
		}
		m.CreadoEn = db.ISO(ts)
		out = append(out, m)
	}
	return out, rows.Err()
}

// Rutas expone la bandeja simulada solo si NOTIFICACIONES_SIMULADAS está activo.
// El envío entre servicios (POST /notificaciones/v1/mensajes del contrato) es interno: no se expone por HTTP,
// porque cualquier usuario autenticado podría usarlo para enviar mensajes arbitrarios.
func (s *Servicio) Rutas(mux *http.ServeMux, auth func(http.Handler) http.Handler) {
	if !s.cfg.NotificacionesSimuladas {
		return
	}
	mux.Handle("GET /notificaciones/v1/mensajes-simulados", auth(httpx.Handler(func(w http.ResponseWriter, r *http.Request) error {
		l, err := s.ListarSimulados(r.Context())
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, l)
	})))
	mux.Handle("POST /notificaciones/v1/mensajes-simulados/leidos", auth(httpx.Handler(func(w http.ResponseWriter, r *http.Request) error {
		if _, err := s.pool.Exec(r.Context(), `UPDATE mensajes SET leido = true WHERE NOT leido`); err != nil {
			return err
		}
		return httpx.SinContenido(w)
	})))
}
