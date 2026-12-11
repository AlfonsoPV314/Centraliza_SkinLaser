package reportes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/skinlaser/centraliza/internal/apperr"
	"github.com/skinlaser/centraliza/internal/auditoria"
	"github.com/skinlaser/centraliza/internal/datos"
	"github.com/skinlaser/centraliza/internal/domain"
	"github.com/skinlaser/centraliza/internal/httpx"
	"github.com/skinlaser/centraliza/internal/plantillas"
	"github.com/skinlaser/centraliza/internal/principal"
)

const (
	vigenciaDescarga = time.Hour
	maxRegistros     = 500000
)

type PeticionReporte struct {
	PlantillaID string             `json:"plantillaId"`
	Rango       domain.RangoFechas `json:"rango"`
	Filtros     *domain.Grupo      `json:"filtros"`
	CampoFecha  string             `json:"campoFecha"`
	Unidad      string             `json:"unidad"`
}

type ArchivoGenerado struct {
	Nombre  string `json:"nombre"`
	Formato string `json:"formato"`
	URL     string `json:"url"`
}

type Resultado struct {
	Archivos []ArchivoGenerado `json:"archivos"`
	Filas    int               `json:"filas"`
	Pasos    []string          `json:"pasos"`
}

type Servicio struct {
	pool       *pgxpool.Pool
	aud        *auditoria.Servicio
	datos      *datos.Servicio
	plantillas *plantillas.Servicio
	cupo       chan struct{} // limita los reportes generándose a la vez (consumen memoria y CPU)
}

func Nuevo(pool *pgxpool.Pool, aud *auditoria.Servicio, d *datos.Servicio, p *plantillas.Servicio) *Servicio {
	return &Servicio{pool: pool, aud: aud, datos: d, plantillas: p, cupo: make(chan struct{}, 2)}
}

var contentTypes = map[string]string{
	"excel": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"pdf":   "application/pdf",
}

// periodoAnterior: mismo rango desplazado hacia atrás por su duración (solo si es un rango de fechas simple).
func periodoAnterior(r domain.RangoFechas) *domain.RangoFechas {
	if len(r.Bloques) != 1 {
		return nil
	}
	b := r.Bloques[0]
	if b.Modo != "incluir" || b.Desde == "" || b.Hasta == "" {
		return nil
	}
	dias := domain.DiasEntre(b.Desde, b.Hasta) + 1
	n := b
	n.Desde, n.Hasta = domain.SumarDias(b.Desde, -dias), domain.SumarDias(b.Hasta, -dias)
	return &domain.RangoFechas{Bloques: []domain.BloqueRango{n}}
}

