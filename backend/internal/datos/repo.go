// Package datos implementa la parte de consulta y mantenimiento del MS Gestor de Información:
// filas guardadas, catálogo de columnas, filas con error, duplicados pendientes y fichas de pacientes.
// Las funciones exportadas de este archivo también las usa el módulo de ingesta dentro de sus transacciones.
package datos

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/skinlaser/centraliza/internal/apperr"
	"github.com/skinlaser/centraliza/internal/db"
	"github.com/skinlaser/centraliza/internal/domain"
	"github.com/skinlaser/centraliza/internal/httpx"
)

const colsFila = `id, importacion_id, archivo, numero, tipo_planilla, doc, tipo_doc, fecha_registro, monto, campos, clave_dup, creada_en`

func escanearFila(row pgx.Row) (*domain.FilaGuardada, error) {
	var f domain.FilaGuardada
	var tipoDoc *string
	var ts time.Time
	err := row.Scan(&f.ID, &f.ImportacionID, &f.Archivo, &f.Numero, &f.TipoPlanilla, &f.Doc, &tipoDoc,
		&f.FechaRegistro, &f.Monto, &f.Campos, &f.ClaveDup, &ts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if tipoDoc != nil {
		f.TipoDoc = domain.Ptr(domain.TipoDocumento(*tipoDoc))
	}
	if f.Campos == nil {
		f.Campos = map[string]domain.ValorCampo{}
	}
	f.CreadaEn = db.ISO(ts)
	return &f, nil
}

func leerFilas(rows pgx.Rows) ([]domain.FilaGuardada, error) {
	defer rows.Close()
	out := []domain.FilaGuardada{}
	for rows.Next() {
		f, err := escanearFila(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	return out, rows.Err()
}

// TodasLasFilas carga todas las filas guardadas.
func TodasLasFilas(ctx context.Context, q db.Q) ([]domain.FilaGuardada, error) {
	rows, err := q.Query(ctx, `SELECT `+colsFila+` FROM filas`)
	if err != nil {
		return nil, err
	}
	return leerFilas(rows)
}

func FilaPorID(ctx context.Context, q db.Q, id string) (*domain.FilaGuardada, error) {
	return escanearFila(q.QueryRow(ctx, `SELECT `+colsFila+` FROM filas WHERE id = $1`, id))
}

// ValidarFila comprueba límites básicos de una fila recibida del cliente (defensa ante datos malformados).
func ValidarFila(f domain.FilaProcesada) error {
	if f.TipoPlanilla != "pacientes" && f.TipoPlanilla != "pagos" {
		return apperr.Validacion("Una fila tiene un tipo de planilla desconocido.")
	}
	if f.Archivo == "" || len(f.Archivo) > 255 || f.Numero < 0 {
		return apperr.Validacion("Una fila no indica su archivo de origen.")
	}
	if len(f.Campos) > 300 || len(f.Crudos) > 300 || len(f.Problemas) > 100 {
		return apperr.Validacion("Una fila tiene demasiadas columnas.")
	}
	for k, v := range f.Campos {
		if len(k) > 120 || len(v.O) > 5000 {
			return apperr.Validacion("Una fila tiene un valor demasiado largo.")
		}
	}
	return nil
}

// AGuardada convierte una fila procesada en fila guardada, calculando la clave de duplicado en el servidor.
func AGuardada(f domain.FilaProcesada, importacionID string) domain.FilaGuardada {
	g := domain.FilaGuardada{
		ID: httpx.IDAleatorio("f-", 12), ImportacionID: importacionID, Archivo: f.Archivo, Numero: f.Numero,
		TipoPlanilla: f.TipoPlanilla, Doc: f.Doc, TipoDoc: f.TipoDoc, FechaRegistro: f.FechaRegistro,
		Monto: f.Monto, Campos: f.Campos, CreadaEn: db.ISO(time.Now()),
	}
	if g.Campos == nil {
		g.Campos = map[string]domain.ValorCampo{}
	}
	g.ClaveDup = domain.ClaveDuplicado(g.Comparable())
	return g
}

// InsertarFilas guarda las filas en lotes.
func InsertarFilas(ctx context.Context, q db.Q, filas []domain.FilaGuardada) error {
	const lote = 500
	for ini := 0; ini < len(filas); ini += lote {
		b := &pgx.Batch{}
		for _, f := range filas[ini:min(ini+lote, len(filas))] {
			var td *string
			if f.TipoDoc != nil {
				td = domain.Ptr(string(*f.TipoDoc))
			}
			ts, _ := time.Parse(db.FormatoISO, f.CreadaEn)
			b.Queue(`INSERT INTO filas (`+colsFila+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
				f.ID, f.ImportacionID, f.Archivo, f.Numero, f.TipoPlanilla, f.Doc, td, f.FechaRegistro,
				f.Monto, f.Campos, f.ClaveDup, ts)
		}
		br := q.(interface {
			SendBatch(context.Context, *pgx.Batch) pgx.BatchResults
		}).SendBatch(ctx, b)
		for range filas[ini:min(ini+lote, len(filas))] {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				return err
			}
		}
		if err := br.Close(); err != nil {
			return err
		}
	}
	return nil
}

func escanearPaciente(row pgx.Row) (*domain.Paciente, error) {
	var p domain.Paciente
	var td string
	var ts time.Time
	err := row.Scan(&p.Doc, &td, &p.Campos, &ts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.TipoDoc, p.ActualizadoEn = domain.TipoDocumento(td), db.ISO(ts)
	if p.Campos == nil {
		p.Campos = map[string]domain.ValorCampo{}
	}
	return &p, nil
}

func PacientePorDoc(ctx context.Context, q db.Q, doc string) (*domain.Paciente, error) {
	return escanearPaciente(q.QueryRow(ctx, `SELECT doc, tipo_doc, campos, actualizado_en FROM pacientes WHERE doc = $1`, doc))
}

func TodosLosPacientes(ctx context.Context, q db.Q) ([]domain.Paciente, error) {
	rows, err := q.Query(ctx, `SELECT doc, tipo_doc, campos, actualizado_en FROM pacientes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Paciente
	for rows.Next() {
		p, err := escanearPaciente(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func GuardarPaciente(ctx context.Context, q db.Q, p domain.Paciente) error {
	_, err := q.Exec(ctx, `INSERT INTO pacientes (doc, tipo_doc, campos, actualizado_en) VALUES ($1,$2,$3,now())
		ON CONFLICT (doc) DO UPDATE SET tipo_doc = EXCLUDED.tipo_doc, campos = EXCLUDED.campos, actualizado_en = now()`,
		p.Doc, string(p.TipoDoc), p.Campos)
	return err
}

// FusionarPaciente: los valores nuevos no vacíos actualizan la ficha anterior.
func FusionarPaciente(previo *domain.Paciente, doc string, tipoDoc domain.TipoDocumento, campos map[string]domain.ValorCampo) domain.Paciente {
	nuevos := map[string]domain.ValorCampo{}
	if previo != nil {
		for k, v := range previo.Campos {
			nuevos[k] = v
		}
	}
	for _, c := range domain.CamposPaciente {
		if v, ok := campos[c]; ok && v.O != "" && (c != "email" || v.N != nil) {
			nuevos[c] = v
		}
	}
	return domain.Paciente{Doc: doc, TipoDoc: tipoDoc, Campos: nuevos}
}

// GuardarFilasYPacientes inserta las filas y actualiza las fichas de pacientes. `previos` acumula el estado
// anterior de cada paciente tocado (nil si no existía) para poder deshacer la importación.
func GuardarFilasYPacientes(ctx context.Context, q db.Q, filas []domain.FilaGuardada, previos map[string]*domain.Paciente) error {
	if len(filas) == 0 {
		return nil
	}
	if err := InsertarFilas(ctx, q, filas); err != nil {
		return err
	}
	actuales := map[string]*domain.Paciente{}
	var orden []string
	for _, f := range filas {
		if f.Doc == nil || *f.Doc == "" || f.TipoDoc == nil {
			continue // los pagos pueden venir sin RUN: no alimentan ninguna ficha
		}
		doc := *f.Doc
		if _, visto := actuales[doc]; !visto {
			p, err := PacientePorDoc(ctx, q, doc)
			if err != nil {
				return err
			}
			if _, ya := previos[doc]; !ya {
				previos[doc] = p
			}
			actuales[doc] = p
			orden = append(orden, doc)
		}
		nuevo := FusionarPaciente(actuales[doc], doc, *f.TipoDoc, f.Campos)
		actuales[doc] = &nuevo
	}
	for _, doc := range orden {
		if err := GuardarPaciente(ctx, q, *actuales[doc]); err != nil {
			return err
		}
	}
	return nil
}

// Bump sube la versión de los datos (invalida cachés de consultas en todas las instancias).
func Bump(ctx context.Context, q db.Q) error {
	_, err := q.Exec(ctx, `UPDATE datos_version SET version = version + 1`)
	return err
}

// GuardarCorregida guarda una fila resuelta después de la importación y lo anota en esa importación.
func GuardarCorregida(ctx context.Context, tx pgx.Tx, importacionID string, f domain.FilaGuardada) error {
	previos := map[string]*domain.Paciente{}
	if err := GuardarFilasYPacientes(ctx, tx, []domain.FilaGuardada{f}, previos); err != nil {
		return err
	}
	for doc, previo := range previos {
		var raw any
		if previo != nil {
			raw = previo
		}
		if _, err := tx.Exec(ctx, `INSERT INTO importacion_pacientes_previos (importacion_id, doc, previo) VALUES ($1,$2,$3)
			ON CONFLICT DO NOTHING`, importacionID, doc, raw); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE importaciones SET conteos = jsonb_set(conteos, '{nuevas}',
		to_jsonb(COALESCE((conteos->>'nuevas')::int, 0) + 1)) WHERE id = $1`, importacionID)
	return err
}

// JSONCrudo evita decodificar campos que solo se reenvían tal cual (p. ej. «existente»).
type JSONCrudo = json.RawMessage
