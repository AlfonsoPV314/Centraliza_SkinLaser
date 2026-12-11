package usuarios

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/skinlaser/centraliza/internal/apperr"
	"github.com/skinlaser/centraliza/internal/auditoria"
	"github.com/skinlaser/centraliza/internal/config"
	"github.com/skinlaser/centraliza/internal/db"
	"github.com/skinlaser/centraliza/internal/domain"
	"github.com/skinlaser/centraliza/internal/httpx"
	"github.com/skinlaser/centraliza/internal/notificaciones"
	"github.com/skinlaser/centraliza/internal/principal"
)

const (
	vigenciaEnlace    = 30 * time.Minute
	vigenciaCodigo    = 5 * time.Minute
	esperaReenvio     = 30 * time.Second
	maxIntentosCodigo = 5
	costeBcrypt       = 12
	maxBytesClave     = 72 // límite de bcrypt
)

type Servicio struct {
	pool *pgxpool.Pool
	cfg  *config.Config
	aud  *auditoria.Servicio
	not  *notificaciones.Servicio

	limLogin       *httpx.Limitador // por IP + correo
	limLoginCorreo *httpx.Limitador // por correo (ataques distribuidos)
	limSolicitudes *httpx.Limitador // recuperaciones por IP
	hashFalso      []byte           // para que «usuario inexistente» tarde lo mismo que «clave incorrecta»
}

func Nuevo(pool *pgxpool.Pool, cfg *config.Config, aud *auditoria.Servicio, not *notificaciones.Servicio) *Servicio {
	h, _ := bcrypt.GenerateFromPassword([]byte("relleno-sin-uso"), costeBcrypt)
	return &Servicio{
		pool: pool, cfg: cfg, aud: aud, not: not,
		limLogin:       httpx.NuevoLimitador(8, 15*time.Minute),
		limLoginCorreo: httpx.NuevoLimitador(20, 15*time.Minute),
		limSolicitudes: httpx.NuevoLimitador(10, 15*time.Minute),
		hashFalso:      h,
	}
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func codigoAleatorio() string {
	n, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%06d", 100000+n.Int64())
}

func hashCodigo(solicitudID, codigo string) string { return hashToken(solicitudID + ":" + codigo) }

func hashearClave(c string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(c), costeBcrypt)
	return string(h), err
}

func (s *Servicio) actor(u *registro) *auditoria.Actor {
	return &auditoria.Actor{ID: u.ID, Nombre: u.NombreUsuario}
}

// ───────────────────────── Sesiones ─────────────────────────

func (s *Servicio) nuevaSesion(ctx context.Context, u *registro) (*Sesion, error) {
	token := httpx.IDAleatorio("s-", 32)
	exp := time.Now().Add(s.cfg.SesionInactividad)
	if err := crearSesion(ctx, s.pool, hashToken(token), u.ID, exp); err != nil {
		return nil, err
	}
	return &Sesion{Token: token, Usuario: u.Usuario, ExpiraEn: db.ISO(exp)}, nil
}

func (s *Servicio) IniciarSesion(ctx context.Context, correo, contrasena, ip string) (*Sesion, error) {
	correo = domain.NormalizarCorreo(correo)
	kIP, kCorreo := ip+"|"+correo, correo
	if s.limLogin.Bloqueado(kIP) || s.limLoginCorreo.Bloqueado(kCorreo) {
		return nil, apperr.Limite("Demasiados intentos fallidos. Espere unos minutos antes de volver a intentar.")
	}
	u, err := porCorreo(ctx, s.pool, correo)
	if err != nil {
		return nil, err
	}
	hash := s.hashFalso
	if u != nil {
		hash = []byte(u.Hash)
	}
	okClave := bcrypt.CompareHashAndPassword(hash, []byte(contrasena)) == nil
	if u == nil || !okClave {
		s.limLogin.Registrar(kIP)
		s.limLoginCorreo.Registrar(kCorreo)
		return nil, apperr.NoAutenticado("El correo o la contraseña no coinciden. Revíselos e intente de nuevo.").
			ConTipo("credenciales-invalidas")
	}
	if !u.Activo {
		return nil, apperr.SinPermisos("Su cuenta está desactivada. Contacte al administrador del sistema.").
			ConTipo("cuenta-desactivada").ConEstado(423)
	}
	s.limLogin.Olvidar(kIP)
	ses, err := s.nuevaSesion(ctx, u)
	if err != nil {
		return nil, err
	}
	s.aud.Registrar(ctx, s.actor(u), "ingreso", "Ingresó al sistema", "")
	return ses, nil
}

