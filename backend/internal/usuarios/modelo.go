// Package usuarios implementa el MS Usuarios y Roles: autenticación, sesiones, roles y perfil.
package usuarios

type Preferencias struct {
	Tema            string  `json:"tema"` // oscuro | claro
	PorPagina       int     `json:"porPagina"`
	VistaPlantillas string  `json:"vistaPlantillas"` // tarjetas | filas
	CarpetaDescarga *string `json:"carpetaDescarga"`
}

var PreferenciasIniciales = Preferencias{Tema: "claro", PorPagina: 12, VistaPlantillas: "tarjetas"}

type Usuario struct {
	ID               string       `json:"id"`
	NombreUsuario    string       `json:"nombreUsuario"`
	Correo           string       `json:"correo"`
	Telefono         string       `json:"telefono"`
	Rol              string       `json:"rol"`
	Activo           bool         `json:"activo"`
	CorreoVerificado bool         `json:"correoVerificado"`
	CreadoEn         string       `json:"creadoEn"`
	Preferencias     Preferencias `json:"preferencias"`
}

type Sesion struct {
	Token    string  `json:"token"`
	Usuario  Usuario `json:"usuario"`
	ExpiraEn string  `json:"expiraEn"`
}

type SolicitudVerificacion struct {
	SolicitudID        string `json:"solicitudId"`
	DestinoEnmascarado string `json:"destinoEnmascarado"`
	Canal              string `json:"canal"`
	ExpiraEn           string `json:"expiraEn"`
	ReenviarDesde      string `json:"reenviarDesde"`
}

type Pagina struct {
	Items     []Usuario `json:"items"`
	Total     int       `json:"total"`
	Pagina    int       `json:"pagina"`
	PorPagina int       `json:"porPagina"`
}
