package reportes

import (
	"bytes"
	"fmt"
	"math"
	"time"

	"github.com/go-pdf/fpdf"

	"github.com/skinlaser/centraliza/internal/domain"
)

var (
	colVerde = [3]int{28, 145, 150}
	colTinta = [3]int{30, 39, 51}
	colSuave = [3]int{91, 104, 120}
	paleta   = [][3]int{{28, 145, 150}, {232, 138, 46}, {94, 129, 244}, {196, 78, 120}, {120, 170, 60}, {150, 110, 200}, {90, 90, 90}, {220, 190, 40}}
)

const maxFilasTabla = 1500

type pdfDoc struct {
	*fpdf.Fpdf
	tr           func(string) string
	margen, util float64
	ancho, alto  float64
}

func (d *pdfDoc) espacio(necesario float64) {
	if d.GetY()+necesario > d.alto-18 {
		d.AddPage()
		d.SetY(d.margen)
	}
}

func (d *pdfDoc) color(c [3]int, f func(r, g, b int)) { f(c[0], c[1], c[2]) }

func (d *pdfDoc) recortar(s string, ancho float64) string {
	if d.GetStringWidth(d.tr(s)) <= ancho {
		return s
	}
	r := []rune(s)
	for len(r) > 1 && d.GetStringWidth(d.tr(string(r)+"…")) > ancho {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

func generarPDF(bloques []Contenido, meta Meta) ([]byte, error) {
	horizontal := false
	for _, b := range bloques {
		if b.Tipo == "tabla" && len(b.Columnas) > 6 {
			horizontal = true
		}
	}
	orient := "P"
	if horizontal {
		orient = "L"
	}
	p := fpdf.New(orient, "mm", "A4", "")
	p.SetTitle(meta.Titulo, true)
	p.SetCreator("Centraliza", true)
	ancho, alto := p.GetPageSize()
	d := &pdfDoc{Fpdf: p, tr: p.UnicodeTranslatorFromDescriptor(""), margen: 16, ancho: ancho, alto: alto}
	d.util = ancho - 2*d.margen
	p.SetMargins(d.margen, d.margen, d.margen)
	p.SetAutoPageBreak(false, 0)
	p.AliasNbPages("{nb}")
	p.SetFooterFunc(func() {
		p.SetY(-12)
		p.SetFont("Helvetica", "", 8)
		p.SetTextColor(colSuave[0], colSuave[1], colSuave[2])
		p.CellFormat(0, 6, d.tr(fmt.Sprintf("Centraliza · página %d de {nb}", p.PageNo())), "", 0, "C", false, 0, "")
	})
	p.AddPage()
	p.SetFillColor(colVerde[0], colVerde[1], colVerde[2])
	p.Rect(0, 0, ancho, 3, "F")
	p.SetFont("Helvetica", "", 9)
	p.SetTextColor(colSuave[0], colSuave[1], colSuave[2])
	p.SetXY(d.margen, d.margen)
	p.CellFormat(0, 4, "CENTRALIZA", "", 1, "L", false, 0, "")
	p.Ln(4)
	p.SetFont("Helvetica", "B", 18)
	p.SetTextColor(colTinta[0], colTinta[1], colTinta[2])
	p.MultiCell(d.util, 7.5, d.tr(meta.Titulo), "", "L", false)
	p.Ln(1)
	p.SetFont("Helvetica", "", 9.5)
	p.SetTextColor(colSuave[0], colSuave[1], colSuave[2])
	generado := time.Now().In(domain.Santiago).Format("02-01-2006 15:04")
	for _, l := range []string{"Período: " + meta.Periodo, "Filtros: " + meta.Filtros,
		fmt.Sprintf("%s filas · generado el %s", domain.NumeroES(float64(meta.Filas), 0), generado)} {
		p.MultiCell(d.util, 4.6, d.tr(l), "", "L", false)
	}
	p.Ln(3)
	p.SetDrawColor(227, 231, 236)
	p.Line(d.margen, p.GetY(), ancho-d.margen, p.GetY())
	p.Ln(6)

	for _, b := range bloques {
		d.espacio(24)
		p.SetFont("Helvetica", "B", 12.5)
		p.SetTextColor(colTinta[0], colTinta[1], colTinta[2])
		p.CellFormat(0, 6, d.tr(b.Titulo), "", 1, "L", false, 0, "")
		p.Ln(1)
		switch b.Tipo {
		case "tabla":
			d.tabla(b)
		case "medidas":
			d.medidas(b)
		case "texto":
			p.SetFont("Helvetica", "", 10)
			p.SetTextColor(colTinta[0], colTinta[1], colTinta[2])
			p.MultiCell(d.util, 5.2, d.tr(b.Texto), "", "L", false)
		case "grafico":
			d.grafico(b.Grafico)
		}
		p.Ln(8)
	}
	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (d *pdfDoc) tabla(b Contenido) {
	n := len(b.Columnas)
	if n == 0 {
		return
	}
	// Columnas numéricas más angostas que las de texto.
	pesos := make([]float64, n)
	var total float64
	for i, c := range b.Columnas {
		pesos[i] = 1
		if c.Tipo == domain.TCTexto || c.Tipo == domain.TCEmail {
			pesos[i] = 1.5
		}
		total += pesos[i]
	}
	anchos := make([]float64, n)
	for i := range anchos {
		anchos[i] = d.util * pesos[i] / total
	}
	cabecera := func() {
		d.SetFont("Helvetica", "B", 8.5)
		d.SetFillColor(colVerde[0], colVerde[1], colVerde[2])
		d.SetTextColor(255, 255, 255)
		for i, c := range b.Columnas {
			d.CellFormat(anchos[i], 7, d.tr(d.recortar(c.Etiqueta, anchos[i]-2)), "0", 0, "L", true, 0, "")
		}
		d.Ln(-1)
	}
	d.espacio(20)
	cabecera()
	d.SetFont("Helvetica", "", 8)
	filas := b.Filas
	truncado := len(filas) > maxFilasTabla
	if truncado {
		filas = filas[:maxFilasTabla]
	}
	for i, r := range filas {
		if d.GetY()+6 > d.alto-18 {
			d.AddPage()
			d.SetY(d.margen)
			cabecera()
			d.SetFont("Helvetica", "", 8)
		}
		fondo := i%2 == 1
		d.SetFillColor(244, 246, 248)
		d.SetTextColor(colTinta[0], colTinta[1], colTinta[2])
		for j, c := range b.Columnas {
			txt := TextoCelda(c.Tipo, c.Clave, r[c.Clave])
			al := "L"
			if c.Tipo == domain.TCMonto || c.Tipo == domain.TCNumero {
				al = "R"
			}
			d.CellFormat(anchos[j], 6, d.tr(d.recortar(txt, anchos[j]-2)), "0", 0, al, fondo, 0, "")
		}
		d.Ln(-1)
	}
	if truncado {
		d.Ln(2)
		d.SetFont("Helvetica", "I", 8.5)
		d.SetTextColor(colSuave[0], colSuave[1], colSuave[2])
		d.MultiCell(d.util, 4.5, d.tr(fmt.Sprintf("Se muestran las primeras %d de %s filas. El detalle completo está en el archivo Excel.",
			maxFilasTabla, domain.NumeroES(float64(len(b.Filas)), 0))), "", "L", false)
	}
}

func (d *pdfDoc) medidas(b Contenido) {
	d.SetFont("Helvetica", "I", 9)
	d.SetTextColor(colSuave[0], colSuave[1], colSuave[2])
	d.CellFormat(0, 5, d.tr("Campo: "+b.Campo), "", 1, "L", false, 0, "")
	d.SetFont("Helvetica", "", 10)
	for i, m := range b.Medidas {
		d.espacio(8)
		d.SetFillColor(244, 246, 248)
		d.SetTextColor(colTinta[0], colTinta[1], colTinta[2])
		d.CellFormat(d.util*0.6, 7, d.tr(m.Medida), "", 0, "L", i%2 == 1, 0, "")
		d.SetFont("Helvetica", "B", 10)
		d.CellFormat(d.util*0.4, 7, d.tr(m.Valor), "", 1, "R", i%2 == 1, 0, "")
		d.SetFont("Helvetica", "", 10)
	}
}

// grafico dibuja el gráfico con primitivas vectoriales. Caja y dispersión grande se resumen en tabla.
func (d *pdfDoc) grafico(g *DatosGrafico) {
	const alto = 70.0
	d.espacio(alto + 24)
	x0, y0, w := d.margen, d.GetY(), d.util
	switch g.Tipo {
	case "circular", "anillo":
		d.pastel(g, x0, y0, w, alto)
	case "heatmap":
		d.mapaCalor(g, x0, y0, w)
		return
	case "caja":
		d.tablaSimple([]string{g.EtiquetaX, "Mín.", "P25", "Mediana", "P75", "Máx."}, func(emit func(...string)) {
			for i, c := range g.Categorias {
				v := g.Cajas[i]
				emit(c, domain.NumeroES(v[0], 2), domain.NumeroES(v[1], 2), domain.NumeroES(v[2], 2), domain.NumeroES(v[3], 2), domain.NumeroES(v[4], 2))
			}
		})
		return
	case "dispersion":
		d.dispersion(g, x0, y0, w, alto)
	default:
		d.ejes(g, x0, y0, w, alto)
		return
	}
	d.SetY(y0 + alto + 4)
}

func (d *pdfDoc) leyenda(nombres []string) {
	d.SetFont("Helvetica", "", 8)
	x := d.margen
	for i, n := range nombres {
		c := paleta[i%len(paleta)]
		w := d.GetStringWidth(d.tr(n)) + 8
		if x+w > d.margen+d.util {
			x = d.margen
			d.Ln(4.5)
		}
		d.SetFillColor(c[0], c[1], c[2])
		d.Rect(x, d.GetY()+1, 3, 3, "F")
		d.SetXY(x+4, d.GetY())
		d.SetTextColor(colSuave[0], colSuave[1], colSuave[2])
		d.CellFormat(w-4, 5, d.tr(n), "", 0, "L", false, 0, "")
		x += w + 2
	}
	d.Ln(5)
}

// ejes dibuja barras (agrupadas o apiladas), líneas o áreas sobre ejes cartesianos.
func (d *pdfDoc) ejes(g *DatosGrafico, x0, y0, w, h float64) {
	if len(g.Categorias) == 0 || len(g.Series) == 0 {
		d.SetFont("Helvetica", "I", 9)
		d.CellFormat(0, 6, "Sin datos para graficar.", "", 1, "L", false, 0, "")
		return
	}
	apilado := g.Tipo == "barras_apiladas" || g.Tipo == "areas"
	esBarra := g.Tipo == "barras" || g.Tipo == "barras_apiladas" || g.Tipo == "histograma"
	maxV := 0.0
	for i := range g.Categorias {
		suma := 0.0
		for _, s := range g.Series {
			if apilado {
				suma += s.Valores[i]
			} else {
				suma = math.Max(suma, s.Valores[i])
			}
		}
		maxV = math.Max(maxV, suma)
	}
	if maxV == 0 {
		maxV = 1
	}
	izq, base := 18.0, y0+h-9
	area := h - 14
	d.SetDrawColor(227, 231, 236)
	d.SetFont("Helvetica", "", 7)
	d.SetTextColor(colSuave[0], colSuave[1], colSuave[2])
	for i := 0; i <= 4; i++ {
		y := base - area*float64(i)/4
		d.Line(x0+izq, y, x0+w, y)
		d.SetXY(x0, y-2)
		d.CellFormat(izq-2, 4, d.tr(domain.NumeroES(maxV*float64(i)/4, 0)), "", 0, "R", false, 0, "")
	}
	n := len(g.Categorias)
	paso := (w - izq) / float64(n)
	cada := 1 + n/14
	for i, c := range g.Categorias {
		if i%cada == 0 {
			d.SetXY(x0+izq+paso*float64(i), base+1)
			d.CellFormat(paso*float64(cada), 4, d.tr(d.recortar(c, paso*float64(cada)-1)), "", 0, "C", false, 0, "")
		}
	}
	acum := make([]float64, n)
	for si, s := range g.Series {
		c := paleta[si%len(paleta)]
		d.SetFillColor(c[0], c[1], c[2])
		d.SetDrawColor(c[0], c[1], c[2])
		if esBarra {
			ns := len(g.Series)
			ancho := paso * 0.7
			if !apilado {
				ancho /= float64(ns)
			}
			for i, v := range s.Valores {
				alt := area * v / maxV
				x := x0 + izq + paso*float64(i) + paso*0.15
				y := base - alt
				if apilado {
					y -= area * acum[i] / maxV
				} else {
					x += ancho * float64(si)
				}
				d.Rect(x, y, ancho, alt, "F")
				acum[i] += v
			}
			continue
		}
		d.SetLineWidth(0.5)
		var pts []fpdf.PointType
		for i, v := range s.Valores {
			base0 := 0.0
			if apilado {
				base0 = acum[i]
			}
			pts = append(pts, fpdf.PointType{X: x0 + izq + paso*(float64(i)+0.5), Y: base - area*(v+base0)/maxV})
			acum[i] += v
		}
		if g.Tipo == "areas" {
			poli := append([]fpdf.PointType{{X: pts[0].X, Y: base}}, pts...)
			poli = append(poli, fpdf.PointType{X: pts[len(pts)-1].X, Y: base})
			d.SetAlpha(0.3, "Normal")
			d.Polygon(poli, "F")
			d.SetAlpha(1, "Normal")
		}
		if s.Nombre == "Tendencia" {
			d.SetDashPattern([]float64{1.5, 1}, 0)
		}
		for i := 1; i < len(pts); i++ {
			d.Line(pts[i-1].X, pts[i-1].Y, pts[i].X, pts[i].Y)
		}
		d.SetDashPattern([]float64{}, 0)
		d.SetLineWidth(0.2)
	}
	d.SetY(y0 + h + 1)
	if len(g.Series) > 1 {
		var nombres []string
		for _, s := range g.Series {
			nombres = append(nombres, s.Nombre)
		}
		d.leyenda(nombres)
	}
}

func (d *pdfDoc) pastel(g *DatosGrafico, x0, y0, w, h float64) {
	if len(g.Series) == 0 {
		return
	}
	var total float64
	for _, v := range g.Series[0].Valores {
		total += v
	}
	if total == 0 {
		return
	}
	cx, cy, r := x0+h/2+4, y0+h/2, h/2-3
	ang := -math.Pi / 2
	for i, v := range g.Series[0].Valores {
		a2 := ang + 2*math.Pi*v/total
		c := paleta[i%len(paleta)]
		d.SetFillColor(c[0], c[1], c[2])
		pts := []fpdf.PointType{{X: cx, Y: cy}}
		for a := ang; a <= a2+1e-9; a += math.Pi / 90 {
			pts = append(pts, fpdf.PointType{X: cx + r*math.Cos(a), Y: cy + r*math.Sin(a)})
		}
		pts = append(pts, fpdf.PointType{X: cx + r*math.Cos(a2), Y: cy + r*math.Sin(a2)})
		d.Polygon(pts, "F")
		ang = a2
	}
	if g.Tipo == "anillo" {
		d.SetFillColor(255, 255, 255)
		d.Circle(cx, cy, r*0.55, "F")
	}
	d.SetFont("Helvetica", "", 8)
	ly := y0 + 2
	for i, c := range g.Categorias {
		if i >= 12 {
			break
		}
		col := paleta[i%len(paleta)]
		d.SetFillColor(col[0], col[1], col[2])
		d.Rect(x0+h+14, ly+1, 3, 3, "F")
		d.SetXY(x0+h+19, ly)
		d.SetTextColor(colTinta[0], colTinta[1], colTinta[2])
		d.CellFormat(w-h-20, 5, d.tr(fmt.Sprintf("%s · %s (%s %%)", d.recortar(c, 60), domain.NumeroES(g.Series[0].Valores[i], 0),
			domain.NumeroES(g.Series[0].Valores[i]/total*100, 1))), "", 0, "L", false, 0, "")
		ly += 5.2
	}
}

func (d *pdfDoc) dispersion(g *DatosGrafico, x0, y0, w, h float64) {
	if len(g.Puntos) == 0 {
		return
	}
	minX, maxX, minY, maxY := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, p := range g.Puntos {
		minX, maxX, minY, maxY = math.Min(minX, p[0]), math.Max(maxX, p[0]), math.Min(minY, p[1]), math.Max(maxY, p[1])
	}
	rx, ry := math.Max(maxX-minX, 1e-9), math.Max(maxY-minY, 1e-9)
	izq := 18.0
	d.SetDrawColor(227, 231, 236)
	d.Rect(x0+izq, y0, w-izq, h-6, "D")
	d.SetFillColor(paleta[0][0], paleta[0][1], paleta[0][2])
	paso := 1 + len(g.Puntos)/3000
	for i := 0; i < len(g.Puntos); i += paso {
		p := g.Puntos[i]
		d.Circle(x0+izq+(p[0]-minX)/rx*(w-izq), y0+(h-6)-(p[1]-minY)/ry*(h-6), 0.5, "F")
	}
	d.SetFont("Helvetica", "", 7)
	d.SetTextColor(colSuave[0], colSuave[1], colSuave[2])
	d.SetXY(x0, y0)
	d.CellFormat(izq-1, 4, d.tr(domain.NumeroES(maxY, 0)), "", 0, "R", false, 0, "")
	d.SetXY(x0, y0+h-10)
	d.CellFormat(izq-1, 4, d.tr(domain.NumeroES(minY, 0)), "", 0, "R", false, 0, "")
	d.SetXY(x0+izq, y0+h-5)
	d.CellFormat(w-izq, 4, d.tr(fmt.Sprintf("%s (%s a %s) · eje Y: %s", g.EtiquetaX, domain.NumeroES(minX, 0), domain.NumeroES(maxX, 0), g.EtiquetaY)), "", 0, "C", false, 0, "")
}

func (d *pdfDoc) mapaCalor(g *DatosGrafico, x0, y0, w float64) {
	izq, celdaH := 12.0, 5.0
	celdaW := (w - izq) / 24
	d.SetFont("Helvetica", "", 7)
	d.SetTextColor(colSuave[0], colSuave[1], colSuave[2])
	for h := 0; h < 24; h++ {
		d.SetXY(x0+izq+celdaW*float64(h), y0)
		d.CellFormat(celdaW, 4, fmt.Sprintf("%02d", h), "", 0, "C", false, 0, "")
	}
	for dia := 0; dia < 7; dia++ {
		y := y0 + 4 + celdaH*float64(dia)
		d.SetXY(x0, y)
		d.CellFormat(izq-1, celdaH, d.tr(domain.DiasCortos[dia]), "", 0, "R", false, 0, "")
		for h := 0; h < 24; h++ {
			t := 0.0
			if g.MapaMax > 0 {
				t = g.Mapa[dia][h] / g.MapaMax
			}
			d.SetFillColor(int(240-212*t), int(246-101*t), int(246-96*t))
			d.Rect(x0+izq+celdaW*float64(h), y, celdaW-0.3, celdaH-0.3, "F")
		}
	}
	d.SetY(y0 + 4 + celdaH*7 + 3)
}

// tablaSimple imprime una tabla pequeña (resumen de gráficos que no tienen equivalente vectorial).
func (d *pdfDoc) tablaSimple(cab []string, filas func(emit func(...string))) {
	ancho := d.util / float64(len(cab))
	d.SetFont("Helvetica", "B", 8.5)
	d.SetFillColor(colVerde[0], colVerde[1], colVerde[2])
	d.SetTextColor(255, 255, 255)
	for _, c := range cab {
		d.CellFormat(ancho, 6, d.tr(d.recortar(c, ancho-2)), "", 0, "L", true, 0, "")
	}
	d.Ln(-1)
	d.SetFont("Helvetica", "", 8)
	d.SetTextColor(colTinta[0], colTinta[1], colTinta[2])
	i := 0
	filas(func(celdas ...string) {
		d.espacio(8)
		for _, c := range celdas {
			d.CellFormat(ancho, 5.5, d.tr(d.recortar(c, ancho-2)), "", 0, "L", i%2 == 1, 0, "")
		}
		d.Ln(-1)
		i++
	})
}
