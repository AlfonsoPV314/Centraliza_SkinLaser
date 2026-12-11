package domain

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	reQuitarMoneda = regexp.MustCompile(`(?i)\$|clp|\s`)
	reMontoMiles   = regexp.MustCompile(`^-?\d{1,3}(\.\d{3})+(,\d+)?$`)
	reMontoComa    = regexp.MustCompile(`^-?\d+,\d+$`)
	reMontoUS      = regexp.MustCompile(`^-?\d{1,3}(,\d{3})+$`)
	reMontoFinal   = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
)

// ParsearMonto: "$45.000", "45.000", "45000,50" → número.
func ParsearMonto(valor any) (float64, bool) {
	switch x := valor.(type) {
	case nil:
		return 0, false
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	}
	s := reQuitarMoneda.ReplaceAllString(ATexto(valor), "")
	if s == "" {
		return 0, false
	}
	switch {
	case reMontoMiles.MatchString(s):
		s = strings.Replace(strings.ReplaceAll(s, ".", ""), ",", ".", 1)
	case reMontoComa.MatchString(s):
		s = strings.Replace(s, ",", ".", 1)
	case reMontoUS.MatchString(s):
		s = strings.ReplaceAll(s, ",", "")
	}
	if !reMontoFinal.MatchString(s) {
		return 0, false
	}
	n, err := strconv.ParseFloat(s, 64)
	return n, err == nil
}

// NumeroES formatea como es-CL: miles con punto y decimales con coma (hasta maxDec).
func NumeroES(v float64, maxDec int) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := strconv.FormatFloat(v, 'f', maxDec, 64)
	ent, dec, _ := strings.Cut(s, ".")
	dec = strings.TrimRight(dec, "0")
	var b strings.Builder
	for i, r := range ent {
		if i > 0 && (len(ent)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	out := b.String()
	if dec != "" {
		out += "," + dec
	}
	if neg && out != "0" {
		out = "-" + out
	}
	return out
}

func FormatearCLP(v float64) string {
	if math.IsNaN(v) {
		return "—"
	}
	s := NumeroES(math.Round(v), 0)
	if strings.HasPrefix(s, "-") {
		return "-$" + s[1:]
	}
	return "$" + s
}

func FormatearNumero(v float64, decimales int) string {
	if math.IsNaN(v) {
		return "—"
	}
	return NumeroES(v, decimales)
}

func FormatearPorcentaje(v float64) string {
	if math.IsNaN(v) {
		return "—"
	}
	return NumeroES(v, 2) + " %"
}
