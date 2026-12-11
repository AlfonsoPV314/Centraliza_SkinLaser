package datos

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/skinlaser/centraliza/internal/apperr"
	"github.com/skinlaser/centraliza/internal/auditoria"
	"github.com/skinlaser/centraliza/internal/db"
	"github.com/skinlaser/centraliza/internal/domain"
	"github.com/skinlaser/centraliza/internal/principal"
)

type Servicio struct {
	pool *pgxpool.Pool
	aud  *auditoria.Servicio

	mu    sync.Mutex
	cache struct {
		clave     string
		registros []domain.Registro
	}
}

func Nuevo(pool *pgxpool.Pool, aud *auditoria.Servicio) *Servicio {
	return &Servicio{pool: pool, aud: aud}
}

// ───────── Tipos del contrato ─────────

type EstadoDatos struct {
	Filas                int            `json:"filas"`
	Pacientes            int            `json:"pacientes"`
	UltimaCarga          *string        `json:"ultimaCarga"`
	FilasConError        int            `json:"filasConError"`
	DuplicadosPendientes int            `json:"duplicadosPendientes"`
	PacientesIncompletos int            `json:"pacientesIncompletos"`
	FaltantesPorCampo    map[string]int `json:"faltantesPorCampo"`
	FilasPorMes          []FilasMes     `json:"filasPorMes"`
	AniosDisponibles     []int          `json:"aniosDisponibles"`
}

type FilasMes struct {
	Mes   string `json:"mes"`
	Filas int    `json:"filas"`
}

type FilaConError struct {
	ID            string               `json:"id"`
	ImportacionID string               `json:"importacionId"`
	Fila          domain.FilaProcesada `json:"fila"`
	CreadaEn      string               `json:"creadaEn"`
}

type DuplicadoPendiente struct {
	ID            string               `json:"id"`
	ImportacionID string               `json:"importacionId"`
	Nueva         domain.FilaProcesada `json:"nueva"`
	ExistenteID   *string              `json:"existenteId"`
	Existente     json.RawMessage      `json:"existente"`
	CreadaEn      string               `json:"creadaEn"`
}

type Busqueda struct {
	Q       string        `json:"q"`
	Filtros *domain.Grupo `json:"filtros"`
}

// SeleccionFilas: una lista explícita de ids o todas las que coinciden con una búsqueda.
type SeleccionFilas struct {
	Ids      []string  `json:"ids"`
	Busqueda *Busqueda `json:"busqueda"`
}

type Consulta struct {
	CampoFecha        string              `json:"campoFecha"`
	Rango             *domain.RangoFechas `json:"rango"`
	Filtros           domain.Grupo        `json:"filtros"`
	Unidad            string              `json:"unidad"`
	IncluirPendientes bool                `json:"incluirPendientes"`
}

type Pagina struct {
	Items     []domain.FilaGuardada `json:"items"`
	Total     int                   `json:"total"`
	Pagina    int                   `json:"pagina"`
	PorPagina int                   `json:"porPagina"`
}

func (s *Servicio) autenticado(ctx context.Context) (principal.Principal, error) {
	return principal.Exigir(ctx)
}

// ───────── Catálogo y registros ─────────

func (s *Servicio) Catalogo(ctx context.Context, q db.Q) ([]domain.ColumnaCatalogo, error) {
	cat := domain.CatalogoConocido()
	rows, err := q.Query(ctx, `SELECT clave, etiqueta, tipo FROM columnas ORDER BY clave`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c domain.ColumnaCatalogo
		if err := rows.Scan(&c.Clave, &c.Etiqueta, &c.Tipo); err != nil {
			return nil, err
		}
		c.Origen = "extra"
		cat = append(cat, c)
	}
	return cat, rows.Err()
}

