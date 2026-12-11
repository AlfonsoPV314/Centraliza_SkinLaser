// Package apperr define los errores de la API con formato Problem Details (RFC 9457).
// El campo `detalle` siempre está en lenguaje del usuario, tal como lo exige el contrato del frontend.
package apperr

import (
	"errors"
	"net/http"
)

type Problema struct {
	Tipo    string `json:"tipo"`
	Titulo  string `json:"titulo"`
	Detalle string `json:"detalle"`
	Estado  int    `json:"estado"`
	Campo   string `json:"campo,omitempty"`
}

type Error struct{ Problema }

func (e *Error) Error() string { return e.Detalle }

func nuevo(tipo, titulo string, estado int, detalle string) *Error {
	return &Error{Problema{Tipo: tipo, Titulo: titulo, Detalle: detalle, Estado: estado}}
}

func NoAutenticado(detalle string) *Error {
	return nuevo("no-autenticado", "Sesión no válida", http.StatusUnauthorized, detalle)
}
func SinPermisos(detalle string) *Error {
	return nuevo("sin-permisos", "Sin permisos", http.StatusForbidden, detalle)
}
func NoEncontrado(detalle string) *Error {
	return nuevo("no-encontrado", "No encontrado", http.StatusNotFound, detalle)
}
func Conflicto(detalle string) *Error {
	return nuevo("conflicto", "Conflicto", http.StatusConflict, detalle)
}
func Validacion(detalle string) *Error {
	return nuevo("validacion", "Datos inválidos", http.StatusUnprocessableEntity, detalle)
}
func Limite(detalle string) *Error {
	return nuevo("demasiados-intentos", "Demasiados intentos", http.StatusTooManyRequests, detalle)
}

// Expirado es un 410: el enlace o código existió pero ya no sirve.
func Expirado(detalle string) *Error {
	return nuevo("expirado", "Expirado", http.StatusGone, detalle)
}
func Peticion(detalle string) *Error {
	return nuevo("peticion-invalida", "Petición inválida", http.StatusBadRequest, detalle)
}
func Interno() *Error {
	return nuevo("error-interno", "Error interno", http.StatusInternalServerError,
		"Ocurrió un problema inesperado. Vuelva a intentarlo en unos minutos.")
}

// ConTipo cambia el identificador del problema (p. ej. «credenciales-invalidas»).
func (e *Error) ConTipo(t string) *Error { c := *e; c.Problema.Tipo = t; return &c }

// ConCampo indica el campo del formulario al que se refiere el error.
func (e *Error) ConCampo(campo string) *Error { c := *e; c.Problema.Campo = campo; return &c }

// ConEstado cambia el código HTTP (p. ej. 423 para cuenta desactivada).
func (e *Error) ConEstado(s int) *Error { c := *e; c.Problema.Estado = s; return &c }

// Como extrae un *Error de una cadena de errores.
func Como(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}
