package domain

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// Nodo es una condición o un grupo (Y/O) del constructor de filtros. Un solo tipo en Go
// para poder leer y escribir el mismo JSON que el frontend (campo «tipo» discrimina).
type Nodo struct {
	ID       string
	Tipo     string // "condicion" | "grupo"
	Union    string // grupo: "Y" | "O"
	Hijos    []Nodo // grupo
	Campo    string // condición
	Operador string
	Valor    string
	Valor2   string
	Valores  []string
}

type Grupo = Nodo

type nodoJSON struct {
	ID       string    `json:"id"`
	Tipo     string    `json:"tipo"`
	Union    string    `json:"union,omitempty"`
	Hijos    *[]Nodo   `json:"hijos,omitempty"`
	Campo    string    `json:"campo,omitempty"`
	Operador string    `json:"operador,omitempty"`
	Valor    *string   `json:"valor,omitempty"`
	Valor2   *string   `json:"valor2,omitempty"`
	Valores  *[]string `json:"valores,omitempty"`
}

func (n Nodo) MarshalJSON() ([]byte, error) {
	j := nodoJSON{ID: n.ID, Tipo: n.Tipo}
	if n.Tipo == "grupo" {
		j.Union = n.Union
		h := n.Hijos
		if h == nil {
			h = []Nodo{}
		}
		j.Hijos = &h
		return json.Marshal(j)
	}
	j.Campo, j.Operador = n.Campo, n.Operador
	if n.Valor != "" {
		j.Valor = &n.Valor
	}
	if n.Valor2 != "" {
		j.Valor2 = &n.Valor2
	}
	if n.Valores != nil {
		j.Valores = &n.Valores
	}
	return json.Marshal(j)
}

func (n *Nodo) UnmarshalJSON(b []byte) error {
	var j nodoJSON
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	*n = Nodo{ID: j.ID, Tipo: j.Tipo, Union: j.Union, Campo: j.Campo, Operador: j.Operador}
	if j.Hijos != nil {
		n.Hijos = *j.Hijos
	}
	if j.Valor != nil {
		n.Valor = *j.Valor
	}
	if j.Valor2 != nil {
		n.Valor2 = *j.Valor2
	}
	if j.Valores != nil {
		n.Valores = *j.Valores
	}
	return nil
}

func GrupoVacio() Grupo { return Nodo{ID: "g0", Tipo: "grupo", Union: "Y", Hijos: []Nodo{}} }

func condicionCompleta(c Nodo) bool {
	switch c.Operador {
	case "vacio", "no_vacio":
		return true
	case "en_lista":
		return len(c.Valores) > 0
	case "entre":
		return c.Valor != "" && c.Valor2 != ""
	}
	return strings.TrimSpace(c.Valor) != ""
}

// dato es un valor ya normalizado: nulo, numérico o de texto.
type dato struct {
	nulo bool
	num  bool
	n    float64
	s    string
}

var nulo = dato{nulo: true}

func normalizarSegunTipo(tipo TipoCampo, valor any) dato {
	if valor == nil {
		return nulo
	}
	if s, ok := valor.(string); ok && s == "" {
		return nulo
	}
	switch tipo {
	case TCNumero, TCMonto:
		if f, ok := valor.(float64); ok {
			return dato{num: true, n: f}
		}
		s := strings.Replace(strings.ReplaceAll(ATexto(valor), ".", ""), ",", ".", 1)
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nulo
		}
		return dato{num: true, n: f}
	case TCFecha:
		r := []rune(ATexto(valor))
		if len(r) > 10 {
			r = r[:10]
		}
		return dato{s: string(r)}
	case TCDocumento:
		if n := AnalizarDocumento(valor, false).Normalizado; n != "" {
			return dato{s: n}
		}
		return dato{s: NormalizarTexto(valor)}
	}
	return dato{s: NormalizarTexto(valor)}
}

func (d dato) texto() string {
	if d.num {
		return strconv.FormatFloat(d.n, 'f', -1, 64)
	}
	return d.s
}

func (a dato) igual(b dato) bool {
	if a.num != b.num {
		return false
	}
	if a.num {
		return a.n == b.n
	}
	return a.s == b.s
}

func (a dato) menor(b dato) bool {
	if a.num && b.num {
		return a.n < b.n
	}
	return a.s < b.s
}

type TipoDe func(campo string) TipoCampo

