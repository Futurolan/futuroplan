// Command simulator answers to ping and SNMP in place of a whole fleet, on an isolated
// Docker network: 500 fictional devices (see `make sim`), or those of a copy of
// a real installation (see `make trial`).
package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const usage = `Commandes du simulateur :

  status                       ce qui n'est pas normal
  down <nom>                   éteint un équipement (et rend muet ce qui est derrière lui)
  up <nom>                     le rallume
  reboot <nom> [secondes]      le redémarre (90 s par défaut)
  loss <nom> <pourcentage>     lui fait perdre des paquets
  snmp <nom> <on|off>          coupe ou rétablit ses réponses SNMP (le ping continue)
  traffic <nom> <pourcentage>  charge tous ses liens (0 pour le trafic habituel)
  cable <nom> <vers>           rebranche un équipement sur un autre
  reset                        tout revient à la normale
  links                        à quoi chaque équipement est relié
  csv                          inventaire fictif, au format de l'import (parc fictif)
  csv-links                    ses liens, au format de leur import (parc fictif)
  check                        envoie un vrai ping à chaque équipement (parc fictif)

<nom> peut valoir « all », ou désigner une série : 'BORNE-*' (avec les apostrophes).
Tous répondent en SNMP v2c, sauf les TV : communauté « public » pour le parc
fictif, n'importe laquelle pour la copie d'une installation.
Exemple : down sw-6400sr-distri-001
`

// The control interface is only reachable from inside the container.
const control = "127.0.0.1:8090"

var (
	// The addresses of the fictional fleet. Containers use its last /24.
	fictionalNetwork = netip.MustParsePrefix("10.213.0.0/16")
	// Reserved for tests (RFC 2544), so never in a real inventory. The simulator
	// is the gateway of the application there: it receives the pings sent to any
	// address, and none can reach a real network.
	trialNetwork = netip.MustParsePrefix(cmp.Or(os.Getenv("SIM_SUBNET"), "198.18.0.0/24"))
	trialGateway = trialNetwork.Addr().Next()
)

func isGateway(a netip.Addr) bool { return a == trialGateway }

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return errors.New("commande manquante")
	}
	switch args[0] {
	case "serve":
		f := fictional()
		return serve(f, fictionalNetwork, f.has)
	case "check":
		return check(os.Stdout, fictional())
	case "csv":
		return fictional().writeCSV(os.Stdout)
	case "csv-links":
		return fictional().writeCables(os.Stdout)
	case "serve-trial":
		return serve(newFleet(), trialNetwork, isGateway)
	case "serve-routed": // the fictional fleet, reached like a real one
		return serve(fictional(), trialNetwork, isGateway)
	case "forward-trial":
		listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", ":8080")
		if err != nil {
			return err
		}
		return forward(context.Background(), listener, "futuroplan:8080")
	case "prepare-trial":
		return prepare(context.Background(), os.Stdout, "/from", "/data")
	case "follow-trial":
		return follow(context.Background(), "/data")
	}
	return send(args)
}

// execute runs a command on the running fleet.
func (f *fleet) execute(w io.Writer, args []string) error {
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	var err error
	switch command, name := arg(0), arg(1); {
	case command == "status" && len(args) == 1:
	case command == "links" && len(args) == 1:
		f.writeLinks(w)
		return nil
	case command == "reset" && len(args) == 1:
		err = f.reset()
	case (command == "up" || command == "down") && len(args) == 2:
		err = f.power(name, command == "up")
	case command == "reboot" && (len(args) == 2 || len(args) == 3):
		seconds := 90
		if len(args) == 3 {
			if seconds, err = strconv.Atoi(arg(2)); err != nil || seconds < 1 || seconds > 86400 {
				return fmt.Errorf("durée invalide : %q", arg(2))
			}
		}
		err = f.reboot(name, time.Duration(seconds)*time.Second)
	case command == "loss" && len(args) == 3:
		percent, perr := strconv.Atoi(arg(2))
		if perr != nil {
			return fmt.Errorf("pourcentage invalide : %q", arg(2))
		}
		err = f.lose(name, percent)
	case command == "traffic" && len(args) == 3:
		percent, perr := strconv.Atoi(arg(2))
		if perr != nil {
			return fmt.Errorf("pourcentage invalide : %q", arg(2))
		}
		err = f.use(name, percent)
	case command == "snmp" && len(args) == 3 && (arg(2) == "on" || arg(2) == "off"):
		err = f.silenceSNMP(name, arg(2) == "off")
	case command == "cable" && len(args) == 3:
		err = f.rewire(name, arg(2))
	default:
		return errors.New(strings.TrimSpace(usage))
	}
	if err != nil {
		return err
	}
	f.status(w)
	return nil
}

// serve answers in place of the fleet. owns tells which addresses are on the
// virtual network itself.
func serve(f *fleet, network netip.Prefix, owns func(netip.Addr) bool) error {
	iface, err := virtualInterface(network)
	if err != nil {
		return err
	}
	srv := &http.Server{Addr: control, ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == inventoryPath {
			var in typedNetwork
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			f.follow(devicesOf(in.Devices), in.Links)
			return
		}
		var out bytes.Buffer
		if err := f.execute(&out, r.URL.Query()["arg"]); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, _ = w.Write(out.Bytes())
	})}
	failed := make(chan error, 2)
	go func() { failed <- srv.ListenAndServe() }()
	go func() { failed <- (&responder{exists: owns, answers: f.answers, snmp: f.snmp}).serve(iface) }()
	slog.Info("simulating", "network", network, "interface", iface.Name)
	return <-failed
}

func send(args []string) error {
	body, err := post(context.Background(), "/?"+url.Values{"arg": args}.Encode(), nil)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(body)
	return err
}

// post calls the control interface of the running simulator.
func post(ctx context.Context, path string, content []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+control+path, bytes.NewReader(content))
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req) // #nosec G704 -- loopback only
	if err != nil {
		return nil, fmt.Errorf("le simulateur ne répond pas : %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, errors.New(string(bytes.TrimSpace(body)))
	}
	return body, nil
}
