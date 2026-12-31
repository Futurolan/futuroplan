// Package api exposes the HTTP interface of the application.
package api

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/netip"
	"time"

	"github.com/Futurolan/futuroplan/internal/collector"
	"github.com/Futurolan/futuroplan/internal/mirror"
	"github.com/Futurolan/futuroplan/internal/plans"
	"github.com/Futurolan/futuroplan/internal/store"
)

// Config is what the API needs.
type Config struct {
	Store *store.Store
	// DataDir also holds the files of the plans.
	DataDir string
	Assets  fs.FS
	// TrustedProxies may tell the original address and protocol of a request.
	TrustedProxies []netip.Prefix
	// Version of the application, shown to everyone signed in.
	Version string
	// Pinger checks the devices.
	Pinger collector.Pinger
	// SNMP reads the devices.
	SNMP collector.Dialer
	// OnlineURL is the public address of the online instance, empty for the
	// local one, which monitors the network.
	OnlineURL string
}

type server struct {
	Config
	now       func() time.Time
	byAccount *limiter
	byAddress *limiter
	pairings  *pairings
	routes    []route
	hub       *hub
	Plans     *plans.Library
	Monitor   monitoring
	// Surveyor reads the devices by SNMP, nil on the online instance.
	Surveyor *collector.Surveyor
	// link is the way to the online instance, nil when this is the one.
	link *mirror.Client
	// mirror is what the online instance receives, nil on the local one.
	mirror *receiver
	incoming
	push *pusher
}

// monitoring is where the states come from: the checks, or the local instance.
type monitoring interface {
	Status() collector.Status
	Revision() int64
	Details(id int64) collector.Details
	Refresh()
	Run(ctx context.Context)
}

// API is the HTTP interface and its background work.
type API struct {
	http.Handler
	server *server
}

// Close ends the live connections, which would delay a stop.
func (a *API) Close() { a.server.hub.close() }

// public marks a route open to everyone. Forgetting the role of a route is an
// error at startup, not an open door.
const public store.Role = "public"

// display marks a route open to the associated screens, and to nobody else:
// they have no account, and reach no other route.
const display store.Role = "display"

// peer marks a route open to the local instance, with the key of the link. It
// only exists online.
const peer store.Role = "peer"

type route struct {
	pattern string
	min     store.Role
	handle  func(http.ResponseWriter, *http.Request) error
}

