// Package mirror links the local instance, which monitors the network and owns
// the data, to the online one, which shows them from anywhere. The local one
// always calls: no port has to be opened towards the network of the event.
//
// Everything goes through ordinary short requests, which any reverse proxy
// accepts with its default settings.
package mirror

import (
	"encoding/json"
	"time"

	"github.com/Futurolan/futuroplan/internal/collector"
	"github.com/Futurolan/futuroplan/internal/store"
)

// Addresses on the online instance. All need the key, as a bearer token, and
// the identifier of the local installation.
const (
	UpdatePath   = "/api/mirror/update"
	FilesPath    = "/api/mirror/files/"
	RequestsPath = "/api/mirror/requests"
	// InstanceHeader identifies the local installation.
	InstanceHeader = "X-Futuroplan-Instance"
)

const (
	// PieceSize bounds each request: some proxies refuse more than 1 MB.
	PieceSize = 700_000
	// Heartbeat is the longest silence of a local instance that works.
	Heartbeat = 10 * time.Second
	// PollTime is how long the online instance keeps a request for work open.
	PollTime = 20 * time.Second
)

// Update is what the local instance sends: changes, or only a sign of life.
type Update struct {
	store.Replica
	// Schema is the version of its database format.
	Schema  int    `json:"schema"`
	Version string `json:"version"`
	// Status is nil when it is still the previous one.
	Status *collector.Status `json:"status,omitempty"`
}

// UpdateAnswer is what the online instance says once an update is stored.
type UpdateAnswer struct {
	// Missing are the plans whose tiles it does not have.
	Missing []string `json:"missing"`
}

// Refusal is the answer when something is wrong.
type Refusal struct {
	Error string `json:"error"`
	// Reset asks for a complete update.
	Reset bool `json:"reset,omitempty"`
}

// Request is a change made by someone on the online instance, for the local
// one to apply.
type Request struct {
	Method string `json:"method"`
	Path   string `json:"path"` // with the query
	Body   []byte `json:"body"`
	// The local instance checks the account and its role again.
	UserID   int64  `json:"userId"`
	Username string `json:"username"`
}

// Answer is what the local instance replied.
type Answer struct {
	Code int             `json:"code"`
	Body json.RawMessage `json:"body"`
}

// Waiting lists the requests to come and fetch.
type Waiting struct {
	IDs []string `json:"ids"`
}
