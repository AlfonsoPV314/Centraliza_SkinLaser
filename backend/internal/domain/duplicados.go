package domain

// Detección de duplicados (REQ-01).

// FilaComparable es lo mínimo que se necesita de una fila para compararla.
type FilaComparable struct {
	Doc           *string
	FechaRegistro *string
	TipoPlanilla  string
	Monto         *float64
	Campos        map[string]ValorCampo
}

func (f FilaProcesada) Comparable() FilaComparable {
	return FilaComparable{f.Doc, f.FechaRegistro, f.TipoPlanilla, f.Monto, f.Campos}
}

func (f FilaGuardada) Comparable() FilaComparable {
	return FilaComparable{f.Doc, f.FechaRegistro, f.TipoPlanilla, f.Monto, f.Campos}
}

func normalizadoDe(c map[string]ValorCampo, campo string) string {
	if v, ok := c[campo]; ok && v.N != nil {
		return *v.N
	}
	return ""
}

// ClaveDuplicado: RUN/pasaporte + fecha (y hora) de registro. Los pagos sin documento usan N° de atención + fecha.
func ClaveDuplicado(f FilaComparable) *string {
	if f.FechaRegistro == nil || *f.FechaRegistro == "" {
		return nil
	}
	if f.Doc != nil && *f.Doc != "" {
		return Ptr(*f.Doc + "|" + *f.FechaRegistro)
	}
	if cita := normalizadoDe(f.Campos, "id_cita"); cita != "" {
		return Ptr("cita:" + cita + "|" + *f.FechaRegistro)
	}
	return nil
}

func mismoMonto(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// SonDuplicadas: misma clave, salvo en pagos: si difieren en monto, concepto o medio son fragmentos de una cita.
func SonDuplicadas(a, b FilaComparable) bool {
	ka := ClaveDuplicado(a)
	if ka == nil {
		return false
	}
	kb := ClaveDuplicado(b)
	if kb == nil || *ka != *kb {
		return false
	}
	if a.TipoPlanilla == "pagos" || b.TipoPlanilla == "pagos" {
		return mismoMonto(a.Monto, b.Monto) &&
			normalizadoDe(a.Campos, "concepto") == normalizadoDe(b.Campos, "concepto") &&
			normalizadoDe(a.Campos, "medio_pago") == normalizadoDe(b.Campos, "medio_pago")
	}
	return true
}

// ClaveCita: si existe N° de atención se usa ese; si no, RUN + fecha/hora + profesional.
func ClaveCita(doc, fecha, idCita, profesional string) string {
	if idCita != "" {
		return "cita:" + idCita
	}
	if doc == "" || fecha == "" {
		return ""
	}
	return doc + "|" + fecha + "|" + profesional
}
