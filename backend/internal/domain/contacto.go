package domain

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	reCorreo  = regexp.MustCompile(`(?i)^[^\s@]+@[^\s@]+\.[a-z]{2,}$`)
	reCelular = regexp.MustCompile(`^\+569\d{8}$`)
)

func NormalizarCorreo(v any) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, strings.ToLower(LimpiarOriginal(v)))
}

func CorreoValido(v any) bool { return reCorreo.MatchString(NormalizarCorreo(v)) }

// EnmascararCorreo: j***@gmail.com
func EnmascararCorreo(correo string) string {
	i := strings.Index(correo, "@")
	if i < 0 {
		return "***"
	}
	usuario := []rune(correo[:i])
	ini := ""
	if len(usuario) > 0 {
		ini = string(usuario[0])
	}
	return ini + "***" + correo[i:]
}

// NormalizarTelefono: +56XXXXXXXXX o "" si no se puede interpretar sin adivinar.
func NormalizarTelefono(v any) string {
	var d strings.Builder
	for _, r := range LimpiarOriginal(v) {
		if r >= '0' && r <= '9' {
			d.WriteRune(r)
		}
	}
	s := d.String()
	switch {
	case len(s) == 11 && strings.HasPrefix(s, "56"):
		return "+" + s
	case len(s) == 9:
		return "+56" + s
	}
	return ""
}

// CelularValido: celular chileno +56 9 XXXX XXXX.
func CelularValido(v any) bool { return reCelular.MatchString(NormalizarTelefono(v)) }

func EnmascararTelefono(n string) string {
	if len(n) < 4 {
		return "+56 9 ****"
	}
	return "+56 9 **** " + n[len(n)-4:]
}

// Requisitos de contraseña (idénticos a los que muestra el frontend).
type RequisitosContrasena struct{ Largo, Mayuscula, Minuscula, Numero, Simbolo bool }

func ContrasenaSegura(c string) bool {
	var r RequisitosContrasena
	r.Largo = len([]rune(c)) >= 10
	for _, ch := range c {
		switch {
		case unicode.IsUpper(ch):
			r.Mayuscula = true
		case unicode.IsLower(ch):
			r.Minuscula = true
		case unicode.IsDigit(ch):
			r.Numero = true
		default:
			r.Simbolo = true
		}
	}
	return r.Largo && r.Mayuscula && r.Minuscula && r.Numero && r.Simbolo
}
