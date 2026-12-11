// Package auditoria implementa el MS Auditoría: trazabilidad central de eventos.
package auditoria

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/skinlaser/centraliza/internal/db"
	"github.com/skinlaser/centraliza/internal/httpx"
	"github.com/skinlaser/centraliza/internal/principal"
)

var tiposValidos = map[string]bool{
	"ingreso": true, "usuario": true, "importacion": true, "deshacer": true,
	"datos": true, "reporte": true, "configuracion": true,
}

type Evento struct {
	ID        string  `json:"id"`
	Tipo      string  `json:"tipo"`
	Accion    string  `json:"accion"`
	Detalle   *string `json:"detalle,omitempty"`
	UsuarioID *string `json:"usuarioId"`
	Usuario   string  `json:"usuario"`
	CreadoEn  string  `json:"creadoEn"`
}

type Pagina struct {
	Items     []Evento `json:"items"`
	Total     int      `json:"total"`
	Pagina    int      `json:"pagina"`
	PorPagina int      `json:"porPagina"`
}

type Servicio struct{ pool *pgxpool.Pool }

func Nuevo(pool *pgxpool.Pool) *Servicio { return &Servicio{pool} }

// Actor es quien ejecuta la acción; nil significa «Sistema».
type Actor struct{ ID, Nombre string }

func ActorDe(p principal.Principal) *Actor { return &Actor{p.ID, p.NombreUsuario} }

// Registrar guarda un evento. La auditoría nunca debe impedir la acción principal:
// si falla, se registra en el log y se sigue.
func (s *Servicio) Registrar(ctx context.Context, a *Actor, tipo, accion, detalle string) {
	// El contexto de la petición puede haberse cancelado ya; el evento igual debe quedar guardado.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var uid *string
	nombre := "Sistema"
	if a != nil {
		uid, nombre = &a.ID, a.Nombre
	}
	var det *string
	if detalle != "" {
		det = &detalle
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO auditoria (id, tipo, accion, detalle, usuario_id, usuario) VALUES ($1,$2,$3,$4,$5,$6)`,
		httpx.IDAleatorio("ev-", 12), tipo, accion, det, uid, nombre)
	if err != nil {
		slog.Error("no se pudo registrar el evento de auditoría", "accion", accion, "error", err)
	}
}

func (s *Servicio) Listar(ctx context.Context, tipo string, pagina, porPagina int) (*Pagina, error) {
	filtro := "$1::text IS NULL OR tipo = $1"
	var t *string
	if tipo != "" {
		t = &tipo
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM auditoria WHERE `+filtro, t).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id, tipo, accion, detalle, usuario_id, usuario, creado_en
		FROM auditoria WHERE `+filtro+` ORDER BY creado_en DESC, id DESC LIMIT $2 OFFSET $3`,
		t, porPagina, (pagina-1)*porPagina)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Evento{}
	for rows.Next() {
		var e Evento
		var ts time.Time
		if err := rows.Scan(&e.ID, &e.Tipo, &e.Accion, &e.Detalle, &e.UsuarioID, &e.Usuario, &ts); err != nil {
			return nil, err
		}
		e.CreadoEn = db.ISO(ts)
		items = append(items, e)
	}
	return &Pagina{Items: items, Total: total, Pagina: pagina, PorPagina: porPagina}, rows.Err()
}

// Rutas registra GET /auditoria/v1/eventos (solo administradores).
func (s *Servicio) Rutas(mux *http.ServeMux, auth func(http.Handler) http.Handler) {
	mux.Handle("GET /auditoria/v1/eventos", auth(httpx.Handler(func(w http.ResponseWriter, r *http.Request) error {
		if _, err := principal.ExigirAdmin(r.Context()); err != nil {
			return err
		}
		tipo := r.URL.Query().Get("tipo")
		if tipo != "" && !tiposValidos[tipo] {
			tipo = "\x00" // tipo desconocido: no coincide con nada
		}
		pagina, porPagina := httpx.Pagina(r)
		p, err := s.Listar(r.Context(), tipo, pagina, porPagina)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, p)
	})))
}
