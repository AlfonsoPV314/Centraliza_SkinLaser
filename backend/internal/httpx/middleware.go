package httpx

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
)

type respuesta struct {
	http.ResponseWriter
	estado int
}

func (r *respuesta) WriteHeader(c int) { r.estado = c; r.ResponseWriter.WriteHeader(c) }

// Registro escribe una línea estructurada por petición.
func Registro(sig http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ini := time.Now()
		rw := &respuesta{ResponseWriter: w, estado: 200}
		sig.ServeHTTP(rw, r)
		slog.Info("petición", "metodo", r.Method, "ruta", r.URL.Path, "estado", rw.estado,
			"ms", time.Since(ini).Milliseconds())
	})
}

// Recuperar evita que un pánico tumbe el servidor.
func Recuperar(sig http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if p := recover(); p != nil {
				slog.Error("pánico", "valor", p, "pila", string(debug.Stack()))
				Error(w, r, nil)
			}
		}()
		sig.ServeHTTP(w, r)
	})
}

// Seguridad añade cabeceras defensivas básicas (la API solo sirve JSON y descargas).
func Seguridad(sig http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		sig.ServeHTTP(w, r)
	})
}

// CORS permite solo los orígenes configurados.
func CORS(origenes []string, sig http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o := r.Header.Get("Origin")
		if o != "" && slices.Contains(origenes, o) {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", o)
			h.Add("Vary", "Origin")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Expose-Headers", "Content-Disposition")
			h.Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		sig.ServeHTTP(w, r)
	})
}

// IDAleatorio devuelve un identificador opaco con prefijo, p. ej. «s-3f9a…».
func IDAleatorio(prefijo string, bytes int) string {
	b := make([]byte, bytes)
	if _, err := rand.Read(b); err != nil {
		panic(err) // sin entropía el sistema no puede operar de forma segura
	}
	return prefijo + hex.EncodeToString(b)
}

// Limitador cuenta intentos por clave en una ventana de tiempo (memoria del proceso).
type Limitador struct {
	mu      sync.Mutex
	max     int
	ventana time.Duration
	eventos map[string][]time.Time
}

func NuevoLimitador(max int, ventana time.Duration) *Limitador {
	return &Limitador{max: max, ventana: ventana, eventos: map[string][]time.Time{}}
}

func (l *Limitador) purgar(clave string, ahora time.Time) []time.Time {
	corte := ahora.Add(-l.ventana)
	var vivos []time.Time
	for _, t := range l.eventos[clave] {
		if t.After(corte) {
			vivos = append(vivos, t)
		}
	}
	if len(vivos) == 0 {
		delete(l.eventos, clave)
	} else {
		l.eventos[clave] = vivos
	}
	return vivos
}

// Bloqueado indica si la clave ya superó el máximo de intentos fallidos.
func (l *Limitador) Bloqueado(clave string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.purgar(clave, time.Now())) >= l.max
}

// Registrar anota un intento fallido.
func (l *Limitador) Registrar(clave string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ahora := time.Now()
	l.purgar(clave, ahora)
	l.eventos[clave] = append(l.eventos[clave], ahora)
}

func (l *Limitador) Olvidar(clave string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.eventos, clave)
}

// ConfiarProxy indica que hay un proxy inverso propio delante (CONFIAR_PROXY=true). Solo entonces se
// usa X-Forwarded-For; si no, un atacante podría falsearlo para evadir el límite de intentos.
var ConfiarProxy bool

// IP de origen de la petición.
func IP(r *http.Request) string {
	if f := r.Header.Get("X-Forwarded-For"); f != "" && ConfiarProxy {
		return strings.TrimSpace(strings.Split(f, ",")[0])
	}
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		host = host[:i]
	}
	return host
}
