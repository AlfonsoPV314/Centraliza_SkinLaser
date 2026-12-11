package domain

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Selector de rangos de fechas: bloques de inclusión/exclusión combinables con Y/O.
// Dentro de un bloque, las dimensiones se combinan con Y y los valores de una dimensión con O.
// Entre bloques de inclusión, Y tiene precedencia sobre O. Las exclusiones se aplican al final.

type BloqueRango struct {
	ID         string   `json:"id"`
	Modo       string   `json:"modo"`  // "incluir" | "excluir"
	Union      string   `json:"union"` // con el bloque de inclusión anterior
	Anios      []int    `json:"anios"`
	Meses      []int    `json:"meses"`
	Trimestres []int    `json:"trimestres"`
	Semestres  []int    `json:"semestres"`
	SemanasMes []int    `json:"semanasMes"`
	DiasSemana []int    `json:"diasSemana"`
	DiasMes    []int    `json:"diasMes"`
	Fechas     []string `json:"fechas"`
	Desde      string   `json:"desde,omitempty"`
	Hasta      string   `json:"hasta,omitempty"`
	HoraDesde  string   `json:"horaDesde,omitempty"`
	HoraHasta  string   `json:"horaHasta,omitempty"`
}

type RangoFechas struct {
	Bloques []BloqueRango `json:"bloques"`
}

func (b BloqueRango) tieneHorario() bool { return b.HoraDesde != "" && b.HoraHasta != "" }

func (b BloqueRango) TieneCriterios() bool {
	return len(b.Anios)+len(b.Meses)+len(b.Trimestres)+len(b.Semestres)+len(b.SemanasMes)+
		len(b.DiasSemana)+len(b.DiasMes)+len(b.Fechas) > 0 ||
		(b.Desde != "" && b.Hasta != "") || b.tieneHorario()
}

func enHorario(hora, desde, hasta string) bool {
	if desde <= hasta {
		return hora >= desde && hora < hasta
	}
	return hora >= desde || hora < hasta // cruza medianoche
}

func contiene[T comparable](l []T, v T) bool { return slices.Contains(l, v) }

func CoincideBloque(b BloqueRango, fechaISO string) bool {
	p, ok := PartesDeFecha(fechaISO)
	if !ok {
		return false
	}
	fecha := fechaISO[:10]
	switch {
	case len(b.Anios) > 0 && !contiene(b.Anios, p.A),
		len(b.Meses) > 0 && !contiene(b.Meses, p.M),
		len(b.Trimestres) > 0 && !contiene(b.Trimestres, (p.M+2)/3),
		len(b.Semestres) > 0 && !contiene(b.Semestres, map[bool]int{true: 1, false: 2}[p.M <= 6]),
		len(b.SemanasMes) > 0 && !contiene(b.SemanasMes, SemanaDelMes(p.A, p.M, p.D)),
		len(b.DiasSemana) > 0 && !contiene(b.DiasSemana, DiaSemana(p.A, p.M, p.D)),
		len(b.DiasMes) > 0 && !contiene(b.DiasMes, p.D),
		len(b.Fechas) > 0 && !contiene(b.Fechas, fecha),
		b.Desde != "" && b.Hasta != "" && (fecha < b.Desde || fecha > b.Hasta):
		return false
	}
	if b.tieneHorario() {
		if p.Hora == "" || !enHorario(p.Hora, b.HoraDesde, b.HoraHasta) {
			return false
		}
	}
	return true
}

func EvaluarRango(r RangoFechas, fechaISO string) bool {
	if fechaISO == "" {
		return false
	}
	var inclusiones []BloqueRango
	for _, b := range r.Bloques {
		if b.Modo == "incluir" && b.TieneCriterios() {
			inclusiones = append(inclusiones, b)
		}
	}
	if len(inclusiones) == 0 {
		return false
	}
	// Agrupa por O: cada grupo es una conjunción (Y) de bloques.
	var grupos [][]BloqueRango
	for i, b := range inclusiones {
		if i == 0 || b.Union == "O" {
			grupos = append(grupos, []BloqueRango{b})
		} else {
			grupos[len(grupos)-1] = append(grupos[len(grupos)-1], b)
		}
	}
	cumple := false
	for _, g := range grupos {
		todos := true
		for _, b := range g {
			if !CoincideBloque(b, fechaISO) {
				todos = false
				break
			}
		}
		if todos {
			cumple = true
			break
		}
	}
	if !cumple {
		return false
	}
	for _, b := range r.Bloques {
		if b.Modo == "excluir" && b.TieneCriterios() && CoincideBloque(b, fechaISO) {
			return false
		}
	}
	return true
}

// RangoValido: debe existir al menos un bloque de inclusión con algún criterio y fechas coherentes.
func RangoValido(r RangoFechas) bool {
	hay := false
	for _, b := range r.Bloques {
		if b.Modo == "incluir" && b.TieneCriterios() {
			hay = true
		}
		if b.Desde != "" && b.Hasta != "" && b.Desde > b.Hasta {
			return false
		}
	}
	return hay
}

