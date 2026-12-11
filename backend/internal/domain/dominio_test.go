package domain

import "testing"

func TestRUN(t *testing.T) {
	casos := []struct {
		in     string
		ok     bool
		norm   string
		motivo string
	}{
		{"12.345.678-5", true, "12345678-5", ""},
		{"12345678-5", true, "12345678-5", ""},
		{"11111111-1", true, "11111111-1", ""},
		{"12345678-9", false, "", "digito_verificador"},
		{"AB123456", true, "AB123456", ""},
		{"", false, "", "vacio"},
		{"!!", false, "", "formato"},
	}
	for _, c := range casos {
		r := AnalizarDocumento(c.in, false)
		if r.OK != c.ok || r.Normalizado != c.norm || r.Motivo != c.motivo {
			t.Errorf("%q: obtuve %+v", c.in, r)
		}
	}
}

func TestFechasYMontos(t *testing.T) {
	if f, ok := ParsearFecha("10/03/2025 9:05"); !ok || f.Fecha != "2025-03-10" || f.Hora != "09:05" {
		t.Errorf("fecha dmy: %+v %v", f, ok)
	}
	if _, ok := ParsearFecha("31/02/2025"); ok {
		t.Error("31/02 no es válida")
	}
	if f, ok := ParsearFecha(45000.5); !ok || f.Fecha != "2023-03-15" || f.Hora != "12:00" {
		t.Errorf("serial excel: %+v", f)
	}
	for in, want := range map[string]float64{"$45.000": 45000, "1.234,56": 1234.56, "45000": 45000, "-1.000": -1000} {
		if v, ok := ParsearMonto(in); !ok || v != want {
			t.Errorf("monto %q → %v %v", in, v, ok)
		}
	}
	if _, ok := ParsearMonto("abc"); ok {
		t.Error("abc no es monto")
	}
	if got := FormatearCLP(1234567); got != "$1.234.567" {
		t.Errorf("CLP: %s", got)
	}
	if NormalizarTexto("  Ñandú  PÉREZ ") != "nandu perez" {
		t.Errorf("normalizar: %q", NormalizarTexto("  Ñandú  PÉREZ "))
	}
}

func TestSemanaYDia(t *testing.T) {
	if DiaSemana(2025, 3, 10) != 1 { // lunes
		t.Error("10-03-2025 es lunes")
	}
	if SemanaDelMes(2025, 3, 1) != 1 || SemanaDelMes(2025, 3, 10) != 3 {
		t.Errorf("semanas: %d %d", SemanaDelMes(2025, 3, 1), SemanaDelMes(2025, 3, 10))
	}
}

func TestRangos(t *testing.T) {
	r := RangoFechas{Bloques: []BloqueRango{
		{ID: "1", Modo: "incluir", Union: "Y", Anios: []int{2025}, Meses: []int{3, 4}},
		{ID: "2", Modo: "excluir", DiasSemana: []int{7}}, // sin domingos
		{ID: "3", Modo: "incluir", Union: "O", Fechas: []string{"2024-12-25"}},
	}}
	if !EvaluarRango(r, "2025-03-10T10:00") {
		t.Error("lunes de marzo 2025 debe entrar")
	}
	if EvaluarRango(r, "2025-03-09") { // domingo
		t.Error("domingo excluido")
	}
	if !EvaluarRango(r, "2024-12-25") || EvaluarRango(r, "2024-12-26") {
		t.Error("bloque O por fecha")
	}
	if got := DescribirRango(RangoFechas{Bloques: []BloqueRango{{Modo: "incluir", Anios: []int{2025}, Meses: []int{1, 2, 3}}}}); got != "enero a marzo de 2025" {
		t.Errorf("descripción: %q", got)
	}
	h := RangoFechas{Bloques: []BloqueRango{{Modo: "incluir", HoraDesde: "22:00", HoraHasta: "02:00"}}}
	if !EvaluarRango(h, "2025-01-01T23:30") || !EvaluarRango(h, "2025-01-01T01:00") || EvaluarRango(h, "2025-01-01T12:00") {
		t.Error("horario que cruza medianoche")
	}
}

func TestFiltros(t *testing.T) {
	tipo := func(c string) TipoCampo {
		if c == "monto" {
			return TCMonto
		}
		return TCTexto
	}
	r := Registro{"monto": 50000.0, "concepto": "Láser Facial"}
	g := Nodo{Tipo: "grupo", Union: "Y", Hijos: []Nodo{
		{Tipo: "condicion", Campo: "monto", Operador: "mayor", Valor: "40.000"},
		{Tipo: "condicion", Campo: "concepto", Operador: "contiene", Valor: "laser"},
	}}
	if !EvaluarFiltro(g, r, tipo) {
		t.Error("debe cumplir (monto mayor y contiene sin tildes)")
	}
	g.Hijos[0].Valor = "60000"
	if EvaluarFiltro(g, r, tipo) {
		t.Error("ya no cumple")
	}
	g.Union = "O"
	if !EvaluarFiltro(g, r, tipo) {
		t.Error("con O basta una")
	}
	if !EvaluarFiltro(GrupoVacio(), r, tipo) {
		t.Error("sin condiciones no filtra")
	}
}

func TestDuplicados(t *testing.T) {
	doc, fecha := "12345678-5", "2025-03-10T10:00"
	m1, m2 := 1000.0, 2000.0
	a := FilaComparable{Doc: &doc, FechaRegistro: &fecha, TipoPlanilla: "pagos", Monto: &m1}
	b := a
	if !SonDuplicadas(a, b) {
		t.Error("idénticas")
	}
	b.Monto = &m2
	if SonDuplicadas(a, b) {
		t.Error("pagos con monto distinto son fragmentos de una cita, no duplicados")
	}
	p1, p2 := a, a
	p1.TipoPlanilla, p2.TipoPlanilla = "pacientes", "pacientes"
	p2.Monto = &m2
	if !SonDuplicadas(p1, p2) {
		t.Error("pacientes con misma clave sí son duplicados")
	}
}

func TestJSONFiltroRoundtrip(t *testing.T) {
	g := GrupoVacio()
	b, _ := g.MarshalJSON()
	if string(b) != `{"id":"g0","tipo":"grupo","union":"Y","hijos":[]}` {
		t.Errorf("grupo vacío: %s", b)
	}
}

func TestContrasena(t *testing.T) {
	if !ContrasenaSegura("Temporal#123x") || ContrasenaSegura("corta1A!") || ContrasenaSegura("sinsimbolosA1aaaa") {
		t.Error("reglas de contraseña")
	}
}