func newServer(c Config) (*server, error) {
	s := &server{Config: c, now: time.Now, hub: newHub()}
	var err error
	if s.Plans, err = plans.Open(c.Store, c.DataDir, s.hub.Changed); err != nil {
		return nil, err
	}
	if s.OnlineURL != "" {
		if err := s.receive(); err != nil {
			return nil, err
		}
	} else {
		monitor := collector.New(c.Store, c.Pinger, s.hub.wake)
		s.Monitor = monitor
		s.Surveyor = collector.NewSurveyor(c.Store, c.SNMP, monitor.Answers, monitor.SetTraffic)
		s.Surveyor.Found = s.followLLDP
		s.link = &mirror.Client{Store: c.Store, Dir: c.DataDir, Version: c.Version, Status: monitor.Status, Pack: s.Plans.Pack}
		if err := s.link.Open(); err != nil {
			return nil, err
		}
		s.hub.changed = func() { monitor.Refresh(); s.Surveyor.Refresh() }
		s.hub.woken = s.link.Wake
	}
	clock := func() time.Time { return s.now() }
	s.byAccount = newLimiter(5, clock)
	s.byAddress = newLimiter(100, clock)
	s.pairings = &pairings{now: clock, list: map[string]*pairing{}, online: map[int64]int{}}
	s.routes = []route{
		{"GET /api/health", public, s.health},
		{"GET /api/session", public, s.getSession},
		{"POST /api/session", public, s.login},
		{"DELETE /api/session", public, s.logout},
		{"POST /api/setup", public, s.setup},
		{"GET /api/tv", public, s.getTV},

		{"GET /api/tv/live", display, s.live},
		{"GET /api/tv/state", display, s.displayState},
		{"GET /api/tv/status", display, s.getStatus},
		{"GET /api/tv/tiles/{files}/{render}/{z}/{y}/{x}", display, s.tile},

		{"POST " + mirror.UpdatePath, peer, s.receiveUpdate},
		{"POST " + mirror.FilesPath + "{files}", peer, s.receivePlan},
		{"GET " + mirror.RequestsPath, peer, s.giveRequests},
		{"GET " + mirror.RequestsPath + "/{id}", peer, s.giveRequest},
		{"POST " + mirror.RequestsPath + "/{id}", peer, s.receiveAnswer},
		{"GET /api/online", store.Administrator, s.getLink},
		{"PUT /api/online", store.Administrator, s.connectLink},
		{"DELETE /api/online", store.Administrator, s.disconnectLink},

		{"GET /api/push", store.Viewer, s.getPush},
		{"PUT /api/push/subscription", store.Viewer, s.subscribe},
		{"DELETE /api/push/subscription", store.Viewer, s.unsubscribe},
		{"PUT /api/push/preferences", store.Viewer, s.setPushPreferences},
		{"POST /api/push/test", store.Viewer, s.testPush},

		{"PUT /api/me/password", store.Viewer, s.changeOwnPassword},

		{"GET /api/users", store.Administrator, s.listUsers},
		{"POST /api/users", store.Administrator, s.createUser},
		{"PATCH /api/users/{id}", store.Administrator, s.updateUser},
		{"PUT /api/users/{id}/password", store.Administrator, s.resetPassword},
		{"GET /api/about", store.Viewer, s.about},
		{"GET /api/system", store.Administrator, s.getSystem},
		{"PUT /api/settings/monitoring", store.Administrator, s.setDefaultRules},
		{"PUT /api/settings/patience", store.Administrator, s.setPatience},
		{"PUT /api/settings/snmp", store.Administrator, s.setDefaultCommunity},
		{"PUT /api/settings/timezone", store.Administrator, s.setTimezone},
		{"DELETE /api/system/recovery", store.Administrator, s.acknowledgeRecovery},

		{"GET /api/live", store.Viewer, s.live},
		{"GET /api/state", store.Viewer, s.getState},
		{"GET /api/status", store.Viewer, s.getStatus},
		{"GET /api/outages", store.Viewer, s.listOutages},
		{"GET /api/tiles/{files}/{render}/{z}/{y}/{x}", store.Viewer, s.tile},
		{"GET /api/operations", store.Editor, s.listOperations},
		{"POST /api/operations/{id}/undo", store.Editor, s.undo},

		{"POST /api/events", store.Administrator, s.createEvent},
		{"PATCH /api/events/{id}", store.Administrator, s.updateEvent},
		{"POST /api/events/{id}/activate", store.Administrator, s.activateEvent},
		{"PUT /api/events/{id}/mode", store.Editor, s.setMode},
		{"DELETE /api/events/{id}", store.Administrator, s.deleteEvent},

		{"POST /api/uploads", store.Editor, s.upload},
		{"GET /api/uploads/{token}/pages/{id}", store.Editor, s.thumbnail},
		{"POST /api/plans", store.Editor, s.createPlan},
		{"PUT /api/plans/order", store.Editor, s.orderPlans},
		{"PATCH /api/plans/{id}", store.Editor, s.updatePlan},
		{"DELETE /api/plans/{id}", store.Administrator, s.deletePlan},
		{"POST /api/plans/{id}/versions", store.Editor, s.addVersion},
		{"POST /api/plans/{id}/versions/{version}/publish", store.Editor, s.publishVersion},
		{"DELETE /api/plans/{id}/versions/{version}", store.Editor, s.discardVersion},

		{"POST /api/devices", store.Editor, s.createDevice},
		{"POST /api/devices/series", store.Editor, s.createSeries},
		{"POST /api/devices/bulk", store.Editor, s.bulk},
		{"PATCH /api/devices/{id}", store.Editor, s.updateDevice},
		{"PUT /api/devices/{id}/place", store.Editor, s.placeDevice},
		{"POST /api/devices/{id}/replace", store.Editor, s.replaceDevice},
		{"PUT /api/devices/{id}/rules", store.Editor, s.setDeviceRules},
		{"PUT /api/devices/{id}/community", store.Editor, s.setCommunity},
		{"POST /api/devices/{id}/snmp-test", store.Editor, s.testSNMP},
		{"PUT /api/devices/{id}/root", store.Administrator, s.setRoot},
		{"GET /api/devices/{id}/monitoring", store.Viewer, s.deviceMonitoring},
		{"GET /api/devices/{id}/history", store.Viewer, s.deviceHistory},
		{"POST /api/import/preview", store.Editor, s.previewImport},
		{"POST /api/import", store.Editor, s.applyImport},

		{"POST /api/links", store.Editor, s.addLinks},
		{"PATCH /api/links/{id}", store.Editor, s.setLinkPorts},
		{"DELETE /api/links/{id}", store.Editor, s.deleteLink},
		{"GET /api/links/{id}/traffic", store.Viewer, s.linkTraffic},
		{"GET /api/discovery", store.Editor, s.getDiscovery},
		{"POST /api/discovery/scan", store.Editor, s.scan},
		{"POST /api/discovery/accept", store.Editor, s.acceptDiscovery},
		{"POST /api/links/import/preview", store.Editor, s.previewLinks},
		{"POST /api/links/import", store.Editor, s.importLinks},

		{"GET /api/displays", store.Editor, s.listDisplays},
		{"POST /api/displays", store.Editor, s.addDisplay},
		{"PATCH /api/displays/{id}", store.Editor, s.updateDisplay},
		{"DELETE /api/displays/{id}", store.Editor, s.deleteDisplay},

		{"PUT /api/device-types/{key}", store.Administrator, s.setTypeIcon},
		{"POST /api/device-roles", store.Administrator, s.createRole},
		{"PUT /api/device-roles/{id}", store.Administrator, s.updateRole},
		{"DELETE /api/device-roles/{id}", store.Administrator, s.deleteRole},
	}
	if s.link != nil {
		s.link.Handle = s.applyRequest()
	}
	return s, nil
}

