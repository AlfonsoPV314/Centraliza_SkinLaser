// Package ingesta implementa la parte transaccional del MS Gestor de Información (confirmar, historial y deshacer
// importaciones, columnas ignoradas) y el MS Gestor Documental (archivos originales con huella SHA-256).
//
// El análisis y la validación de las planillas ocurren en el navegador (Web Worker): el servidor recibe filas ya
// procesadas, vuelve a calcular las claves de duplicado, rechaza filas con errores entre las que se guardan y
// aplica todo en una única transacción.
package ingesta

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/skinlaser/centraliza/internal/apperr"
	"github.com/skinlaser/centraliza/internal/auditoria"
	"github.com/skinlaser/centraliza/internal/config"
	"github.com/skinlaser/centraliza/internal/datos"
	"github.com/skinlaser/centraliza/internal/db"
	"github.com/skinlaser/centraliza/internal/domain"
	"github.com/skinlaser/centraliza/internal/httpx"
	"github.com/skinlaser/centraliza/internal/principal"
)

var extensionesPermitidas = []string{"xlsx", "xls", "xlsm", "csv", "tsv", "txt"}

var reClave = regexp.MustCompile(`^[a-z0-9_]{1,80}$`)

type ArchivoInfo struct {
	Nombre       string `json:"nombre"`
	TipoPlanilla string `json:"tipoPlanilla"`
	Filas        int    `json:"filas"`
}

type Decision struct {
	Nueva       domain.FilaProcesada `json:"nueva"`
	Accion      string               `json:"accion"`
	ExistenteID *string              `json:"existenteId"`
	Existente   json.RawMessage      `json:"existente"`
	Combinacion map[string]string    `json:"combinacion,omitempty"`
}

type ColumnaExtra struct {
	Clave    string           `json:"clave"`
	Etiqueta string           `json:"etiqueta"`
	Tipo     domain.TipoCampo `json:"tipo"`
}

type Peticion struct {
	Archivos      []ArchivoInfo          `json:"archivos"`
	Insertar      []domain.FilaProcesada `json:"insertar"`
	Decisiones    []Decision             `json:"decisiones"`
	ConError      []domain.FilaProcesada `json:"conError"`
	ColumnasExtra []ColumnaExtra         `json:"columnasExtra"`
}

type Conteos struct {
	Nuevas       int `json:"nuevas"`
	Reemplazadas int `json:"reemplazadas"`
	Ambas        int `json:"ambas"`
	Descartadas  int `json:"descartadas"`
	ConError     int `json:"conError"`
	Pendientes   int `json:"pendientes"`
	Combinadas   int `json:"combinadas"`
}

type Importacion struct {
	ID              string          `json:"id"`
	CreadaEn        string          `json:"creadaEn"`
	Usuario         string          `json:"usuario"`
	Archivos        json.RawMessage `json:"archivos"`
	Conteos         json.RawMessage `json:"conteos"`
	Estado          string          `json:"estado"`
	SePuedeDeshacer bool            `json:"sePuedeDeshacer"`
	Originales      []string        `json:"originales"`
}

type ArchivoSubido struct {
	Nombre    string
	Contenido []byte
}

type Servicio struct {
	pool  *pgxpool.Pool
	cfg   *config.Config
	aud   *auditoria.Servicio
	datos *datos.Servicio
}

func Nuevo(pool *pgxpool.Pool, cfg *config.Config, aud *auditoria.Servicio, d *datos.Servicio) *Servicio {
	return &Servicio{pool: pool, cfg: cfg, aud: aud, datos: d}
}

// ───────── Confirmar ─────────

