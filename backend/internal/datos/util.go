package datos

import "github.com/skinlaser/centraliza/internal/httpx"

func httpxID(prefijo string) string { return httpx.IDAleatorio(prefijo, 12) }
