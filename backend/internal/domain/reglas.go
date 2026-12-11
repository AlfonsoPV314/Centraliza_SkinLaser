package domain

import "strconv"

// NormalizarValor convierte un valor crudo en {original, normalizado} según el tipo del campo.
func NormalizarValor(tipo TipoCampo, valor any, forzarPasaporte bool) ValorCampo {
	var o string
	if n, ok := valor.(float64); ok && tipo != TCFecha && tipo != TCHora {
		o = ATexto(n)
	} else {
		o = LimpiarOriginal(valor)
	}
	if valor == nil || o == "" {
		return ValorCampo{O: ""}
	}
	n := func(s string) ValorCampo {
		if s == "" {
			return ValorCampo{O: o}
		}
		return ValorCampo{O: o, N: &s}
	}
	switch tipo {
	case TCDocumento:
		return n(AnalizarDocumento(valor, forzarPasaporte).Normalizado)
	case TCFecha:
		p, ok := ParsearFecha(valor)
		if !ok {
			return ValorCampo{O: o}
		}
		original := o
		if _, esNum := valor.(float64); esNum {
			original = invertirFecha(p.Fecha)
		}
		norm := p.Fecha
		if p.Hora != "" {
			norm += "T" + p.Hora
		}
		return ValorCampo{O: original, N: &norm}
	case TCHora:
		h, ok := ParsearHora(valor)
		if !ok {
			return ValorCampo{O: o}
		}
		orig := o
		if _, esNum := valor.(float64); esNum {
			orig = h
		}
		return ValorCampo{O: orig, N: &h}
	case TCEmail:
		if CorreoValido(valor) {
			return n(NormalizarCorreo(valor))
		}
		return ValorCampo{O: o}
	case TCTelefono:
		return n(NormalizarTelefono(valor))
	case TCMonto, TCNumero:
		if m, ok := ParsearMonto(valor); ok {
			return n(strconv.FormatFloat(m, 'f', -1, 64))
		}
		return ValorCampo{O: o}
	default:
		return n(NormalizarTexto(valor))
	}
}

// «2025-03-04» → «04-03-2025».
func invertirFecha(f string) string { return FormatearFecha(f, false) }