// New returns the handler serving the API and the frontend.
func New(c Config) (*API, error) {
	s, err := newServer(c)
	if err != nil {
		return nil, err
	}
	return &API{s.handler(), s}, nil
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	for _, rt := range s.routes {
		mux.Handle(rt.pattern, s.guard(s.whereItRuns(rt)))
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, &apiError{http.StatusNotFound, "Adresse inconnue."})
	})
	mux.Handle("/", staticHandler(s.Assets))

	// Refuses requests sent by another site. It works in plain HTTP too, by
	// comparing Origin with Host.
	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, &apiError{http.StatusForbidden, "Requête refusée : elle vient d'un autre site."})
	}))
	next := csrf.Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

type contextKey struct{}

// signedIn is the user making the request.
type signedIn struct {
	store.User
	tokenHash []byte
}

func currentUser(r *http.Request) signedIn {
	u, _ := r.Context().Value(contextKey{}).(signedIn)
	return u
}

// guard checks the role before a route runs.
func (s *server) guard(rt route) http.Handler {
	if rt.min == display {
		return s.guardDisplay(rt)
	}
	if rt.min == peer {
		return s.guardPeer(rt)
	}
	if rt.min != public && !rt.min.Valid() {
		panic("route without a valid role: " + rt.pattern)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rt.min != public {
			u, err := s.authenticate(w, r)
			if errors.Is(err, store.ErrNotFound) {
				err = &apiError{http.StatusUnauthorized, "Connexion nécessaire."}
			} else if err == nil && !u.Role.Includes(rt.min) {
				err = &apiError{http.StatusForbidden, "Ton rôle ne permet pas cette action."}
			}
			if err != nil {
				writeError(w, r, err)
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), contextKey{}, u))
		}
		if err := rt.handle(w, r); err != nil {
			writeError(w, r, err)
			return
		}
		// Accounts and settings too: a disabled account must not stay open online.
		if s.link != nil && r.Method != http.MethodGet {
			s.link.Wake()
		}
	})
}

func (s *server) health(w http.ResponseWriter, _ *http.Request) error {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	return nil
}