func (s *Servicio) generar(ctx context.Context, p PeticionReporte, contarUso bool) (*Resultado, error) {
	u, err := principal.Exigir(ctx)
	if err != nil {
		return nil, err
	}
	if !domain.RangoValido(p.Rango) {
		return nil, apperr.Validacion("Elija un período válido: al menos un criterio de inclusión y fechas coherentes.").ConCampo("rango")
	}
	pl, err := s.plantillas.Obtener(ctx, s.pool, p.PlantillaID)
	if err != nil {
		return nil, err
	}
	var archivos []domain.ArchivoPlantilla
	if err := json.Unmarshal(pl.Archivos, &archivos); err != nil {
		return nil, apperr.Validacion("La plantilla tiene archivos con formato inválido.")
	}
	if len(archivos) == 0 {
		return nil, apperr.Validacion("La plantilla no tiene archivos de salida.")
	}
	campoFecha, unidad := p.CampoFecha, p.Unidad
	if campoFecha == "" {
		campoFecha = pl.CampoFecha
	}
	if unidad != "citas" && unidad != "filas" {
		unidad = pl.Unidad
	}
	filtros := pl.Filtros
	if p.Filtros != nil && p.Filtros.Tipo != "" {
		filtros = *p.Filtros
	}

	select {
	case s.cupo <- struct{}{}:
		defer func() { <-s.cupo }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	pasos := []string{"Consultando los datos del período…"}
	rango := p.Rango
	regs, err := s.datos.EjecutarConsulta(ctx, datos.Consulta{CampoFecha: campoFecha, Rango: &rango, Filtros: filtros, Unidad: unidad})
	if err != nil {
		return nil, err
	}
	if len(regs) == 0 {
		return nil, apperr.Validacion("No hay datos que cumplan el período y los filtros elegidos. Amplíe el período o quite algún filtro.")
	}
	if len(regs) > maxRegistros {
		return nil, apperr.Validacion("El reporte incluiría demasiadas filas. Acote el período o agregue filtros.")
	}
	cat, err := s.datos.Catalogo(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	var anteriores []domain.Registro
	if necesaria := necesitaAnterior(archivos); necesaria {
		if prev := periodoAnterior(p.Rango); prev != nil {
			anteriores, err = s.datos.EjecutarConsulta(ctx, datos.Consulta{CampoFecha: campoFecha, Rango: prev, Filtros: filtros, Unidad: unidad})
			if err != nil {
				return nil, err
			}
			if anteriores == nil {
				anteriores = []domain.Registro{}
			}
		}
	}
	etiqueta := func(c string) string {
		for _, x := range append(append([]domain.ColumnaCatalogo{}, cat...), domain.CamposDerivados...) {
			if x.Clave == c {
				return x.Etiqueta
			}
		}
		return c
	}
	periodo := domain.DescribirRango(p.Rango)
	ctxC := contexto{plantilla: pl.Nombre, registros: regs, anteriores: anteriores, columnas: cat, periodo: periodo}
	meta := Meta{Plantilla: pl.Nombre, Periodo: periodo, Filas: len(regs),
		Filtros: domain.DescribirFiltro(filtros, etiqueta, true)}

	var generados []ArchivoGenerado
	err = s.conTx(ctx, func(tx pgx.Tx) error {
		for _, a := range archivos {
			pasos = append(pasos, "Armando «"+a.Nombre+"»…")
			bloques := prepararArchivo(a, ctxC)
			m := meta
			m.Titulo = pl.Nombre
			if a.Nombre != "" {
				m.Titulo = a.Nombre
			}
			var contenido []byte
			var err error
			ext := "xlsx"
			if a.Formato == "pdf" {
				ext = "pdf"
				contenido, err = generarPDF(bloques, m)
			} else {
				contenido, err = generarExcel(bloques, m)
			}
			if err != nil {
				return fmt.Errorf("generando %s: %w", a.Nombre, err)
			}
			id := httpx.IDAleatorio("rep-", 16)
			nombre := nombreArchivo(pl.Nombre, a, ext)
			if _, err := tx.Exec(ctx, `INSERT INTO reportes_generados (id, usuario_id, nombre, formato, contenido, expira_en)
				VALUES ($1,$2,$3,$4,$5,$6)`, id, u.ID, nombre, a.Formato, contenido, time.Now().Add(vigenciaDescarga)); err != nil {
				return err
			}
			generados = append(generados, ArchivoGenerado{Nombre: nombre, Formato: a.Formato, URL: "/reportes/v1/descargas/" + id})
		}
		if contarUso {
			return s.plantillas.RegistrarUso(ctx, tx, pl.ID)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	pasos = append(pasos, "Listo.")
	if contarUso {
		s.aud.Registrar(ctx, auditoria.ActorDe(u), "reporte", "Generó el reporte «"+pl.Nombre+"»",
			fmt.Sprintf("%s · %d filas", periodo, len(regs)))
	}
	return &Resultado{Archivos: generados, Filas: len(regs), Pasos: pasos}, nil
}

func (s *Servicio) conTx(ctx context.Context, f func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type descarga struct {
	nombre, formato string
	contenido       []byte
}

func (s *Servicio) Descargar(ctx context.Context, id string) (*descarga, error) {
	u, err := principal.Exigir(ctx)
	if err != nil {
		return nil, err
	}
	var d descarga
	err = s.pool.QueryRow(ctx, `SELECT nombre, formato, contenido FROM reportes_generados
		WHERE id = $1 AND usuario_id = $2 AND expira_en > now()`, id, u.ID).Scan(&d.nombre, &d.formato, &d.contenido)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.Expirado("El archivo ya no está disponible. Genere el reporte de nuevo.")
	}
	return &d, err
}

// Limpiar borra las descargas vencidas; se invoca periódicamente.
func (s *Servicio) Limpiar(ctx context.Context) {
	_, _ = s.pool.Exec(ctx, `DELETE FROM reportes_generados WHERE expira_en < now()`)
}

func (s *Servicio) Rutas(mux *http.ServeMux, auth func(http.Handler) http.Handler, maxJSON int64) {
	h := func(f func(w http.ResponseWriter, r *http.Request) error) http.Handler {
		return auth(httpx.Handler(f))
	}
	gen := func(uso bool) http.Handler {
		return h(func(w http.ResponseWriter, r *http.Request) error {
			var p PeticionReporte
			if err := httpx.Decodificar(w, r, &p, maxJSON); err != nil {
				return err
			}
			res, err := s.generar(r.Context(), p, uso)
			if err != nil {
				return err
			}
			return httpx.JSON(w, http.StatusCreated, res)
		})
	}
	mux.Handle("POST /reportes/v1/reportes", gen(true))
	mux.Handle("POST /reportes/v1/previsualizaciones", gen(false))
	mux.Handle("GET /reportes/v1/descargas/{id}", h(func(w http.ResponseWriter, r *http.Request) error {
		d, err := s.Descargar(r.Context(), r.PathValue("id"))
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", contentTypes[d.formato])
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": d.nombre}))
		w.Header().Set("Content-Length", fmt.Sprint(len(d.contenido)))
		_, err = w.Write(d.contenido)
		return err
	}))
}