func validarPeticion(p *Peticion) error {
	const maxFilas = 200000
	if len(p.Insertar)+len(p.Decisiones)+len(p.ConError) > maxFilas {
		return apperr.Validacion("La importación tiene demasiadas filas. Divídala en varias.")
	}
	if len(p.Archivos) == 0 || len(p.Archivos) > 100 {
		return apperr.Validacion("Indique los archivos de la importación.")
	}
	for _, f := range p.Insertar {
		if err := datos.ValidarFila(f); err != nil {
			return err
		}
		if f.TieneErrores() {
			return apperr.Validacion("Hay filas con errores entre las que se van a guardar. Corríjalas o envíelas como filas con error.")
		}
	}
	for _, d := range p.Decisiones {
		if err := datos.ValidarFila(d.Nueva); err != nil {
			return err
		}
		switch d.Accion {
		case "conservar_anterior", "decidir_despues":
		case "conservar_nueva", "guardar_ambas", "combinar":
			if d.Nueva.TieneErrores() {
				return apperr.Validacion("Hay filas con errores entre las que se van a guardar. Corríjalas o envíelas como filas con error.")
			}
		default:
			return apperr.Validacion("Una decisión sobre duplicados tiene una acción desconocida.")
		}
		if len(d.Existente) == 0 {
			return apperr.Validacion("Falta la fila con la que coincide un duplicado.")
		}
	}
	for _, f := range p.ConError {
		if err := datos.ValidarFila(f); err != nil {
			return err
		}
	}
	for _, c := range p.ColumnasExtra {
		if !reClave.MatchString(c.Clave) || !c.Tipo.Valido() || len([]rune(c.Etiqueta)) > 160 {
			return apperr.Validacion("Una columna nueva tiene una clave o tipo no válidos.")
		}
	}
	return nil
}

func nombreSeguro(n string) string {
	n = strings.ReplaceAll(n, "\\", "/")
	n = path.Base(n)
	n = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, n)
	return n
}

