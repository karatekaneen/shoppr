package push_test

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/karatekaneen/shoppr/internal/push"
	"github.com/matryer/is"
)

var b64 = base64.RawURLEncoding

// browser is a fake browser subscription with its private key.
type browser struct {
	key  *ecdh.PrivateKey
	auth []byte
}

func newBrowser(t *testing.T) browser {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	return browser{key: key, auth: auth}
}

func (b browser) subscription(endpoint string) push.Subscription {
	return push.Subscription{
		Endpoint: endpoint,
		P256dh:   b64.EncodeToString(b.key.PublicKey().Bytes()),
		Auth:     b64.EncodeToString(b.auth),
	}
}

func TestEncryptRoundTrip(t *testing.T) {
	is := is.New(t)
	b := newBrowser(t)
	sub := b.subscription("https://fcm.googleapis.com/fcm/send/abc")
	body, err := push.Encrypt(sub, []byte(`{"title":"Hej"}`))
	is.NoErr(err)
	is.Equal(len(body), 16+4+1+65+len(`{"title":"Hej"}`)+1+16) // header, payload, delimiter, tag

	plain, err := push.Decrypt(body, b.key, b.auth)
	is.NoErr(err)
	is.Equal(string(plain), `{"title":"Hej"}`)

	// Another browser cannot read it.
	_, err = push.Decrypt(body, newBrowser(t).key, b.auth)
	is.True(err != nil)
}

func TestKeysSurviveStorage(t *testing.T) {
	is := is.New(t)
	keys, err := push.GenerateKeys()
	is.NoErr(err)
	again, err := push.ParseKeys(keys.String())
	is.NoErr(err)
	is.Equal(again.PublicKey(), keys.PublicKey())
	pub, _ := b64.DecodeString(keys.PublicKey())
	is.Equal(len(pub), 65) // uncompressed P-256 point
}

func TestCheckSubscription(t *testing.T) {
	is := is.New(t)
	b := newBrowser(t)
	for _, endpoint := range []string{
		"https://fcm.googleapis.com/fcm/send/abc",
		"https://web.push.apple.com/QGx",
		"https://updates.push.services.mozilla.com/wpush/v2/x",
		"https://wns2-db5p.notify.windows.com/w/?token=x",
	} {
		is.NoErr(push.CheckSubscription(b.subscription(endpoint), push.KnownService))
	}
	for _, endpoint := range []string{
		"http://fcm.googleapis.com/fcm/send/abc",   // not https
		"https://localhost/push",                   // not a push service
		"https://169.254.169.254/latest/meta-data", // not a push service
		"https://evilpush.apple.com/x",             // only subdomains of push.apple.com
		"https://user@fcm.googleapis.com/x",        // credentials in the URL
		"fcm.googleapis.com/x",
	} {
		is.True(errors.Is(push.CheckSubscription(b.subscription(endpoint), push.KnownService), push.ErrEndpoint))
	}
	bad := b.subscription("https://fcm.googleapis.com/x")
	bad.P256dh = "AAAA"
	is.True(push.CheckSubscription(bad, push.KnownService) != nil)
	bad = b.subscription("https://fcm.googleapis.com/x")
	bad.Auth = "AAAA"
	is.True(push.CheckSubscription(bad, push.KnownService) != nil)
}

func TestSend(t *testing.T) {
	is := is.New(t)
	b := newBrowser(t)
	keys, err := push.GenerateKeys()
	is.NoErr(err)

	var got *http.Request
	var body []byte
	status := http.StatusCreated
	service := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
	}))
	defer service.Close()

	c := push.NewClient(keys, "https://shoppr.example.com")
	c.HTTP = service.Client()
	c.AllowHost = func(host string) bool { return host == "127.0.0.1" }
	sub := b.subscription(service.URL + "/push/abc")

	err = c.Send(t.Context(), sub, push.Message{Payload: []byte("hej"), TTL: time.Hour, Topic: "summary"})
	is.NoErr(err)
	is.Equal(got.Header.Get("Content-Encoding"), "aes128gcm")
	is.Equal(got.Header.Get("TTL"), "3600")
	is.Equal(got.Header.Get("Topic"), "summary")
	plain, err := push.Decrypt(body, b.key, b.auth)
	is.NoErr(err)
	is.Equal(string(plain), "hej")

	// The VAPID token is signed by the server key, for the push service's origin.
	auth := got.Header.Get("Authorization")
	is.True(strings.HasPrefix(auth, "vapid t="))
	token, k, ok := strings.Cut(strings.TrimPrefix(auth, "vapid t="), ", k=")
	is.True(ok)
	is.Equal(k, keys.PublicKey())
	parts := strings.Split(token, ".")
	is.Equal(len(parts), 3)
	var claims struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}
	raw, _ := b64.DecodeString(parts[1])
	is.NoErr(json.Unmarshal(raw, &claims))
	u, _ := url.Parse(service.URL)
	is.Equal(claims.Aud, "https://"+u.Host)
	is.Equal(claims.Sub, "https://shoppr.example.com")
	is.True(claims.Exp > time.Now().Unix())
	pubBytes, _ := b64.DecodeString(k)
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), pubBytes)
	is.NoErr(err)
	sig, _ := b64.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	is.True(ecdsa.Verify(pub, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])))

	// An expired subscription is reported as gone.
	status = http.StatusGone
	is.True(errors.Is(c.Send(t.Context(), sub, push.Message{Payload: []byte("hej")}), push.ErrGone))

	// Hosts outside the allow-list are never contacted.
	got = nil
	c.AllowHost = push.KnownService
	is.True(errors.Is(c.Send(t.Context(), sub, push.Message{Payload: []byte("hej")}), push.ErrEndpoint))
	is.True(got == nil)
}

// TestDecryptRFC8291Example decrypts the example message of RFC 8291,
// appendix A, which shows that the key derivation matches browsers.
func TestDecryptRFC8291Example(t *testing.T) {
	is := is.New(t)
	priv, err := b64.DecodeString("q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94")
	is.NoErr(err)
	ua, err := ecdh.P256().NewPrivateKey(priv)
	is.NoErr(err)
	is.Equal(b64.EncodeToString(ua.PublicKey().Bytes()),
		"BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4")
	auth, _ := b64.DecodeString("BTBZMqHH6r4Tts7J_aSIgg")
	body, err := b64.DecodeString("DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN")
	is.NoErr(err)
	plain, err := push.Decrypt(body, ua, auth)
	is.NoErr(err)
	is.Equal(string(plain), "When I grow up, I want to be a watermelon")
}
