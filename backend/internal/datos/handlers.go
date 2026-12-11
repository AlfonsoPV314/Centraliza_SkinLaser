package datos

import (
	"net/http"
	"strconv"

	"github.com/skinlaser/centraliza/internal/domain"
	"github.com/skinlaser/centraliza/internal/httpx"
)

// Rutas registra la API /datos/v1.
func (s *Servicio) Rutas(mux *http.ServeMux, auth func(http.Handler) http.Handler, maxJSON int64) {
	h := func(f func(w http.ResponseWriter, r *http.Request) error) http.Handler {
		return auth(httpx.Handler(f))
	}
	ok := func(w http.ResponseWriter, v any, err error) error {
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, v)
	}

	mux.Handle("GET /datos/v1/estado", h(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.Estado(r.Context())
		return ok(w, v, err)
	}))
	mux.Handle("GET /datos/v1/columnas", h(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.Columnas(r.Context())
		return ok(w, v, err)
	}))
	mux.Handle("GET /datos/v1/columnas/uso", h(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.UsoColumnas(r.Context())
		return ok(w, v, err)
	}))
	mux.Handle("GET /datos/v1/columnas/{clave}/valores", h(func(w http.ResponseWriter, r *http.Request) error {
		lim, _ := strconv.Atoi(r.URL.Query().Get("limite"))
		v, err := s.ValoresDistintos(r.Context(), r.PathValue("clave"), lim)
		return ok(w, v, err)
	}))
	mux.Handle("DELETE /datos/v1/columnas/{clave}", h(func(w http.ResponseWriter, r *http.Request) error {
		n, err := s.EliminarColumna(r.Context(), r.PathValue("clave"))
		return ok(w, map[string]int{"filas": n}, err)
	}))

	mux.Handle("POST /datos/v1/duplicados/consulta", h(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Claves []string }
		if err := httpx.Decodificar(w, r, &b, maxJSON); err != nil {
			return err
		}
		v, err := s.BuscarPorClaves(r.Context(), b.Claves)
		return ok(w, v, err)
	}))
	mux.Handle("POST /datos/v1/filas/consulta", h(func(w http.ResponseWriter, r *http.Request) error {
		var b struct {
			Q         string        `json:"q"`
			Filtros   *domain.Grupo `json:"filtros"`
			Pagina    int           `json:"pagina"`
			PorPagina int           `json:"porPagina"`
		}
		if err := httpx.Decodificar(w, r, &b, maxJSON); err != nil {
			return err
		}
		if b.Pagina < 1 {
			b.Pagina = 1
		}
		if b.PorPagina < 1 || b.PorPagina > 200 {
			b.PorPagina = 12
		}
		v, err := s.ListarFilas(r.Context(), b.Q, b.Pagina, b.PorPagina, b.Filtros)
		return ok(w, v, err)
	}))
	mux.Handle("POST /datos/v1/filas/eliminar", h(func(w http.ResponseWriter, r *http.Request) error {
		var sel SeleccionFilas
		if err := httpx.Decodificar(w, r, &sel, maxJSON); err != nil {
			return err
		}
		n, err := s.EliminarFilas(r.Context(), sel)
		return ok(w, map[string]int{"eliminadas": n}, err)
	}))

	mux.Handle("GET /datos/v1/filas-con-error", h(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.ListarFilasConError(r.Context())
		return ok(w, v, err)
	}))
	mux.Handle("PUT /datos/v1/filas-con-error/{id}", h(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Fila domain.FilaProcesada }
		if err := httpx.Decodificar(w, r, &b, maxJSON); err != nil {
			return err
		}
		res, err := s.CorregirFila(r.Context(), r.PathValue("id"), b.Fila)
		return ok(w, map[string]string{"resultado": res}, err)
	}))
	mux.Handle("DELETE /datos/v1/filas-con-error/{id}", h(func(w http.ResponseWriter, r *http.Request) error {
		if err := s.DescartarFilaConError(r.Context(), r.PathValue("id")); err != nil {
			return err
		}
		return httpx.SinContenido(w)
	}))

	mux.Handle("GET /datos/v1/duplicados-pendientes", h(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.ListarDuplicadosPendientes(r.Context())
		return ok(w, v, err)
	}))
	mux.Handle("POST /datos/v1/duplicados-pendientes/{id}/resolver", h(func(w http.ResponseWriter, r *http.Request) error {
		var b struct {
			Accion    string     `json:"accion"`
			Combinada *Combinada `json:"combinada"`
		}
		if err := httpx.Decodificar(w, r, &b, maxJSON); err != nil {
			return err
		}
		if err := s.ResolverDuplicado(r.Context(), r.PathValue("id"), b.Accion, b.Combinada); err != nil {
			return err
		}
		return httpx.SinContenido(w)
	}))

	mux.Handle("GET /datos/v1/pacientes/incompletos", h(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.PacientesIncompletos(r.Context())
		return ok(w, v, err)
	}))
	mux.Handle("PATCH /datos/v1/pacientes/{doc}", h(func(w http.ResponseWriter, r *http.Request) error {
		var b struct {
			Campos map[string]string `json:"campos"`
		}
		if err := httpx.Decodificar(w, r, &b, maxJSON); err != nil {
			return err
		}
		if err := s.ActualizarPaciente(r.Context(), r.PathValue("doc"), b.Campos); err != nil {
			return err
		}
		return httpx.SinContenido(w)
	}))

	mux.Handle("POST /datos/v1/consultas", h(func(w http.ResponseWriter, r *http.Request) error {
		var c Consulta
		if err := httpx.Decodificar(w, r, &c, maxJSON); err != nil {
			return err
		}
		v, err := s.Consultar(r.Context(), c)
		return ok(w, v, err)
	}))
	mux.Handle("POST /datos/v1/consultas/conteo", h(func(w http.ResponseWriter, r *http.Request) error {
		var c Consulta
		if err := httpx.Decodificar(w, r, &c, maxJSON); err != nil {
			return err
		}
		total, sinHora, err := s.Contar(r.Context(), c)
		return ok(w, map[string]int{"total": total, "sinHora": sinHora}, err)
	}))
}