func (s *Servicio) Confirmar(ctx context.Context, p Peticion, originales []ArchivoSubido) (*Importacion, error) {
	u, err := principal.Exigir(ctx)
	if err != nil {
		return nil, err
	}
	if err := validarPeticion(&p); err != nil {
		return nil, err
	}
	id, creada := httpx.IDAleatorio("imp-", 12), time.Now()
	conteos := Conteos{Nuevas: len(p.Insertar), ConError: len(p.ConError)}
	previos := map[string]*domain.Paciente{}
	var nuevas []domain.FilaGuardada
	var reemplazadas []domain.FilaGuardada
	nombres := []string{}

	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		for _, a := range originales {
			nombres = append(nombres, a.Nombre)
		}
		// La importación debe existir antes que las filas (clave foránea).
		archivosJSON, _ := json.Marshal(p.Archivos)
		if _, err := tx.Exec(ctx, `INSERT INTO importaciones (id, creada_en, usuario, archivos, conteos, estado, originales)
			VALUES ($1,$2,$3,$4,'{}','activa',$5)`, id, creada, u.NombreUsuario, archivosJSON, nombres); err != nil {
			return err
		}
		for _, a := range originales {
			h := sha256.Sum256(a.Contenido)
			if _, err := tx.Exec(ctx, `INSERT INTO archivos_originales (id, importacion_id, nombre, tipo, tamano, sha256, contenido)
				VALUES ($1,$2,$3,$4,$5,$6,$7)`, httpx.IDAleatorio("doc-", 12), id, a.Nombre, "application/octet-stream",
				len(a.Contenido), hex.EncodeToString(h[:]), a.Contenido); err != nil {
				return err
			}
		}
		for _, f := range p.Insertar {
			nuevas = append(nuevas, datos.AGuardada(f, id))
		}
		for _, d := range p.Decisiones {
			switch d.Accion {
			case "conservar_anterior":
				conteos.Descartadas++
			case "guardar_ambas":
				nuevas = append(nuevas, datos.AGuardada(d.Nueva, id))
				conteos.Ambas++
			case "conservar_nueva", "combinar":
				if d.ExistenteID != nil {
					anterior, err := datosFilaBorrar(ctx, tx, *d.ExistenteID)
					if err != nil {
						return err
					}
					if anterior != nil {
						reemplazadas = append(reemplazadas, *anterior)
					}
				}
				nuevas = append(nuevas, datos.AGuardada(d.Nueva, id))
				if d.Accion == "combinar" {
					conteos.Combinadas++
				} else {
					conteos.Reemplazadas++
				}
			default: // decidir_despues
				if _, err := tx.Exec(ctx, `INSERT INTO pendientes (id, importacion_id, nueva, existente_id, existente, creada_en)
					VALUES ($1,$2,$3,$4,$5,$6)`, httpx.IDAleatorio("p-", 12), id, d.Nueva, d.ExistenteID, d.Existente, creada); err != nil {
					return err
				}
				conteos.Pendientes++
			}
		}
		if err := datos.GuardarFilasYPacientes(ctx, tx, nuevas, previos); err != nil {
			return err
		}
		for _, f := range p.ConError {
			if _, err := tx.Exec(ctx, `INSERT INTO filas_error (id, importacion_id, fila, creada_en) VALUES ($1,$2,$3,$4)`,
				httpx.IDAleatorio("e-", 12), id, f, creada); err != nil {
				return err
			}
		}
		for _, c := range p.ColumnasExtra {
			if _, conocida := domain.Definicion(c.Clave); conocida {
				continue
			}
			et := strings.TrimSpace(c.Etiqueta)
			if et == "" {
				et = c.Clave
			}
			if _, err := tx.Exec(ctx, `INSERT INTO columnas (clave, etiqueta, tipo) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
				c.Clave, et, string(c.Tipo)); err != nil {
				return err
			}
		}
		for _, f := range reemplazadas {
			if _, err := tx.Exec(ctx, `INSERT INTO importacion_reemplazadas (importacion_id, fila) VALUES ($1,$2)`, id, f); err != nil {
				return err
			}
		}
		for doc, previo := range previos {
			var raw any
			if previo != nil {
				raw = previo
			}
			if _, err := tx.Exec(ctx, `INSERT INTO importacion_pacientes_previos (importacion_id, doc, previo) VALUES ($1,$2,$3)`, id, doc, raw); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE importaciones SET conteos = $2 WHERE id = $1`, id, conteos); err != nil {
			return err
		}
		return datos.Bump(ctx, tx)
	})
	if err != nil {
		return nil, err
	}
	var nom []string
	for _, a := range p.Archivos {
		nom = append(nom, a.Nombre)
	}
	s.aud.Registrar(ctx, auditoria.ActorDe(u), "importacion", "Confirmó una importación",
		fmt.Sprintf("%s · %d nuevas, %d con error, %d duplicados pendientes", strings.Join(nom, ", "), conteos.Nuevas, conteos.ConError, conteos.Pendientes))
	return s.obtener(ctx, id)
}

