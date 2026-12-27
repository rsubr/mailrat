// Command mailrat-web serves mailrat to a web browser.
package main

import (
	"cmp"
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
	// An optional command comes first: "token" prints the sign-in link, "health"
	// checks a running server (containers have no shell or curl).
	command, args := "", os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	}
	addr := flag.String("addr", cmp.Or(os.Getenv("MAILRAT_ADDR"), "127.0.0.1:9000"), "address to listen on (one specific IP and port; $MAILRAT_ADDR)")
	listenAny := flag.Bool("listen-any", os.Getenv("MAILRAT_LISTEN_ANY") == "1", "permit --addr 0.0.0.0, only inside a container network ($MAILRAT_LISTEN_ANY=1)")
	publicURL := flag.String("public-url", os.Getenv("MAILRAT_PUBLIC_URL"), "URL browsers use behind a TLS proxy, such as https://mail.example.com ($MAILRAT_PUBLIC_URL)")
	hideLink := flag.Bool("hide-link", os.Getenv("MAILRAT_HIDE_LINK") == "1", "do not print the sign-in link (it holds the access token) at start ($MAILRAT_HIDE_LINK=1)")
	dataDir := flag.String("data-dir", "", "data directory (default $MAILRAT_DATA_DIR, else ~/.mailrat)")
	var allow []string
	flag.Func("allow-host", "additional host name the browser may use, such as a MagicDNS name (repeatable)", func(v string) error {
		allow = append(allow, strings.Split(v, ",")...)
		return nil
	})
	reset := flag.Bool("reset-token", false, "replace the access token and sign out every browser")
	if err := flag.CommandLine.Parse(args); err != nil {
		return err
	}

	switch command {
	case "health":
		return health(*addr)
	case "", "token":
	default:
		return fmt.Errorf("unknown command %q (token, health)", command)
	}
	if !*listenAny {
		if err := web.ValidateAddr(*addr); err != nil {
			return err
		}
	}
	link := "http://" + dialAddr(*addr)
	if *publicURL != "" {
		u, err := web.ParsePublicURL(*publicURL)
		if err != nil {
			return err
		}
		link = u.String()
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
	if command == "token" {
		fmt.Printf("%s/#token=%s\n", link, token)
		if *reset {
			fmt.Println("Restart the server for the new token to take effect.")
		}
		return nil
	}

	ln, err := net.Listen("tcp", *addr) // before opening the database: fail fast
	if err != nil {
		return err
	}
	defer ln.Close()

	app := desktop.NewApp()
	handler, err := web.New(app, web.Options{Addr: *addr, AllowHosts: allow, DataDir: dir, Token: token, ListenAny: *listenAny, PublicURL: *publicURL})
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
	if *hideLink {
		fmt.Printf("mailrat is at %s (run \"mailrat-web token\" for the sign-in link)\n", link)
	} else {
		fmt.Printf("mailrat is at %s/#token=%s\n", link, token)
	}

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

// dialAddr is addr, or loopback when addr is all interfaces.
func dialAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if ip := net.ParseIP(host); err == nil && ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
		if ip.To4() == nil {
			host = "::1"
		}
		return net.JoinHostPort(host, port)
	}
	return addr
}

// health reports whether the server listening on addr answers.
func health(addr string) error {
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}} // no proxy
	res, err := client.Get("http://" + dialAddr(addr) + "/")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("health check: status %d", res.StatusCode)
	}
	return nil
}
