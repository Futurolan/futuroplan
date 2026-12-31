// Command futuroplan runs the FuturoPLAN server and its maintenance commands.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // the application must not rely on the time zones of the host

	"github.com/Futurolan/futuroplan/internal/api"
	"github.com/Futurolan/futuroplan/internal/collector"
	"github.com/Futurolan/futuroplan/internal/store"
	"github.com/Futurolan/futuroplan/migrations"
	"github.com/Futurolan/futuroplan/web"
)

// version is set at build time.
var version = "dev"

const usage = `Utilisation : futuroplan [commande]

  serve                       lance le serveur (par défaut)
  setup-code                  affiche le code de création du premier administrateur
  setup-code --new            remplace ce code, tant qu'aucun administrateur n'existe
  reset-password <identifiant>  donne un nouveau mot de passe à un compte
  link-key                    affiche la clé de liaison (instance en ligne)
  link-key --new              remplace cette clé. Redémarrer ensuite
  healthcheck                 vérifie que le serveur répond
  version                     affiche la version
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		slog.Error("stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	command := "serve"
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	switch {
	case command == "serve" && len(args) == 0:
		return serve(ctx)
	case command == "setup-code" && (len(args) == 0 || len(args) == 1 && args[0] == "--new"):
		return setupCode(ctx, len(args) == 1)
	case command == "reset-password" && len(args) == 1:
		return resetPassword(ctx, args[0])
	case command == "link-key" && (len(args) == 0 || len(args) == 1 && args[0] == "--new"):
		return linkKey(ctx, len(args) == 1)
	case command == "healthcheck" && len(args) == 0:
		return healthcheck(ctx)
	case command == "version":
		fmt.Println(version)
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	return errors.New("commande inconnue")
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func address() string { return env("FUTUROPLAN_ADDR", "0.0.0.0:8080") }
func dataDir() string { return env("FUTUROPLAN_DATA", "data/dev") }

// onlineURL is the public address of an online instance. Without it, this is
// the local one.
func onlineURL() (string, error) {
	v := strings.TrimRight(os.Getenv("FUTUROPLAN_ONLINE_URL"), "/")
	if v == "" {
		return "", nil
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.Path != "" {
		return "", errors.New("FUTUROPLAN_ONLINE_URL: expected an address like https://futuroplan.example.org")
	}
	return v, nil
}

func trustedProxies() ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, v := range strings.FieldsFunc(os.Getenv("FUTUROPLAN_TRUSTED_PROXIES"), func(r rune) bool { return r == ',' || r == ' ' }) {
		p, err := netip.ParsePrefix(v)
		if err != nil {
			a, aerr := netip.ParseAddr(v)
			if aerr != nil {
				return nil, fmt.Errorf("FUTUROPLAN_TRUSTED_PROXIES: %w", err)
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		out = append(out, p)
	}
	return out, nil
}

func serve(ctx context.Context) (err error) {
	proxies, err := trustedProxies()
	if err != nil {
		return err
	}
	online, err := onlineURL()
	if err != nil {
		return err
	}
	db, err := store.Open(ctx, dataDir(), migrations.FS)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()

	// The code itself stays out of the logs.
	switch _, err := db.SetupCode(ctx, false); {
	case online != "": // the accounts come from the local instance
	case err == nil:
		slog.Info("no administrator yet: run `futuroplan setup-code` to get the code asked by the interface")
	case !errors.Is(err, store.ErrAdminExists):
		return err
	}
	go db.RunBackups(ctx)

	app, err := api.New(api.Config{Store: db, DataDir: dataDir(), Assets: web.Dist(), TrustedProxies: proxies, Version: version, Pinger: collector.NewICMP(), SNMP: collector.DialSNMP, OnlineURL: online})
	if err != nil {
		return err
	}
	background := make(chan struct{})
	work, stopWork := context.WithCancel(ctx)
	go func() { defer close(background); app.Run(work) }()
	// Before the database is closed.
	defer func() { stopWork(); <-background }()

	srv := &http.Server{
		Addr:              address(),
		Handler:           app,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	srv.RegisterOnShutdown(app.Close)
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("listening", "addr", srv.Addr, "version", version, "online", online != "")

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}

// localOnly refuses a command about the accounts on the online instance: they
// come from the local one.
func localOnly() error {
	online, err := onlineURL()
	if err == nil && online != "" {
		err = errors.New("les comptes se gèrent sur l'instance locale")
	}
	return err
}

func setupCode(ctx context.Context, renew bool) error {
	if err := localOnly(); err != nil {
		return err
	}
	db, err := store.OpenBeside(ctx, dataDir())
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	code, err := db.SetupCode(ctx, renew)
	if errors.Is(err, store.ErrAdminExists) {
		return errors.New("un administrateur existe déjà : le code n'est plus utile (mot de passe perdu : reset-password)")
	}
	if err != nil {
		return err
	}
	fmt.Println(code)
	return nil
}

func linkKey(ctx context.Context, renew bool) error {
	online, err := onlineURL()
	if err != nil {
		return err
	}
	if online == "" {
		return errors.New("cette instance est locale : la clé se lit sur l'instance en ligne")
	}
	db, err := store.OpenBeside(ctx, dataDir())
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	key, err := db.LinkKey(renew)
	if err != nil {
		return err
	}
	fmt.Println(key)
	return nil
}

func resetPassword(ctx context.Context, username string) error {
	if err := localOnly(); err != nil {
		return err
	}
	db, err := store.OpenBeside(ctx, dataDir())
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	u, _, err := db.UserByName(ctx, username)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("aucun compte %q", username)
	}
	if err != nil {
		return err
	}
	password := store.RandomCode(12)
	hash, err := api.HashPassword(ctx, password)
	if err != nil {
		return err
	}
	if err := db.SetPassword(ctx, u.ID, hash, nil); err != nil {
		return err
	}
	fmt.Printf("Nouveau mot de passe de %s : %s\n", u.Username, password)
	return nil
}

func healthcheck(ctx context.Context) error {
	_, port, err := net.SplitHostPort(address())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/api/health", nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req) // #nosec G704 -- loopback only
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected answer: %s", res.Status)
	}
	return nil
}
