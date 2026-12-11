package reportes

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/skinlaser/centraliza/internal/domain"
)

const (
	verde      = "1C9196"
	fmtCLP     = `"$"#,##0;-"$"#,##0`
	fmtFecha   = "dd-mm-yyyy"
	fmtFechaHM = "dd-mm-yyyy hh:mm"
)

type estilos struct{ encabezado, clp, fecha, fechaHM, titulo, suave, negrita, envuelto int }

func crearEstilos(f *excelize.File) (e estilos) {
	e.encabezado, _ = f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{verde}},
		Alignment: &excelize.Alignment{Vertical: "center", WrapText: true},
	})
	cl := fmtCLP
	e.clp, _ = f.NewStyle(&excelize.Style{CustomNumFmt: &cl})
	ff, fh := fmtFecha, fmtFechaHM
	e.fecha, _ = f.NewStyle(&excelize.Style{CustomNumFmt: &ff})
	e.fechaHM, _ = f.NewStyle(&excelize.Style{CustomNumFmt: &fh})
	e.titulo, _ = f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 16, Color: verde}})
	e.suave, _ = f.NewStyle(&excelize.Style{Font: &excelize.Font{Color: "5B6878", Italic: true}})
	e.negrita, _ = f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 12}})
	e.envuelto, _ = f.NewStyle(&excelize.Style{Alignment: &excelize.Alignment{WrapText: true, Vertical: "top"}})
	return
}

