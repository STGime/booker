package webpush

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// the browser's side of RFC 8291, written from the spec independently of
// Encrypt: derive the keys from the receiver's private key and decrypt
func decrypt(t *testing.T, ua *ecdh.PrivateKey, auth, body []byte) []byte {
	t.Helper()
	salt, rs, idlen := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	if rs != recordSize || idlen != 65 {
		t.Fatalf("header rs=%d idlen=%d", rs, idlen)
	}
	asPub := body[21 : 21+idlen]
	ct := body[21+idlen:]
	pub, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := ua.ECDH(pub)
	ikm, _ := hkdf.Key(sha256.New, secret, auth, "WebPush: info\x00"+string(ua.PublicKey().Bytes())+string(asPub), 32)
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	pt, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if pt[len(pt)-1] != 0x02 {
		t.Fatalf("padding delimiter %x", pt[len(pt)-1])
	}
	return pt[:len(pt)-1]
}

func browser(t *testing.T) (*ecdh.PrivateKey, []byte, Subscription) {
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	return ua, auth, Subscription{Endpoint: "https://fcm.googleapis.com/fcm/send/abc", P256dh: b64.EncodeToString(ua.PublicKey().Bytes()), Auth: b64.EncodeToString(auth)}
}

func TestEncryptRoundTrip(t *testing.T) {
	ua, auth, sub := browser(t)
	msg := []byte(`{"title":"Neue Buchung","body":"Sa., 12.12. 16:00 · 9 Personen"}`)
	body, err := Encrypt(sub, msg)
	if err != nil {
		t.Fatal(err)
	}
	if got := decrypt(t, ua, auth, body); string(got) != string(msg) {
		t.Fatalf("got %q", got)
	}
	// padded base64 from some browsers works too
	sub.Auth += "=="
	if _, err := Encrypt(sub, msg); err != nil {
		t.Fatal(err)
	}
	if _, err := Encrypt(sub, make([]byte, MaxPayload+1)); err == nil {
		t.Fatal("payload too long accepted")
	}
	if _, err := Encrypt(Subscription{P256dh: "x", Auth: sub.Auth}, msg); err == nil {
		t.Fatal("bad key accepted")
	}
}

func TestVAPID(t *testing.T) {
	k, _ := NewKeys()
	// keys survive storing
	k2, err := KeysFrom(k.Private())
	if err != nil || k2.PublicKey() != k.PublicKey() {
		t.Fatalf("restore: %v", err)
	}
	now := time.Unix(1_800_000_000, 0)
	h, err := k2.VAPID("https://fcm.googleapis.com/fcm/send/abc", "mailto:support@example.com", now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "vapid t=") || !strings.HasSuffix(h, ", k="+k.PublicKey()) {
		t.Fatalf("header %q", h)
	}
	jwt := strings.TrimSuffix(strings.TrimPrefix(h, "vapid t="), ", k="+k.PublicKey())
	parts := strings.Split(jwt, ".")
	claimsRaw, _ := b64.DecodeString(parts[1])
	var c struct {
		Aud string
		Exp int64
		Sub string
	}
	_ = json.Unmarshal(claimsRaw, &c)
	if c.Aud != "https://fcm.googleapis.com" || c.Exp != now.Add(12*time.Hour).Unix() || c.Sub != "mailto:support@example.com" {
		t.Fatalf("claims %+v", c)
	}
	sig, _ := b64.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	pub := &ecdsa.PublicKey{Curve: k.priv.Curve, X: k.priv.X, Y: k.priv.Y}
	if len(sig) != 64 || !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("signature does not verify")
	}
}

func TestAllowedEndpoint(t *testing.T) {
	for _, u := range []string{"https://fcm.googleapis.com/fcm/send/x", "https://updates.push.services.mozilla.com/wpush/v2/x",
		"https://web.push.apple.com/QG", "https://wns2-par02p.notify.windows.com/w/?token=x"} {
		if !AllowedEndpoint(u) {
			t.Errorf("%s refused", u)
		}
	}
	for _, u := range []string{"http://fcm.googleapis.com/x", "https://evil.example/fcm.googleapis.com", "https://fcm.googleapis.com.evil.example/x",
		"https://localhost/x", "https://fcm.googleap\u0130s.com/x", "https://fcm.googleapi\u017fs.com/x", "https://updates.push.services.mozilla.com\u3002x/", "https://169.254.169.254/x", "https://user@fcm.googleapis.com/x", "https://fcm.googleapis.com:8443/x", "notaurl"} {
		if AllowedEndpoint(u) {
			t.Errorf("%s allowed", u)
		}
	}
}

func TestSend(t *testing.T) {
	ua, auth, sub := browser(t)
	var got []byte
	var hdr http.Header
	status := 201
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr = r.Header
		buf := make([]byte, 8192)
		n, _ := r.Body.Read(buf)
		got = buf[:n]
		w.WriteHeader(status)
	}))
	defer srv.Close()
	k, _ := NewKeys()
	s := &Sender{Keys: k, Subject: "mailto:x@example.com", Client: srv.Client()}
	sub.Endpoint = srv.URL + "/push/abc"
	if err := s.Send(context.Background(), sub, []byte("hi"), time.Hour); err == nil {
		t.Fatal("test server is not a push service: refused")
	}
	if err := s.send(context.Background(), sub, []byte("hi"), time.Hour); err != nil {
		t.Fatal(err)
	}
	if hdr.Get("Content-Encoding") != "aes128gcm" || hdr.Get("TTL") != "3600" || !strings.HasPrefix(hdr.Get("Authorization"), "vapid t=") {
		t.Fatalf("headers %v", hdr)
	}
	if string(decrypt(t, ua, auth, got)) != "hi" {
		t.Fatal("payload")
	}
	status = 410
	if err := s.send(context.Background(), sub, []byte("hi"), time.Hour); err != ErrGone {
		t.Fatalf("gone: %v", err)
	}
}

// RFC 8291 section 5 / appendix A: with the RFC's keys and salt, the
// message body must come out exactly as published
func TestRFC8291Vector(t *testing.T) {
	d := func(s string) []byte { b, _ := b64.DecodeString(s); return b }
	as, err := ecdh.P256().NewPrivateKey(d("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	if b64.EncodeToString(as.PublicKey().Bytes()) != "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8" {
		t.Fatal("as_public")
	}
	sub := Subscription{P256dh: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", Auth: "BTBZMqHH6r4Tts7J_aSIgg"}
	got, err := encrypt(sub, d("V2hlbiBJIGdyb3cgdXAsIEkgd2FudCB0byBiZSBhIHdhdGVybWVsb24"), as, d("DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27ml" +
		"mlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPT" +
		"pK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Fatalf("body\n got %s\nwant %s", b64.EncodeToString(got), want)
	}
	// and the browser side decrypts it with the RFC's private key
	ua, _ := ecdh.P256().NewPrivateKey(d("q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"))
	if string(decrypt(t, ua, d("BTBZMqHH6r4Tts7J_aSIgg"), got)) != "When I grow up, I want to be a watermelon" {
		t.Fatal("plaintext")
	}
}