func (s *Servicio) TipoDe(ctx context.Context) (domain.TipoDe, error) {
	cat, err := s.Catalogo(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	m := map[string]domain.TipoCampo{}
	for _, c := range append(cat, domain.CamposDerivados...) {
		m[c.Clave] = c.Tipo
	}
	return func(c string) domain.TipoCampo {
		if t, ok := m[c]; ok {
			return t
		}
		return domain.TCTexto
	}, nil
}

func (s *Servicio) version(ctx context.Context) (int64, error) {
	var v int64
	err := s.pool.QueryRow(ctx, `SELECT version FROM datos_version`).Scan(&v)
	return v, err
}

// filasPendientes: filas con error y duplicados nuevos sin resolver, con forma de fila guardada (solo para consultas).
func (s *Servicio) filasPendientes(ctx context.Context) ([]domain.FilaGuardada, error) {
	var out []domain.FilaGuardada
	errores, err := s.FilasConError(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range errores {
		g := AGuardada(e.Fila, e.ImportacionID)
		g.ID = e.ID
		out = append(out, g)
	}
	dups, err := s.DuplicadosPendientes(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range dups {
		g := AGuardada(d.Nueva, d.ImportacionID)
		g.ID = d.ID
		out = append(out, g)
	}
	return out, nil
}

func (s *Servicio) registrosBase(ctx context.Context, campoFecha, unidad string, incluirPend bool) ([]domain.Registro, error) {
	v, err := s.version(ctx)
	if err != nil {
		return nil, err
	}
	clave := fmt.Sprintf("%d|%s|%s|%t", v, campoFecha, unidad, incluirPend)
	s.mu.Lock()
	if s.cache.clave == clave {
		r := s.cache.registros
		s.mu.Unlock()
		return r, nil
	}
	s.mu.Unlock()

	filas, err := TodasLasFilas(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	if incluirPend {
		p, err := s.filasPendientes(ctx)
		if err != nil {
			return nil, err
		}
		filas = append(filas, p...)
	}
	pacientes, err := TodosLosPacientes(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	cat, err := s.Catalogo(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	mp := make(map[string]*domain.Paciente, len(pacientes))
	for i := range pacientes {
		mp[pacientes[i].Doc] = &pacientes[i]
	}
	mc := make(map[string]domain.ColumnaCatalogo, len(cat))
	for _, c := range cat {
		mc[c.Clave] = c
	}
	registros := make([]domain.Registro, 0, len(filas))
	for _, f := range filas {
		var p *domain.Paciente
		if f.Doc != nil {
			p = mp[*f.Doc]
		}
		registros = append(registros, domain.AplanarFila(f, p, mc, campoFecha))
	}
	if unidad == "citas" {
		registros = domain.RegistrosACitas(registros, campoFecha)
	}
	s.mu.Lock()
	s.cache.clave, s.cache.registros = clave, registros
	s.mu.Unlock()
	return registros, nil
}

// EjecutarConsulta devuelve los registros que cumplen el rango y los filtros. Lo usa también el MS Reportes.
func (s *Servicio) EjecutarConsulta(ctx context.Context, c Consulta) ([]domain.Registro, error) {
	if c.CampoFecha == "" {
		c.CampoFecha = "fecha_registro"
	}
	if c.Unidad != "citas" {
		c.Unidad = "filas"
	}
	if c.Filtros.Tipo == "" {
		c.Filtros = domain.GrupoVacio()
	}
	base, err := s.registrosBase(ctx, c.CampoFecha, c.Unidad, c.IncluirPendientes)
	if err != nil {
		return nil, err
	}
	tipoDe, err := s.TipoDe(ctx)
	if err != nil {
		return nil, err
	}
	out := []domain.Registro{}
	for _, r := range base {
		if c.Rango != nil {
			f, _ := r["__fecha"].(string)
			if !domain.EvaluarRango(*c.Rango, f) {
				continue
			}
		}
		if domain.EvaluarFiltro(c.Filtros, r, tipoDe) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *Servicio) Consultar(ctx context.Context, c Consulta) ([]domain.Registro, error) {
	if _, err := s.autenticado(ctx); err != nil {
		return nil, err
	}
	return s.EjecutarConsulta(ctx, c)
}

func (s *Servicio) Contar(ctx context.Context, c Consulta) (total, sinHora int, err error) {
	if _, err = s.autenticado(ctx); err != nil {
		return
	}
	r, err := s.EjecutarConsulta(ctx, c)
	if err != nil {
		return
	}
	total = len(r)
	if c.Rango != nil && domain.RangoUsaHorario(*c.Rango) {
		c.Rango = nil
		todos, err := s.EjecutarConsulta(ctx, c)
		if err != nil {
			return 0, 0, err
		}
		for _, x := range todos {
			if f, ok := x["__fecha"].(string); ok && len(f) == 10 {
				sinHora++
			}
		}
	}
	return
}

// ───────── Estado, columnas, valores ─────────

func (s *Servicio) Estado(ctx context.Context) (*EstadoDatos, error) {
	if _, err := s.autenticado(ctx); err != nil {
		return nil, err
	}
	e := &EstadoDatos{FaltantesPorCampo: map[string]int{}, FilasPorMes: []FilasMes{}, AniosDisponibles: []int{}}
	var ultima *time.Time
	if err := s.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM filas), (SELECT count(*) FROM pacientes),
		(SELECT count(*) FROM filas_error), (SELECT count(*) FROM pendientes),
		(SELECT max(creada_en) FROM importaciones WHERE estado = 'activa')`).
		Scan(&e.Filas, &e.Pacientes, &e.FilasConError, &e.DuplicadosPendientes, &ultima); err != nil {
		return nil, err
	}
	e.UltimaCarga = db.ISOPtr(ultima)
	for _, c := range domain.CamposBase {
		e.FaltantesPorCampo[c] = 0
	}
	pacs, err := TodosLosPacientes(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	for _, p := range pacs {
		f := domain.CamposFaltantes(p)
		if len(f) > 0 {
			e.PacientesIncompletos++
		}
		for _, c := range f {
			e.FaltantesPorCampo[c]++
		}
	}
	rows, err := s.pool.Query(ctx, `SELECT mes, n FROM (
			SELECT substr(fecha_registro,1,7) AS mes, count(*)::int AS n FROM filas
			WHERE fecha_registro IS NOT NULL GROUP BY 1 ORDER BY 1 DESC LIMIT 15) t ORDER BY mes`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m FilasMes
		if err := rows.Scan(&m.Mes, &m.Filas); err != nil {
			rows.Close()
			return nil, err
		}
		e.FilasPorMes = append(e.FilasPorMes, m)
	}
	rows.Close()
	rows, err = s.pool.Query(ctx, `SELECT DISTINCT substr(fecha_registro,1,4)::int AS a FROM filas
		WHERE fecha_registro ~ '^[0-9]{4}-' ORDER BY a`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a int
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		e.AniosDisponibles = append(e.AniosDisponibles, a)
	}
	return e, rows.Err()
}

func (s *Servicio) Columnas(ctx context.Context) ([]domain.ColumnaCatalogo, error) {
	if _, err := s.autenticado(ctx); err != nil {
		return nil, err
	}
	return s.Catalogo(ctx, s.pool)
}

func (s *Servicio) ValoresDistintos(ctx context.Context, campo string, limite int) ([]string, error) {
	if _, err := s.autenticado(ctx); err != nil {
		return nil, err
	}
	if limite < 1 || limite > 200 {
		limite = 40
	}
	sql := `SELECT v FROM (
		SELECT campos->$1->>'o' AS v FROM filas`
	for _, b := range domain.CamposBase {
		if b == campo {
			sql += ` UNION ALL SELECT campos->$1->>'o' FROM pacientes`
			break
		}
	}
	sql += `) t WHERE v IS NOT NULL AND v <> '' GROUP BY v ORDER BY count(*) DESC, v LIMIT $2`
	rows, err := s.pool.Query(ctx, sql, campo, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Servicio) BuscarPorClaves(ctx context.Context, claves []string) ([]domain.FilaGuardada, error) {
	if _, err := s.autenticado(ctx); err != nil {
		return nil, err
	}
	if len(claves) == 0 {
		return []domain.FilaGuardada{}, nil
	}
	if len(claves) > 20000 {
		return nil, apperr.Validacion("Demasiadas claves en una sola consulta.")
	}
	rows, err := s.pool.Query(ctx, `SELECT `+colsFila+` FROM filas WHERE clave_dup = ANY($1)`, claves)
	if err != nil {
		return nil, err
	}
	return leerFilas(rows)
}

// ───────── Filas ─────────

func (s *Servicio) buscarFilas(ctx context.Context, q string, filtros *domain.Grupo) ([]domain.FilaGuardada, error) {
	filas, err := TodasLasFilas(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(q) != "" {
		var f []domain.FilaGuardada
		for _, fila := range filas {
			textos := []string{domain.Val(fila.Doc), fila.Archivo}
			for _, v := range fila.Campos {
				textos = append(textos, v.O)
			}
			if domain.CoincideBusqueda(textos, q) {
				f = append(f, fila)
			}
		}
		filas = f
	}
	if filtros != nil && domain.ContarCondiciones(*filtros) > 0 {
		regs, err := s.registrosBase(ctx, "fecha_registro", "filas", false)
		if err != nil {
			return nil, err
		}
		tipoDe, err := s.TipoDe(ctx)
		if err != nil {
			return nil, err
		}
		pasan := map[string]bool{}
		for _, r := range regs {
			if domain.EvaluarFiltro(*filtros, r, tipoDe) {
				pasan[r["__id"].(string)] = true
			}
		}
		var f []domain.FilaGuardada
		for _, fila := range filas {
			if pasan[fila.ID] {
				f = append(f, fila)
			}
		}
		filas = f
	}
	return filas, nil
}

func (s *Servicio) ListarFilas(ctx context.Context, q string, pagina, porPagina int, filtros *domain.Grupo) (*Pagina, error) {
	if _, err := s.autenticado(ctx); err != nil {
		return nil, err
	}
	filas, err := s.buscarFilas(ctx, q, filtros)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(filas, func(i, j int) bool {
		return domain.Val(filas[i].FechaRegistro) > domain.Val(filas[j].FechaRegistro)
	})
	ini := min((pagina-1)*porPagina, len(filas))
	fin := min(ini+porPagina, len(filas))
	items := filas[ini:fin]
	if items == nil {
		items = []domain.FilaGuardada{}
	}
	return &Pagina{Items: items, Total: len(filas), Pagina: pagina, PorPagina: porPagina}, nil
}

func describirBusqueda(b *Busqueda) string {
	var partes []string
	if strings.TrimSpace(b.Q) != "" {
		partes = append(partes, "búsqueda «"+strings.TrimSpace(b.Q)+"»")
	}
	if b.Filtros != nil {
		if n := domain.ContarCondiciones(*b.Filtros); n > 0 {
			partes = append(partes, fmt.Sprintf("%d %s", n, map[bool]string{true: "filtro", false: "filtros"}[n == 1]))
		}
	}
	if len(partes) == 0 {
		return "Todas las filas guardadas"
	}
	return "Todas las que coincidían con " + strings.Join(partes, " y ")
}

// EliminarFilas borra de forma irreversible (no pasan al historial). Devuelve la cantidad eliminada.
func (s *Servicio) EliminarFilas(ctx context.Context, sel SeleccionFilas) (int, error) {
	p, err := s.autenticado(ctx)
	if err != nil {
		return 0, err
	}
	ids := sel.Ids
	if sel.Busqueda != nil {
		filas, err := s.buscarFilas(ctx, sel.Busqueda.Q, sel.Busqueda.Filtros)
		if err != nil {
			return 0, err
		}
		ids = make([]string, len(filas))
		for i, f := range filas {
			ids[i] = f.ID
		}
	} else if sel.Ids == nil {
		return 0, apperr.Validacion("Indique las filas a eliminar (ids) o una búsqueda.")
	}
	if len(ids) == 0 {
		return 0, nil
	}
	eliminadas := 0
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `DELETE FROM filas WHERE id = ANY($1) RETURNING doc`, ids)
		if err != nil {
			return err
		}
		docs := map[string]bool{}
		for rows.Next() {
			var doc *string
			if err := rows.Scan(&doc); err != nil {
				rows.Close()
				return err
			}
			eliminadas++
			if doc != nil && *doc != "" {
				docs[*doc] = true
			}
		}
		rows.Close()
		if rows.Err() != nil {
			return rows.Err()
		}
		for doc := range docs {
			// Un paciente sin filas restantes deja de existir: su ficha solo se arma desde las filas.
			if _, err := tx.Exec(ctx, `DELETE FROM pacientes WHERE doc = $1 AND NOT EXISTS (SELECT 1 FROM filas WHERE doc = $1)`, doc); err != nil {
				return err
			}
		}
		return Bump(ctx, tx)
	})
	if err != nil {
		return 0, err
	}
	detalle := ""
	if sel.Busqueda != nil {
		detalle = describirBusqueda(sel.Busqueda)
	}
	s.aud.Registrar(ctx, auditoria.ActorDe(p), "datos",
		fmt.Sprintf("Eliminó %d %s de forma permanente", eliminadas, map[bool]string{true: "fila", false: "filas"}[eliminadas == 1]), detalle)
	return eliminadas, nil
}

func (s *Servicio) UsoColumnas(ctx context.Context) (map[string]int, error) {
	if _, err := s.autenticado(ctx); err != nil {
		return nil, err
	}
	uso := map[string]int{}
	rows, err := s.pool.Query(ctx, `SELECT e.key, count(*)::int FROM filas, jsonb_each(campos) e
		WHERE e.value->>'o' <> '' GROUP BY e.key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		uso[k] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var doc, fecha, monto int
	if err := s.pool.QueryRow(ctx, `SELECT count(doc), count(fecha_registro), count(monto) FROM filas`).Scan(&doc, &fecha, &monto); err != nil {
		return nil, err
	}
	if doc > 0 {
		uso["documento"] = doc
	}
	if fecha > 0 {
		uso["fecha_registro"] = fecha
	}
	if monto > 0 {
		uso["monto"] = monto
	}
	return uso, nil
}

// EliminarColumna borra la columna y sus valores en todas las filas (solo administradores, irreversible).
func (s *Servicio) EliminarColumna(ctx context.Context, clave string) (int, error) {
	p, err := principal.ExigirAdmin(ctx)
	if err != nil {
		return 0, err
	}
	if domain.ColumnaProtegida(clave) {
		return 0, apperr.Validacion("Esta columna identifica o fecha cada registro y no se puede eliminar.")
	}
	cat, err := s.Catalogo(ctx, s.pool)
	if err != nil {
		return 0, err
	}
	var col *domain.ColumnaCatalogo
	for i := range cat {
		if cat[i].Clave == clave {
			col = &cat[i]
		}
	}
	if col == nil {
		return 0, apperr.NoEncontrado("La columna ya no existe.")
	}
	filas := 0
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM filas WHERE campos->$1->>'o' <> ''`, clave).Scan(&filas); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE filas SET campos = campos - $1::text WHERE jsonb_exists(campos, $1)`, clave); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE pacientes SET campos = campos - $1::text WHERE jsonb_exists(campos, $1)`, clave); err != nil {
			return err
		}
		if col.Origen == "extra" {
			if _, err := tx.Exec(ctx, `DELETE FROM columnas WHERE clave = $1`, clave); err != nil {
				return err
			}
		}
		return Bump(ctx, tx)
	})
	if err != nil {
		return 0, err
	}
	s.aud.Registrar(ctx, auditoria.ActorDe(p), "datos", "Eliminó la columna «"+col.Etiqueta+"» de forma permanente",
		fmt.Sprintf("%d %s valor", filas, map[bool]string{true: "fila tenía", false: "filas tenían"}[filas == 1]))
	return filas, nil
}

// ───────── Filas con error ─────────

func (s *Servicio) FilasConError(ctx context.Context) ([]FilaConError, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, importacion_id, fila, creada_en FROM filas_error ORDER BY creada_en, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FilaConError{}
	for rows.Next() {
		var e FilaConError
		var ts time.Time
		if err := rows.Scan(&e.ID, &e.ImportacionID, &e.Fila, &ts); err != nil {
			return nil, err
		}
		e.CreadaEn = db.ISO(ts)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Servicio) ListarFilasConError(ctx context.Context) ([]FilaConError, error) {
	if _, err := s.autenticado(ctx); err != nil {
		return nil, err
	}
	return s.FilasConError(ctx)
}

func describirFila(f domain.FilaProcesada) string {
	return fmt.Sprintf("%s, fila %d", f.Archivo, f.Numero)
}

func (s *Servicio) CorregirFila(ctx context.Context, id string, fila domain.FilaProcesada) (string, error) {
	p, err := s.autenticado(ctx)
	if err != nil {
		return "", err
	}
	if err := ValidarFila(fila); err != nil {
		return "", err
	}
	if fila.TieneErrores() {
		return "", apperr.Validacion("La fila todavía tiene errores. Revise los campos marcados.")
	}
	resultado := "guardada"
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		var impID string
		if err := tx.QueryRow(ctx, `DELETE FROM filas_error WHERE id = $1 RETURNING importacion_id`, id).Scan(&impID); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NoEncontrado("Esta fila ya fue corregida o descartada.")
			}
			return err
		}
		var existente *domain.FilaGuardada
		if clave := domain.ClaveDuplicado(fila.Comparable()); clave != nil {
			rows, err := tx.Query(ctx, `SELECT `+colsFila+` FROM filas WHERE clave_dup = $1`, *clave)
			if err != nil {
				return err
			}
			cands, err := leerFilas(rows)
			if err != nil {
				return err
			}
			for i := range cands {
				if domain.SonDuplicadas(fila.Comparable(), cands[i].Comparable()) {
					existente = &cands[i]
					break
				}
			}
		}
		if existente != nil {
			resultado = "duplicada"
			_, err := tx.Exec(ctx, `INSERT INTO pendientes (id, importacion_id, nueva, existente_id, existente) VALUES ($1,$2,$3,$4,$5)`,
				httpxID("p-"), impID, fila, existente.ID, existente)
			if err != nil {
				return err
			}
		} else if err := GuardarCorregida(ctx, tx, impID, AGuardada(fila, impID)); err != nil {
			return err
		}
		return Bump(ctx, tx)
	})
	if err != nil {
		return "", err
	}
	accion := "Corrigió y guardó una fila"
	if resultado == "duplicada" {
		accion = "Corrigió una fila que resultó duplicada"
	}
	s.aud.Registrar(ctx, auditoria.ActorDe(p), "datos", accion, describirFila(fila))
	return resultado, nil
}

func (s *Servicio) DescartarFilaConError(ctx context.Context, id string) error {
	p, err := s.autenticado(ctx)
	if err != nil {
		return err
	}
	var fila domain.FilaProcesada
	err = s.pool.QueryRow(ctx, `DELETE FROM filas_error WHERE id = $1 RETURNING fila`, id).Scan(&fila)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	_ = Bump(ctx, s.pool)
	s.aud.Registrar(ctx, auditoria.ActorDe(p), "datos", "Descartó una fila con error", describirFila(fila))
	return nil
}

// ───────── Duplicados pendientes ─────────

func (s *Servicio) DuplicadosPendientes(ctx context.Context) ([]DuplicadoPendiente, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, importacion_id, nueva, existente_id, existente, creada_en FROM pendientes ORDER BY creada_en, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DuplicadoPendiente{}
	for rows.Next() {
		var d DuplicadoPendiente
		var ts time.Time
		if err := rows.Scan(&d.ID, &d.ImportacionID, &d.Nueva, &d.ExistenteID, &d.Existente, &ts); err != nil {
			return nil, err
		}
		d.CreadaEn = db.ISO(ts)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Servicio) ListarDuplicadosPendientes(ctx context.Context) ([]DuplicadoPendiente, error) {
	if _, err := s.autenticado(ctx); err != nil {
		return nil, err
	}
	return s.DuplicadosPendientes(ctx)
}

type Combinada struct {
	Fila        domain.FilaProcesada `json:"fila"`
	Combinacion map[string]string    `json:"combinacion"`
}

var accionesDuplicado = map[string]string{
	"conservar_anterior": "conservó la versión guardada",
	"conservar_nueva":    "usó la versión nueva",
	"guardar_ambas":      "guardó ambas versiones",
	"combinar":           "combinó ambas versiones",
}

func (s *Servicio) ResolverDuplicado(ctx context.Context, id, accion string, comb *Combinada) error {
	p, err := s.autenticado(ctx)
	if err != nil {
		return err
	}
	if _, ok := accionesDuplicado[accion]; !ok {
		return apperr.Validacion("La acción elegida no es válida.").ConCampo("accion")
	}
	if accion == "combinar" {
		if comb == nil {
			return apperr.Validacion("Falta la fila combinada.")
		}
		if err := ValidarFila(comb.Fila); err != nil {
			return err
		}
		if comb.Fila.TieneErrores() {
			return apperr.Validacion("La combinación elegida deja la fila con errores. Elija otros valores.")
		}
	}
	var nueva domain.FilaProcesada
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		var impID string
		var existenteID *string
		if err := tx.QueryRow(ctx, `DELETE FROM pendientes WHERE id = $1 RETURNING importacion_id, nueva, existente_id`, id).
			Scan(&impID, &nueva, &existenteID); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NoEncontrado("Este duplicado ya fue resuelto.")
			}
			return err
		}
		reemplaza := accion == "conservar_nueva" || accion == "combinar"
		if reemplaza && existenteID != nil {
			anterior, err := escanearFila(tx.QueryRow(ctx, `DELETE FROM filas WHERE id = $1 RETURNING `+colsFila, *existenteID))
			if err != nil {
				return err
			}
			if anterior != nil {
				if _, err := tx.Exec(ctx, `INSERT INTO importacion_reemplazadas (importacion_id, fila) VALUES ($1,$2)`, impID, anterior); err != nil {
					return err
				}
			}
		}
		if accion != "conservar_anterior" {
			aGuardar := nueva
			if accion == "combinar" {
				aGuardar = comb.Fila
			}
			if err := GuardarCorregida(ctx, tx, impID, AGuardada(aGuardar, impID)); err != nil {
				return err
			}
		}
		return Bump(ctx, tx)
	})
	if err != nil {
		return err
	}
	detalle := describirFila(nueva)
	if comb != nil {
		var ant []string
		for c, lado := range comb.Combinacion {
			if lado == "anterior" {
				ant = append(ant, c)
			}
		}
		sort.Strings(ant)
		if len(ant) > 0 {
			detalle += " · de la versión guardada: " + strings.Join(ant, ", ")
		}
	}
	s.aud.Registrar(ctx, auditoria.ActorDe(p), "datos", "Resolvió un duplicado: "+accionesDuplicado[accion], detalle)
	return nil
}

// ───────── Pacientes ─────────

type PacienteIncompleto struct {
	domain.Paciente
	Faltantes []string `json:"faltantes"`
}

func (s *Servicio) PacientesIncompletos(ctx context.Context) ([]PacienteIncompleto, error) {
	if _, err := s.autenticado(ctx); err != nil {
		return nil, err
	}
	pacs, err := TodosLosPacientes(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	out := []PacienteIncompleto{}
	for _, p := range pacs {
		if f := domain.CamposFaltantes(p); len(f) > 0 {
			out = append(out, PacienteIncompleto{p, f})
		}
	}
	return out, nil
}

func (s *Servicio) ActualizarPaciente(ctx context.Context, doc string, campos map[string]string) error {
	p, err := s.autenticado(ctx)
	if err != nil {
		return err
	}
	permitidos := map[string]bool{}
	for _, c := range domain.CamposPaciente {
		permitidos[c] = c != "documento"
	}
	var tocados []string
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		pac, err := escanearPaciente(tx.QueryRow(ctx,
			`SELECT doc, tipo_doc, campos, actualizado_en FROM pacientes WHERE doc = $1 FOR UPDATE`, doc))
		if err != nil {
			return err
		}
		if pac == nil {
			return apperr.NoEncontrado("El paciente ya no existe.")
		}
		for clave, valor := range campos {
			if strings.TrimSpace(valor) == "" {
				continue
			}
			if !permitidos[clave] {
				return apperr.Validacion("El campo «" + clave + "» no se puede editar aquí.").ConCampo(clave)
			}
			if len(valor) > 2000 {
				return apperr.Validacion("El valor es demasiado largo.").ConCampo(clave)
			}
			d, _ := domain.Definicion(clave)
			v := domain.NormalizarValor(d.Tipo, valor, false)
			if (d.Tipo == domain.TCEmail || d.Tipo == domain.TCFecha) && v.N == nil {
				msg := "La fecha «" + valor + "» no es válida (use día-mes-año)."
				if d.Tipo == domain.TCEmail {
					msg = "El correo «" + valor + "» no tiene un formato válido."
				}
				return apperr.Validacion(msg).ConCampo(clave)
			}
			pac.Campos[clave] = v
			tocados = append(tocados, clave)
		}
		if err := GuardarPaciente(ctx, tx, *pac); err != nil {
			return err
		}
		return Bump(ctx, tx)
	})
	if err != nil {
		return err
	}
	sort.Strings(tocados)
	s.aud.Registrar(ctx, auditoria.ActorDe(p), "datos", "Completó datos de un paciente", strings.Join(tocados, ", "))
	return nil
}
