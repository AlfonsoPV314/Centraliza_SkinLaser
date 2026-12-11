// Package reportes implementa el MS Reportes: recibe una plantilla, un período y filtros, consulta los datos
// y devuelve archivos Excel y/o PDF. Punto de variación LPS: formatos de exportación.
package reportes

import (
	"regexp"
	"strings"

	"github.com/skinlaser/centraliza/internal/domain"
)

type Columna struct {
	Clave    string
	Etiqueta string
	Tipo     domain.TipoCampo
}

type FilaMedida struct {
	Medida                string
	Valor                 string
	Bruto                 any
	EsMonto, EsPorcentaje bool
}

type DatosGrafico struct {
	Tipo       string
	Categorias []string
	Series     []domain.Serie
	EtiquetaY  string
	Puntos     [][2]float64 // dispersión
	EtiquetaX  string
	Cajas      [][5]float64
	Mapa       [7][24]float64
	MapaMax    float64
}

// Contenido es un bloque de la plantilla ya calculado con los datos del período.
type Contenido struct {
	Tipo     string // tabla | grafico | medidas | texto
	Titulo   string
	Columnas []Columna         // tabla
	Filas    []domain.Registro // tabla
	Grafico  *DatosGrafico     // grafico
	Campo    string            // medidas
	Medidas  []FilaMedida      // medidas
	Texto    string            // texto
}

type Meta struct {
	Titulo, Plantilla, Periodo, Filtros string
	Filas                               int
}

type contexto struct {
	plantilla  string
	registros  []domain.Registro
	anteriores []domain.Registro // nil si no corresponde
	columnas   []domain.ColumnaCatalogo
	periodo    string
}

func (c contexto) tipoColumna(clave string) domain.TipoCampo {
	for _, x := range append(append([]domain.ColumnaCatalogo{}, c.columnas...), domain.CamposDerivados...) {
		if x.Clave == clave {
			return x.Tipo
		}
	}
	return domain.TCTexto
}

func (c contexto) etiqueta(clave string) string {
	for _, x := range append(append([]domain.ColumnaCatalogo{}, c.columnas...), domain.CamposDerivados...) {
		if x.Clave == clave {
			return x.Etiqueta
		}
	}
	return clave
}

var reRunNorm = regexp.MustCompile(`^\d+-[\dK]$`)

// TextoCelda: texto legible de una celda (PDF y vista previa).
func TextoCelda(tipo domain.TipoCampo, clave string, v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok && s == "" {
		return ""
	}
	if strings.HasPrefix(clave, "__") {
		return domain.EtiquetaCategoria(clave, v)
	}
	switch x := v.(type) {
	case float64:
		switch tipo {
		case domain.TCMonto:
			return domain.FormatearCLP(x)
		case domain.TCNumero:
			return domain.FormatearNumero(x, 2)
		}
	case string:
		if tipo == domain.TCFecha {
			return domain.FormatearFecha(x, true)
		}
		if tipo == domain.TCDocumento && reRunNorm.MatchString(x) {
			cuerpo, dv, _ := strings.Cut(x, "-")
			var b strings.Builder
			for i, r := range cuerpo {
				if i > 0 && (len(cuerpo)-i)%3 == 0 {
					b.WriteByte('.')
				}
				b.WriteRune(r)
			}
			return b.String() + "-" + dv
		}
	}
	return domain.ATexto(v)
}

func valores(regs []domain.Registro, campo string) []any {
	out := make([]any, len(regs))
	for i, r := range regs {
		out[i] = r[campo]
	}
	return out
}

func construirGrafico(b domain.Bloque, regs []domain.Registro, etiqueta func(string) string) *DatosGrafico {
	nombreY := "Cantidad"
	if b.Agregacion != "conteo" {
		pref := "Promedio"
		if b.Agregacion == "suma" {
			pref = "Suma"
		}
		nombreY = pref + " de " + strings.ToLower(etiqueta(b.CampoY))
	}
	d := &DatosGrafico{Tipo: b.Grafico, EtiquetaY: nombreY, EtiquetaX: etiqueta(b.CampoX)}
	switch b.Grafico {
	case "barras", "barras_apiladas", "lineas", "areas", "tendencia", "circular", "anillo":
		serie := ""
		if b.Grafico == "barras_apiladas" {
			serie = b.CampoSerie
		}
		max := 24
		if b.Grafico == "circular" || b.Grafico == "anillo" {
			max = 12
		}
		c := domain.Agrupar(regs, b.CampoX, b.Agregacion, b.CampoY, serie, max)
		d.Categorias, d.Series = c.Categorias, c.Series
		for i := range d.Series {
			if d.Series[i].Nombre == "Total" {
				d.Series[i].Nombre = nombreY
			}
		}
		if b.Grafico == "tendencia" && len(d.Series) > 0 {
			d.Series = append(d.Series, domain.Serie{Nombre: "Tendencia", Valores: domain.TendenciaLineal(d.Series[0].Valores)})
		}
	case "histograma":
		var v []float64
		for _, r := range regs {
			if x, ok := r[b.CampoX].(float64); ok {
				v = append(v, x)
			}
		}
		cats, cont := domain.Histograma(v, 10)
		d.Categorias, d.Series = cats, []domain.Serie{{Nombre: "Cantidad", Valores: cont}}
		d.EtiquetaY = "Cantidad"
	case "dispersion":
		d.EtiquetaY = etiqueta(b.CampoY)
		for _, r := range regs {
			x, ok1 := r[b.CampoX].(float64)
			y, ok2 := r[b.CampoY].(float64)
			if ok1 && ok2 {
				d.Puntos = append(d.Puntos, [2]float64{x, y})
			}
		}
	case "caja":
		d.Categorias, d.Cajas = domain.Cajas(regs, b.CampoX, b.CampoY)
		d.EtiquetaY = etiqueta(b.CampoY)
	case "heatmap":
		d.Mapa, d.MapaMax = domain.MapaCalor(regs)
	}
	return d
}

