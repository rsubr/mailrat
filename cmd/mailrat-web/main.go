// Command mailrat-web serves mailrat to a web browser.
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
	"strings"
	"syscall"
	"time"

	"github.com/mailrat/mailrat/internal/desktop"
	"github.com/mailrat/mailrat/internal/web"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	addr := flag.String("addr", "127.0.0.1:9000", "address to listen on (one specific IP and port)")
	dataDir := flag.String("data-dir", "", "data directory (default $MAILRAT_DATA_DIR, else ~/.mailrat)")
	var allow []string
	flag.Func("allow-host", "additional host name the browser may use, such as a MagicDNS name (repeatable)", func(v string) error {
		allow = append(allow, strings.Split(v, ",")...)
		return nil
	})
	reset := flag.Bool("reset-token", false, "replace the access token and sign out every browser")
	flag.Parse()

	if err := web.ValidateAddr(*addr); err != nil {
		return err
	}
	if *dataDir != "" {
		if err := os.Setenv("MAILRAT_DATA_DIR", *dataDir); err != nil {
			return err
		}
	}
	dir, err := desktop.DataDir()
	if err != nil {
		return err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return err
	}
	token, err := web.LoadToken(dir, *reset)
	if err != nil {
		return fmt.Errorf("access token: %w", err)
	}

	ln, err := net.Listen("tcp", *addr) // before opening the database: fail fast
	if err != nil {
		return err
	}
	defer ln.Close()

	app := desktop.NewApp()
	app.NoBrowser = true
	handler, err := web.New(app, web.Options{Addr: *addr, AllowHosts: allow, DataDir: dir, Token: token})
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	app.Start(context.Background())
	if err := app.Ready(); err != nil {
		return err
	}
	defer app.Shutdown()
	defer handler.Close() // runs first: image prefetch uses the database
	if app.HasCredentials() {
		go func() { _ = app.Sync("unified") }()
	}

	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	fmt.Printf("mailrat is at http://%s/#token=%s\n", *addr, token)

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	stop() // a second signal kills the process
	handler.Close()
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}