// datosFilaBorrar elimina una fila guardada y la devuelve (nil si ya no existía).
func datosFilaBorrar(ctx context.Context, tx pgx.Tx, id string) (*domain.FilaGuardada, error) {
	f, err := datos.FilaPorID(ctx, tx, id)
	if err != nil || f == nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM filas WHERE id = $1`, id)
	return f, err
}

// ───────── Historial ─────────

func (s *Servicio) ultimaActiva(ctx context.Context, q db.Q) (string, error) {
	var id string
	err := q.QueryRow(ctx, `SELECT id FROM importaciones WHERE estado = 'activa' ORDER BY creada_en DESC, id DESC LIMIT 1`).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func leerImportaciones(rows pgx.Rows, ultima string) ([]Importacion, error) {
	defer rows.Close()
	out := []Importacion{}
	for rows.Next() {
		var i Importacion
		var ts time.Time
		if err := rows.Scan(&i.ID, &ts, &i.Usuario, &i.Archivos, &i.Conteos, &i.Estado, &i.Originales); err != nil {
			return nil, err
		}
		i.CreadaEn = db.ISO(ts)
		i.SePuedeDeshacer = i.Estado == "activa" && i.ID == ultima
		if i.Originales == nil {
			i.Originales = []string{}
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

const colsImp = `id, creada_en, usuario, archivos, conteos, estado, ARRAY(SELECT jsonb_array_elements_text(originales))`

func (s *Servicio) obtener(ctx context.Context, id string) (*Importacion, error) {
	ultima, err := s.ultimaActiva(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+colsImp+` FROM importaciones WHERE id = $1`, id)
	if err != nil {
		return nil, err
	}
	l, err := leerImportaciones(rows, ultima)
	if err != nil || len(l) == 0 {
		return nil, err
	}
	return &l[0], nil
}

func (s *Servicio) Listar(ctx context.Context, limite int) ([]Importacion, error) {
	if _, err := principal.Exigir(ctx); err != nil {
		return nil, err
	}
	if limite < 1 || limite > 200 {
		limite = 10
	}
	ultima, err := s.ultimaActiva(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+colsImp+` FROM importaciones ORDER BY creada_en DESC, id DESC LIMIT $1`, limite)
	if err != nil {
		return nil, err
	}
	return leerImportaciones(rows, ultima)
}

// Deshacer revierte la última importación activa (las importaciones se deshacen en orden inverso).
func (s *Servicio) Deshacer(ctx context.Context, id string) error {
	u, err := principal.Exigir(ctx)
	if err != nil {
		return err
	}
	var archivos []ArchivoInfo
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		// Bloquea el historial para que dos deshacer simultáneos no se pisen.
		if _, err := tx.Exec(ctx, `LOCK TABLE importaciones IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		var estado string
		var arch json.RawMessage
		err := tx.QueryRow(ctx, `SELECT estado, archivos FROM importaciones WHERE id = $1`, id).Scan(&estado, &arch)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && estado == "deshecha") {
			return apperr.NoEncontrado("Esta importación ya fue deshecha.")
		}
		if err != nil {
			return err
		}
		_ = json.Unmarshal(arch, &archivos)
		ultima, err := s.ultimaActiva(ctx, tx)
		if err != nil {
			return err
		}
		if ultima != "" && ultima != id {
			var ua json.RawMessage
			_ = tx.QueryRow(ctx, `SELECT archivos FROM importaciones WHERE id = $1`, ultima).Scan(&ua)
			var uas []ArchivoInfo
			_ = json.Unmarshal(ua, &uas)
			nombres := make([]string, len(uas))
			for i, a := range uas {
				nombres[i] = a.Nombre
			}
			return apperr.Conflicto(fmt.Sprintf("Primero deshaga la importación más reciente (%s). Las importaciones se deshacen en orden inverso para no mezclar datos.",
				strings.Join(nombres, ", "))).ConTipo("hay-importaciones-posteriores")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM filas WHERE importacion_id = $1`, id); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT fila FROM importacion_reemplazadas WHERE importacion_id = $1 ORDER BY id`, id)
		if err != nil {
			return err
		}
		var restaurar []domain.FilaGuardada
		for rows.Next() {
			var f domain.FilaGuardada
			if err := rows.Scan(&f); err != nil {
				rows.Close()
				return err
			}
			restaurar = append(restaurar, f)
		}
		rows.Close()
		if err := datos.InsertarFilas(ctx, tx, restaurar); err != nil {
			return err
		}
		prev, err := tx.Query(ctx, `SELECT doc, previo FROM importacion_pacientes_previos WHERE importacion_id = $1`, id)
		if err != nil {
			return err
		}
		type pp struct {
			doc    string
			previo *domain.Paciente
		}
		var previos []pp
		for prev.Next() {
			var x pp
			if err := prev.Scan(&x.doc, &x.previo); err != nil {
				prev.Close()
				return err
			}
			previos = append(previos, x)
		}
		prev.Close()
		for _, x := range previos {
			if x.previo != nil {
				if err := datos.GuardarPaciente(ctx, tx, *x.previo); err != nil {
					return err
				}
			} else if _, err := tx.Exec(ctx, `DELETE FROM pacientes WHERE doc = $1`, x.doc); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM filas_error WHERE importacion_id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM pendientes WHERE importacion_id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE importaciones SET estado = 'deshecha' WHERE id = $1`, id); err != nil {
			return err
		}
		return datos.Bump(ctx, tx)
	})
	if err != nil {
		return err
	}
	nombres := make([]string, len(archivos))
	for i, a := range archivos {
		nombres[i] = a.Nombre
	}
	s.aud.Registrar(ctx, auditoria.ActorDe(u), "deshacer", "Deshizo una importación", strings.Join(nombres, ", "))
	return nil
}

// ───────── Gestor documental ─────────

func (s *Servicio) DescargarOriginal(ctx context.Context, importacionID, nombre string) (*ArchivoSubido, error) {
	if _, err := principal.Exigir(ctx); err != nil {
		return nil, err
	}
	var a ArchivoSubido
	err := s.pool.QueryRow(ctx, `SELECT nombre, contenido FROM archivos_originales WHERE importacion_id = $1 AND nombre = $2 LIMIT 1`,
		importacionID, nombre).Scan(&a.Nombre, &a.Contenido)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NoEncontrado("No se guardó el archivo original «" + nombre + "».")
	}
	return &a, err
}

// ───────── Columnas ignoradas ─────────

const claveIgnoradas = "columnas-ignoradas"

func (s *Servicio) leerIgnoradas(ctx context.Context, q db.Q) ([]string, error) {
	var v []string
	err := q.QueryRow(ctx, `SELECT valor FROM ajustes WHERE clave = $1`, claveIgnoradas).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return []string{}, nil
	}
	if v == nil {
		v = []string{}
	}
	return v, err
}

func (s *Servicio) ColumnasIgnoradas(ctx context.Context) ([]string, error) {
	if _, err := principal.Exigir(ctx); err != nil {
		return nil, err
	}
	return s.leerIgnoradas(ctx, s.pool)
}

func (s *Servicio) FijarColumnasIgnoradas(ctx context.Context, encabezados []string) ([]string, error) {
	u, err := principal.Exigir(ctx)
	if err != nil {
		return nil, err
	}
	if len(encabezados) > 1000 {
		return nil, apperr.Validacion("Hay demasiadas columnas en la lista.")
	}
	vistas := map[string]string{}
	for _, e := range encabezados {
		t := strings.TrimSpace(e)
		k := domain.NormalizarTexto(t)
		if _, ya := vistas[k]; k != "" && !ya {
			if r := []rune(t); len(r) > 120 {
				t = string(r[:120])
			}
			vistas[k] = t
		}
	}
	lista := make([]string, 0, len(vistas))
	for _, v := range vistas {
		lista = append(lista, v)
	}
	sort.Slice(lista, func(i, j int) bool { return domain.NormalizarTexto(lista[i]) < domain.NormalizarTexto(lista[j]) })
	previas, err := s.leerIgnoradas(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO ajustes (clave, valor) VALUES ($1,$2)
		ON CONFLICT (clave) DO UPDATE SET valor = EXCLUDED.valor`, claveIgnoradas, lista); err != nil {
		return nil, err
	}
	var partes []string
	if ag := diferencia(lista, previas); len(ag) > 0 {
		partes = append(partes, "ignora: "+strings.Join(ag, ", "))
	}
	if q := diferencia(previas, lista); len(q) > 0 {
		partes = append(partes, "vuelve a importar: "+strings.Join(q, ", "))
	}
	s.aud.Registrar(ctx, auditoria.ActorDe(u), "configuracion", "Cambió las columnas que siempre se ignoran", strings.Join(partes, " · "))
	return lista, nil
}