var medidasPorcentuales = map[string]bool{"porcentaje": true, "variacion": true}

func prepararArchivo(a domain.ArchivoPlantilla, ctx contexto) []Contenido {
	pacientes := map[any]bool{}
	for _, r := range ctx.registros {
		if r["documento"] != nil && r["documento"] != "" {
			pacientes[r["documento"]] = true
		}
	}
	anterior := func(campo string) []any {
		if ctx.anteriores == nil {
			return nil
		}
		return valores(ctx.anteriores, campo)
	}
	out := make([]Contenido, 0, len(a.Bloques))
	for _, b := range a.Bloques {
		switch b.Tipo {
		case "tabla":
			cols := make([]Columna, len(b.Campos))
			for i, c := range b.Campos {
				cols[i] = Columna{c, ctx.etiqueta(c), ctx.tipoColumna(c)}
			}
			out = append(out, Contenido{Tipo: "tabla", Titulo: b.Titulo, Columnas: cols, Filas: ctx.registros})
		case "grafico":
			out = append(out, Contenido{Tipo: "grafico", Titulo: b.Titulo, Grafico: construirGrafico(b, ctx.registros, ctx.etiqueta)})
		case "medidas":
			esMonto := ctx.tipoColumna(b.Campo) == domain.TCMonto
			r := domain.CalcularMedidas(valores(ctx.registros, b.Campo), b.Medidas, len(ctx.registros), anterior(b.Campo))
			c := Contenido{Tipo: "medidas", Titulo: b.Titulo, Campo: ctx.etiqueta(b.Campo)}
			for _, m := range b.Medidas {
				v := r[m]
				pct := medidasPorcentuales[m]
				txt := "Sin dato"
				switch x := v.(type) {
				case string:
					txt = x
				case float64:
					switch {
					case pct:
						txt = domain.FormatearPorcentaje(x)
					case m == "conteo":
						txt = domain.FormatearNumero(x, 0)
					case esMonto:
						txt = domain.FormatearCLP(x)
					default:
						txt = domain.FormatearNumero(x, 2)
					}
				}
				c.Medidas = append(c.Medidas, FilaMedida{domain.EtiquetasMedida[m], txt, v, esMonto && !pct && m != "conteo", pct})
			}
			out = append(out, c)
		case "texto":
			todas := []string{"conteo", "suma", "promedio", "mediana", "moda", "minimo", "maximo", "desviacion", "variacion"}
			med := domain.CalcularMedidas(valores(ctx.registros, b.Campo), todas, len(ctx.registros), anterior(b.Campo))
			out = append(out, Contenido{Tipo: "texto", Titulo: b.Titulo, Texto: domain.RedactarProsa(b.Texto, domain.ValoresProsa{
				Periodo: ctx.periodo, Filas: len(ctx.registros), Pacientes: len(pacientes), Campo: ctx.etiqueta(b.Campo),
				EsMonto: ctx.tipoColumna(b.Campo) == domain.TCMonto, Medidas: med,
			})})
		}
	}
	return out
}

// necesitaAnterior: ¿algún bloque necesita el período anterior?
func necesitaAnterior(archivos []domain.ArchivoPlantilla) bool {
	for _, a := range archivos {
		for _, b := range a.Bloques {
			if b.Tipo == "texto" {
				return true
			}
			if b.Tipo == "medidas" {
				for _, m := range b.Medidas {
					if m == "variacion" {
						return true
					}
				}
			}
		}
	}
	return false
}

var reNombreArchivo = regexp.MustCompile(`[\\/:*?"<>|]+`)

func limpiarNombre(s string) string {
	return strings.Join(strings.Fields(reNombreArchivo.ReplaceAllString(s, " ")), " ")
}

func nombreArchivo(plantilla string, a domain.ArchivoPlantilla, ext string) string {
	n := limpiarNombre(a.Nombre)
	if n == "" {
		n = "Reporte"
	}
	return limpiarNombre(plantilla) + " - " + n + " " + domain.HoyISO() + "." + ext
}

// neutralizarCelda mitiga la inyección de fórmulas: los textos que empiezan con = + - @ se anteponen con apóstrofo.
func neutralizarCelda(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
