package domain

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Medidas estadísticas. Desviación estándar muestral (n − 1); percentiles con interpolación lineal.

var EtiquetasMedida = map[string]string{
	"conteo": "Conteo", "suma": "Suma", "promedio": "Promedio", "mediana": "Mediana", "moda": "Moda",
	"minimo": "Mínimo", "maximo": "Máximo", "desviacion": "Desviación estándar", "p25": "Percentil 25",
	"p75": "Percentil 75", "p90": "Percentil 90", "porcentaje": "Porcentaje con dato",
	"variacion": "Variación vs. período anterior",
}

func Suma(v []float64) float64 {
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s
}

func Promedio(v []float64) (float64, bool) {
	if len(v) == 0 {
		return 0, false
	}
	return Suma(v) / float64(len(v)), true
}

func Percentil(v []float64, p float64) (float64, bool) {
	if len(v) == 0 {
		return 0, false
	}
	o := append([]float64{}, v...)
	sort.Float64s(o)
	pos := float64(len(o)-1) * (p / 100)
	base := int(math.Floor(pos))
	resto := pos - float64(base)
	if base+1 < len(o) {
		return o[base] + resto*(o[base+1]-o[base]), true
	}
	return o[base], true
}

func Desviacion(v []float64) (float64, bool) {
	if len(v) < 2 {
		return 0, false
	}
	m, _ := Promedio(v)
	s := 0.0
	for _, x := range v {
		s += (x - m) * (x - m)
	}
	return math.Sqrt(s / float64(len(v)-1)), true
}

func llena(v any) bool {
	if v == nil {
		return false
	}
	s, esTexto := v.(string)
	return !esTexto || s != ""
}

func aNumero(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}

func numericos(valores []any) (llenos []any, nums []float64) {
	for _, v := range valores {
		if llena(v) {
			llenos = append(llenos, v)
			if n, ok := aNumero(v); ok {
				nums = append(nums, n)
			}
		}
	}
	return
}

// CalcularMedidas devuelve valores float64, string o nil. `anterior` es nil si no hay período anterior.
func CalcularMedidas(valores []any, medidas []string, total int, anterior []any) map[string]any {
	llenos, nums := numericos(valores)
	esNum := len(llenos) > 0 && len(nums) == len(llenos)
	r := map[string]any{}
	num := func(f func() (float64, bool)) any {
		if !esNum {
			return nil
		}
		if v, ok := f(); ok {
			return v
		}
		return nil
	}
	for _, m := range medidas {
		switch m {
		case "conteo":
			r[m] = float64(len(llenos))
		case "suma":
			r[m] = num(func() (float64, bool) { return Suma(nums), true })
		case "promedio":
			r[m] = num(func() (float64, bool) { return Promedio(nums) })
		case "mediana":
			r[m] = num(func() (float64, bool) { return Percentil(nums, 50) })
		case "moda":
			r[m] = moda(llenos)
		case "minimo":
			r[m] = num(func() (float64, bool) {
				mn := math.Inf(1)
				for _, x := range nums {
					mn = math.Min(mn, x)
				}
				return mn, true
			})
		case "maximo":
			r[m] = num(func() (float64, bool) {
				mx := math.Inf(-1)
				for _, x := range nums {
					mx = math.Max(mx, x)
				}
				return mx, true
			})
		case "desviacion":
			r[m] = num(func() (float64, bool) { return Desviacion(nums) })
		case "p25":
			r[m] = num(func() (float64, bool) { return Percentil(nums, 25) })
		case "p75":
			r[m] = num(func() (float64, bool) { return Percentil(nums, 75) })
		case "p90":
			r[m] = num(func() (float64, bool) { return Percentil(nums, 90) })
		case "porcentaje":
			if total > 0 {
				r[m] = float64(len(llenos)) / float64(total) * 100
			} else {
				r[m] = nil
			}
		case "variacion":
			if anterior == nil {
				r[m] = nil
				break
			}
			prev, prevNums := numericos(anterior)
			actual, antes := float64(len(llenos)), float64(len(prev))
			if esNum {
				actual, antes = Suma(nums), Suma(prevNums)
			}
			if antes != 0 {
				r[m] = (actual - antes) / antes * 100
			} else {
				r[m] = nil
			}
		}
	}
	return r
}

func moda(v []any) any {
	if len(v) == 0 {
		return nil
	}
	cuenta := map[string]int{}
	mejor, max := v[0], 0
	for _, x := range v {
		k := ATexto(x)
		cuenta[k]++
		if cuenta[k] > max {
			max, mejor = cuenta[k], x
		}
	}
	if f, ok := mejor.(float64); ok {
		return f
	}
	return ATexto(mejor)
}

// ───────── Prosa (informes redactados sin IA generativa) ─────────

var reMarcador = regexp.MustCompile(`\{(\w+)\}`)

type ValoresProsa struct {
	Periodo   string
	Filas     int
	Pacientes int
	Campo     string
	EsMonto   bool
	Medidas   map[string]any
}

func RedactarProsa(texto string, v ValoresProsa) string {
	num := func(x any) string {
		switch t := x.(type) {
		case nil:
			return "sin dato"
		case string:
			return t
		case float64:
			if v.EsMonto {
				return FormatearCLP(t)
			}
			return FormatearNumero(t, 2)
		}
		return ATexto(x)
	}
	return reMarcador.ReplaceAllStringFunc(texto, func(m string) string {
		clave := reMarcador.FindStringSubmatch(m)[1]
		switch clave {
		case "periodo":
			return v.Periodo
		case "filas":
			return FormatearNumero(float64(v.Filas), 0)
		case "pacientes":
			return FormatearNumero(float64(v.Pacientes), 0)
		case "campo":
			return fmt.Sprint(lower(v.Campo))
		case "conteo":
			if c, ok := v.Medidas["conteo"].(float64); ok {
				return FormatearNumero(c, 0)
			}
			return "—"
		case "variacion":
			if f, ok := v.Medidas["variacion"].(float64); ok {
				return FormatearPorcentaje(f)
			}
			return "sin dato (no hay datos del período anterior)"
		}
		if x, ok := v.Medidas[clave]; ok {
			return num(x)
		}
		return m
	})
}

func lower(s string) string { return strings.ToLower(s) }
