// Command api arranca el backend de Centraliza (API HTTP + PostgreSQL).
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/skinlaser/centraliza/internal/auditoria"
	"github.com/skinlaser/centraliza/internal/config"
	"github.com/skinlaser/centraliza/internal/datos"
	"github.com/skinlaser/centraliza/internal/db"
	"github.com/skinlaser/centraliza/internal/httpx"
	"github.com/skinlaser/centraliza/internal/ingesta"
	"github.com/skinlaser/centraliza/internal/notificaciones"
	"github.com/skinlaser/centraliza/internal/plantillas"
	"github.com/skinlaser/centraliza/internal/reportes"
	"github.com/skinlaser/centraliza/internal/usuarios"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := ejecutar(); err != nil {
		slog.Error("el servicio terminó con error", "error", err)
		os.Exit(1)
	}
}

func ejecutar() error {
	cfg, err := config.Cargar()
	if err != nil {
		return err
	}
	httpx.ConfiarProxy = os.Getenv("CONFIAR_PROXY") == "true"
	ctx, parar := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer parar()

	pool, err := db.Conectar(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrar(ctx, pool); err != nil {
		return err
	}

	aud := auditoria.Nuevo(pool)
	not := notificaciones.Nuevo(pool, cfg)
	usr := usuarios.Nuevo(pool, cfg, aud, not)
	dat := datos.Nuevo(pool, aud)
	ing := ingesta.Nuevo(pool, cfg, aud, dat)
	pla := plantillas.Nuevo(pool)
	rep := reportes.Nuevo(pool, aud, dat, pla)

	if err := usr.Sembrar(ctx); err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		c, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := pool.Ping(c); err != nil {
			http.Error(w, "base de datos no disponible", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"estado":"ok"}`))
	})
	usr.Rutas(mux)
	aut := usr.Autenticar
	aud.Rutas(mux, aut)
	not.Rutas(mux, aut)
	dat.Rutas(mux, aut, cfg.MaxJSONBytes)
	ing.Rutas(mux, aut)
	pla.Rutas(mux, aut, cfg.MaxJSONBytes)
	rep.Rutas(mux, aut, cfg.MaxJSONBytes)

	var h http.Handler = mux
	h = httpx.CORS(cfg.CORSOrigins, h)
	h = httpx.Seguridad(h)
	h = httpx.Recuperar(h)
	h = httpx.Registro(h)

	srv := &http.Server{
		Addr: cfg.Addr, Handler: h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute, // subidas grandes de planillas
		WriteTimeout:      5 * time.Minute, // generación de reportes
		IdleTimeout:       2 * time.Minute,
	}

	// Mantenimiento periódico: sesiones, tokens y descargas vencidas.
	go func() {
		t := time.NewTicker(10 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				usr.LimpiarCaducados(ctx)
				rep.Limpiar(ctx)
			}
		}
	}()

	errCh := make(chan error, 1)
	go func() {
		slog.Info("API escuchando", "addr", cfg.Addr)
		errCh <- srv.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		slog.Info("apagando…")
		c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return srv.Shutdown(c)
	}
	return nil
}
