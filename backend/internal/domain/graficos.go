package domain

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// EtiquetaCategoria da un nombre legible a los valores de los campos derivados.
func EtiquetaCategoria(campo string, valor any) string {
	if !llena(valor) {
		return "Sin dato"
	}
	switch campo {
	case "__dia_semana":
		if n, ok := aNumero(valor); ok && n >= 1 && n <= 7 {
			return DiasCortos[int(n)-1]
		}
	case "__mes":
		if s, ok := valor.(string); ok {
			if a, m, ok := strings.Cut(s, "-"); ok {
				if i, _ := strconv.Atoi(m); i >= 1 && i <= 12 {
					return MesesCortos[i-1] + " " + a
				}
			}
		}
	case "__hora":
		if n, ok := aNumero(valor); ok {
			return fmt.Sprintf("%02d:00", int(n))
		}
	case "__trimestre":
		if s, ok := valor.(string); ok {
			return strings.Replace(s, "-T", " T", 1)
		}
	}
	return ATexto(valor)
}

type Serie struct {
	Nombre  string
	Valores []float64
}

type DatosCategoricos struct {
	Categorias []string
	Series     []Serie
}

func agregar(valores []float64, agregacion string, n int) float64 {
	switch agregacion {
	case "conteo":
		return float64(n)
	case "suma":
		return Suma(valores)
	}
	p, _ := Promedio(valores)
	return p
}

func ordenarClaves(a, b any) bool {
	fa, oka := a.(float64)
	fb, okb := b.(float64)
	if oka && okb {
		return fa < fb
	}
	return NormalizarTexto(ATexto(a)) < NormalizarTexto(ATexto(b))
}

// Agrupar agrupa por campoX (y opcionalmente por campoSerie) y agrega campoY.
func Agrupar(registros []Registro, campoX, agregacion, campoY, campoSerie string, maxCategorias int) DatosCategoricos {
	type celda struct {
		valores []float64
		n       int
	}
	grupos := map[string]map[string]*celda{}
	claveVal := map[string]any{}
	var orden []string
	series := map[string]bool{}
	for _, r := range registros {
		x := r[campoX]
		if x == nil {
			x = "Sin dato"
		}
		k := ATexto(x)
		s := "Total"
		if campoSerie != "" {
			s = "Sin dato"
			if v := r[campoSerie]; v != nil {
				s = ATexto(v)
			}
		}
		series[s] = true
		g, ok := grupos[k]
		if !ok {
			g = map[string]*celda{}
			grupos[k] = g
			claveVal[k] = x
			orden = append(orden, k)
		}
		c := g[s]
		if c == nil {
			c = &celda{}
			g[s] = c
		}
		c.n++
		if campoY != "" {
			if y, ok := r[campoY].(float64); ok {
				c.valores = append(c.valores, y)
			}
		}
	}
	temporal := strings.HasPrefix(campoX, "__") || strings.Contains(campoX, "fecha")
	if temporal {
		sort.SliceStable(orden, func(i, j int) bool { return ordenarClaves(claveVal[orden[i]], claveVal[orden[j]]) })
	} else {
		total := func(k string) float64 {
			t := 0.0
			for _, c := range grupos[k] {
				t += agregar(c.valores, agregacion, c.n)
			}
			return t
		}
		sort.SliceStable(orden, func(i, j int) bool { return total(orden[i]) > total(orden[j]) })
		if len(orden) > maxCategorias {
			orden = orden[:maxCategorias]
		}
	}
	nombres := make([]string, 0, len(series))
	for s := range series {
		nombres = append(nombres, s)
	}
	sort.Strings(nombres)
	d := DatosCategoricos{}
	for _, k := range orden {
		d.Categorias = append(d.Categorias, EtiquetaCategoria(campoX, claveVal[k]))
	}
	for _, nombre := range nombres {
		s := Serie{Nombre: nombre}
		for _, k := range orden {
			v := 0.0
			if c := grupos[k][nombre]; c != nil {
				v = math.Round(agregar(c.valores, agregacion, c.n)*100) / 100
			}
			s.Valores = append(s.Valores, v)
		}
		d.Series = append(d.Series, s)
	}
	return d
}

// TendenciaLineal: regresión lineal simple sobre una serie.
func TendenciaLineal(v []float64) []float64 {
	n := len(v)
	if n < 2 {
		return append([]float64{}, v...)
	}
	xs := make([]float64, n)
	for i := range xs {
		xs[i] = float64(i)
	}
	mx, _ := Promedio(xs)
	my, _ := Promedio(v)
	var num, den float64
	for i, x := range xs {
		num += (x - mx) * (v[i] - my)
		den += (x - mx) * (x - mx)
	}
	m := 0.0
	if den != 0 {
		m = num / den
	}
	out := make([]float64, n)
	for i, x := range xs {
		out[i] = math.Round((my+m*(x-mx))*100) / 100
	}
	return out
}

func Histograma(valores []float64, tramos int) (categorias []string, conteos []float64) {
	if len(valores) == 0 {
		return nil, nil
	}
	mn, mx := math.Inf(1), math.Inf(-1)
	for _, v := range valores {
		mn, mx = math.Min(mn, v), math.Max(mx, v)
	}
	ancho := (mx - mn) / float64(tramos)
	if ancho == 0 {
		ancho = 1
	}
	conteos = make([]float64, tramos)
	for _, v := range valores {
		conteos[min(tramos-1, int(math.Floor((v-mn)/ancho)))]++
	}
	for i := 0; i < tramos; i++ {
		categorias = append(categorias, fmt.Sprintf("%s–%s", NumeroES(mn+float64(i)*ancho, 0), NumeroES(mn+float64(i+1)*ancho, 0)))
	}
	return
}

// Cajas: [min, p25, mediana, p75, max] por categoría (hasta 20).
func Cajas(registros []Registro, campoX, campoY string) (categorias []string, datos [][5]float64) {
	g := map[string][]float64{}
	claveVal := map[string]any{}
	var claves []string
	for _, r := range registros {
		y, ok := r[campoY].(float64)
		if !ok {
			continue
		}
		x := r[campoX]
		if x == nil {
			x = "Sin dato"
		}
		k := ATexto(x)
		if _, ya := g[k]; !ya {
			claves = append(claves, k)
			claveVal[k] = x
		}
		g[k] = append(g[k], y)
	}
	sort.SliceStable(claves, func(i, j int) bool { return ordenarClaves(claveVal[claves[i]], claveVal[claves[j]]) })
	if len(claves) > 20 {
		claves = claves[:20]
	}
	for _, k := range claves {
		v := g[k]
		mn, mx := math.Inf(1), math.Inf(-1)
		for _, x := range v {
			mn, mx = math.Min(mn, x), math.Max(mx, x)
		}
		p25, _ := Percentil(v, 25)
		p50, _ := Percentil(v, 50)
		p75, _ := Percentil(v, 75)
		categorias = append(categorias, EtiquetaCategoria(campoX, claveVal[k]))
		datos = append(datos, [5]float64{mn, p25, p50, p75, mx})
	}
	return
}

// MapaCalor: matriz día de la semana × hora (conteo de filas); celdas[dia][hora].
func MapaCalor(registros []Registro) (celdas [7][24]float64, maximo float64) {
	for _, r := range registros {
		d, ok1 := r["__dia_semana"].(float64)
		h, ok2 := r["__hora"].(float64)
		if !ok1 || !ok2 {
			continue
		}
		celdas[int(d)-1][int(h)]++
		maximo = math.Max(maximo, celdas[int(d)-1][int(h)])
	}
	return
}