// Autenticar es el middleware que exige una sesión vigente y deja la identidad en el contexto.
func (s *Servicio) Autenticar(sig http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := httpx.Token(r)
		if token == "" {
			httpx.Error(w, r, apperr.NoAutenticado("Su sesión expiró. Inicie sesión nuevamente."))
			return
		}
		u, exp, err := sesionPorHash(r.Context(), s.pool, hashToken(token))
		switch {
		case err != nil:
			httpx.Error(w, r, err)
			return
		case u == nil || exp.Before(time.Now()):
			httpx.Error(w, r, apperr.NoAutenticado("Su sesión expiró. Inicie sesión nuevamente."))
			return
		case !u.Activo:
			httpx.Error(w, r, apperr.NoAutenticado("Su cuenta no está disponible. Contacte al administrador."))
			return
		}
		ctx := principal.Con(r.Context(), principal.Principal{
			ID: u.ID, NombreUsuario: u.NombreUsuario, Rol: u.Rol, Token: token,
		})
		sig.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Servicio) SesionActual(ctx context.Context) (*Sesion, error) {
	p, err := principal.Exigir(ctx)
	if err != nil {
		return nil, err
	}
	u, exp, err := sesionPorHash(ctx, s.pool, hashToken(p.Token))
	if err != nil || u == nil {
		return nil, apperr.NoAutenticado("Su sesión expiró. Inicie sesión nuevamente.")
	}
	return &Sesion{Token: p.Token, Usuario: u.Usuario, ExpiraEn: db.ISO(exp)}, nil
}

func (s *Servicio) Renovar(ctx context.Context) (*Sesion, error) {
	p, err := principal.Exigir(ctx)
	if err != nil {
		return nil, err
	}
	exp := time.Now().Add(s.cfg.SesionInactividad)
	if err := renovarSesion(ctx, s.pool, hashToken(p.Token), exp); err != nil {
		return nil, err
	}
	return s.SesionActual(ctx)
}

func (s *Servicio) CerrarSesion(ctx context.Context) error {
	p, err := principal.Exigir(ctx)
	if err != nil {
		return err
	}
	return borrarSesion(ctx, s.pool, hashToken(p.Token))
}

func (s *Servicio) CorreoDisponible(ctx context.Context, correo string) (bool, error) {
	u, err := porCorreo(ctx, s.pool, domain.NormalizarCorreo(correo))
	return u == nil, err
}

// ───────────────────────── Contraseña ─────────────────────────

func (s *Servicio) enlace(ruta, token string) string {
	return s.cfg.URLFrontend + ruta + "?token=" + token
}

// enviarEnlaceContrasena crea un token de un solo uso y lo envía por correo.
func (s *Servicio) enviarEnlaceContrasena(ctx context.Context, u *registro, proposito string) error {
	token := httpx.IDAleatorio("t-", 32)
	if err := crearToken(ctx, s.pool, hashToken(token), u.ID, proposito, time.Now().Add(vigenciaEnlace)); err != nil {
		return err
	}
	ruta, asunto, cuerpo := "/restablecer", "Recupere su contraseña",
		fmt.Sprintf("Hola %s: recibimos una solicitud para restablecer su contraseña. El enlace vence en 30 minutos. Si no fue usted, ignore este mensaje.", u.NombreUsuario)
	if proposito == "confirmacion" {
		ruta, asunto = "/cambiar-contrasena", "Confirme el cambio de contraseña"
		cuerpo = fmt.Sprintf("Hola %s: para cambiar su contraseña abra el enlace e ingrese su contraseña actual y la nueva. Vence en 30 minutos.", u.NombreUsuario)
	}
	enlace := s.enlace(ruta, token)
	return s.not.Enviar(ctx, notificaciones.Mensaje{Canal: "correo", Destino: u.Correo, Asunto: asunto, Cuerpo: cuerpo, Enlace: &enlace})
}

// SolicitarRecuperacion responde siempre igual para no revelar qué correos existen.
func (s *Servicio) SolicitarRecuperacion(ctx context.Context, correo, ip string) error {
	if s.limSolicitudes.Bloqueado(ip) {
		return apperr.Limite("Demasiadas solicitudes. Espere unos minutos antes de volver a intentar.")
	}
	s.limSolicitudes.Registrar(ip)
	u, err := porCorreo(ctx, s.pool, domain.NormalizarCorreo(correo))
	if err != nil {
		return err
	}
	if u != nil && u.Activo {
		// En segundo plano: así la respuesta tarda lo mismo exista o no la cuenta.
		go func() {
			c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := s.enviarEnlaceContrasena(c, u, "recuperacion"); err != nil {
				slog.Error("no se pudo enviar el enlace de recuperación", "error", err)
			}
		}()
	}
	return nil
}

