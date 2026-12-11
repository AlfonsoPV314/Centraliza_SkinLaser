package domain

import (
	"regexp"
	"strconv"
	"strings"
)

type TipoDocumento string

const (
	DocRun       TipoDocumento = "run"
	DocPasaporte TipoDocumento = "pasaporte"
)

type ResultadoDocumento struct {
	OK          bool
	Tipo        TipoDocumento // vacío si no se pudo determinar
	Normalizado string        // vacío si no es válido
	Motivo      string        // "", "vacio", "digito_verificador", "formato"
	DVEsperado  string
}

var (
	reRunPuntos = regexp.MustCompile(`^\d{1,2}\.\d{3}\.\d{3}-?[\dK]$`)
	reRunPlano  = regexp.MustCompile(`^\d{7,8}-?[\dK]$`)
	rePasaporte = regexp.MustCompile(`^[A-Z0-9]{5,15}$`)
	reSepDoc    = regexp.MustCompile(`[.\s-]`)
)

// CalcularDV: dígito verificador por módulo 11.
func CalcularDV(cuerpo string) string {
	suma, mult := 0, 2
	for i := len(cuerpo) - 1; i >= 0; i-- {
		suma += int(cuerpo[i]-'0') * mult
		if mult == 7 {
			mult = 2
		} else {
			mult++
		}
	}
	switch resto := 11 - (suma % 11); resto {
	case 11:
		return "0"
	case 10:
		return "K"
	default:
		return strconv.Itoa(resto)
	}
}

func PareceRun(valor string) bool {
	v := strings.ToUpper(strings.Join(strings.Fields(valor), ""))
	return reRunPuntos.MatchString(v) || reRunPlano.MatchString(v)
}

// AnalizarDocumento detecta si el valor es un RUN (y valida su DV) o un pasaporte extranjero.
func AnalizarDocumento(valor any, forzarPasaporte bool) ResultadoDocumento {
	limpio := LimpiarOriginal(valor)
	if limpio == "" {
		return ResultadoDocumento{Motivo: "vacio"}
	}
	if !forzarPasaporte && PareceRun(limpio) {
		compacto := reSepDoc.ReplaceAllString(strings.ToUpper(limpio), "")
		cuerpo := strings.TrimLeft(compacto[:len(compacto)-1], "0")
		dv := compacto[len(compacto)-1:]
		esperado := CalcularDV(cuerpo)
		if dv != esperado {
			return ResultadoDocumento{Tipo: DocRun, Motivo: "digito_verificador", DVEsperado: esperado}
		}
		return ResultadoDocumento{OK: true, Tipo: DocRun, Normalizado: cuerpo + "-" + dv}
	}
	pas := reSepDoc.ReplaceAllString(strings.ToUpper(limpio), "")
	if rePasaporte.MatchString(pas) {
		return ResultadoDocumento{OK: true, Tipo: DocPasaporte, Normalizado: pas}
	}
	return ResultadoDocumento{Motivo: "formato"}
}
