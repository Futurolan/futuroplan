package alerts

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Web Push: the content is encrypted for the browser (RFC 8291), and signed so
// that the push services know who sends it (VAPID, RFC 8292).

var b64 = base64.RawURLEncoding

// Subscription is a browser that accepts notifications.
type Subscription struct {
	Endpoint string
	Key      []byte // public key of the browser
	Auth     []byte
}

// pushHosts are the services of the browsers: Chrome and the others based on
// it, Firefox, Safari, Edge. The address comes from the browser: without this
// list, anyone signed in could make the server call any address.
var pushHosts = []string{".googleapis.com", ".google.com", ".push.services.mozilla.com", ".push.apple.com", ".notify.windows.com"}

// Check refuses what no browser would give.
func (s Subscription) Check() error {
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || len(s.Endpoint) > 2000 {
		return errors.New("invalid address")
	}
	known := false
	for _, h := range pushHosts {
		known = known || strings.HasSuffix(u.Hostname(), h)
	}
	if !known {
		return fmt.Errorf("unknown push service %q", u.Hostname())
	}
	if _, err := ecdh.P256().NewPublicKey(s.Key); err != nil {
		return err
	}
	if len(s.Auth) != 16 {
		return errors.New("invalid secret")
	}
	return nil
}

// recordSize is the only one that every push service accepts.
const recordSize = 4096

// encrypt returns the body of the request.
func encrypt(plain []byte, s Subscription, private *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	// One byte ends the content, 16 authenticate it.
	if len(plain) > recordSize-86-17 {
		return nil, errors.New("message too long")
	}
	browser, err := ecdh.P256().NewPublicKey(s.Key)
	if err != nil {
		return nil, err
	}
	shared, err := private.ECDH(browser)
	if err != nil {
		return nil, err
	}
	public := private.PublicKey().Bytes()
	ikm, err := hkdf.Key(sha256.New, shared, s.Auth, "WebPush: info\x00"+string(s.Key)+string(public), 32)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := append([]byte{}, salt...)
	out = binary.BigEndian.AppendUint32(out, recordSize)
	out = append(out, byte(len(public))) // #nosec G115 -- always 65
	out = append(out, public...)
	return gcm.Seal(out, nonce, append(bytes.Clone(plain), 2), nil), nil
}

// Sender signs and sends the notifications.
type Sender struct {
	key    *ecdsa.PrivateKey
	public string
	// contact is an address where the push services find who sends.
	contact string
	client  http.Client
	now     func() time.Time
}

// NewKey creates the identity of a server. Changing it ends every subscription.
func NewKey() ([]byte, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return x509.MarshalPKCS8PrivateKey(k)
}

// NewSender uses a key made by NewKey.
func NewSender(key []byte, contact string) (*Sender, error) {
	parsed, err := x509.ParsePKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	k, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("unexpected kind of key")
	}
	public, err := k.PublicKey.ECDH()
	if err != nil {
		return nil, err
	}
	s := &Sender{key: k, public: b64.EncodeToString(public.Bytes()), contact: contact, now: time.Now}
	s.client.Timeout = 15 * time.Second
	s.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return s, nil
}

// PublicKey is what a browser needs to subscribe.
func (s *Sender) PublicKey() string { return s.public }

func (s *Sender) authorization(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": s.now().Add(12 * time.Hour).Unix(), "sub": s.contact})
	if err != nil {
		return "", err
	}
	text := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(text))
	r, v, err := ecdsa.Sign(rand.Reader, s.key, sum[:])
	if err != nil {
		return "", err
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	v.FillBytes(signature[32:])
	return "vapid t=" + text + "." + b64.EncodeToString(signature) + ", k=" + s.public, nil
}

// ErrGone means that the browser no longer accepts notifications.
var ErrGone = errors.New("subscription ended")

// lifetime is how long a push service keeps a message for a phone that is off.
const lifetime = time.Hour

// Send delivers a message to one browser. A message not delivered yet is
// replaced by the next one with the same tag.
func (s *Sender) Send(ctx context.Context, to Subscription, m Message) error {
	plain, err := json.Marshal(m)
	if err != nil {
		return err
	}
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt) // never fails
	body, err := encrypt(plain, to, private, salt)
	if err != nil {
		return err
	}
	auth, err := s.authorization(to.Endpoint)
	if err != nil {
		return err
	}
	topic := sha256.Sum256([]byte(m.Tag)) // 32 characters at most, of the base64 alphabet
	for attempt := 0; ; attempt++ {
		again, err := s.post(ctx, to.Endpoint, body, map[string]string{
			"Authorization": auth, "Content-Encoding": "aes128gcm", "Content-Type": "application/octet-stream",
			"TTL": strconv.Itoa(int(lifetime.Seconds())), "Topic": b64.EncodeToString(topic[:18]), "Urgency": urgency(m),
		})
		if err == nil || !again || attempt == 2 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second << attempt):
		}
	}
}

func urgency(m Message) string {
	if m.urgent {
		return "high"
	}
	return "normal"
}

func (s *Sender) post(ctx context.Context, endpoint string, body []byte, header map[string]string) (again bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := s.client.Do(req) // #nosec G704 -- limited to the push services, see Check
	if err != nil {
		return true, err
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode < 300:
		return false, nil
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return false, ErrGone
	}
	reason, _ := io.ReadAll(io.LimitReader(res.Body, 300))
	return res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500, fmt.Errorf("push service: %s %s", res.Status, reason)
}