func nombreHoja(base string, usados map[string]bool) string {
	limpio := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/*?:[]`, r) {
			return ' '
		}
		return r
	}, base)
	limpio = strings.TrimSpace(limpio)
	if r := []rune(limpio); len(r) > 28 {
		limpio = string(r[:28])
	}
	if limpio == "" {
		limpio = "Hoja"
	}
	n := limpio
	for i := 2; usados[strings.ToLower(n)]; i++ {
		r := []rune(limpio)
		if len(r) > 25 {
			r = r[:25]
		}
		n = fmt.Sprintf("%s (%d)", string(r), i)
	}
	usados[strings.ToLower(n)] = true
	return n
}

func aFechaExcel(iso string) (time.Time, bool) {
	p, ok := domain.PartesDeFecha(iso)
	if !ok {
		return time.Time{}, false
	}
	var h, m int
	if p.Hora != "" {
		fmt.Sscanf(p.Hora, "%d:%d", &h, &m)
	}
	return time.Date(p.A, time.Month(p.M), p.D, h, m, 0, 0, time.UTC), true
}

func celda(col, fila int) string {
	c, _ := excelize.CoordinatesToCellName(col, fila)
	return c
}

// generarExcel arma el libro: hoja «Resumen» + una hoja por tabla; medidas, textos y gráficos van en el resumen.
func generarExcel(bloques []Contenido, meta Meta) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	st := crearEstilos(f)
	usados := map[string]bool{}
	resumen := nombreHoja("Resumen", usados)
	_ = f.SetSheetName("Sheet1", resumen)
	_ = f.SetDocProps(&excelize.DocProperties{Creator: "Centraliza", Created: time.Now().UTC().Format(time.RFC3339)})
	_ = f.SetSheetView(resumen, 0, &excelize.ViewOptions{ShowGridLines: boolPtr(false)})
	for i, w := range []float64{34, 22, 18, 18, 18, 18} {
		c, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(resumen, c, c, w)
	}
	_ = f.SetCellValue(resumen, "A1", neutralizarCelda(meta.Titulo))
	_ = f.SetCellStyle(resumen, "A1", "A1", st.titulo)
	generado := time.Now().In(domain.Santiago).Format("02-01-2006 15:04")
	for i, kv := range [][2]any{{"Plantilla", meta.Plantilla}, {"Período", meta.Periodo}, {"Filtros", meta.Filtros},
		{"Filas incluidas", meta.Filas}, {"Generado", generado}} {
		r := 3 + i
		_ = f.SetCellValue(resumen, celda(1, r), kv[0])
		_ = f.SetCellStyle(resumen, celda(1, r), celda(1, r), st.suave)
		if s, ok := kv[1].(string); ok {
			_ = f.SetCellValue(resumen, celda(2, r), neutralizarCelda(s))
		} else {
			_ = f.SetCellValue(resumen, celda(2, r), kv[1])
		}
	}
	fila := 3 + 5 + 2

	for n, b := range bloques {
		switch b.Tipo {
		case "tabla":
			hoja := nombreHoja(b.Titulo, usados)
			if err := escribirTabla(f, hoja, b, st); err != nil {
				return nil, err
			}
			_ = f.SetCellValue(resumen, celda(1, fila), fmt.Sprintf("%s: ver hoja «%s» (%d filas)", neutralizarCelda(b.Titulo), hoja, len(b.Filas)))
			_ = f.SetCellStyle(resumen, celda(1, fila), celda(1, fila), st.suave)
			fila += 2
		case "medidas":
			_ = f.SetCellValue(resumen, celda(1, fila), neutralizarCelda(b.Titulo)+" · "+neutralizarCelda(b.Campo))
			_ = f.SetCellStyle(resumen, celda(1, fila), celda(1, fila), st.negrita)
			fila++
			for _, m := range b.Medidas {
				_ = f.SetCellValue(resumen, celda(1, fila), m.Medida)
				switch v := m.Bruto.(type) {
				case float64:
					_ = f.SetCellValue(resumen, celda(2, fila), v)
					if m.EsMonto {
						_ = f.SetCellStyle(resumen, celda(2, fila), celda(2, fila), st.clp)
					}
					if m.EsPorcentaje {
						_ = f.SetCellValue(resumen, celda(2, fila), m.Valor)
					}
				case string:
					_ = f.SetCellValue(resumen, celda(2, fila), neutralizarCelda(v))
				default:
					_ = f.SetCellValue(resumen, celda(2, fila), "Sin dato")
				}
				fila++
			}
			fila++
		case "texto":
			_ = f.SetCellValue(resumen, celda(1, fila), neutralizarCelda(b.Titulo))
			_ = f.SetCellStyle(resumen, celda(1, fila), celda(1, fila), st.negrita)
			fila++
			_ = f.MergeCell(resumen, celda(1, fila), celda(6, fila))
			_ = f.SetCellValue(resumen, celda(1, fila), neutralizarCelda(b.Texto))
			_ = f.SetCellStyle(resumen, celda(1, fila), celda(1, fila), st.envuelto)
			_ = f.SetRowHeight(resumen, fila, float64(18*(len(b.Texto)/95+1)))
			fila += 2
		case "grafico":
			fila = escribirGrafico(f, resumen, fila, n, b, st)
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func boolPtr(b bool) *bool { return &b }

func escribirTabla(f *excelize.File, hoja string, b Contenido, st estilos) error {
	if _, err := f.NewSheet(hoja); err != nil {
		return err
	}
	sw, err := f.NewStreamWriter(hoja)
	if err != nil {
		return err
	}
	for i, c := range b.Columnas {
		w := float64(max(12, len([]rune(c.Etiqueta))+4, map[bool]int{true: 24, false: 14}[c.Tipo == domain.TCTexto]))
		_ = sw.SetColWidth(i+1, i+1, min(w, 42))
	}
	_ = sw.SetPanes(&excelize.Panes{Freeze: true, Split: false, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	cab := make([]any, len(b.Columnas))
	for i, c := range b.Columnas {
		cab[i] = excelize.Cell{StyleID: st.encabezado, Value: c.Etiqueta}
	}
	if err := sw.SetRow("A1", cab); err != nil {
		return err
	}
	for i, r := range b.Filas {
		fila := make([]any, len(b.Columnas))
		for j, c := range b.Columnas {
			v := r[c.Clave]
			switch x := v.(type) {
			case nil:
				fila[j] = nil
			case string:
				if strings.HasPrefix(c.Clave, "__") {
					fila[j] = domain.EtiquetaCategoria(c.Clave, x)
				} else if c.Tipo == domain.TCFecha {
					if t, ok := aFechaExcel(x); ok {
						est := st.fecha
						if len(x) > 10 {
							est = st.fechaHM
						}
						fila[j] = excelize.Cell{StyleID: est, Value: t}
					} else {
						fila[j] = neutralizarCelda(x)
					}
				} else {
					fila[j] = neutralizarCelda(TextoCelda(c.Tipo, c.Clave, x))
				}
			case float64:
				switch {
				case strings.HasPrefix(c.Clave, "__"):
					fila[j] = domain.EtiquetaCategoria(c.Clave, x)
				case c.Tipo == domain.TCMonto:
					fila[j] = excelize.Cell{StyleID: st.clp, Value: x}
				default:
					fila[j] = x
				}
			default:
				fila[j] = neutralizarCelda(domain.ATexto(v))
			}
		}
		if err := sw.SetRow(celda(1, i+2), fila); err != nil {
			return err
		}
	}
	if err := sw.Flush(); err != nil {
		return err
	}
	if len(b.Columnas) > 0 {
		_ = f.AutoFilter(hoja, fmt.Sprintf("A1:%s", celda(len(b.Columnas), max(1, len(b.Filas)+1))), nil)
	}
	return nil
}

// escribirGrafico agrega los datos del gráfico al resumen y, cuando existe equivalente, un gráfico nativo de Excel.
func escribirGrafico(f *excelize.File, hoja string, fila, n int, b Contenido, st estilos) int {
	g := b.Grafico
	titulo := neutralizarCelda(b.Titulo)
	_ = f.SetCellValue(hoja, celda(1, fila), titulo)
	_ = f.SetCellStyle(hoja, celda(1, fila), celda(1, fila), st.negrita)
	fila++
	ini := fila
	switch g.Tipo {
	case "dispersion":
		_ = f.SetCellValue(hoja, celda(1, fila), g.EtiquetaX)
		_ = f.SetCellValue(hoja, celda(2, fila), g.EtiquetaY)
		fila++
		for i, p := range g.Puntos {
			if i >= 5000 {
				break
			}
			_ = f.SetCellValue(hoja, celda(1, fila), p[0])
			_ = f.SetCellValue(hoja, celda(2, fila), p[1])
			fila++
		}
	case "caja":
		for i, h := range []string{g.EtiquetaX, "Mínimo", "Percentil 25", "Mediana", "Percentil 75", "Máximo"} {
			_ = f.SetCellValue(hoja, celda(i+1, fila), h)
		}
		fila++
		for i, c := range g.Categorias {
			_ = f.SetCellValue(hoja, celda(1, fila), neutralizarCelda(c))
			for j, v := range g.Cajas[i] {
				_ = f.SetCellValue(hoja, celda(j+2, fila), v)
			}
			fila++
		}
	case "heatmap":
		_ = f.SetCellValue(hoja, celda(1, fila), "Día \\ Hora")
		for h := 0; h < 24; h++ {
			_ = f.SetCellValue(hoja, celda(h+2, fila), fmt.Sprintf("%02d", h))
		}
		fila++
		for d := 0; d < 7; d++ {
			_ = f.SetCellValue(hoja, celda(1, fila), domain.DiasCortos[d])
			for h := 0; h < 24; h++ {
				_ = f.SetCellValue(hoja, celda(h+2, fila), g.Mapa[d][h])
			}
			fila++
		}
	default:
		_ = f.SetCellValue(hoja, celda(1, fila), g.EtiquetaX)
		for j, s := range g.Series {
			_ = f.SetCellValue(hoja, celda(j+2, fila), neutralizarCelda(s.Nombre))
		}
		fila++
		for i, c := range g.Categorias {
			_ = f.SetCellValue(hoja, celda(1, fila), neutralizarCelda(c))
			for j, s := range g.Series {
				_ = f.SetCellValue(hoja, celda(j+2, fila), s.Valores[i])
			}
			fila++
		}
	}
	fin := fila - 1
	tipo, hayGrafico := map[string]excelize.ChartType{
		"barras": excelize.Col, "barras_apiladas": excelize.ColStacked, "lineas": excelize.Line, "tendencia": excelize.Line,
		"areas": excelize.AreaStacked, "circular": excelize.Pie, "anillo": excelize.Doughnut, "histograma": excelize.Col,
		"dispersion": excelize.Scatter,
	}[g.Tipo]
	if hayGrafico && fin > ini {
		var series []excelize.ChartSeries
		if g.Tipo == "dispersion" {
			series = []excelize.ChartSeries{{Name: g.EtiquetaY,
				Categories: fmt.Sprintf("'%s'!$A$%d:$A$%d", hoja, ini+1, fin), Values: fmt.Sprintf("'%s'!$B$%d:$B$%d", hoja, ini+1, fin)}}
		} else {
			for j := range g.Series {
				col, _ := excelize.ColumnNumberToName(j + 2)
				series = append(series, excelize.ChartSeries{Name: fmt.Sprintf("'%s'!$%s$%d", hoja, col, ini),
					Categories: fmt.Sprintf("'%s'!$A$%d:$A$%d", hoja, ini+1, fin), Values: fmt.Sprintf("'%s'!$%s$%d:$%s$%d", hoja, col, ini+1, col, fin)})
			}
		}
		_ = f.AddChart(hoja, celda(8, ini), &excelize.Chart{
			Type: tipo, Series: series, Title: []excelize.RichTextRun{{Text: b.Titulo}},
			Dimension: excelize.ChartDimension{Width: 640, Height: 320},
			Legend:    excelize.ChartLegend{Position: "bottom"},
		})
		if filas := 17; fila-ini < filas {
			fila = ini + filas
		}
	}
	return fila + 1
}
