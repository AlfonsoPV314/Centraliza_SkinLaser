package usuarios

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/skinlaser/centraliza/internal/db"
)

type registro struct {
	Usuario
	Hash string
}

const colsUsuario = `id, nombre_usuario, correo, telefono, rol, activo, correo_verificado, creado_en, preferencias, hash`

func escanear(row pgx.Row) (*registro, error) {
	var r registro
	var ts time.Time
	err := row.Scan(&r.ID, &r.NombreUsuario, &r.Correo, &r.Telefono, &r.Rol, &r.Activo,
		&r.CorreoVerificado, &ts, &r.Preferencias, &r.Hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.CreadoEn = db.ISO(ts)
	return &r, nil
}

func porID(ctx context.Context, q db.Q, id string) (*registro, error) {
	return escanear(q.QueryRow(ctx, `SELECT `+colsUsuario+` FROM usuarios WHERE id = $1`, id))
}

func porCorreo(ctx context.Context, q db.Q, correo string) (*registro, error) {
	return escanear(q.QueryRow(ctx, `SELECT `+colsUsuario+` FROM usuarios WHERE lower(correo) = lower($1)`, correo))
}

func todos(ctx context.Context, q db.Q) ([]Usuario, error) {
	rows, err := q.Query(ctx, `SELECT `+colsUsuario+` FROM usuarios`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Usuario
	for rows.Next() {
		var r registro
		var ts time.Time
		if err := rows.Scan(&r.ID, &r.NombreUsuario, &r.Correo, &r.Telefono, &r.Rol, &r.Activo,
			&r.CorreoVerificado, &ts, &r.Preferencias, &r.Hash); err != nil {
			return nil, err
		}
		r.CreadoEn = db.ISO(ts)
		out = append(out, r.Usuario)
	}
	return out, rows.Err()
}

func porTelefono(ctx context.Context, q db.Q, tel string) ([]Usuario, error) {
	rows, err := q.Query(ctx, `SELECT `+colsUsuario+` FROM usuarios WHERE telefono = $1 AND activo`, tel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Usuario
	for rows.Next() {
		var r registro
		var ts time.Time
		if err := rows.Scan(&r.ID, &r.NombreUsuario, &r.Correo, &r.Telefono, &r.Rol, &r.Activo,
			&r.CorreoVerificado, &ts, &r.Preferencias, &r.Hash); err != nil {
			return nil, err
		}
		r.CreadoEn = db.ISO(ts)
		out = append(out, r.Usuario)
	}
	return out, rows.Err()
}

func insertar(ctx context.Context, q db.Q, r registro) error {
	_, err := q.Exec(ctx, `INSERT INTO usuarios (id, nombre_usuario, correo, telefono, rol, activo, correo_verificado, preferencias, hash)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		r.ID, r.NombreUsuario, r.Correo, r.Telefono, r.Rol, r.Activo, r.CorreoVerificado, r.Preferencias, r.Hash)
	return err
}

// guardar actualiza todos los campos editables (se lee, se modifica en memoria y se escribe).
func guardar(ctx context.Context, q db.Q, r registro) error {
	_, err := q.Exec(ctx, `UPDATE usuarios SET nombre_usuario=$2, correo=$3, telefono=$4, rol=$5, activo=$6,
		correo_verificado=$7, preferencias=$8, hash=$9 WHERE id=$1`,
		r.ID, r.NombreUsuario, r.Correo, r.Telefono, r.Rol, r.Activo, r.CorreoVerificado, r.Preferencias, r.Hash)
	return err
}

func eliminar(ctx context.Context, q db.Q, id string) error {
	_, err := q.Exec(ctx, `DELETE FROM usuarios WHERE id = $1`, id)
	return err
}

func contarAdminsActivos(ctx context.Context, q db.Q, excepto string) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM usuarios WHERE rol='administrador' AND activo AND id <> $1`, excepto).Scan(&n)
	return n, err
}

func contarUsuarios(ctx context.Context, q db.Q) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM usuarios`).Scan(&n)
	return n, err
}

// ───────── Sesiones ─────────

func crearSesion(ctx context.Context, q db.Q, hash, usuarioID string, expira time.Time) error {
	_, err := q.Exec(ctx, `INSERT INTO sesiones (token_hash, usuario_id, expira_en) VALUES ($1,$2,$3)`, hash, usuarioID, expira)
	return err
}

func sesionPorHash(ctx context.Context, q db.Q, hash string) (*registro, time.Time, error) {
	var exp time.Time
	var r registro
	var ts time.Time
	err := q.QueryRow(ctx, `SELECT u.id, u.nombre_usuario, u.correo, u.telefono, u.rol, u.activo, u.correo_verificado,
		u.creado_en, u.preferencias, u.hash, s.expira_en
		FROM sesiones s JOIN usuarios u ON u.id = s.usuario_id WHERE s.token_hash = $1`, hash).
		Scan(&r.ID, &r.NombreUsuario, &r.Correo, &r.Telefono, &r.Rol, &r.Activo, &r.CorreoVerificado,
			&ts, &r.Preferencias, &r.Hash, &exp)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, exp, nil
	}
	if err != nil {
		return nil, exp, err
	}
	r.CreadoEn = db.ISO(ts)
	return &r, exp, nil
}

func renovarSesion(ctx context.Context, q db.Q, hash string, expira time.Time) error {
	_, err := q.Exec(ctx, `UPDATE sesiones SET expira_en = $2 WHERE token_hash = $1`, hash, expira)
	return err
}

func borrarSesion(ctx context.Context, q db.Q, hash string) error {
	_, err := q.Exec(ctx, `DELETE FROM sesiones WHERE token_hash = $1`, hash)
	return err
}

func borrarSesionesDe(ctx context.Context, q db.Q, usuarioID, excepto string) error {
	_, err := q.Exec(ctx, `DELETE FROM sesiones WHERE usuario_id = $1 AND token_hash <> $2`, usuarioID, excepto)
	return err
}

func purgarSesiones(ctx context.Context, q db.Q) error {
	_, err := q.Exec(ctx, `DELETE FROM sesiones WHERE expira_en < now();
		DELETE FROM tokens_contrasena WHERE expira_en < now() - interval '1 day';
		DELETE FROM solicitudes_verificacion WHERE expira_en < now() - interval '1 day'`)
	return err
}

// ───────── Tokens de contraseña ─────────

type tokenContrasena struct {
	UsuarioID string
	Proposito string
	ExpiraEn  time.Time
	Usado     bool
}

func crearToken(ctx context.Context, q db.Q, hash, usuarioID, proposito string, expira time.Time) error {
	_, err := q.Exec(ctx, `INSERT INTO tokens_contrasena (token_hash, usuario_id, proposito, expira_en) VALUES ($1,$2,$3,$4)`,
		hash, usuarioID, proposito, expira)
	return err
}

func obtenerToken(ctx context.Context, q db.Q, hash string) (*tokenContrasena, error) {
	var t tokenContrasena
	err := q.QueryRow(ctx, `SELECT usuario_id, proposito, expira_en, usado FROM tokens_contrasena WHERE token_hash = $1`, hash).
		Scan(&t.UsuarioID, &t.Proposito, &t.ExpiraEn, &t.Usado)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &t, err
}

// consumirToken marca el token como usado; devuelve false si otro proceso se adelantó (un solo uso).
func consumirToken(ctx context.Context, q db.Q, hash string) (bool, error) {
	ct, err := q.Exec(ctx, `UPDATE tokens_contrasena SET usado = true WHERE token_hash = $1 AND NOT usado`, hash)
	return ct.RowsAffected() == 1, err
}

// ───────── Solicitudes de verificación ─────────

type solicitud struct {
	ID            string
	UsuarioID     string
	Tipo          string
	NuevoValor    string
	CodigoHash    string
	Canal         string
	Destino       string
	ExpiraEn      time.Time
	ReenviarDesde time.Time
	Intentos      int
}

const colsSolicitud = `id, usuario_id, tipo, nuevo_valor, codigo_hash, canal, destino, expira_en, reenviar_desde, intentos`

func guardarSolicitud(ctx context.Context, q db.Q, s solicitud) error {
	_, err := q.Exec(ctx, `INSERT INTO solicitudes_verificacion (`+colsSolicitud+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (id) DO UPDATE SET codigo_hash=EXCLUDED.codigo_hash, expira_en=EXCLUDED.expira_en,
		reenviar_desde=EXCLUDED.reenviar_desde, intentos=EXCLUDED.intentos`,
		s.ID, s.UsuarioID, s.Tipo, s.NuevoValor, s.CodigoHash, s.Canal, s.Destino, s.ExpiraEn, s.ReenviarDesde, s.Intentos)
	return err
}

func obtenerSolicitud(ctx context.Context, q db.Q, id, usuarioID string) (*solicitud, error) {
	var s solicitud
	err := q.QueryRow(ctx, `SELECT `+colsSolicitud+` FROM solicitudes_verificacion WHERE id = $1 AND usuario_id = $2`, id, usuarioID).
		Scan(&s.ID, &s.UsuarioID, &s.Tipo, &s.NuevoValor, &s.CodigoHash, &s.Canal, &s.Destino, &s.ExpiraEn, &s.ReenviarDesde, &s.Intentos)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &s, err
}

func sumarIntento(ctx context.Context, q db.Q, id string) error {
	_, err := q.Exec(ctx, `UPDATE solicitudes_verificacion SET intentos = intentos + 1 WHERE id = $1`, id)
	return err
}

func borrarSolicitud(ctx context.Context, q db.Q, id string) error {
	_, err := q.Exec(ctx, `DELETE FROM solicitudes_verificacion WHERE id = $1`, id)
	return err
}
