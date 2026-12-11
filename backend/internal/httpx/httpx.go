// Package httpx reúne utilidades HTTP comunes: respuestas JSON, errores, paginación y middlewares.
package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/skinlaser/centraliza/internal/apperr"
)

// Handler es un manejador que devuelve error; Handler.ServeHTTP lo traduce a Problem Details.
type Handler func(http.ResponseWriter, *http.Request) error

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := h(w, r); err != nil {
		Error(w, r, err)
	}
}

// Error escribe un error como application/problem+json. Los errores no previstos se registran
// y se responden con un mensaje genérico para no filtrar detalles internos.
func Error(w http.ResponseWriter, r *http.Request, err error) {
	e, ok := apperr.Como(err)
	if !ok {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			e = apperr.Peticion("El envío es demasiado grande. Divídalo en partes más pequeñas.")
			e = e.ConEstado(http.StatusRequestEntityTooLarge)
		} else {
			slog.Error("error no controlado", "ruta", r.Method+" "+r.URL.Path, "error", err)
			e = apperr.Interno()
		}
	}
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(e.Estado)
	_ = json.NewEncoder(w).Encode(e.Problema)
}

func JSON(w http.ResponseWriter, estado int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(estado)
	return json.NewEncoder(w).Encode(v)
}

func SinContenido(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Decodificar lee el cuerpo JSON con un límite de tamaño.
func Decodificar(w http.ResponseWriter, r *http.Request, v any, max int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, max)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return err
		}
		if errors.Is(err, io.EOF) {
			return apperr.Peticion("Falta el cuerpo de la petición.")
		}
		return apperr.Peticion("El cuerpo de la petición no es un JSON válido.")
	}
	return nil
}

// Pagina lee ?pagina= y ?porPagina= con límites razonables.
func Pagina(r *http.Request) (pagina, porPagina int) {
	pagina, _ = strconv.Atoi(r.URL.Query().Get("pagina"))
	porPagina, _ = strconv.Atoi(r.URL.Query().Get("porPagina"))
	if pagina < 1 {
		pagina = 1
	}
	if porPagina < 1 {
		porPagina = 12
	}
	if porPagina > 200 {
		porPagina = 200
	}
	return
}

// Token extrae el token de «Authorization: Bearer …».
func Token(r *http.Request) string {
	const pref = "Bearer "
	h := r.Header.Get("Authorization")
	if len(h) > len(pref) && h[:len(pref)] == pref {
		return h[len(pref):]
	}
	return ""
}