func EvaluarCondicion(c Nodo, r Registro, tipoDe TipoDe) bool {
	if !condicionCompleta(c) {
		return true // las condiciones incompletas no filtran
	}
	tipo := tipoDe(c.Campo)
	v := normalizarSegunTipo(tipo, r[c.Campo])
	switch c.Operador {
	case "vacio":
		return v.nulo
	case "no_vacio":
		return !v.nulo
	}
	if v.nulo {
		return c.Operador == "distinto"
	}
	var a dato = nulo
	if c.Valor != "" {
		a = normalizarSegunTipo(tipo, c.Valor)
	}
	switch c.Operador {
	case "igual":
		return v.igual(a)
	case "distinto":
		return !v.igual(a)
	case "contiene":
		return strings.Contains(v.texto(), a.texto())
	case "empieza":
		return strings.HasPrefix(v.texto(), a.texto())
	case "mayor":
		return !a.nulo && a.menor(v)
	case "menor":
		return !a.nulo && v.menor(a)
	case "entre":
		var b dato = nulo
		if c.Valor2 != "" {
			b = normalizarSegunTipo(tipo, c.Valor2)
		}
		return !a.nulo && !b.nulo && !v.menor(a) && !b.menor(v)
	case "en_lista":
		for _, x := range c.Valores {
			if normalizarSegunTipo(tipo, x).igual(v) {
				return true
			}
		}
	}
	return false
}

func EvaluarFiltro(g Grupo, r Registro, tipoDe TipoDe) bool {
	var activos []Nodo
	for _, h := range g.Hijos {
		if h.Tipo == "grupo" || condicionCompleta(h) {
			activos = append(activos, h)
		}
	}
	if len(activos) == 0 {
		return true
	}
	ev := func(h Nodo) bool {
		if h.Tipo == "grupo" {
			return EvaluarFiltro(h, r, tipoDe)
		}
		return EvaluarCondicion(h, r, tipoDe)
	}
	for _, h := range activos {
		ok := ev(h)
		if g.Union == "Y" && !ok {
			return false
		}
		if g.Union != "Y" && ok {
			return true
		}
	}
	return g.Union == "Y"
}

func ContarCondiciones(g Grupo) int {
	n := 0
	for _, h := range g.Hijos {
		if h.Tipo == "grupo" {
			n += ContarCondiciones(h)
		} else if condicionCompleta(h) {
			n++
		}
	}
	return n
}

func CamposDeFiltro(g Grupo) []string {
	var out []string
	for _, h := range g.Hijos {
		if h.Tipo == "grupo" {
			out = append(out, CamposDeFiltro(h)...)
		} else {
			out = append(out, h.Campo)
		}
	}
	return out
}

var etiquetasOperador = map[string]string{
	"igual": "es igual a", "distinto": "es distinto de", "contiene": "contiene", "empieza": "empieza con",
	"entre": "está entre", "mayor": "es mayor que", "menor": "es menor que", "vacio": "está vacío",
	"no_vacio": "no está vacío", "en_lista": "está en la lista",
}

// DescribirFiltro: descripción en lenguaje natural para los encabezados de los reportes.
func DescribirFiltro(g Grupo, etiqueta func(string) string, raiz bool) string {
	var partes []string
	for _, h := range g.Hijos {
		if h.Tipo == "grupo" {
			if d := DescribirFiltro(h, etiqueta, false); d != "" {
				partes = append(partes, "("+d+")")
			}
			continue
		}
		if !condicionCompleta(h) {
			continue
		}
		op, campo := etiquetasOperador[h.Operador], etiqueta(h.Campo)
		switch h.Operador {
		case "vacio", "no_vacio":
			partes = append(partes, campo+" "+op)
		case "entre":
			partes = append(partes, campo+" "+op+" «"+h.Valor+"» y «"+h.Valor2+"»")
		case "en_lista":
			vs := make([]string, len(h.Valores))
			for i, v := range h.Valores {
				vs[i] = "«" + v + "»"
			}
			partes = append(partes, campo+" "+op+" "+strings.Join(vs, ", "))
		default:
			partes = append(partes, campo+" "+op+" «"+h.Valor+"»")
		}
	}
	if len(partes) == 0 {
		if raiz {
			return "Sin filtros: se incluyen todas las filas."
		}
		return ""
	}
	if g.Union == "Y" {
		return strings.Join(partes, " y ")
	}
	return strings.Join(partes, " o ")
}
