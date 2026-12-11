// Package plantillas implementa el MS Plantillas de Reporte: crear, versionar y almacenar plantillas.
package plantillas

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/skinlaser/centraliza/internal/apperr"
	"github.com/skinlaser/centraliza/internal/db"
	"github.com/skinlaser/centraliza/internal/domain"
	"github.com/skinlaser/centraliza/internal/httpx"
	"github.com/skinlaser/centraliza/internal/principal"
)

type Uso struct {
	Veces     int     `json:"veces"`
	UltimoUso *string `json:"ultimoUso"`
}

type Plantilla struct {
	ID            string          `json:"id"`
	Nombre        string          `json:"nombre"`
	Descripcion   string          `json:"descripcion"`
	Archivos      json.RawMessage `json:"archivos"`
	Filtros       domain.Grupo    `json:"filtros"`
	CampoFecha    string          `json:"campoFecha"`
	Unidad        string          `json:"unidad"`
	Uso           Uso             `json:"uso"`
	CreadaEn      string          `json:"creadaEn"`
	ActualizadaEn string          `json:"actualizadaEn"`
	EliminadaEn   *string         `json:"eliminadaEn"`
}

// Datos son los campos editables (DatosPlantilla del contrato).
type Datos struct {
	Nombre      string          `json:"nombre"`
	Descripcion string          `json:"descripcion"`
	Archivos    json.RawMessage `json:"archivos"`
	Filtros     domain.Grupo    `json:"filtros"`
	CampoFecha  string          `json:"campoFecha"`
	Unidad      string          `json:"unidad"`
}

type Pagina struct {
	Items     []Plantilla `json:"items"`
	Total     int         `json:"total"`
	Pagina    int         `json:"pagina"`
	PorPagina int         `json:"porPagina"`
}

type Filtro struct {
	Q                 string
	Tipo              string
	Campo             string
	Orden             string
	Pagina, PorPagina int
}

type Servicio struct{ pool *pgxpool.Pool }

func Nuevo(pool *pgxpool.Pool) *Servicio { return &Servicio{pool} }

const cols = `id, nombre, descripcion, archivos, filtros, campo_fecha, unidad, uso_veces, ultimo_uso, creada_en, actualizada_en, eliminada_en`

func escanear(row pgx.Row) (*Plantilla, error) {
	var p Plantilla
	var ultimo, eliminada *time.Time
	var creada, actualizada time.Time
	err := row.Scan(&p.ID, &p.Nombre, &p.Descripcion, &p.Archivos, &p.Filtros, &p.CampoFecha, &p.Unidad,
		&p.Uso.Veces, &ultimo, &creada, &actualizada, &eliminada)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.Uso.UltimoUso, p.EliminadaEn = db.ISOPtr(ultimo), db.ISOPtr(eliminada)
	p.CreadaEn, p.ActualizadaEn = db.ISO(creada), db.ISO(actualizada)
	return &p, nil
}

// Obtener devuelve una plantilla vigente (no eliminada). Lo usa también el MS Reportes.
func (s *Servicio) Obtener(ctx context.Context, q db.Q, id string) (*Plantilla, error) {
	p, err := escanear(q.QueryRow(ctx, `SELECT `+cols+` FROM plantillas WHERE id = $1`, id))
	if err != nil {
		return nil, err
	}
	if p == nil || p.EliminadaEn != nil {
		return nil, apperr.NoEncontrado("La plantilla no existe o fue eliminada.")
	}
	return p, nil
}