func (s *Servicio) RecuperarCorreo(ctx context.Context, telefono, canal, ip string) error {
	if canal != "sms" && canal != "whatsapp" {
		return apperr.Validacion("El canal debe ser SMS o WhatsApp.").ConCampo("canal")
	}
	if s.limSolicitudes.Bloqueado(ip) {
		return apperr.Limite("Demasiadas solicitudes. Espere unos minutos antes de volver a intentar.")
	}
	s.limSolicitudes.Registrar(ip)
	n := domain.NormalizarTelefono(telefono)
	if n == "" {
		return nil
	}
	us, err := porTelefono(ctx, s.pool, n)
	if err != nil {
		return err
	}
	for _, u := range us {
		s.not.EnviarAsync(notificaciones.Mensaje{
			Canal: canal, Destino: n, Asunto: "Su correo de acceso",
			Cuerpo: fmt.Sprintf("Su cuenta en el sistema está asociada al correo %s.", domain.EnmascararCorreo(u.Correo)),
		})
	}
	return nil
}

func (s *Servicio) ValidarToken(ctx context.Context, token, ip string) (proposito, expiraEn string, err error) {
	if s.limSolicitudes.Bloqueado("tok|" + ip) {
		return "", "", apperr.Limite("Demasiados intentos. Espere unos minutos.")
	}
	t, err := obtenerToken(ctx, s.pool, hashToken(token))
	if err != nil {
		return "", "", err
	}
	if t == nil || t.Usado {
		s.limSolicitudes.Registrar("tok|" + ip)
		return "", "", apperr.NoEncontrado("El enlace no es válido o ya fue usado. Solicite uno nuevo.")
	}
	if t.ExpiraEn.Before(time.Now()) {
		return "", "", apperr.Expirado("El enlace expiró. Solicite uno nuevo.")
	}
	return t.Proposito, db.ISO(t.ExpiraEn), nil
}

func validarClaveNueva(nueva, campo string) error {
	if len(nueva) > maxBytesClave {
		return apperr.Validacion("La contraseña es demasiado larga (máximo 72 caracteres).").ConCampo(campo)
	}
	if !domain.ContrasenaSegura(nueva) {
		return apperr.Validacion("La contraseña no cumple los requisitos de seguridad.").ConCampo(campo)
	}
	return nil
}

func (s *Servicio) Restablecer(ctx context.Context, token, nueva string) error {
	if err := validarClaveNueva(nueva, "nueva"); err != nil {
		return err
	}
	th := hashToken(token)
	t, err := obtenerToken(ctx, s.pool, th)
	if err != nil {
		return err
	}
	if t == nil || t.Usado || t.ExpiraEn.Before(time.Now()) || t.Proposito != "recuperacion" {
		return apperr.Expirado("El enlace expiró o ya fue usado. Solicite uno nuevo.")
	}
	hash, err := hashearClave(nueva)
	if err != nil {
		return err
	}
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		if ok, err := consumirToken(ctx, tx, th); err != nil {
			return err
		} else if !ok {
			return apperr.Expirado("El enlace expiró o ya fue usado. Solicite uno nuevo.")
		}
		if _, err := tx.Exec(ctx, `UPDATE usuarios SET hash = $2 WHERE id = $1`, t.UsuarioID, hash); err != nil {
			return err
		}
		return borrarSesionesDe(ctx, tx, t.UsuarioID, "")
	})
}

