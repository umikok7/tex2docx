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

	"tex2docx-server/api"
	"tex2docx-server/api/handler"
	"tex2docx-server/config"
)

func main() {
	if e := run(); e != nil {
		slog.Error("server stopped", "error", e)
		os.Exit(1)
	}
}
func run() error {
	if e := config.Init(); e != nil {
		return e
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	container, e := handler.NewApiContainer(ctx)
	if e != nil {
		return e
	}
	server := &http.Server{Addr: config.GetAll().Server.Address, Handler: api.NewRouter(container), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 2 * time.Minute, WriteTimeout: 2 * time.Minute, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	done := make(chan error, 1)
	go func() { slog.Info("listening", "address", server.Addr); done <- server.ListenAndServe() }()
	select {
	case e = <-done:
		cancel()
		container.Conversion.Wait()
		if errors.Is(e, http.ErrServerClosed) {
			return nil
		}
		return e
	case <-ctx.Done():
	}
	stopCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
	defer stop()
	e = server.Shutdown(stopCtx)
	container.Conversion.Wait()
	return e
}
