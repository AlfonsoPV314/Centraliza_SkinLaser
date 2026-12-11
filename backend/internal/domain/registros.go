package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// ValorPara convierte un campo guardado en el valor que usan filtros y reportes.
func ValorPara(tipo TipoCampo, v *ValorCampo) any {
	if v == nil || (v.O == "" && v.N == nil) {
		return nil
	}
	switch tipo {
	case TCFecha, TCHora:
		if v.N == nil {
			return nil
		}
		return *v.N
	case TCMonto, TCNumero:
		if v.N == nil {
			return nil
		}
		n, err := strconv.ParseFloat(*v.N, 64)
		if err != nil {
			return nil
		}
		return n
	case TCDocumento:
		if v.N != nil {
			return *v.N
		}
		return v.O
	}
	return v.O
}

// AgregarDerivados añade __fecha, __anio, __mes, __trimestre, __dia_semana y __hora.
func AgregarDerivados(r Registro, campoFecha string) Registro {
	f, esTexto := r[campoFecha].(string)
	var p PartesFecha
	ok := false
	if esTexto {
		p, ok = PartesDeFecha(f)
	}
	r["__fecha"], r["__anio"], r["__mes"], r["__trimestre"], r["__dia_semana"], r["__hora"] = nil, nil, nil, nil, nil, nil
	if esTexto {
		r["__fecha"] = f
	}
	if ok {
		r["__anio"] = float64(p.A)
		r["__mes"] = fmt.Sprintf("%d-%02d", p.A, p.M)
		r["__trimestre"] = fmt.Sprintf("%d-T%d", p.A, (p.M+2)/3)
		r["__dia_semana"] = float64(DiaSemana(p.A, p.M, p.D))
		if p.Hora != "" {
			h, _ := strconv.Atoi(p.Hora[:2])
			r["__hora"] = float64(h)
		}
	}
	return r
}

func tipoClave(clave string, catalogo map[string]ColumnaCatalogo) TipoCampo {
	if d, ok := Definicion(clave); ok {
		return d.Tipo
	}
	if c, ok := catalogo[clave]; ok {
		return c.Tipo
	}
	return TCTexto
}

// AplanarFila arma el registro de una fila, completando los datos del paciente que falten en ella.
func AplanarFila(fila FilaGuardada, paciente *Paciente, catalogo map[string]ColumnaCatalogo, campoFecha string) Registro {
	r := Registro{"__id": fila.ID, "__tipo_planilla": fila.TipoPlanilla}
	if fila.Doc != nil {
		r["documento"] = *fila.Doc
	} else {
		r["documento"] = nil
	}
	for clave, v := range fila.Campos {
		v := v
		r[clave] = ValorPara(tipoClave(clave, catalogo), &v)
	}
	if paciente != nil {
		for _, clave := range CamposPaciente {
			if r[clave] == nil {
				d, _ := Definicion(clave)
				if v, ok := paciente.Campos[clave]; ok {
					r[clave] = ValorPara(d.Tipo, &v)
				}
			}
		}
	}
	if r["nombre_completo"] == nil {
		var partes []string
		for _, c := range []string{"nombres", "apellido_paterno", "apellido_materno"} {
			if s := ATexto(r[c]); s != "" {
				partes = append(partes, s)
			}
		}
		if len(partes) > 0 {
			r["nombre_completo"] = strings.Join(partes, " ")
		}
	}
	r["fecha_registro"] = nil
	if fila.FechaRegistro != nil {
		r["fecha_registro"] = *fila.FechaRegistro
	}
	r["monto"] = nil
	if fila.Monto != nil {
		r["monto"] = *fila.Monto
	}
	return AgregarDerivados(r, campoFecha)
}

func numero(v any) float64 {
	f, _ := v.(float64)
	return f
}

// RegistrosACitas consolida los pagos en citas: una fila por cita con monto total.
// Un pago sin N° de atención ni RUN no se puede asociar a una cita y queda fuera.
func RegistrosACitas(registros []Registro, campoFecha string) []Registro {
	type cita struct {
		r         Registro
		n         int
		conceptos []string
		medios    []string
	}
	var orden []string
	citas := map[string]*cita{}
	agregar := func(lista []string, v any) []string {
		s := ATexto(v)
		if s == "" {
			return lista
		}
		for _, x := range lista {
			if x == s {
				return lista
			}
		}
		return append(lista, s)
	}
	for _, r := range registros {
		if r["__tipo_planilla"] != "pagos" {
			continue
		}
		clave := ClaveCita(
			ATexto(r["documento"]), ATexto(r["fecha_registro"]),
			strings.ToLower(ATexto(r["id_cita"])), strings.ToLower(ATexto(r["profesional"])),
		)
		if clave == "" {
			continue
		}
		if c, ok := citas[clave]; ok {
			c.r["monto"] = numero(c.r["monto"]) + numero(r["monto"])
			c.n++
			c.conceptos = agregar(c.conceptos, r["concepto"])
			c.medios = agregar(c.medios, r["medio_pago"])
			continue
		}
		copia := make(Registro, len(r))
		for k, v := range r {
			copia[k] = v
		}
		citas[clave] = &cita{r: copia, n: 1,
			conceptos: agregar(nil, r["concepto"]), medios: agregar(nil, r["medio_pago"])}
		orden = append(orden, clave)
	}
	out := make([]Registro, 0, len(orden))
	for _, k := range orden {
		c := citas[k]
		c.r["n_pagos"] = float64(c.n)
		c.r["concepto"] = strings.Join(c.conceptos, " + ")
		c.r["medio_pago"] = strings.Join(c.medios, " + ")
		out = append(out, AgregarDerivados(c.r, campoFecha))
	}
	return out
}

// CamposFaltantes: campos base vacíos de un paciente («datos incompletos»).
func CamposFaltantes(p Paciente) []string {
	vacio := func(c string) bool { return p.Campos[c].O == "" }
	var out []string
	for _, c := range CamposBase {
		if c == "nombre_completo" {
			if vacio("nombre_completo") && vacio("nombres") && vacio("apellido_paterno") {
				out = append(out, c)
			}
			continue
		}
		if vacio(c) {
			out = append(out, c)
		}
	}
	return out
}