func RangoUsaHorario(r RangoFechas) bool {
	for _, b := range r.Bloques {
		if b.TieneCriterios() && b.tieneHorario() {
			return true
		}
	}
	return false
}

// ───────── Resumen en lenguaje natural ─────────

func tramos(valores []int) [][]int {
	orden := slices.Clone(valores)
	sort.Ints(orden)
	orden = slices.Compact(orden)
	var res [][]int
	for _, v := range orden {
		if n := len(res); n > 0 && v == res[n-1][len(res[n-1])-1]+1 {
			res[n-1] = append(res[n-1], v)
		} else {
			res = append(res, []int{v})
		}
	}
	return res
}

func describirSecuencia(valores []int, nombre func(int) string) string {
	var partes []string
	for _, t := range tramos(valores) {
		if len(t) >= 3 {
			partes = append(partes, nombre(t[0])+" a "+nombre(t[len(t)-1]))
			continue
		}
		var ns []string
		for _, v := range t {
			ns = append(ns, nombre(v))
		}
		partes = append(partes, strings.Join(ns, ", "))
	}
	return UnirLista(partes, "y")
}

func plural1(n int, uno, varios string) string {
	if n == 1 {
		return uno
	}
	return varios
}

func DescribirBloque(b BloqueRango) string {
	var partes []string
	itoa := strconv.Itoa
	meses, anios := "", ""
	if len(b.Meses) > 0 {
		meses = describirSecuencia(b.Meses, func(m int) string { return Meses[m-1] })
	}
	if len(b.Anios) > 0 {
		anios = describirSecuencia(b.Anios, itoa)
	}
	switch {
	case meses != "" && anios != "":
		partes = append(partes, meses+" de "+anios)
	case meses != "":
		partes = append(partes, meses+" de cualquier año")
	case anios != "":
		if len(b.Anios) == 1 {
			partes = append(partes, "todo "+anios)
		} else {
			partes = append(partes, "los años "+anios)
		}
	}
	if n := len(b.Trimestres); n > 0 {
		partes = append(partes, plural1(n, "el trimestre ", "los trimestres ")+
			describirSecuencia(b.Trimestres, func(t int) string { return itoa(t) + "°" }))
	}
	if n := len(b.Semestres); n > 0 {
		partes = append(partes, plural1(n, "el semestre ", "los semestres ")+
			describirSecuencia(b.Semestres, func(s int) string { return itoa(s) + "°" }))
	}
	if b.Desde != "" && b.Hasta != "" {
		partes = append(partes, "del "+FormatearFecha(b.Desde, true)+" al "+FormatearFecha(b.Hasta, true))
	}
	if n := len(b.Fechas); n > 0 {
		f := slices.Clone(b.Fechas)
		sort.Strings(f)
		for i := range f {
			f[i] = FormatearFecha(f[i], true)
		}
		partes = append(partes, plural1(n, "el día ", "los días ")+UnirLista(f, "y"))
	}
	if n := len(b.SemanasMes); n > 0 {
		partes = append(partes, plural1(n, "la semana ", "las semanas ")+describirSecuencia(b.SemanasMes, itoa)+" de cada mes")
	}
	if len(b.DiasSemana) > 0 {
		partes = append(partes, "solo "+describirSecuencia(b.DiasSemana, func(d int) string { return DiasSemana[d-1] }))
	}
	if n := len(b.DiasMes); n > 0 {
		partes = append(partes, plural1(n, "el día ", "los días ")+describirSecuencia(b.DiasMes, itoa)+" de cada mes")
	}
	if b.tieneHorario() {
		partes = append(partes, fmt.Sprintf("de %s a %s", b.HoraDesde, b.HoraHasta))
	}
	return strings.Join(partes, ", ")
}

// DescribirRango devuelve el período sin el prefijo «Se incluirán: » ni el punto final.
func DescribirRango(r RangoFechas) string {
	var incl, excl []BloqueRango
	for _, b := range r.Bloques {
		if !b.TieneCriterios() {
			continue
		}
		if b.Modo == "incluir" {
			incl = append(incl, b)
		} else if b.Modo == "excluir" {
			excl = append(excl, b)
		}
	}
	if len(incl) == 0 {
		return "Sin período elegido"
	}
	var t strings.Builder
	for i, b := range incl {
		if i > 0 {
			if b.Union == "Y" {
				t.WriteString(" y además ")
			} else {
				t.WriteString("; o bien ")
			}
		}
		t.WriteString(DescribirBloque(b))
	}
	if len(excl) > 0 {
		ds := make([]string, len(excl))
		for i, b := range excl {
			ds[i] = DescribirBloque(b)
		}
		t.WriteString("; se excluye " + UnirLista(ds, "y"))
	}
	return t.String()
}