func (s *Servicio) vigentes(ctx context.Context) ([]Plantilla, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+cols+` FROM plantillas WHERE eliminada_en IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Plantilla
	for rows.Next() {
		p, err := escanear(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func validar(d *Datos) (archivos []domain.ArchivoPlantilla, err error) {
	d.Nombre = domain.LimpiarOriginal(d.Nombre)
	if d.Nombre == "" {
		return nil, apperr.Validacion("La plantilla necesita un nombre.").ConCampo("nombre")
	}
	if len([]rune(d.Nombre)) > 120 {
		return nil, apperr.Validacion("El nombre es demasiado largo (máximo 120 caracteres).").ConCampo("nombre")
	}
	if len([]rune(d.Descripcion)) > 500 {
		return nil, apperr.Validacion("La descripción es demasiado larga (máximo 500 caracteres).").ConCampo("descripcion")
	}
	if d.Unidad != "filas" && d.Unidad != "citas" {
		return nil, apperr.Validacion("La unidad debe ser filas o citas.").ConCampo("unidad")
	}
	if d.CampoFecha == "" {
		return nil, apperr.Validacion("Falta el campo de fecha de la plantilla.").ConCampo("campoFecha")
	}
	if d.Filtros.Tipo == "" {
		d.Filtros = domain.GrupoVacio()
	}
	if len(d.Archivos) == 0 {
		d.Archivos = json.RawMessage("[]")
	}
	if err := json.Unmarshal(d.Archivos, &archivos); err != nil {
		return nil, apperr.Validacion("Los archivos de la plantilla no tienen un formato válido.").ConCampo("archivos")
	}
	if msg := domain.ValidarArchivos(archivos); msg != "" {
		return nil, apperr.Validacion(msg).ConCampo("archivos")
	}
	return archivos, nil
}

func errNombre(err error) error {
	if db.EsViolacionUnica(err) {
		return apperr.Conflicto("Ya existe una plantilla con ese nombre. Elija otro.").ConTipo("nombre-duplicado").ConCampo("nombre")
	}
	return err
}

func (s *Servicio) Listar(ctx context.Context, f Filtro) (*Pagina, error) {
	todas, err := s.vigentes(ctx)
	if err != nil {
		return nil, err
	}
	var lista []Plantilla
	for _, p := range todas {
		var archivos []domain.ArchivoPlantilla
		_ = json.Unmarshal(p.Archivos, &archivos)
		if !domain.CoincideBusqueda([]string{p.Nombre, p.Descripcion}, f.Q) {
			continue
		}
		if f.Tipo != "" && f.Tipo != "todos" && domain.TipoSalida(archivos) != f.Tipo {
			continue
		}
		if f.Campo != "" {
			usa := false
			for _, c := range append(domain.CamposActivos(archivos), domain.CamposDeFiltro(p.Filtros)...) {
				usa = usa || c == f.Campo
			}
			if !usa {
				continue
			}
		}
		lista = append(lista, p)
	}
	sort.SliceStable(lista, func(i, j int) bool {
		a, b := lista[i], lista[j]
		switch f.Orden {
		case "nombre":
			return domain.NormalizarTexto(a.Nombre) < domain.NormalizarTexto(b.Nombre)
		case "mas_usadas":
			return a.Uso.Veces > b.Uso.Veces
		}
		return a.ActualizadaEn > b.ActualizadaEn
	})
	paginas := max(1, (len(lista)+f.PorPagina-1)/f.PorPagina)
	pagina := max(1, min(f.Pagina, paginas))
	ini := min((pagina-1)*f.PorPagina, len(lista))
	fin := min(ini+f.PorPagina, len(lista))
	items := lista[ini:fin]
	if items == nil {
		items = []Plantilla{}
	}
	return &Pagina{Items: items, Total: len(lista), Pagina: pagina, PorPagina: f.PorPagina}, nil
}

func (s *Servicio) Crear(ctx context.Context, d Datos) (*Plantilla, error) {
	if _, err := validar(&d); err != nil {
		return nil, err
	}
	id := httpx.IDAleatorio("pl-", 12)
	_, err := s.pool.Exec(ctx, `INSERT INTO plantillas (id, nombre, nombre_norm, descripcion, archivos, filtros, campo_fecha, unidad)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		id, d.Nombre, domain.NormalizarTexto(d.Nombre), d.Descripcion, d.Archivos, d.Filtros, d.CampoFecha, d.Unidad)
	if err != nil {
		return nil, errNombre(err)
	}
	return s.Obtener(ctx, s.pool, id)
}

// Actualizar devuelve la versión nueva y la anterior (el frontend la usa para «deshacer»).
func (s *Servicio) Actualizar(ctx context.Context, id string, d Datos) (actual, anterior *Plantilla, err error) {
	if _, err := validar(&d); err != nil {
		return nil, nil, err
	}
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		anterior, err = escanear(tx.QueryRow(ctx, `SELECT `+cols+` FROM plantillas WHERE id = $1 FOR UPDATE`, id))
		if err != nil {
			return err
		}
		if anterior == nil || anterior.EliminadaEn != nil {
			return apperr.NoEncontrado("La plantilla ya no existe.")
		}
		if _, err := tx.Exec(ctx, `UPDATE plantillas SET nombre=$2, nombre_norm=$3, descripcion=$4, archivos=$5, filtros=$6,
			campo_fecha=$7, unidad=$8, actualizada_en=now() WHERE id=$1`,
			id, d.Nombre, domain.NormalizarTexto(d.Nombre), d.Descripcion, d.Archivos, d.Filtros, d.CampoFecha, d.Unidad); err != nil {
			return errNombre(err)
		}
		actual, err = escanear(tx.QueryRow(ctx, `SELECT `+cols+` FROM plantillas WHERE id = $1`, id))
		return err
	})
	return
}

