package domain

import "slices"

// Estructura tipada de los archivos de una plantilla (para validar y para generar reportes).

type Bloque struct {
	ID         string   `json:"id"`
	Tipo       string   `json:"tipo"` // tabla | grafico | medidas | texto
	Titulo     string   `json:"titulo"`
	Campos     []string `json:"campos,omitempty"`     // tabla
	Grafico    string   `json:"grafico,omitempty"`    // grafico
	CampoX     string   `json:"campoX,omitempty"`     // grafico
	CampoY     string   `json:"campoY,omitempty"`     // grafico
	Agregacion string   `json:"agregacion,omitempty"` // grafico: conteo | suma | promedio
	CampoSerie string   `json:"campoSerie,omitempty"` // grafico
	Campo      string   `json:"campo,omitempty"`      // medidas, texto
	Medidas    []string `json:"medidas,omitempty"`    // medidas
	Texto      string   `json:"texto,omitempty"`      // texto
}

type ArchivoPlantilla struct {
	ID      string   `json:"id"`
	Formato string   `json:"formato"` // excel | pdf
	Nombre  string   `json:"nombre"`
	Bloques []Bloque `json:"bloques"`
}

var (
	tiposBloque    = []string{"tabla", "grafico", "medidas", "texto"}
	tiposGrafico   = []string{"barras", "barras_apiladas", "lineas", "tendencia", "areas", "circular", "anillo", "histograma", "dispersion", "caja", "heatmap"}
	agregaciones   = []string{"conteo", "suma", "promedio"}
	medidasValidas = []string{"conteo", "suma", "promedio", "mediana", "moda", "minimo", "maximo", "desviacion", "p25", "p75", "p90", "porcentaje", "variacion"}
)

// ValidarArchivos devuelve un mensaje en lenguaje del usuario si la estructura es inválida, o "".
func ValidarArchivos(archivos []ArchivoPlantilla) string {
	if len(archivos) > 20 {
		return "Una plantilla admite como máximo 20 archivos."
	}
	for _, a := range archivos {
		if a.Formato != "excel" && a.Formato != "pdf" {
			return "Cada archivo debe ser Excel o PDF."
		}
		if len([]rune(a.Nombre)) > 120 {
			return "El nombre de un archivo es demasiado largo."
		}
		if len(a.Bloques) > 50 {
			return "Un archivo admite como máximo 50 bloques."
		}
		for _, b := range a.Bloques {
			if !slices.Contains(tiposBloque, b.Tipo) {
				return "Hay un bloque de un tipo desconocido."
			}
			if b.Tipo == "grafico" {
				if !slices.Contains(tiposGrafico, b.Grafico) {
					return "Hay un gráfico de un tipo desconocido."
				}
				if b.Agregacion != "" && !slices.Contains(agregaciones, b.Agregacion) {
					return "Hay un gráfico con una agregación desconocida."
				}
			}
			for _, m := range b.Medidas {
				if !slices.Contains(medidasValidas, m) {
					return "Hay una medida estadística desconocida."
				}
			}
			if len(b.Texto) > 5000 {
				return "El texto de un bloque es demasiado largo."
			}
		}
	}
	return ""
}

func (b Bloque) CamposUsados() []string {
	switch b.Tipo {
	case "tabla":
		return b.Campos
	case "grafico":
		var out []string
		for _, c := range []string{b.CampoX, b.CampoY, b.CampoSerie} {
			if c != "" {
				out = append(out, c)
			}
		}
		return out
	}
	if b.Campo != "" {
		return []string{b.Campo}
	}
	return nil
}

// CamposActivos: campos usados en algún bloque (sin los derivados «__»).
func CamposActivos(archivos []ArchivoPlantilla) []string {
	var out []string
	for _, a := range archivos {
		for _, b := range a.Bloques {
			for _, c := range b.CamposUsados() {
				if len(c) > 1 && c[:2] == "__" {
					continue
				}
				if !slices.Contains(out, c) {
					out = append(out, c)
				}
			}
		}
	}
	return out
}

// TipoSalida: excel | pdf | ambos | "" (sin archivos).
func TipoSalida(archivos []ArchivoPlantilla) string {
	var xl, pdf bool
	for _, a := range archivos {
		xl = xl || a.Formato == "excel"
		pdf = pdf || a.Formato == "pdf"
	}
	switch {
	case xl && pdf:
		return "ambos"
	case xl:
		return "excel"
	case pdf:
		return "pdf"
	}
	return ""
}