func diferencia(a, b []string) []string {
	var out []string
	for _, x := range a {
		if !slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}

// ───────── HTTP ─────────

func extensionValida(nombre string) bool {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(nombre), "."))
	return slices.Contains(extensionesPermitidas, ext)
}

func (s *Servicio) leerMultipart(w http.ResponseWriter, r *http.Request) (Peticion, []ArchivoSubido, error) {
	var p Peticion
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxJSONBytes+20*s.cfg.MaxArchivoBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return p, nil, err
		}
		return p, nil, apperr.Peticion("El envío no es un formulario multipart válido.")
	}
	defer r.MultipartForm.RemoveAll() //nolint:errcheck
	raw := r.FormValue("peticion")
	if raw == "" {
		return p, nil, apperr.Peticion("Falta el campo «peticion» con el detalle de la importación.")
	}
	if int64(len(raw)) > s.cfg.MaxJSONBytes {
		return p, nil, apperr.Peticion("La importación es demasiado grande.")
	}
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return p, nil, apperr.Peticion("El campo «peticion» no es un JSON válido.")
	}
	var archivos []ArchivoSubido
	for _, fh := range r.MultipartForm.File["archivos"] {
		nombre := nombreSeguro(fh.Filename)
		if nombre == "" || nombre == "." || !extensionValida(nombre) {
			return p, nil, apperr.Validacion("«" + fh.Filename + "» no es un tipo de archivo permitido (xlsx, xls, xlsm, csv, tsv o txt).")
		}
		if fh.Size > s.cfg.MaxArchivoBytes {
			return p, nil, apperr.Validacion(fmt.Sprintf("«%s» supera el límite de %d MB.", nombre, s.cfg.MaxArchivoBytes>>20))
		}
		f, err := fh.Open()
		if err != nil {
			return p, nil, err
		}
		b, err := readAll(f, s.cfg.MaxArchivoBytes)
		f.Close()
		if err != nil {
			return p, nil, err
		}
		archivos = append(archivos, ArchivoSubido{Nombre: nombre, Contenido: b})
	}
	return p, archivos, nil
}

