package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAssets holds the manifest and the icon files, which Safari's Add to Dock
// reads, to what it needs: their types, their bytes, the Host check, and the
// page's two links.
func TestAssets(t *testing.T) {
	f := newFixture(t)
	types := map[string]string{"/manifest.webmanifest": "application/manifest+json", "/icon.svg": "image/svg+xml", "/icon-512.png": "image/png"}
	for _, path := range assetPaths {
		body, contentType, ok := Asset(path)
		if !ok || contentType != types[path] {
			t.Fatalf("Asset(%q): %q, %v, want %q", path, contentType, ok, types[path])
		}
		w := f.do(t, "GET", path, "")
		if w.Code != 200 || w.Header().Get("Content-Type") != contentType || !bytes.Equal(w.Body.Bytes(), body) {
			t.Errorf("GET %s: %d %q, and the body is the embedded one: %v", path, w.Code, w.Header().Get("Content-Type"), bytes.Equal(w.Body.Bytes(), body))
		}
		for h, want := range map[string]string{"X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer", "Cache-Control": "no-store"} {
			if got := w.Header().Get(h); got != want {
				t.Errorf("GET %s: %s is %q, want %q", path, h, got, want)
			}
		}
		bad := f.do(t, "GET", path, "", func(r *http.Request) { r.Host = "evil.example:4747" })
		if bad.Code != 403 {
			t.Errorf("GET %s with a wrong Host: %d, want 403", path, bad.Code)
		}
	}
	if len(assetPaths) != len(types) {
		t.Errorf("%d asset paths, want %d", len(assetPaths), len(types))
	}
	if _, _, ok := Asset("/favicon.ico"); ok {
		t.Error("Asset(/favicon.ico) is ok")
	}

	var m struct {
		Name      string `json:"name"`
		ShortName string `json:"short_name"`
		ID        string `json:"id"`
		StartURL  string `json:"start_url"`
		Scope     string `json:"scope"`
		Display   string `json:"display"`
		Icons     []struct {
			Src     string `json:"src"`
			Type    string `json:"type"`
			Sizes   string `json:"sizes"`
			Purpose string `json:"purpose"`
		} `json:"icons"`
	}
	if err := json.Unmarshal(f.do(t, "GET", "/manifest.webmanifest", "").Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m.Name != "Kiln" || m.ShortName != "Kiln" || m.ID != "/" || m.StartURL != "/" || m.Scope != "/" || m.Display != "standalone" || len(m.Icons) != 2 {
		t.Errorf("the manifest: %+v", m)
	}
	for _, icon := range m.Icons {
		w := f.do(t, "GET", icon.Src, "")
		if icon.Purpose != "" || w.Code != 200 || w.Header().Get("Content-Type") != icon.Type {
			t.Errorf("the manifest's icon %+v: %d %q", icon, w.Code, w.Header().Get("Content-Type"))
		}
	}

	sum := sha256.Sum256(iconSVG)
	if got := hex.EncodeToString(sum[:]); got != "d536abcd1be954c69530e52e8a62451f23defaf65c3054e656f0752da710cf8b" {
		t.Errorf("icon.svg's SHA-256 is %s", got)
	}
	// The PNG was rendered from icon.svg by Chromium (playwright-core, a 512×512
	// page, omitBackground), the card's fallback to resvg's file.
	sum = sha256.Sum256(iconPNG)
	if got := hex.EncodeToString(sum[:]); got != "772425ae0619c2ed35fe1db921862a4d3a9d01afbe958c5f76cb2d17a2d3eeee" {
		t.Errorf("icon-512.png's SHA-256 is %s", got)
	}
	img, err := png.Decode(bytes.NewReader(iconPNG))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 512 || b.Dy() != 512 {
		t.Errorf("icon-512.png is %dx%d", b.Dx(), b.Dy())
	}

	index := f.do(t, "GET", "/", "").Body.String()
	for _, want := range []string{`<link rel="manifest" href="/manifest.webmanifest">`, `<link rel="icon" href="/icon.svg" type="image/svg+xml">`} {
		if !strings.Contains(index, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	if strings.Contains(index, "apple-touch-icon") {
		t.Error("the page has an apple-touch-icon, with which Safari ignores the manifest's icons")
	}

	// With --page only the page is read from the file.
	file := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(file, []byte("<title>One</title><style>p{}</style><script>let a</script>"), 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := Handler(f.store, Info{Page: file}, f.act, addr)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://"+addr+"/icon.svg", nil))
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), iconSVG) {
		t.Errorf("GET /icon.svg with --page: %d, and the body is the embedded one: %v", w.Code, bytes.Equal(w.Body.Bytes(), iconSVG))
	}
}
