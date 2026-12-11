package domain

// Los 7 atributos base de un paciente (irreductibles).
var CamposBase = []string{"documento", "nombre_completo", "fecha_nacimiento", "prevision", "direccion", "email", "seguro"}

// CamposPaciente: atributos que alimentan la ficha consolidada del paciente.
var CamposPaciente = append(append([]string{}, CamposBase...),
	"nombres", "apellido_paterno", "apellido_materno", "telefono", "tipo_documento")

type DefinicionCampo struct {
	Clave    string
	Etiqueta string
	Tipo     TipoCampo
	Base     bool
}

// CamposConocidos, en el mismo orden que el frontend.
var CamposConocidos = []DefinicionCampo{
	{"documento", "RUN / pasaporte", TCDocumento, true},
	{"nombre_completo", "Nombre completo", TCTexto, true},
	{"fecha_nacimiento", "Fecha de nacimiento", TCFecha, true},
	{"prevision", "Previsión", TCTexto, true},
	{"direccion", "Dirección", TCTexto, true},
	{"email", "Correo electrónico", TCEmail, true},
	{"seguro", "Seguro", TCTexto, true},
	{"nombres", "Nombres", TCTexto, false},
	{"apellido_paterno", "Apellido paterno", TCTexto, false},
	{"apellido_materno", "Apellido materno", TCTexto, false},
	{"telefono", "Teléfono", TCTelefono, false},
	{"fecha_registro", "Fecha de registro (PhilaxMed)", TCFecha, false},
	{"hora_registro", "Hora de registro", TCHora, false},
	{"id_cita", "N° de atención / cita", TCTexto, false},
	{"profesional", "Profesional", TCTexto, false},
	{"concepto", "Concepto / prestación", TCTexto, false},
	{"medio_pago", "Medio de pago", TCTexto, false},
	{"monto", "Monto (CLP)", TCMonto, false},
}

var conocidosPorClave = func() map[string]DefinicionCampo {
	m := make(map[string]DefinicionCampo, len(CamposConocidos))
	for _, c := range CamposConocidos {
		m[c.Clave] = c
	}
	return m
}()

func Definicion(clave string) (DefinicionCampo, bool) {
	d, ok := conocidosPorClave[clave]
	return d, ok
}

func CatalogoConocido() []ColumnaCatalogo {
	out := make([]ColumnaCatalogo, 0, len(CamposConocidos))
	for _, c := range CamposConocidos {
		out = append(out, ColumnaCatalogo{Clave: c.Clave, Etiqueta: c.Etiqueta, Tipo: c.Tipo, Base: c.Base, Origen: "conocida"})
	}
	return out
}

// CamposDerivados de la fecha elegida, útiles para agrupar en gráficos.
var CamposDerivados = []ColumnaCatalogo{
	{Clave: "__anio", Etiqueta: "Año", Tipo: TCNumero, Origen: "conocida"},
	{Clave: "__mes", Etiqueta: "Mes", Tipo: TCTexto, Origen: "conocida"},
	{Clave: "__trimestre", Etiqueta: "Trimestre", Tipo: TCTexto, Origen: "conocida"},
	{Clave: "__dia_semana", Etiqueta: "Día de la semana", Tipo: TCNumero, Origen: "conocida"},
	{Clave: "__hora", Etiqueta: "Hora del día", Tipo: TCNumero, Origen: "conocida"},
}

// ColumnaProtegida: estructurales, no se pueden eliminar.
func ColumnaProtegida(clave string) bool {
	return clave == "documento" || clave == "fecha_registro" || clave == "monto"
}
