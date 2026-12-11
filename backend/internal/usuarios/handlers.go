package usuarios

import (
	"net/http"

	"github.com/skinlaser/centraliza/internal/httpx"
)

// Rutas registra las APIs /auth/v1 y /usuarios/v1.
func (s *Servicio) Rutas(mux *http.ServeMux) {
	max := s.cfg.MaxJSONBytes
	if max > 1<<20 {
		max = 1 << 20 // estos cuerpos son pequeños
	}
	pub := func(h httpx.Handler) http.Handler { return h }
	aut := func(h httpx.Handler) http.Handler { return s.Autenticar(h) }

	// ── /auth/v1 ──
	mux.Handle("POST /auth/v1/sesiones", pub(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Correo, Contrasena string }
		if err := httpx.Decodificar(w, r, &b, max); err != nil {
			return err
		}
		ses, err := s.IniciarSesion(r.Context(), b.Correo, b.Contrasena, httpx.IP(r))
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusCreated, ses)
	}))
	mux.Handle("GET /auth/v1/sesiones/actual", aut(func(w http.ResponseWriter, r *http.Request) error {
		ses, err := s.SesionActual(r.Context())
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, ses)
	}))
	mux.Handle("POST /auth/v1/sesiones/actual/renovar", aut(func(w http.ResponseWriter, r *http.Request) error {
		ses, err := s.Renovar(r.Context())
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, ses)
	}))
	mux.Handle("DELETE /auth/v1/sesiones/actual", aut(func(w http.ResponseWriter, r *http.Request) error {
		if err := s.CerrarSesion(r.Context()); err != nil {
			return err
		}
		return httpx.SinContenido(w)
	}))
	mux.Handle("GET /auth/v1/registro/correo-disponible", aut(func(w http.ResponseWriter, r *http.Request) error {
		ok, err := s.CorreoDisponible(r.Context(), r.URL.Query().Get("correo"))
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]bool{"disponible": ok})
	}))
	mux.Handle("POST /auth/v1/contrasena/recuperacion", pub(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Correo string }
		if err := httpx.Decodificar(w, r, &b, max); err != nil {
			return err
		}
		if err := s.SolicitarRecuperacion(r.Context(), b.Correo, httpx.IP(r)); err != nil {
			return err
		}
		w.WriteHeader(http.StatusAccepted)
		return nil
	}))
	mux.Handle("POST /auth/v1/correo/recuperacion", pub(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Telefono, Canal string }
		if err := httpx.Decodificar(w, r, &b, max); err != nil {
			return err
		}
		if err := s.RecuperarCorreo(r.Context(), b.Telefono, b.Canal, httpx.IP(r)); err != nil {
			return err
		}
		w.WriteHeader(http.StatusAccepted)
		return nil
	}))
	mux.Handle("GET /auth/v1/contrasena/tokens/{token}", pub(func(w http.ResponseWriter, r *http.Request) error {
		p, exp, err := s.ValidarToken(r.Context(), r.PathValue("token"), httpx.IP(r))
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]string{"proposito": p, "expiraEn": exp})
	}))
	mux.Handle("POST /auth/v1/contrasena/restablecer", pub(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Token, Nueva string }
		if err := httpx.Decodificar(w, r, &b, max); err != nil {
			return err
		}
		if err := s.Restablecer(r.Context(), b.Token, b.Nueva); err != nil {
			return err
		}
		return httpx.SinContenido(w)
	}))
	mux.Handle("POST /auth/v1/contrasena/cambiar", aut(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ TokenConfirmacion, Actual, Nueva string }
		if err := httpx.Decodificar(w, r, &b, max); err != nil {
			return err
		}
		if err := s.Cambiar(r.Context(), b.TokenConfirmacion, b.Actual, b.Nueva); err != nil {
			return err
		}
		return httpx.SinContenido(w)
	}))

	// ── /usuarios/v1 (administración) ──
	mux.Handle("GET /usuarios/v1/usuarios", aut(func(w http.ResponseWriter, r *http.Request) error {
		pag, por := httpx.Pagina(r)
		p, err := s.Listar(r.Context(), r.URL.Query().Get("q"), pag, por)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, p)
	}))
	mux.Handle("POST /usuarios/v1/usuarios", aut(func(w http.ResponseWriter, r *http.Request) error {
		var d DatosCrear
		if err := httpx.Decodificar(w, r, &d, max); err != nil {
			return err
		}
		u, err := s.Crear(r.Context(), d)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusCreated, u)
	}))
	mux.Handle("PATCH /usuarios/v1/usuarios/{id}", aut(func(w http.ResponseWriter, r *http.Request) error {
		var c Cambios
		if err := httpx.Decodificar(w, r, &c, max); err != nil {
			return err
		}
		u, err := s.Actualizar(r.Context(), r.PathValue("id"), c)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, u)
	}))
	mux.Handle("DELETE /usuarios/v1/usuarios/{id}", aut(func(w http.ResponseWriter, r *http.Request) error {
		if err := s.Eliminar(r.Context(), r.PathValue("id")); err != nil {
			return err
		}
		return httpx.SinContenido(w)
	}))

	// ── /usuarios/v1/yo (perfil propio) ──
	mux.Handle("PATCH /usuarios/v1/yo", aut(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ NombreUsuario *string }
		if err := httpx.Decodificar(w, r, &b, max); err != nil {
			return err
		}
		u, err := s.ActualizarPerfil(r.Context(), b.NombreUsuario)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, u)
	}))
	mux.Handle("PUT /usuarios/v1/yo/preferencias", aut(func(w http.ResponseWriter, r *http.Request) error {
		var p Preferencias
		if err := httpx.Decodificar(w, r, &p, max); err != nil {
			return err
		}
		u, err := s.GuardarPreferencias(r.Context(), p)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, u)
	}))
	mux.Handle("POST /usuarios/v1/yo/contrasena/enlace", aut(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Modo string }
		if err := httpx.Decodificar(w, r, &b, max); err != nil {
			return err
		}
		if err := s.SolicitarEnlaceContrasena(r.Context(), b.Modo); err != nil {
			return err
		}
		w.WriteHeader(http.StatusAccepted)
		return nil
	}))
	mux.Handle("POST /usuarios/v1/yo/correo/solicitudes", aut(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ NuevoCorreo, Canal string }
		if err := httpx.Decodificar(w, r, &b, max); err != nil {
			return err
		}
		sol, err := s.SolicitarCambioCorreo(r.Context(), b.NuevoCorreo, b.Canal)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusCreated, sol)
	}))
	mux.Handle("POST /usuarios/v1/yo/telefono/solicitudes", aut(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ NuevoTelefono string }
		if err := httpx.Decodificar(w, r, &b, max); err != nil {
			return err
		}
		sol, err := s.SolicitarCambioTelefono(r.Context(), b.NuevoTelefono)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusCreated, sol)
	}))
	mux.Handle("POST /usuarios/v1/yo/solicitudes/{id}/reenviar", aut(func(w http.ResponseWriter, r *http.Request) error {
		sol, err := s.ReenviarCodigo(r.Context(), r.PathValue("id"))
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, sol)
	}))
	mux.Handle("POST /usuarios/v1/yo/solicitudes/{id}/confirmar", aut(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Codigo string }
		if err := httpx.Decodificar(w, r, &b, max); err != nil {
			return err
		}
		u, err := s.ConfirmarCodigo(r.Context(), r.PathValue("id"), b.Codigo)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, u)
	}))
}
