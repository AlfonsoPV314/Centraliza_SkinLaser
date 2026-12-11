// Package principal transporta la identidad autenticada por el contexto de la petición.
// Vive aparte para que los demás módulos no dependan del módulo de usuarios.
package principal

import (
	"context"

	"github.com/skinlaser/centraliza/internal/apperr"
)

type Principal struct {
	ID            string
	NombreUsuario string
	Rol           string
	Token         string // token de sesión con el que se hizo la petición
}

func (p Principal) EsAdmin() bool { return p.Rol == "administrador" }

type clave struct{}

func Con(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, clave{}, p)
}

// Exigir devuelve la identidad o un 401 si la petición no está autenticada.
func Exigir(ctx context.Context) (Principal, error) {
	p, ok := ctx.Value(clave{}).(Principal)
	if !ok {
		return Principal{}, apperr.NoAutenticado("Su sesión expiró. Inicie sesión nuevamente.")
	}
	return p, nil
}

// ExigirAdmin exige además el rol de administrador.
func ExigirAdmin(ctx context.Context) (Principal, error) {
	p, err := Exigir(ctx)
	if err != nil {
		return p, err
	}
	if !p.EsAdmin() {
		return p, apperr.SinPermisos("Esta acción es solo para administradores.")
	}
	return p, nil
}
