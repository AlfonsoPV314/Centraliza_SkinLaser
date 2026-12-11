package domain

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // zona America/Santiago disponible aunque el contenedor no tenga tzdata
)

var Santiago = func() *time.Location {
	l, err := time.LoadLocation("America/Santiago")
	if err != nil {
		return time.UTC
	}
	return l
}()

var (
	Meses       = []string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}
	MesesCortos = []string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}
	DiasSemana  = []string{"lunes", "martes", "miércoles", "jueves", "viernes", "sábado", "domingo"}
	DiasCortos  = []string{"Lun", "Mar", "Mié", "Jue", "Vie", "Sáb", "Dom"}
)

func HoyISO() string { return time.Now().In(Santiago).Format("2006-01-02") }

func EsFechaValida(a, m, d int) bool {
	if a < 1900 || a > 2100 || m < 1 || m > 12 || d < 1 {
		return false
	}
	return d <= time.Date(a, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

type FechaParseada struct {
	Fecha string // AAAA-MM-DD
	Hora  string // HH:mm o ""
}

func serialExcelAFecha(serial float64) (FechaParseada, bool) {
	if math.IsNaN(serial) || serial < 1 || serial > 2958465 {
		return FechaParseada{}, false
	}
	ms := int64(math.Round((serial - 25569) * 86400000))
	d := time.UnixMilli(ms).UTC()
	f := FechaParseada{Fecha: d.Format("2006-01-02")}
	if _, frac := math.Modf(serial); frac > 0.00001 {
		f.Hora = d.Format("15:04")
	}
	return f, true
}

var (
	reSerial = regexp.MustCompile(`^\d{5}(\.\d+)?$`)
	reISO    = regexp.MustCompile(`^(\d{4})-(\d{1,2})-(\d{1,2})(?:[ T](\d{1,2}):(\d{2})(?::\d{2}(?:\.\d+)?)?)?$`)
	reDMY    = regexp.MustCompile(`^(\d{1,2})[/.-](\d{1,2})[/.-](\d{4})(?:[ T](\d{1,2}):(\d{2})(?::\d{2})?)?$`)
	reHora   = regexp.MustCompile(`(?i)^(\d{1,2}):(\d{2})(?::\d{2})?\s*(hrs?\.?)?$`)
	reParte  = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})(?:T(\d{2}:\d{2}))?`)
)

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// ParsearFecha acepta dd/mm/aaaa, dd-mm-aaaa, aaaa-mm-dd (con hora opcional) y seriales de Excel.
// Interpreta siempre día/mes/año (convención chilena).
func ParsearFecha(valor any) (FechaParseada, bool) {
	switch x := valor.(type) {
	case nil:
		return FechaParseada{}, false
	case float64:
		return serialExcelAFecha(x)
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return FechaParseada{}, false
		}
		if reSerial.MatchString(s) {
			n, _ := strconv.ParseFloat(s, 64)
			return serialExcelAFecha(n)
		}
		var a, m, d int
		var h, min string
		if g := reISO.FindStringSubmatch(s); g != nil {
			a, m, d, h, min = atoi(g[1]), atoi(g[2]), atoi(g[3]), g[4], g[5]
		} else if g := reDMY.FindStringSubmatch(s); g != nil {
			d, m, a, h, min = atoi(g[1]), atoi(g[2]), atoi(g[3]), g[4], g[5]
		} else {
			return FechaParseada{}, false
		}
		if !EsFechaValida(a, m, d) {
			return FechaParseada{}, false
		}
		f := FechaParseada{Fecha: fmt.Sprintf("%d-%02d-%02d", a, m, d)}
		if h != "" {
			hh, mm := atoi(h), atoi(min)
			if hh > 23 || mm > 59 {
				return FechaParseada{}, false
			}
			f.Hora = fmt.Sprintf("%02d:%02d", hh, mm)
		}
		return f, true
	default:
		return ParsearFecha(ATexto(valor))
	}
}

// ParsearHora: "9:05", "09:05:00" o fracción de día de Excel → "HH:mm".
func ParsearHora(valor any) (string, bool) {
	switch x := valor.(type) {
	case nil:
		return "", false
	case float64:
		if x < 0 || x >= 1 {
			return "", false
		}
		total := int(math.Round(x * 1440))
		return fmt.Sprintf("%02d:%02d", (total/60)%24, total%60), true
	}
	s := strings.TrimSpace(ATexto(valor))
	g := reHora.FindStringSubmatch(s)
	if g == nil {
		return "", false
	}
	h, m := atoi(g[1]), atoi(g[2])
	if h > 23 || m > 59 {
		return "", false
	}
	return fmt.Sprintf("%02d:%02d", h, m), true
}

type PartesFecha struct {
	A, M, D int
	Hora    string // "" si no hay
}

func PartesDeFecha(iso string) (PartesFecha, bool) {
	g := reParte.FindStringSubmatch(iso)
	if g == nil {
		return PartesFecha{}, false
	}
	return PartesFecha{A: atoi(g[1]), M: atoi(g[2]), D: atoi(g[3]), Hora: g[4]}, true
}

// DiaSemana: 1 = lunes … 7 = domingo.
func DiaSemana(a, m, d int) int {
	w := int(time.Date(a, time.Month(m), d, 0, 0, 0, 0, time.UTC).Weekday())
	if w == 0 {
		return 7
	}
	return w
}

// SemanaDelMes: la semana 1 contiene el día 1; semanas de lunes a domingo.
func SemanaDelMes(a, m, d int) int {
	return (d-1+DiaSemana(a, m, 1)-1)/7 + 1
}

func FormatearFecha(iso string, conHora bool) string {
	if iso == "" {
		return ""
	}
	p, ok := PartesDeFecha(iso)
	if !ok {
		return iso
	}
	base := fmt.Sprintf("%02d-%02d-%d", p.D, p.M, p.A)
	if conHora && p.Hora != "" {
		return base + " " + p.Hora
	}
	return base
}

func SumarDias(fecha string, dias int) string {
	p, _ := PartesDeFecha(fecha)
	return time.Date(p.A, time.Month(p.M), p.D+dias, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}

func DiasEntre(desde, hasta string) int {
	a, _ := PartesDeFecha(desde)
	b, _ := PartesDeFecha(hasta)
	ta := time.Date(a.A, time.Month(a.M), a.D, 0, 0, 0, 0, time.UTC)
	tb := time.Date(b.A, time.Month(b.M), b.D, 0, 0, 0, 0, time.UTC)
	return int(math.Round(tb.Sub(ta).Hours() / 24))
}