func (s *Servicio) Cambiar(ctx context.Context, tokenConfirmacion, actual, nueva string) error {
	p, err := principal.Exigir(ctx)
	if err != nil {
		return err
	}
	u, err := porID(ctx, s.pool, p.ID)
	if err != nil || u == nil {
		return apperr.NoAutenticado("Su sesión expiró. Inicie sesión nuevamente.")
	}
	th := hashToken(tokenConfirmacion)
	t, err := obtenerToken(ctx, s.pool, th)
	if err != nil {
		return err
	}
	if t == nil || t.Usado || t.ExpiraEn.Before(time.Now()) || t.UsuarioID != u.ID || t.Proposito != "confirmacion" {
		return apperr.Expirado("El enlace de confirmación expiró o no corresponde a su cuenta. Solicite uno nuevo desde su perfil.")
	}
	if bcrypt.CompareHashAndPassword([]byte(u.Hash), []byte(actual)) != nil {
		return apperr.Validacion("La contraseña actual no es correcta.").ConTipo("contrasena-incorrecta").ConCampo("actual")
	}
	if err := validarClaveNueva(nueva, "nueva"); err != nil {
		return apperr.Validacion("La nueva contraseña no cumple los requisitos de seguridad.").ConCampo("nueva")
	}
	hash, err := hashearClave(nueva)
	if err != nil {
		return err
	}
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		if ok, err := consumirToken(ctx, tx, th); err != nil {
			return err
		} else if !ok {
			return apperr.Expirado("El enlace de confirmación expiró o ya fue usado. Solicite uno nuevo desde su perfil.")
		}
		if _, err := tx.Exec(ctx, `UPDATE usuarios SET hash = $2 WHERE id = $1`, u.ID, hash); err != nil {
			return err
		}
		// Se cierran las demás sesiones: si alguien más tenía acceso, deja de tenerlo.
		return borrarSesionesDe(ctx, tx, u.ID, hashToken(p.Token))
	})
}

// ───────────────────────── Administración de usuarios ─────────────────────────

func normalizarNombre(n string) string { return domain.LimpiarOriginal(n) }

