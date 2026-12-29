// Command bridge-admin is the Newsletters app: a tailnet-only web app that
// manages the Bridge's Newsletter Sources (spec #225, ADR-0012). It is served
// at newsletters.<domain> by the homelab-edge Caddy, which admits only
// tailnet addresses; the app itself has no login.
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

	"github.com/felipeafreitas/agregado/internal/bridgeadmin"
	"github.com/felipeafreitas/agregado/internal/cloudflare/d1"
	"github.com/felipeafreitas/agregado/internal/cloudflare/r2"
	"github.com/felipeafreitas/agregado/internal/config"
	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/logging"
	"github.com/felipeafreitas/agregado/internal/miniflux"
	"github.com/felipeafreitas/agregado/internal/provenance"
	"github.com/felipeafreitas/agregado/internal/resend"
	"github.com/joho/godotenv"
)

// fatal records why the app can't run and exits. That is a setting or a taken
// port, so the cause is a dependency.
func fatal(msg string, err error) {
	evidence.Helper()
	evidence.Error(context.Background(), evidence.Failure{Code: evidence.StartFailed, Cause: evidence.Dependency, Msg: msg, Err: err}, "component", "main")
	os.Exit(1)
}

func main() {
	defer evidence.ExitOnPanic(context.Background())
	godotenv.Load()
	cfg, err := config.LoadBridgeAdmin()
	if err != nil {
		logging.Setup("info", "json")
		fatal("failed to load config", err)
	}
	installOK := provenance.SetInstallID(cfg.Install.ID)
	logging.Setup(cfg.Level, cfg.Format)
	if !installOK {
		slog.Warn("INSTALL_ID is not 32 lower-case hex digits; Evidence will say unset", "component", "main")
	}
	slog.Info("bridge-admin starting", startupFields(cfg)...)

	store := bridgeadmin.NewD1Store(d1.New(d1.Options{
		AccountID:  cfg.Cloudflare.AccountID,
		DatabaseID: cfg.Bridge.D1DatabaseID,
		APIToken:   cfg.Cloudflare.APIToken,
	}))
	reader := miniflux.New(cfg.Miniflux.URL, cfg.Miniflux.APIKey, 0)
	mail := resend.New(resend.DefaultBaseURL, cfg.Resend.APIKey, 0)
	objects := r2.New(r2.Options{
		AccountID:       cfg.Cloudflare.AccountID,
		AccessKeyID:     cfg.R2.AccessKeyID,
		SecretAccessKey: cfg.R2.SecretAccessKey,
		Bucket:          cfg.R2.Bucket,
	})
	app := bridgeadmin.New(store, reader, mail, objects, bridgeadmin.Config{
		ReceivingDomain: cfg.Bridge.ReceivingDomain,
		BridgeOrigin:    cfg.Bridge.Origin,
	})

	server := &http.Server{
		Addr:              ":" + cfg.Http.Port,
		Handler:           app.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatal("http server failed", err)
		}
	}()
	slog.Info("bridge-admin listening", "component", "main", "addr", server.Addr)

	<-ctx.Done()
	shutdownCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if err := server.Shutdown(shutdownCtx); err != nil {
		slog.Warn("shutdown failed", "component", "main", "err", err)
	}
}