func (s *Servicio) Eliminar(ctx context.Context, ids []string) error {
	_, err := s.pool.Exec(ctx, `UPDATE plantillas SET eliminada_en = now() WHERE id = ANY($1) AND eliminada_en IS NULL`, ids)
	return err
}

func (s *Servicio) Restaurar(ctx context.Context, ids []string) error {
	_, err := s.pool.Exec(ctx, `UPDATE plantillas SET eliminada_en = NULL WHERE id = ANY($1)`, ids)
	if db.EsViolacionUnica(err) {
		return apperr.Conflicto("No se puede restaurar: ya existe otra plantilla con ese nombre.").ConTipo("nombre-duplicado")
	}
	return err
}

func (s *Servicio) RegistrarUso(ctx context.Context, q db.Q, id string) error {
	_, err := q.Exec(ctx, `UPDATE plantillas SET uso_veces = uso_veces + 1, ultimo_uso = now() WHERE id = $1`, id)
	return err
}

func (s *Servicio) Resumen(ctx context.Context) (map[string]any, error) {
	l, err := s.vigentes(ctx)
	if err != nil {
		return nil, err
	}
	mas := []Plantilla{}
	for _, p := range l {
		if p.Uso.Veces > 0 {
			mas = append(mas, p)
		}
	}
	sort.SliceStable(mas, func(i, j int) bool { return mas[i].Uso.Veces > mas[j].Uso.Veces })
	rec := append([]Plantilla{}, l...)
	sort.SliceStable(rec, func(i, j int) bool { return rec[i].ActualizadaEn > rec[j].ActualizadaEn })
	return map[string]any{"total": len(l), "masUsadas": mas[:min(4, len(mas))], "recientes": rec[:min(4, len(rec))]}, nil
}

func (s *Servicio) Rutas(mux *http.ServeMux, auth func(http.Handler) http.Handler, maxJSON int64) {
	h := func(f func(w http.ResponseWriter, r *http.Request) error) http.Handler {
		return auth(httpx.Handler(func(w http.ResponseWriter, r *http.Request) error {
			if _, err := principal.Exigir(r.Context()); err != nil {
				return err
			}
			return f(w, r)
		}))
	}
	mux.Handle("GET /plantillas/v1/plantillas", h(func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		pag, por := httpx.Pagina(r)
		p, err := s.Listar(r.Context(), Filtro{Q: q.Get("q"), Tipo: q.Get("tipo"), Campo: q.Get("campo"),
			Orden: q.Get("orden"), Pagina: pag, PorPagina: por})
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, p)
	}))
	mux.Handle("GET /plantillas/v1/plantillas/resumen", h(func(w http.ResponseWriter, r *http.Request) error {
		res, err := s.Resumen(r.Context())
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, res)
	}))
	mux.Handle("GET /plantillas/v1/plantillas/{id}", h(func(w http.ResponseWriter, r *http.Request) error {
		p, err := s.Obtener(r.Context(), s.pool, r.PathValue("id"))
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, p)
	}))
	mux.Handle("POST /plantillas/v1/plantillas", h(func(w http.ResponseWriter, r *http.Request) error {
		var d Datos
		if err := httpx.Decodificar(w, r, &d, maxJSON); err != nil {
			return err
		}
		p, err := s.Crear(r.Context(), d)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusCreated, p)
	}))
	mux.Handle("PUT /plantillas/v1/plantillas/{id}", h(func(w http.ResponseWriter, r *http.Request) error {
		var d Datos
		if err := httpx.Decodificar(w, r, &d, maxJSON); err != nil {
			return err
		}
		a, b, err := s.Actualizar(r.Context(), r.PathValue("id"), d)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]*Plantilla{"actual": a, "anterior": b})
	}))
	ids := func(f func(context.Context, []string) error) http.Handler {
		return h(func(w http.ResponseWriter, r *http.Request) error {
			var b struct{ Ids []string }
			if err := httpx.Decodificar(w, r, &b, maxJSON); err != nil {
				return err
			}
			if err := f(r.Context(), b.Ids); err != nil {
				return err
			}
			return httpx.SinContenido(w)
		})
	}
	mux.Handle("POST /plantillas/v1/plantillas/eliminar", ids(s.Eliminar))
	mux.Handle("POST /plantillas/v1/plantillas/restaurar", ids(s.Restaurar))
	mux.Handle("POST /plantillas/v1/plantillas/{id}/usos", h(func(w http.ResponseWriter, r *http.Request) error {
		if err := s.RegistrarUso(r.Context(), s.pool, r.PathValue("id")); err != nil {
			return err
		}
		return httpx.SinContenido(w)
	}))
}