func (s *Servicio) Listar(ctx context.Context, q string, pagina, porPagina int) (*Pagina, error) {
	if _, err := principal.ExigirAdmin(ctx); err != nil {
		return nil, err
	}
	todos, err := todos(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	var filtrados []Usuario
	for _, u := range todos {
		if domain.CoincideBusqueda([]string{u.NombreUsuario, u.Correo, u.Telefono}, q) {
			filtrados = append(filtrados, u)
		}
	}
	sort.Slice(filtrados, func(i, j int) bool {
		return domain.NormalizarTexto(filtrados[i].NombreUsuario) < domain.NormalizarTexto(filtrados[j].NombreUsuario)
	})
	ini := min((pagina-1)*porPagina, len(filtrados))
	fin := min(ini+porPagina, len(filtrados))
	items := filtrados[ini:fin]
	if items == nil {
		items = []Usuario{}
	}
	return &Pagina{Items: items, Total: len(filtrados), Pagina: pagina, PorPagina: porPagina}, nil
}

type DatosCrear struct {
	NombreUsuario      string `json:"nombreUsuario"`
	Correo             string `json:"correo"`
	Telefono           string `json:"telefono"`
	Rol                string `json:"rol"`
	ContrasenaTemporal string `json:"contrasenaTemporal"`
}

func validarRol(rol string) error {
	if rol != "administrador" && rol != "usuario" {
		return apperr.Validacion("El rol debe ser administrador o usuario.").ConCampo("rol")
	}
	return nil
}

func validarNombreUsuario(n string) error {
	if len([]rune(n)) < 3 {
		return apperr.Validacion("El nombre de usuario debe tener al menos 3 caracteres.").ConCampo("nombreUsuario")
	}
	if len([]rune(n)) > 80 {
		return apperr.Validacion("El nombre de usuario es demasiado largo (máximo 80 caracteres).").ConCampo("nombreUsuario")
	}
	return nil
}

func (s *Servicio) Crear(ctx context.Context, d DatosCrear) (*Usuario, error) {
	admin, err := principal.ExigirAdmin(ctx)
	if err != nil {
		return nil, err
	}
	nombre := normalizarNombre(d.NombreUsuario)
	if err := validarNombreUsuario(nombre); err != nil {
		return nil, err
	}
	if err := validarRol(d.Rol); err != nil {
		return nil, err
	}
	correo := domain.NormalizarCorreo(d.Correo)
	if !domain.CorreoValido(correo) {
		return nil, apperr.Validacion("El correo no tiene un formato válido.").ConCampo("correo")
	}
	if !domain.CelularValido(d.Telefono) {
		return nil, apperr.Validacion("El teléfono debe ser un celular chileno (+56 9 XXXX XXXX).").ConCampo("telefono")
	}
	if err := validarClaveNueva(d.ContrasenaTemporal, "contrasenaTemporal"); err != nil {
		return nil, err
	}
	hash, err := hashearClave(d.ContrasenaTemporal)
	if err != nil {
		return nil, err
	}
	u := registro{Usuario: Usuario{
		ID: httpx.IDAleatorio("u-", 12), NombreUsuario: nombre, Correo: correo,
		Telefono: domain.NormalizarTelefono(d.Telefono), Rol: d.Rol, Activo: true,
		Preferencias: PreferenciasIniciales,
	}, Hash: hash}
	if err := insertar(ctx, s.pool, u); err != nil {
		if db.EsViolacionUnica(err) {
			return nil, apperr.Conflicto("Ya existe una cuenta con ese correo.").ConTipo("correo-existente").ConCampo("correo")
		}
		return nil, err
	}
	creado, _ := porID(ctx, s.pool, u.ID)
	if creado == nil {
		creado = &u
	}
	if err := s.not.Enviar(ctx, notificaciones.Mensaje{
		Canal: "correo", Destino: correo, Asunto: "Invitación al sistema",
		Cuerpo: fmt.Sprintf("Hola %s: un administrador creó su cuenta. Su contraseña temporal es %s; cámbiela al ingresar.", nombre, d.ContrasenaTemporal),
	}); err != nil {
		slog.Error("no se pudo enviar la invitación", "error", err)
	}
	s.aud.Registrar(ctx, &auditoria.Actor{ID: admin.ID, Nombre: admin.NombreUsuario}, "usuario",
		"Creó la cuenta de "+nombre, "Rol: "+d.Rol)
	return &creado.Usuario, nil
}

type Cambios struct {
	NombreUsuario *string `json:"nombreUsuario"`
	Correo        *string `json:"correo"`
	Telefono      *string `json:"telefono"`
	Rol           *string `json:"rol"`
	Activo        *bool   `json:"activo"`
}

func (s *Servicio) Actualizar(ctx context.Context, id string, c Cambios) (*Usuario, error) {
	admin, err := principal.ExigirAdmin(ctx)
	if err != nil {
		return nil, err
	}
	var out *registro
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		u, err := escanear(tx.QueryRow(ctx, `SELECT `+colsUsuario+` FROM usuarios WHERE id = $1 FOR UPDATE`, id))
		if err != nil {
			return err
		}
		if u == nil {
			return apperr.NoEncontrado("El usuario ya no existe.")
		}
		pierdeAdmin := (c.Activo != nil && !*c.Activo) || (c.Rol != nil && *c.Rol == "usuario")
		if pierdeAdmin && id == admin.ID {
			return apperr.Conflicto("No puede desactivarse ni quitarse el rol de administrador a sí mismo.")
		}
		if pierdeAdmin && u.Rol == "administrador" && u.Activo {
			if n, err := contarAdminsActivos(ctx, tx, id); err != nil {
				return err
			} else if n == 0 {
				return apperr.Conflicto("Debe quedar al menos un administrador activo.")
			}
		}
		antes := u.Activo
		if c.NombreUsuario != nil {
			n := normalizarNombre(*c.NombreUsuario)
			if err := validarNombreUsuario(n); err != nil {
				return err
			}
			u.NombreUsuario = n
		}
		if c.Correo != nil {
			co := domain.NormalizarCorreo(*c.Correo)
			if !domain.CorreoValido(co) {
				return apperr.Validacion("El correo no tiene un formato válido.").ConCampo("correo")
			}
			u.Correo = co
		}
		if c.Telefono != nil {
			if !domain.CelularValido(*c.Telefono) {
				return apperr.Validacion("El teléfono debe ser un celular chileno (+56 9 XXXX XXXX).").ConCampo("telefono")
			}
			u.Telefono = domain.NormalizarTelefono(*c.Telefono)
		}
		if c.Rol != nil {
			if err := validarRol(*c.Rol); err != nil {
				return err
			}
			u.Rol = *c.Rol
		}
		if c.Activo != nil {
			u.Activo = *c.Activo
		}
		if err := guardar(ctx, tx, *u); err != nil {
			if db.EsViolacionUnica(err) {
				return apperr.Conflicto("Ya existe una cuenta con ese correo.").ConTipo("correo-existente").ConCampo("correo")
			}
			return err
		}
		if !u.Activo || (c.Rol != nil) {
			// Desactivar o cambiar el rol obliga a iniciar sesión de nuevo.
			if err := borrarSesionesDe(ctx, tx, id, ""); err != nil {
				return err
			}
		}
		out = u
		accion := "Editó la cuenta de " + u.NombreUsuario
		switch {
		case c.Activo != nil && !*c.Activo:
			accion = "Desactivó a " + u.NombreUsuario
		case c.Activo != nil && *c.Activo && !antes:
			accion = "Activó a " + u.NombreUsuario
		}
		s.aud.Registrar(ctx, &auditoria.Actor{ID: admin.ID, Nombre: admin.NombreUsuario}, "usuario", accion, "")
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out.Usuario, nil
}

func (s *Servicio) Eliminar(ctx context.Context, id string) error {
	admin, err := principal.ExigirAdmin(ctx)
	if err != nil {
		return err
	}
	if id == admin.ID {
		return apperr.Conflicto("No puede eliminar su propia cuenta.").ConTipo("no-puede-eliminarse-a-si-mismo")
	}
	u, err := porID(ctx, s.pool, id)
	if err != nil || u == nil {
		return err // ya no existe: la eliminación es idempotente
	}
	if u.Rol == "administrador" && u.Activo {
		if n, err := contarAdminsActivos(ctx, s.pool, id); err != nil {
			return err
		} else if n == 0 {
			return apperr.Conflicto("Debe quedar al menos un administrador activo.")
		}
	}
	if err := eliminar(ctx, s.pool, id); err != nil { // las sesiones caen por ON DELETE CASCADE
		return err
	}
	s.aud.Registrar(ctx, &auditoria.Actor{ID: admin.ID, Nombre: admin.NombreUsuario}, "usuario", "Eliminó la cuenta de "+u.NombreUsuario, "")
	return nil
}

// ───────────────────────── Perfil propio ─────────────────────────

func (s *Servicio) yo(ctx context.Context) (*registro, error) {
	p, err := principal.Exigir(ctx)
	if err != nil {
		return nil, err
	}
	u, err := porID(ctx, s.pool, p.ID)
	if err != nil {
		return nil, err
	}
	if u == nil || !u.Activo {
		return nil, apperr.NoAutenticado("Su cuenta no está disponible. Contacte al administrador.")
	}
	return u, nil
}

func (s *Servicio) ActualizarPerfil(ctx context.Context, nombre *string) (*Usuario, error) {
	u, err := s.yo(ctx)
	if err != nil {
		return nil, err
	}
	if nombre != nil {
		n := normalizarNombre(*nombre)
		if err := validarNombreUsuario(n); err != nil {
			return nil, err
		}
		u.NombreUsuario = n
		if err := guardar(ctx, s.pool, *u); err != nil {
			return nil, err
		}
	}
	return &u.Usuario, nil
}

func (s *Servicio) GuardarPreferencias(ctx context.Context, pr Preferencias) (*Usuario, error) {
	u, err := s.yo(ctx)
	if err != nil {
		return nil, err
	}
	if pr.Tema != "claro" && pr.Tema != "oscuro" {
		return nil, apperr.Validacion("El tema debe ser claro u oscuro.").ConCampo("tema")
	}
	if pr.VistaPlantillas != "tarjetas" && pr.VistaPlantillas != "filas" {
		return nil, apperr.Validacion("La vista de plantillas debe ser tarjetas o filas.").ConCampo("vistaPlantillas")
	}
	if pr.PorPagina < 1 || pr.PorPagina > 200 {
		return nil, apperr.Validacion("Las filas por página deben estar entre 1 y 200.").ConCampo("porPagina")
	}
	if pr.CarpetaDescarga != nil && len([]rune(*pr.CarpetaDescarga)) > 255 {
		return nil, apperr.Validacion("El nombre de la carpeta es demasiado largo.").ConCampo("carpetaDescarga")
	}
	u.Preferencias = pr
	if err := guardar(ctx, s.pool, *u); err != nil {
		return nil, err
	}
	return &u.Usuario, nil
}

func (s *Servicio) SolicitarEnlaceContrasena(ctx context.Context, modo string) error {
	u, err := s.yo(ctx)
	if err != nil {
		return err
	}
	if modo != "recuperacion" && modo != "confirmacion" {
		return apperr.Validacion("El modo debe ser recuperacion o confirmacion.").ConCampo("modo")
	}
	return s.enviarEnlaceContrasena(ctx, u, modo)
}

func (s *Servicio) enviarCodigo(ctx context.Context, sol solicitud, codigo string) error {
	texto := "confirmar el cambio de su teléfono"
	if sol.Tipo == "correo" {
		texto = "confirmar el cambio de su correo"
	}
	return s.not.Enviar(ctx, notificaciones.Mensaje{
		Canal: sol.Canal, Destino: sol.Destino, Asunto: "Código de verificación",
		Cuerpo: fmt.Sprintf("Su código para %s es %s. Vence en %d minutos. No lo comparta con nadie.", texto, codigo, int(vigenciaCodigo.Minutes())),
		Codigo: &codigo,
	})
}

func aSolicitud(s solicitud) *SolicitudVerificacion {
	dest := domain.EnmascararTelefono(s.Destino)
	if s.Canal == "correo" {
		dest = domain.EnmascararCorreo(s.Destino)
	}
	return &SolicitudVerificacion{SolicitudID: s.ID, DestinoEnmascarado: dest, Canal: s.Canal,
		ExpiraEn: db.ISO(s.ExpiraEn), ReenviarDesde: db.ISO(s.ReenviarDesde)}
}

func (s *Servicio) nuevaSolicitud(ctx context.Context, u *registro, tipo, nuevo, canal, destino string) (*SolicitudVerificacion, error) {
	id := httpx.IDAleatorio("v-", 12)
	codigo := codigoAleatorio()
	sol := solicitud{ID: id, UsuarioID: u.ID, Tipo: tipo, NuevoValor: nuevo, CodigoHash: hashCodigo(id, codigo),
		Canal: canal, Destino: destino, ExpiraEn: time.Now().Add(vigenciaCodigo), ReenviarDesde: time.Now().Add(esperaReenvio)}
	if err := guardarSolicitud(ctx, s.pool, sol); err != nil {
		return nil, err
	}
	if err := s.enviarCodigo(ctx, sol, codigo); err != nil {
		return nil, err
	}
	return aSolicitud(sol), nil
}

func (s *Servicio) SolicitarCambioCorreo(ctx context.Context, nuevoCorreo, canal string) (*SolicitudVerificacion, error) {
	u, err := s.yo(ctx)
	if err != nil {
		return nil, err
	}
	if canal != "sms" && canal != "whatsapp" {
		return nil, apperr.Validacion("El canal debe ser SMS o WhatsApp.").ConCampo("canal")
	}
	correo := domain.NormalizarCorreo(nuevoCorreo)
	if !domain.CorreoValido(correo) {
		return nil, apperr.Validacion("El nuevo correo no tiene un formato válido.").ConCampo("correo")
	}
	if correo == u.Correo {
		return nil, apperr.Validacion("El nuevo correo es igual al actual.").ConCampo("correo")
	}
	if otro, err := porCorreo(ctx, s.pool, correo); err != nil {
		return nil, err
	} else if otro != nil {
		return nil, apperr.Conflicto("Ese correo ya está en uso por otra cuenta.").ConCampo("correo")
	}
	return s.nuevaSolicitud(ctx, u, "correo", correo, canal, u.Telefono)
}

func (s *Servicio) SolicitarCambioTelefono(ctx context.Context, nuevoTelefono string) (*SolicitudVerificacion, error) {
	u, err := s.yo(ctx)
	if err != nil {
		return nil, err
	}
	if !domain.CelularValido(nuevoTelefono) {
		return nil, apperr.Validacion("El teléfono debe ser un celular chileno (+56 9 XXXX XXXX).").ConCampo("telefono")
	}
	tel := domain.NormalizarTelefono(nuevoTelefono)
	if tel == u.Telefono {
		return nil, apperr.Validacion("El nuevo teléfono es igual al actual.").ConCampo("telefono")
	}
	return s.nuevaSolicitud(ctx, u, "telefono", tel, "correo", u.Correo)
}

func (s *Servicio) ReenviarCodigo(ctx context.Context, id string) (*SolicitudVerificacion, error) {
	u, err := s.yo(ctx)
	if err != nil {
		return nil, err
	}
	sol, err := obtenerSolicitud(ctx, s.pool, id, u.ID)
	if err != nil {
		return nil, err
	}
	if sol == nil {
		return nil, apperr.NoEncontrado("La solicitud ya no existe. Comience de nuevo.")
	}
	if sol.ReenviarDesde.After(time.Now()) {
		return nil, apperr.Limite("Espere unos segundos antes de pedir otro código.")
	}
	codigo := codigoAleatorio()
	sol.CodigoHash = hashCodigo(sol.ID, codigo)
	sol.ExpiraEn = time.Now().Add(vigenciaCodigo)
	sol.ReenviarDesde = time.Now().Add(esperaReenvio)
	sol.Intentos = 0
	if err := guardarSolicitud(ctx, s.pool, *sol); err != nil {
		return nil, err
	}
	if err := s.enviarCodigo(ctx, *sol, codigo); err != nil {
		return nil, err
	}
	return aSolicitud(*sol), nil
}

func (s *Servicio) ConfirmarCodigo(ctx context.Context, id, codigo string) (*Usuario, error) {
	u, err := s.yo(ctx)
	if err != nil {
		return nil, err
	}
	sol, err := obtenerSolicitud(ctx, s.pool, id, u.ID)
	if err != nil {
		return nil, err
	}
	if sol == nil {
		return nil, apperr.NoEncontrado("La solicitud ya no existe. Comience de nuevo.")
	}
	if sol.ExpiraEn.Before(time.Now()) {
		return nil, apperr.Expirado("El código expiró. Pida uno nuevo con «Reenviar código».").ConTipo("codigo-expirado")
	}
	if sol.Intentos >= maxIntentosCodigo {
		return nil, apperr.Limite("Demasiados intentos. Pida un código nuevo.")
	}
	esperado, _ := hex.DecodeString(sol.CodigoHash)
	recibido, _ := hex.DecodeString(hashCodigo(sol.ID, strings.TrimSpace(codigo)))
	if subtle.ConstantTimeCompare(esperado, recibido) != 1 {
		if err := sumarIntento(ctx, s.pool, sol.ID); err != nil {
			return nil, err
		}
		quedan := maxIntentosCodigo - sol.Intentos - 1
		return nil, apperr.Validacion(fmt.Sprintf("El código no es correcto. Le quedan %d intentos.", quedan)).ConTipo("codigo-incorrecto")
	}
	if sol.Tipo == "correo" {
		u.Correo, u.CorreoVerificado = sol.NuevoValor, true
	} else {
		u.Telefono = sol.NuevoValor
	}
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := guardar(ctx, tx, *u); err != nil {
			return err
		}
		return borrarSolicitud(ctx, tx, sol.ID)
	})
	if db.EsViolacionUnica(err) {
		return nil, apperr.Conflicto("Ese correo ya está en uso por otra cuenta.").ConCampo("correo")
	}
	if err != nil {
		return nil, err
	}
	return &u.Usuario, nil
}

