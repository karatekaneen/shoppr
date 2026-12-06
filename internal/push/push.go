// Package push sends Web Push messages: VAPID authentication (RFC 8292) and
// payload encryption with aes128gcm (RFC 8188 and RFC 8291), built on the
// standard library.
package push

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

// ErrGone is returned when the push service no longer knows the
// subscription. The subscription should be deleted.
var ErrGone = errors.New("push subscription is gone")

// ErrEndpoint is returned for an endpoint that is not an https URL on a
// known push service.
var ErrEndpoint = errors.New("push endpoint not allowed")

// b64 is the encoding of keys in the Push API and in VAPID.
var b64 = base64.RawURLEncoding

// Subscription is what the browser's PushManager hands out.
type Subscription struct {
	Endpoint string
	// P256dh is the browser's public key, Auth its authentication secret,
	// both base64url encoded.
	P256dh string
	Auth   string
}

// Keys is the server's VAPID key pair.
type Keys struct {
	private *ecdsa.PrivateKey
	public  []byte
}

// GenerateKeys makes a new VAPID key pair.
func GenerateKeys() (Keys, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Keys{}, err
	}
	return newKeys(priv)
}

// ParseKeys reads a key pair saved with Keys.String.
func ParseKeys(s string) (Keys, error) {
	raw, err := b64.DecodeString(s)
	if err != nil {
		return Keys{}, fmt.Errorf("decode VAPID key: %w", err)
	}
	priv, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return Keys{}, fmt.Errorf("parse VAPID key: %w", err)
	}
	return newKeys(priv)
}

func newKeys(priv *ecdsa.PrivateKey) (Keys, error) {
	pub, err := priv.PublicKey.Bytes()
	if err != nil {
		return Keys{}, err
	}
	return Keys{private: priv, public: pub}, nil
}

// String encodes the private key for storage.
func (k Keys) String() string {
	raw, err := k.private.Bytes()
	if err != nil {
		return ""
	}
	return b64.EncodeToString(raw)
}

// PublicKey is the application server key that the browser subscribes with.
func (k Keys) PublicKey() string { return b64.EncodeToString(k.public) }

// token signs a VAPID JWT for the origin of a push service.
func (k Keys) token(audience, subject string, expires time.Time) (string, error) {
	header := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, err := json.Marshal(map[string]any{"aud": audience, "exp": expires.Unix(), "sub": subject})
	if err != nil {
		return "", err
	}
	unsigned := header + "." + b64.EncodeToString(claims)
	digest := sha256.Sum256([]byte(unsigned))
	r, s, err := ecdsa.Sign(rand.Reader, k.private, digest[:])
	if err != nil {
		return "", err
	}
	// JWS wants the raw r || s, each padded to 32 bytes.
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return unsigned + "." + b64.EncodeToString(sig), nil
}

// KnownService reports whether host belongs to one of the push services
// that browsers use. Only these are contacted, so that a subscription cannot
// make the server send requests to arbitrary hosts.
func KnownService(host string) bool {
	host = strings.ToLower(host)
	switch host {
	case "fcm.googleapis.com", "android.googleapis.com", "updates.push.services.mozilla.com":
		return true
	}
	return strings.HasSuffix(host, ".push.apple.com") || strings.HasSuffix(host, ".notify.windows.com")
}

// CheckEndpoint returns ErrEndpoint unless endpoint is an https URL on a
// host that allow accepts.
func CheckEndpoint(endpoint string, allow func(host string) bool) (*url.URL, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || len(endpoint) > 2000 {
		return nil, ErrEndpoint
	}
	if !allow(u.Hostname()) {
		return nil, ErrEndpoint
	}
	return u, nil
}

// CheckSubscription validates the keys and endpoint of a subscription.
func CheckSubscription(sub Subscription, allow func(host string) bool) error {
	if _, err := CheckEndpoint(sub.Endpoint, allow); err != nil {
		return err
	}
	if _, err := uaKeys(sub); err != nil {
		return err
	}
	return nil
}

type browserKeys struct {
	public *ecdh.PublicKey
	auth   []byte
}

func uaKeys(sub Subscription) (browserKeys, error) {
	raw, err := b64.DecodeString(strings.TrimRight(sub.P256dh, "="))
	if err != nil {
		return browserKeys{}, fmt.Errorf("invalid p256dh key: %w", err)
	}
	pub, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return browserKeys{}, fmt.Errorf("invalid p256dh key: %w", err)
	}
	auth, err := b64.DecodeString(strings.TrimRight(sub.Auth, "="))
	if err != nil || len(auth) != 16 {
		return browserKeys{}, errors.New("invalid auth secret")
	}
	return browserKeys{public: pub, auth: auth}, nil
}

