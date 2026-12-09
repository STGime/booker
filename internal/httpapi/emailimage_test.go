package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/store"
)

func pngOf(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func put(t *testing.T, url, token string, body []byte) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("PUT", url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/octet-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestEmailImage(t *testing.T) {
	svc := booking.New(store.NewMemory())
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AdminToken: "secret"}))
	defer ts.Close()
	up := ts.URL + "/v1/admin/venues/schwarzlicht-insel/email-image"

	// only the venue's admins
	if code, _ := put(t, up, "", pngOf(10, 10)); code != 401 && code != 403 {
		t.Fatalf("without sign-in: %d", code)
	}
	// not an image, too large
	if code, _ := put(t, up, "secret", []byte("<svg onload=alert(1)>")); code != 400 {
		t.Fatalf("svg: %d", code)
	}
	if code, _ := put(t, up, "secret", append(pngOf(10, 10), make([]byte, httpapi.MaxEmailImageBytes)...)); code != 413 {
		t.Fatalf("too large: %d", code)
	}
	if code, _ := put(t, up, "secret", pngOf(5000, 10)); code != 400 {
		t.Fatalf("too wide: %d", code)
	}

	code, out := put(t, up, "secret", pngOf(320, 80))
	if code != 200 || out["width"] != 320.0 || out["height"] != 80.0 {
		t.Fatalf("upload: %d %v", code, out)
	}
	name, _ := out["image"].(string)
	if len(name) != 68 || name[64:] != ".png" {
		t.Fatalf("name %q", name)
	}

	// served publicly (email clients load it), cached for good
	res, err := http.Get(ts.URL + "/v1/venues/schwarzlicht-insel/email-image/" + name)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	got, _, derr := image.DecodeConfig(bytes.NewReader(body))
	if res.StatusCode != 200 || derr != nil || got.Width != 320 || got.Height != 80 || res.Header.Get("Content-Type") != "image/png" ||
		res.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("serve: %d %v", res.StatusCode, res.Header)
	}
	for _, bad := range []string{"other-venue/email-image/" + name, "x%2F..%2F..%2Fschwarzlicht-insel/email-image/" + name, "schwarzlicht-insel/email-image/../x.png", "schwarzlicht-insel/email-image/" + name[:60] + ".png"} {
		res, _ := http.Get(ts.URL + "/v1/venues/" + bad)
		if res.StatusCode != 404 {
			t.Fatalf("%s: %d", bad, res.StatusCode)
		}
		res.Body.Close()
	}
}

func TestEmailImageUploadLimits(t *testing.T) {
	svc := booking.New(store.NewMemory())
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AdminToken: "secret"}))
	defer ts.Close()
	up := ts.URL + "/v1/admin/venues/schwarzlicht-insel/email-image"
	n := 0
	for i := 1; i <= 25; i++ {
		code, _ := put(t, up, "secret", pngOf(i, 10))
		if code == 429 {
			break
		}
		if code != 200 {
			t.Fatalf("upload %d: %d", i, code)
		}
		n++
	}
	if n != httpapi.EmailImagesPerHour {
		t.Fatalf("uploads before the brake: %d", n)
	}
}

func TestEmailImageIsShrunk(t *testing.T) {
	svc := booking.New(store.NewMemory())
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AdminToken: "secret"}))
	defer ts.Close()
	up := ts.URL + "/v1/admin/venues/schwarzlicht-insel/email-image"
	for _, c := range []struct {
		use          string
		w, h         int
		wantW, wantH float64
	}{
		{"logo", 1536, 2752, 89, 160},    // twice the 80 px it is shown at
		{"logo", 2000, 400, 480, 96},     // and at most 480 wide
		{"banner", 3000, 900, 1120, 336}, // twice the 560 px email width
		{"banner", 600, 200, 600, 200},   // never enlarged
		{"", 3000, 900, 1120, 336},       // no use given: like a banner
	} {
		code, out := put(t, up+"?for="+c.use, "secret", pngOf(c.w, c.h))
		if code != 200 || out["width"] != c.wantW || out["height"] != c.wantH {
			t.Errorf("%s %dx%d: %d %v", c.use, c.w, c.h, code, out)
			continue
		}
		// what is stored is the smaller image
		res, _ := http.Get(ts.URL + "/v1/venues/schwarzlicht-insel/email-image/" + out["image"].(string))
		cfg, _, err := image.DecodeConfig(res.Body)
		res.Body.Close()
		if err != nil || float64(cfg.Width) != c.wantW || float64(cfg.Height) != c.wantH {
			t.Errorf("%s stored %dx%d %v", c.use, cfg.Width, cfg.Height, err)
		}
	}
}