func readAll(f multipart.File, max int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err == nil && int64(len(b)) > max {
		return nil, apperr.Validacion("Un archivo supera el tamaño máximo permitido.")
	}
	return b, err
}

func (s *Servicio) Rutas(mux *http.ServeMux, auth func(http.Handler) http.Handler) {
	h := func(f func(w http.ResponseWriter, r *http.Request) error) http.Handler {
		return auth(httpx.Handler(f))
	}
	mux.Handle("POST /ingesta/v1/importaciones", h(func(w http.ResponseWriter, r *http.Request) error {
		var p Peticion
		var orig []ArchivoSubido
		var err error
		if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct == "multipart/form-data" {
			p, orig, err = s.leerMultipart(w, r)
		} else {
			err = httpx.Decodificar(w, r, &p, s.cfg.MaxJSONBytes)
		}
		if err != nil {
			return err
		}
		imp, err := s.Confirmar(r.Context(), p, orig)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusCreated, imp)
	}))
	mux.Handle("GET /ingesta/v1/importaciones", h(func(w http.ResponseWriter, r *http.Request) error {
		lim, _ := strconv.Atoi(r.URL.Query().Get("limite"))
		l, err := s.Listar(r.Context(), lim)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, l)
	}))
	mux.Handle("POST /ingesta/v1/importaciones/{id}/deshacer", h(func(w http.ResponseWriter, r *http.Request) error {
		if err := s.Deshacer(r.Context(), r.PathValue("id")); err != nil {
			return err
		}
		return httpx.SinContenido(w)
	}))
	mux.Handle("GET /documentos/v1/importaciones/{id}/originales/{nombre}", h(func(w http.ResponseWriter, r *http.Request) error {
		a, err := s.DescargarOriginal(r.Context(), r.PathValue("id"), r.PathValue("nombre"))
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": a.Nombre}))
		w.Header().Set("Content-Length", strconv.Itoa(len(a.Contenido)))
		_, err = w.Write(a.Contenido)
		return err
	}))
	mux.Handle("GET /ingesta/v1/columnas-ignoradas", h(func(w http.ResponseWriter, r *http.Request) error {
		l, err := s.ColumnasIgnoradas(r.Context())
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, l)
	}))
	mux.Handle("PUT /ingesta/v1/columnas-ignoradas", h(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Encabezados []string }
		if err := httpx.Decodificar(w, r, &b, 1<<20); err != nil {
			return err
		}
		l, err := s.FijarColumnasIgnoradas(r.Context(), b.Encabezados)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, l)
	}))
}
