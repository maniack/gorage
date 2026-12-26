// Package server runs the app and ops HTTP listeners and shuts them down
// gracefully.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// Config holds the listener settings.
type Config struct {
	Listen          string
	OpsListen       string
	Dev             bool
	ShutdownTimeout time.Duration
}

// Drainer is told when the process stops accepting new work, so readiness
// fails while in-flight requests complete.
type Drainer interface {
	SetDraining()
}

type Server struct {
	cfg     Config
	logger  *slog.Logger
	drainer Drainer
	app     *http.Server
	ops     *http.Server
	appLn   net.Listener
	opsLn   net.Listener
}

func New(cfg Config, logger *slog.Logger, appHandler, opsHandler http.Handler, drainer Drainer) *Server {
	errorLog := slog.NewLogLogger(logger.Handler(), slog.LevelWarn)
	return &Server{
		cfg:     cfg,
		logger:  logger,
		drainer: drainer,
		app: &http.Server{
			Handler:           appHandler,
			ReadHeaderTimeout: 10 * time.Second,
			// Generous: photo uploads (up to 10 MiB) come from phones on mobile networks.
			ReadTimeout: 2 * time.Minute,
			// No WriteTimeout: SSE streams are long-lived; handlers bound their own work.
			IdleTimeout:    2 * time.Minute,
			MaxHeaderBytes: 64 << 10,
			ErrorLog:       errorLog,
		},
		ops: &http.Server{
			Handler:           opsHandler,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       10 * time.Second,
			WriteTimeout:      30 * time.Second,
			IdleTimeout:       time.Minute,
			MaxHeaderBytes:    16 << 10,
			ErrorLog:          errorLog,
		},
	}
}

// Listen binds both listeners. In dev mode the app listener must be bound to
// a loopback address: the check runs on the bound socket, so a hostname that
// unexpectedly resolves to a routable address is caught too.
func (s *Server) Listen(ctx context.Context) error {
	var lc net.ListenConfig
	appLn, err := lc.Listen(ctx, "tcp", s.cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen app: %w", err)
	}
	if s.cfg.Dev {
		if err := RequireLoopback(appLn.Addr()); err != nil {
			_ = appLn.Close()
			return err
		}
	}
	opsLn, err := lc.Listen(ctx, "tcp", s.cfg.OpsListen)
	if err != nil {
		_ = appLn.Close()
		return fmt.Errorf("listen ops: %w", err)
	}
	s.appLn, s.opsLn = appLn, opsLn
	return nil
}

// OnShutdown registers f to run when the app listener starts shutting down:
// long-lived responses (SSE) must end for the shutdown to complete.
func (s *Server) OnShutdown(f func()) { s.app.RegisterOnShutdown(f) }

// AppAddr and OpsAddr are valid after Listen.
func (s *Server) AppAddr() net.Addr { return s.appLn.Addr() }
func (s *Server) OpsAddr() net.Addr { return s.opsLn.Addr() }

// Run serves until ctx is cancelled or a listener fails, then drains:
// readiness fails first, the app listener stops, and the ops listener stops
// last so liveness keeps answering during the drain.
func (s *Server) Run(ctx context.Context) error {
	if s.appLn == nil || s.opsLn == nil {
		return errors.New("server: Run called before Listen")
	}
	errc := make(chan error, 2)
	serve := func(name string, srv *http.Server, ln net.Listener) {
		s.logger.InfoContext(ctx, "listening", "listener", name, "addr", ln.Addr().String())
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- fmt.Errorf("serve %s: %w", name, err)
		}
	}
	go serve("app", s.app, s.appLn)
	go serve("ops", s.ops, s.opsLn)

	var runErr error
	select {
	case <-ctx.Done():
		s.logger.InfoContext(ctx, "shutting down")
	case runErr = <-errc:
		s.logger.ErrorContext(ctx, "listener failed, shutting down", "error", runErr)
	}

	s.drainer.SetDraining()
	// The parent ctx is already cancelled; shutdown gets its own deadline.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.cfg.ShutdownTimeout)
	defer cancel()
	if err := s.app.Shutdown(shutdownCtx); err != nil {
		runErr = errors.Join(runErr, fmt.Errorf("shutdown app: %w", err))
	}
	if err := s.ops.Shutdown(shutdownCtx); err != nil {
		runErr = errors.Join(runErr, fmt.Errorf("shutdown ops: %w", err))
	}
	return runErr
}

// ValidateDevListen is the static half of the dev guard, usable before
// binding (config-check): the host must be "localhost" or a loopback IP.
func ValidateDevListen(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("listen address %q: %w", addr, err)
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("--dev requires a loopback listen address (127.0.0.1, [::1] or localhost), got %q", addr)
}

// RequireLoopback is the authoritative half of the dev guard, applied to the
// bound socket address.
func RequireLoopback(addr net.Addr) error {
	tcp, ok := addr.(*net.TCPAddr)
	if !ok || !tcp.IP.IsLoopback() {
		return fmt.Errorf("--dev requires the app listener on a loopback address, bound to %s", addr)
	}
	return nil
}
