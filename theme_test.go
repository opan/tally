package main

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// style.css repeats the light palette: once for the device setting, once for
// a theme picked in the header. The two must not drift apart.
func TestLightPaletteBlocksMatch(t *testing.T) {
	css, err := staticEmbed.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	block := func(re string) string {
		m := regexp.MustCompile(`(?s)` + re + `\s*\{(.*?)\}`).FindSubmatch(css)
		if m == nil {
			t.Fatalf("no block for %s", re)
		}
		return strings.Join(strings.Fields(string(m[1])), " ")
	}
	device := block(`:root:not\(\[data-theme=dark\]\)`)
	picked := block(`:root\[data-theme=light\]`)
	if device != picked {
		t.Fatalf("light palettes differ:\ndevice: %s\npicked: %s", device, picked)
	}
	// Every colour the dark :root sets has a light value too.
	root := block(`(?m)^:root`)
	for _, m := range regexp.MustCompile(`(--[a-z0-9-]+):`).FindAllStringSubmatch(root, -1) {
		if m[1] != "--radius" && !strings.Contains(picked, m[1]+":") {
			t.Errorf("%s has no light value", m[1])
		}
	}
}

func TestSetTheme(t *testing.T) {
	app := &App{}
	set := func(mode, next string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/theme/"+mode+"?next="+next, nil)
		r.SetPathValue("mode", mode)
		w := httptest.NewRecorder()
		app.handleSetTheme(w, r)
		return w
	}
	cookie := func(w *httptest.ResponseRecorder) *http.Cookie {
		for _, c := range w.Result().Cookies() {
			if c.Name == themeCookie {
				return c
			}
		}
		t.Fatal("no theme cookie set")
		return nil
	}
	w := set("light", "/t/x?board=b")
	if c := cookie(w); c.Value != "light" || c.MaxAge <= 0 {
		t.Fatalf("light: cookie %q max-age %d", c.Value, c.MaxAge)
	}
	if loc := w.Header().Get("Location"); loc != "/t/x?board=b" {
		t.Fatalf("redirect to %q", loc)
	}
	if c := cookie(set("auto", "/")); c.MaxAge >= 0 {
		t.Fatalf("auto should delete the cookie, max-age %d", c.MaxAge)
	}
	if c := cookie(set("purple", "//evil.com")); c.MaxAge >= 0 {
		t.Fatal("an unknown theme should fall back to the device setting")
	}
	if loc := set("dark", "//evil.com").Header().Get("Location"); loc != "/" {
		t.Fatalf("off-site next followed: %q", loc)
	}
}

func TestThemeOnPage(t *testing.T) {
	app := &App{tmpl: buildTemplates()}
	page := func(cookie string) string {
		r := httptest.NewRequest("GET", "/panduan", nil)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: themeCookie, Value: cookie})
		}
		w := httptest.NewRecorder()
		app.render(w, r, "landing", nil)
		return w.Body.String()
	}
	if body := page(""); strings.Contains(body, "data-theme=") || !strings.Contains(body, `media="(prefers-color-scheme: light)"`) {
		t.Fatal("no cookie: the page should follow the device")
	}
	if body := page("dark"); !strings.Contains(body, `<html lang="id" data-theme="dark">`) {
		t.Fatal("dark cookie: want data-theme=dark")
	}
	// One toggle: both targets are in the page and CSS shows the one that
	// switches away from the look in use.
	body := page("")
	for _, want := range []string{`class="to-light" href="/theme/light?next=%2fpanduan"`, `class="to-dark" href="/theme/dark?next=%2fpanduan"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("toggle link missing: %s", want)
		}
	}
	if body := page("neon"); strings.Contains(body, "data-theme=") {
		t.Fatal("an unknown cookie value should be ignored")
	}
}
