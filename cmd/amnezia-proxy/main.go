package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/alexeykomissarov/amnezia-proxy/internal/config"
	"github.com/alexeykomissarov/amnezia-proxy/internal/proxy"
	"github.com/alexeykomissarov/amnezia-proxy/internal/tunnel"
)

var version = "dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("amnezia-proxy", version)
		return
	}
	if err := run(); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Printf("error: %v", err)
		os.Exit(1)
	}
}

func run() error {
	settings, err := config.Load(os.Args[1:], os.Stderr)
	if err != nil {
		return err
	}
	file, err := os.Open(settings.Profile)
	if err != nil {
		return err
	}
	p, err := config.ParseProfile(file)
	file.Close()
	if err != nil {
		return fmt.Errorf("profile: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	listener, err := net.Listen("tcp", settings.Listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	t, err := tunnel.Start(ctx, p, settings.Timeout, settings.Verbose)
	if err != nil {
		return err
	}
	defer t.Close()
	if settings.Verbose {
		defer t.LogStats()
	}
	srv := &http.Server{
		Handler:           proxy.Handler(t.DialContext, settings.Verbose),
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	log.Printf("HTTP proxy listening on http://%s (AmneziaWG, Ctrl+C to stop)", listener.Addr())
	go func() {
		<-ctx.Done()
		srv.Close()
	}()
	if err := srv.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	log.Print("Stopping proxy")
	return nil
}
