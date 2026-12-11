package domain

// Tipos de dominio compartidos. Los nombres JSON coinciden con las interfaces TypeScript del frontend.

type TipoCampo string

const (
	TCTexto     TipoCampo = "texto"
	TCFecha     TipoCampo = "fecha"
	TCHora      TipoCampo = "hora"
	TCNumero    TipoCampo = "numero"
	TCMonto     TipoCampo = "monto"
	TCDocumento TipoCampo = "documento"
	TCEmail     TipoCampo = "email"
	TCTelefono  TipoCampo = "telefono"
)

func (t TipoCampo) Valido() bool {
	switch t {
	case TCTexto, TCFecha, TCHora, TCNumero, TCMonto, TCDocumento, TCEmail, TCTelefono:
		return true
	}
	return false
}

// ValorCampo guarda dos valores: el original (mostrar/exportar) y el normalizado (buscar/comparar).
type ValorCampo struct {
	O string  `json:"o"`
	N *string `json:"n"`
}

type Problema struct {
	Regla     string `json:"regla"`
	Campo     string `json:"campo"`
	Severidad string `json:"severidad"` // "error" | "advertencia"
	Mensaje   string `json:"mensaje"`
}

// FilaProcesada: fila leída de una planilla, ya normalizada y validada (aún no guardada).
type FilaProcesada struct {
	UID             string                `json:"uid"`
	Archivo         string                `json:"archivo"`
	Hoja            string                `json:"hoja,omitempty"`
	Numero          int                   `json:"numero"`
	TipoPlanilla    string                `json:"tipoPlanilla"`
	Crudos          map[string]any        `json:"crudos"`
	Campos          map[string]ValorCampo `json:"campos"`
	Doc             *string               `json:"doc"`
	TipoDoc         *TipoDocumento        `json:"tipoDoc"`
	ForzarPasaporte bool                  `json:"forzarPasaporte,omitempty"`
	FechaRegistro   *string               `json:"fechaRegistro"`
	Monto           *float64              `json:"monto"`
	Problemas       []Problema            `json:"problemas"`
}

func (f FilaProcesada) TieneErrores() bool {
	for _, p := range f.Problemas {
		if p.Severidad == "error" {
			return true
		}
	}
	return false
}

type FilaGuardada struct {
	ID            string                `json:"id"`
	ImportacionID string                `json:"importacionId"`
	Archivo       string                `json:"archivo"`
	Numero        int                   `json:"numero"`
	TipoPlanilla  string                `json:"tipoPlanilla"`
	Doc           *string               `json:"doc"`
	TipoDoc       *TipoDocumento        `json:"tipoDoc"`
	FechaRegistro *string               `json:"fechaRegistro"`
	Monto         *float64              `json:"monto"`
	Campos        map[string]ValorCampo `json:"campos"`
	ClaveDup      *string               `json:"claveDup"`
	CreadaEn      string                `json:"creadaEn"`
}

type Paciente struct {
	Doc           string                `json:"doc"`
	TipoDoc       TipoDocumento         `json:"tipoDoc"`
	Campos        map[string]ValorCampo `json:"campos"`
	ActualizadoEn string                `json:"actualizadoEn"`
}

type ColumnaCatalogo struct {
	Clave    string    `json:"clave"`
	Etiqueta string    `json:"etiqueta"`
	Tipo     TipoCampo `json:"tipo"`
	Base     bool      `json:"base"`
	Origen   string    `json:"origen"` // "conocida" | "extra"
}

// Registro: fila «aplanada» para filtros y reportes. Valores: string, float64 o nil.
type Registro map[string]any

func Ptr[T any](v T) *T { return &v }

func Val(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
