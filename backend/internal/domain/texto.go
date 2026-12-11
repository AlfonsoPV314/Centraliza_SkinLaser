// Package domain contiene las reglas puras del negocio (sin E/S), portadas del frontend
// para que ambos lados interpreten igual RUN, fechas, filtros, períodos y duplicados.
package domain

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var (
	reControl = regexp.MustCompile("[\u0000-\u001F\u007F-\u009F\u200B-\u200D\u2028\u2029\uFEFF]")
	reEspacio = regexp.MustCompile(`\s+`)
	reNoClave = regexp.MustCompile(`[^a-z0-9]+`)
)

// ATexto convierte un valor dinámico (JSON) en texto, como String(valor) de JavaScript.
func ATexto(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case bool:
		return strconv.FormatBool(x)
	default:
		return fmt.Sprint(x)
	}
}

// LimpiarOriginal: sin caracteres de control ni espacios sobrantes; conserva mayúsculas y tildes.
func LimpiarOriginal(v any) string {
	s := reControl.ReplaceAllString(ATexto(v), " ")
	return strings.TrimSpace(reEspacio.ReplaceAllString(s, " "))
}

// NormalizarTexto: minúsculas y sin tildes (la ñ queda como n), para buscar y comparar.
func NormalizarTexto(v any) string {
	d := norm.NFD.String(LimpiarOriginal(v))
	var b strings.Builder
	for _, r := range d {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.ToLower(b.String())
}

// ClaveDesdeEncabezado: «Fecha de Nacimiento» → «fecha_de_nacimiento».
func ClaveDesdeEncabezado(v any) string {
	return strings.Trim(reNoClave.ReplaceAllString(NormalizarTexto(v), "_"), "_")
}

// CoincideBusqueda: cada palabra de q debe aparecer en alguno de los textos (sin tildes ni mayúsculas).
func CoincideBusqueda(textos []string, q string) bool {
	terminos := strings.Fields(NormalizarTexto(q))
	if len(terminos) == 0 {
		return true
	}
	var llenos []string
	for _, t := range textos {
		if t != "" {
			llenos = append(llenos, t)
		}
	}
	pajar := NormalizarTexto(strings.Join(llenos, " \u0000 "))
	for _, t := range terminos {
		if !strings.Contains(pajar, t) {
			return false
		}
	}
	return true
}

// UnirLista: ["a","b","c"] → "a, b y c".
func UnirLista(items []string, conector string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " " + conector + " " + items[len(items)-1]
}