// ───────────────────────── Arranque ─────────────────────────

// Sembrar crea la cuenta administradora inicial (y las de demostración si se pidió) solo si no hay usuarios.
func (s *Servicio) Sembrar(ctx context.Context) error {
	n, err := contarUsuarios(ctx, s.pool)
	if err != nil || n > 0 {
		return err
	}
	crear := func(correo, clave, nombre, tel, rol string) error {
		if !domain.CelularValido(tel) {
			tel = "+56900000000"
		}
		h, err := hashearClave(clave)
		if err != nil {
			return err
		}
		return insertar(ctx, s.pool, registro{Hash: h, Usuario: Usuario{
			ID: httpx.IDAleatorio("u-", 12), NombreUsuario: nombre, Correo: domain.NormalizarCorreo(correo),
			Telefono: domain.NormalizarTelefono(tel), Rol: rol, Activo: true, CorreoVerificado: true,
			Preferencias: PreferenciasIniciales,
		}})
	}
	switch {
	case s.cfg.SembrarDemo:
		slog.Warn("sembrando cuentas de DEMOSTRACIÓN con contraseña conocida: no usar en producción")
		if err := crear("admin@skinlaser.cl", "SkinLaser#2025", "Fabricio Guaya", "+56987654321", "administrador"); err != nil {
			return err
		}
		return crear("usuario@skinlaser.cl", "SkinLaser#2025", "Matías Rojas", "+56912345678", "usuario")
	case s.cfg.AdminCorreo != "" && s.cfg.AdminContrasena != "":
		if !domain.CorreoValido(s.cfg.AdminCorreo) {
			return fmt.Errorf("ADMIN_CORREO no es un correo válido")
		}
		if err := validarClaveNueva(s.cfg.AdminContrasena, "ADMIN_CONTRASENA"); err != nil {
			return fmt.Errorf("ADMIN_CONTRASENA no cumple los requisitos (10+ caracteres, mayúscula, minúscula, número y símbolo)")
		}
		slog.Info("creando la cuenta administradora inicial", "correo", s.cfg.AdminCorreo)
		return crear(s.cfg.AdminCorreo, s.cfg.AdminContrasena, s.cfg.AdminNombre, s.cfg.AdminTelefono, "administrador")
	}
	slog.Warn("no hay usuarios: defina ADMIN_CORREO y ADMIN_CONTRASENA para crear el primer administrador")
	return nil
}

// LimpiarCaducados borra sesiones y tokens vencidos; se invoca periódicamente.
func (s *Servicio) LimpiarCaducados(ctx context.Context) {
	if err := purgarSesiones(ctx, s.pool); err != nil {
		slog.Error("no se pudieron purgar sesiones vencidas", "error", err)
	}
}
