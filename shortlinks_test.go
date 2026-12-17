package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestShortCodeAndPath(t *testing.T) {
	for i := 0; i < 50; i++ {
		c, err := newShortCode()
		if err != nil || !validShortCode(c) {
			t.Fatalf("newShortCode = %q, %v", c, err)
		}
	}
	for _, c := range []string{"", "abc", "Ab3xK9q8", "Ab3-K9q", "Ab3xK9é"} {
		if validShortCode(c) {
			t.Errorf("validShortCode(%q) = true", c)
		}
	}
	tl := &Tally{Slug: "club"}
	for path, want := range map[string]bool{
		"/t/club": true, "/t/club/penghargaan/x?season=y": true, "/t/club?season=y": true,
		"/t/clubs/polls/x": false, "/t/other": false, "https://example.com/t/club": false, "//example.com": false,
	} {
		if got := inTally(tl, path); got != want {
			t.Errorf("inTally(%q) = %v", path, got)
		}
	}
}

func TestShortLinks(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	app := &App{store: s, tmpl: buildTemplates(), guard: newSubmitGuard(time.Hour)}
	owner, _ := s.CreateUser(ctx, "owner", "x")
	tl, err := s.CreateTally(ctx, owner.ID, Tally{Slug: "club", Name: "Badminton Sampai Pingsan", Visibility: VisibilityLink}, Leaderboard{Template: "badminton_doubles"})
	if err != nil {
		t.Fatal(err)
	}
	start := today().AddDate(0, 0, -20)
	period, err := s.CreatePeriod(ctx, owner.ID, Period{TallyID: tl.ID, LeaderboardID: defaultBoard(t, s, tl.ID), Name: "Musim 1", StartsOn: start, EndsOn: start.AddDate(0, 3, 0), Scoring: DefaultContinuous})
	if err != nil {
		t.Fatal(err)
	}

	// The store: one code per page, only pages of the tally.
	a1, created, err := s.ShortLink(ctx, tl, owner.ID, "/t/club/polls/x")
	if err != nil || !created {
		t.Fatalf("first link: %q %v %v", a1, created, err)
	}
	if a2, created, _ := s.ShortLink(ctx, tl, "", "/t/club/polls/x"); a2 != a1 || created {
		t.Errorf("same page should reuse %q, got %q (created %v)", a1, a2, created)
	}
	if b, _, _ := s.ShortLink(ctx, tl, owner.ID, "/t/club/polls/y"); b == a1 || b == "" {
		t.Errorf("another page should get its own code, got %q", b)
	}
	if _, _, err := s.ShortLink(ctx, tl, owner.ID, "https://example.com/"); err == nil {
		t.Errorf("a link outside the tally should be refused")
	}

	do := func(h http.HandlerFunc, user *User, target string, path map[string]string, form url.Values) *httptest.ResponseRecorder {
		method, body := "GET", strings.NewReader("")
		if form != nil {
			method, body = "POST", strings.NewReader(form.Encode())
		}
		r := httptest.NewRequest(method, target, body)
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		r.SetPathValue("slug", "club")
		for k, v := range path {
			r.SetPathValue(k, v)
		}
		if user != nil {
			r = r.WithContext(context.WithValue(r.Context(), userCtxKey, user))
		}
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	short := regexp.MustCompile(`value="http://example\.com/s/([0-9A-Za-z]{7})"`)
	follow := func(code string) string {
		t.Helper()
		w := do(app.handleShortLink, nil, "/s/"+code, map[string]string{"code": code}, nil)
		if w.Code != http.StatusFound {
			t.Fatalf("/s/%s: %d", code, w.Code)
		}
		return w.Header().Get("Location")
	}

	// The board's share card.
	m := short.FindStringSubmatch(do(app.handleTally, owner, "/t/club", nil, nil).Body.String())
	if m == nil {
		t.Fatalf("the board's share card should show a short link")
	}
	if loc := follow(m[1]); loc != "/t/club" {
		t.Errorf("board link leads to %q", loc)
	}

	// The award page's share card, for this season.
	w := do(app.handleCreateSeasonAward, owner, "/t/club/penghargaan", nil, url.Values{"name": {"Paling banyak menang"}, "scope": {"season"}, "metric": {"wins"}, "dir": {"most"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("create award: %d", w.Code)
	}
	aid := strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/t/club/penghargaan/")
	page := do(app.handleSeasonAward, owner, "/t/club/penghargaan/"+aid+"?season="+period.ID, map[string]string{"aid": aid}, nil).Body.String()
	if m = short.FindStringSubmatch(page); m == nil {
		t.Fatalf("the award page should have a share card with a short link")
	}
	if loc := follow(m[1]); loc != "/t/club/penghargaan/"+aid+"?season="+period.ID {
		t.Errorf("award link leads to %q", loc)
	}

	// Viewers see no share card and make no links.
	var before, after int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM short_links`).Scan(&before)
	if p := do(app.handleSeasonAward, nil, "/t/club/penghargaan/"+aid+"?season="+period.ID, map[string]string{"aid": aid}, nil).Body.String(); strings.Contains(p, "/s/") {
		t.Errorf("a viewer shouldn't see a short link")
	}
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM short_links`).Scan(&after)
	if after != before {
		t.Errorf("a viewer made %d links", after-before)
	}

	for _, code := range []string{"zzzzzzz", "nope", "Ab3-K9q"} {
		if w := do(app.handleShortLink, nil, "/s/"+code, map[string]string{"code": code}, nil); w.Code != http.StatusNotFound {
			t.Errorf("/s/%s: %d, want 404", code, w.Code)
		}
	}
}