// recordSize is the aes128gcm record size. Payloads are sent in one record.
const recordSize = 4096

// Encrypt encrypts a payload for a subscription with aes128gcm (RFC 8291).
func Encrypt(sub Subscription, payload []byte) ([]byte, error) {
	ua, err := uaKeys(sub)
	if err != nil {
		return nil, err
	}
	// One record holds the payload, a delimiter byte and the 16 byte tag.
	if len(payload)+1+16 > recordSize {
		return nil, errors.New("push payload too large")
	}
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	shared, err := as.ECDH(ua.public)
	if err != nil {
		return nil, err
	}
	asPublic := as.PublicKey().Bytes()
	gcm, nonce, err := contentKey(shared, ua.auth, salt, ua.public.Bytes(), asPublic)
	if err != nil {
		return nil, err
	}

	var out bytes.Buffer
	out.Write(salt)
	binary.Write(&out, binary.BigEndian, uint32(recordSize))
	out.WriteByte(byte(len(asPublic)))
	out.Write(asPublic)
	// 0x02 marks the last record; no padding follows.
	plain := append(append([]byte{}, payload...), 2)
	return gcm.Seal(out.Bytes(), nonce, plain, nil), nil
}

// contentKey derives the AES-GCM key and nonce (RFC 8291, section 3.4).
func contentKey(shared, auth, salt, uaPublic, asPublic []byte) (cipher.AEAD, []byte, error) {
	prkKey, err := hkdf.Extract(sha256.New, shared, auth)
	if err != nil {
		return nil, nil, err
	}
	keyInfo := "WebPush: info\x00" + string(uaPublic) + string(asPublic)
	ikm, err := hkdf.Expand(sha256.New, prkKey, keyInfo, 32)
	if err != nil {
		return nil, nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	return gcm, nonce, err
}

// Decrypt reverses Encrypt with the browser's private key and auth secret.
// Browsers do this themselves; it is here for tests.
func Decrypt(body []byte, ua *ecdh.PrivateKey, auth []byte) ([]byte, error) {
	if len(body) < 21 {
		return nil, errors.New("short body")
	}
	salt, idLen := body[:16], int(body[20])
	if len(body) < 21+idLen {
		return nil, errors.New("short body")
	}
	asPublic, ciphertext := body[21:21+idLen], body[21+idLen:]
	as, err := ecdh.P256().NewPublicKey(asPublic)
	if err != nil {
		return nil, err
	}
	shared, err := ua.ECDH(as)
	if err != nil {
		return nil, err
	}
	gcm, nonce, err := contentKey(shared, auth, salt, ua.PublicKey().Bytes(), asPublic)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, err
	}
	end := bytes.LastIndexByte(plain, 2)
	if end < 0 {
		return nil, errors.New("missing record delimiter")
	}
	return plain[:end], nil
}

// Client sends push messages.
type Client struct {
	Keys Keys
	// Subject is the contact the push services may use: a mailto: or https: URL.
	Subject string
	// HTTP sends the requests. It must not follow redirects.
	HTTP *http.Client
	// AllowHost decides which push services may be contacted. Defaults to KnownService.
	AllowHost func(host string) bool
}

// NewClient returns a client with a timeout that does not follow redirects.
func NewClient(keys Keys, subject string) *Client {
	return &Client{
		Keys:    keys,
		Subject: subject,
		HTTP: &http.Client{
			Timeout: 15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		AllowHost: KnownService,
	}
}

func (c *Client) allow() func(string) bool {
	if c.AllowHost == nil {
		return KnownService
	}
	return c.AllowHost
}

// Message is what is sent to one subscription.
type Message struct {
	Payload []byte
	// TTL is how long the push service keeps the message for an offline device.
	TTL time.Duration
	// Topic replaces an undelivered message with the same topic.
	Topic string
}

// Send encrypts and delivers a message. It returns ErrGone when the
// subscription has expired or been revoked.
func (c *Client) Send(ctx context.Context, sub Subscription, msg Message) error {
	endpoint, err := CheckEndpoint(sub.Endpoint, c.allow())
	if err != nil {
		return err
	}
	body, err := Encrypt(sub, msg.Payload)
	if err != nil {
		return err
	}
	jwt, err := c.Keys.token(endpoint.Scheme+"://"+endpoint.Host, c.Subject, time.Now().Add(12*time.Hour))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "vapid t="+jwt+", k="+c.Keys.PublicKey())
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", strconv.Itoa(int(msg.TTL.Seconds())))
	req.Header.Set("Urgency", "normal")
	if msg.Topic != "" {
		req.Header.Set("Topic", msg.Topic)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("send push: %w", err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return ErrGone
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return fmt.Errorf("send push: push service answered %s", resp.Status)
	}
	return nil
}
