package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Futurolan/futuroplan/internal/inventory"
)

// The SNMP communities are encrypted, so that a copy of the database alone does
// not give them. Without the key, they only have to be typed again.
const (
	secretKeyFile    = "snmp.key"
	communitySetting = "snmp-community"
)

// errSecret means that a secret cannot be read with the key of this
// installation.
var errSecret = errors.New("unreadable secret")

func (s *Store) secretCipher(create bool) (cipher.AEAD, error) {
	path := filepath.Join(s.dir, secretKeyFile)
	key, err := os.ReadFile(path) // #nosec G304 -- internal path
	if errors.Is(err, os.ErrNotExist) || err == nil && len(key) != 32 {
		if !create {
			return nil, errSecret
		}
		key = make([]byte, 32)
		_, _ = rand.Read(key) // never fails
		err = WriteFileAtomic(path, key)
	}
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// seal encrypts a secret. owner prevents from giving it to another device.
func (s *Store) seal(owner, secret string) (string, error) {
	c, err := s.secretCipher(true)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, c.NonceSize())
	_, _ = rand.Read(nonce) // never fails
	return base64.StdEncoding.EncodeToString(c.Seal(nonce, nonce, []byte(secret), []byte(owner))), nil
}

func unseal(c cipher.AEAD, owner, text string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(text)
	if err != nil || len(data) < c.NonceSize() {
		return "", errSecret
	}
	out, err := c.Open(nil, data[:c.NonceSize()], data[c.NonceSize():], []byte(owner))
	if err != nil {
		return "", errSecret
	}
	return string(out), nil
}

func checkCommunity(v string) error {
	if utf8.RuneCountInString(v) > 100 || strings.ContainsFunc(v, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return inventory.Refuse("Communauté invalide : 100 caractères au plus, sans espace ni accent.")
	}
	return nil
}

// SetDefaultCommunity changes the SNMP community of the devices without their
// own, or forgets it when empty.
func (s *Store) SetDefaultCommunity(ctx context.Context, community string) error {
	if err := checkCommunity(community); err != nil {
		return err
	}
	if community == "" {
		return s.tx(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, "DELETE FROM setting WHERE name = ?", communitySetting)
			return err
		})
	}
	text, err := s.seal("", community)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO setting VALUES (?1, ?2) ON CONFLICT (name) DO UPDATE SET value = ?2", communitySetting, text)
		return err
	})
}

// SetCommunity gives a device its own SNMP community, or the default one when
// empty. It stays out of the history: nothing there must hold a secret.
func (s *Store) SetCommunity(ctx context.Context, id int64, community string) error {
	if err := checkCommunity(community); err != nil {
		return err
	}
	text := ""
	if community != "" {
		var err error
		if text, err = s.seal(fmt.Sprint(id), community); err != nil {
			return err
		}
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := readDevice(ctx, tx, id); err != nil {
			return err
		}
		if text == "" {
			_, err := tx.ExecContext(ctx, "DELETE FROM snmp_community WHERE device_id = ?", id)
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO snmp_community VALUES (?1, ?2) ON CONFLICT (device_id) DO UPDATE SET value = ?2", id, text)
		return err
	})
}

// communities reads them all: the default one, and those of the devices. lost
// tells that some cannot be read any more.
func (s *Store) communities(ctx context.Context, q interface {
	queryer
	rowsQueryer
}) (common string, own map[int64]string, lost bool, err error) {
	own = map[int64]string{}
	texts := map[int64]string{}
	var text string
	err = q.QueryRowContext(ctx, "SELECT value FROM setting WHERE name = ?", communitySetting).Scan(&text)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", nil, false, err
	}
	if err = each(ctx, q, "SELECT device_id, value FROM snmp_community", func(scan func(...any) error) error {
		var id int64
		var v string
		err := scan(&id, &v)
		texts[id] = v
		return err
	}); err != nil {
		return "", nil, false, err
	}
	if text == "" && len(texts) == 0 {
		return "", own, false, nil
	}
	c, err := s.secretCipher(false)
	if errors.Is(err, errSecret) {
		return "", own, true, nil
	}
	if err != nil {
		return "", nil, false, err
	}
	if text != "" {
		if common, err = unseal(c, "", text); err != nil {
			lost = true
		}
	}
	for id, v := range texts {
		if own[id], err = unseal(c, fmt.Sprint(id), v); err != nil {
			delete(own, id)
			lost = true
		}
	}
	return common, own, lost, nil
}

// SNMPSettings is what the interface may know of the communities.
type SNMPSettings struct {
	// Default tells that there is a default community.
	Default bool `json:"default"`
	// Lost tells that some must be typed again.
	Lost bool `json:"lost"`
}

// Community returns the one to use with a device, empty when there is none.
func (s *Store) Community(ctx context.Context, id int64) (string, error) {
	common, own, _, err := s.communities(ctx, s.read)
	if v := own[id]; v != "" {
		return v, err
	}
	return common, err
}

// Survey is what the SNMP readings need: the active event.
type Survey struct {
	EventID int64
	Targets []SurveyTarget
	// Devices is the whole inventory.
	Devices []Device
	Links   []inventory.Link
}

// SurveyTarget is a device to read by SNMP.
type SurveyTarget struct {
	DeviceID  int64
	Address   netip.Addr
	Community string
}

// Survey reads the devices to ask by SNMP: the switches and the firewalls, and
// any other that was given a community.
func (s *Store) Survey(ctx context.Context) (out Survey, err error) {
	tx, err := s.read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()
	err = tx.QueryRowContext(ctx, "SELECT id FROM event WHERE active = 1").Scan(&out.EventID)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if out.Devices, err = queryDevices(ctx, tx, out.EventID); err != nil {
		return out, err
	}
	if out.Links, err = queryLinks(ctx, tx, out.EventID); err != nil {
		return out, err
	}
	common, own, lost, err := s.communities(ctx, tx)
	if err != nil {
		return out, err
	}
	if lost {
		slog.Warn("some SNMP communities cannot be read: type them again")
	}
	for _, d := range out.Devices {
		if !d.InUse() {
			continue
		}
		t := SurveyTarget{DeviceID: d.ID, Community: own[d.ID]}
		if t.Community == "" && (d.Type == "switch" || d.Type == "firewall") {
			t.Community = common
		}
		if t.Address, err = netip.ParseAddr(d.Deployment.IP); err == nil && t.Community != "" {
			out.Targets = append(out.Targets, t)
		}
	}
	return out, nil
}
