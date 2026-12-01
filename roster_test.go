package main

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// RFC-006 PR 2: the member list sheet, read without a database.
func TestParseRosterSheet(t *testing.T) {
	levels := []string{"A+", "A", "B"}
	g := &sheetGrid{Cells: map[[2]int]string{}}
	set := func(row int, vals ...string) {
		for c, v := range vals {
			if v != "" {
				g.Cells[[2]int{row, c + 1}] = v
				g.Rows, g.Cols = max(g.Rows, row), max(g.Cols, c+1)
			}
		}
	}
	set(1, "Daftar anggota Badminton Sampai Pingsan")
	set(2, "No", "Nama Pemain", "L/P", "Level", "Status", "No. HP")
	set(3, "1", "  Jacque   Oui ", "L", "a+", "Anggota", "0812")
	set(4, "2", "Prabski", "Perempuan", "", "tamu")
	set(5, "3", "Bahlul", "", "Z", "")                    // unknown level
	set(6, "4", "Mas Gembul", "X", "", "")                // unknown gender
	set(7, "5", "Tante Smash", "", "", "VIP")             // unknown status
	set(8, "6", "jacque oui", "", "B", "")                // duplicate of row 3
	set(9, "7", "", "", "B", "")                          // a value but no name
	set(10, "8")                                          // only the number: ignored
	set(11, "9", strings.Repeat("x", maxPlayerNameLen+1)) // name too long
	set(12, "10", "Si Lob", "male", "", "Member")

	p := parseRosterSheet(g, levels)
	if p.Err != "" {
		t.Fatalf("err %s", p.Err)
	}
	if got := strings.Join(p.Columns, ","); got != "name,level,gender,status" {
		t.Errorf("columns: %s", got)
	}
	want := []RosterRow{
		{Name: "Jacque Oui", Profile: Profile{Level: "A+", Gender: GenderMale, Membership: Member}},
		{Name: "Prabski", Profile: Profile{Gender: GenderFemale, Membership: Guest}},
		{Name: "Si Lob", Profile: Profile{Gender: GenderMale, Membership: Member}},
	}
	if len(p.Rows) != len(want) {
		t.Fatalf("rows: %+v", p.Rows)
	}
	for i := range want {
		if p.Rows[i] != want[i] {
			t.Errorf("row %d: %+v, want %+v", i, p.Rows[i], want[i])
		}
	}
	var skips []string
	for _, s := range p.Skipped {
		skips = append(skips, s.Key)
	}
	if got := strings.Join(skips, ","); got != "level,gender,status,duplicate,no_name,name_long" {
		t.Errorf("skipped: %s", got)
	}
	if p.Skipped[3].Row != 8 || p.Skipped[3].Args[0] != 3 {
		t.Errorf("duplicate should point at row 3: %+v", p.Skipped[3])
	}

	// No levels set up: a level is skipped with its own reason.
	if p := parseRosterSheet(g, nil); p.Skipped[0].Key != "no_levels" {
		t.Errorf("without levels: %+v", p.Skipped[0])
	}
	// English headers work too, and no name column is an error.
	en := &sheetGrid{Cells: map[[2]int]string{{1, 1}: "Name", {1, 2}: "Gender", {2, 1}: "Bahlul", {2, 2}: "F"}, Rows: 2, Cols: 2}
	if p := parseRosterSheet(en, levels); len(p.Rows) != 1 || p.Rows[0].Gender != GenderFemale {
		t.Errorf("english header: %+v", p)
	}
	none := &sheetGrid{Cells: map[[2]int]string{{1, 1}: "Siapa", {2, 1}: "Bahlul"}, Rows: 2, Cols: 1}
	if p := parseRosterSheet(none, levels); p.Err != "no_name" {
		t.Errorf("no name column: %+v", p)
	}
	empty := &sheetGrid{Cells: map[[2]int]string{{1, 1}: "Nama"}, Rows: 1, Cols: 1}
	if p := parseRosterSheet(empty, levels); p.Err != "no_rows" {
		t.Errorf("header only: %+v", p)
	}

	if !checkRosterRows(want) {
		t.Errorf("checkRosterRows rejects good rows")
	}
	for _, bad := range [][]RosterRow{
		nil,
		{{Name: " Bahlul"}},
		{{Name: "Bahlul"}, {Name: "bahlul"}},
		{{Name: "Bahlul", Profile: Profile{Gender: "x"}}},
		{{Name: "Bahlul", Profile: Profile{Membership: "vip"}}},
	} {
		if checkRosterRows(bad) {
			t.Errorf("checkRosterRows accepts %+v", bad)
		}
	}
}

// RFC-006 PR 2 on Pemain: search and filters, the bulk bar, and the member
// list import, for admins only.
func TestPlayerFindBulkImport(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	app := &App{store: s, tmpl: buildTemplates()}
	owner, _ := s.CreateUser(ctx, "owner", "x")
	member, _ := s.CreateUser(ctx, "member", "x")
	tl, _ := s.CreateTally(ctx, owner.ID, Tally{Slug: "club", Name: "Club", Visibility: VisibilityLink}, Leaderboard{Template: "badminton_doubles"})
	other, _ := s.CreateTally(ctx, owner.ID, Tally{Slug: "other", Name: "Other", Visibility: VisibilityLink}, Leaderboard{Template: "badminton_doubles"})
	s.AddParticipantsAs(ctx, tl.ID, owner.ID, []string{"Jacque Oui", "Prabski"}, Member)
	s.AddParticipantsAs(ctx, tl.ID, owner.ID, []string{"Bahlul", "Mas Gembul"}, Guest)
	s.AddParticipantsAs(ctx, tl.ID, owner.ID, []string{"Tante Smash"}, "")
	s.AddParticipantsAs(ctx, other.ID, owner.ID, []string{"Orang Lain"}, "")
	if err := s.UseDefaultLevels(ctx, tl.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, id := range []string{tl.ID, other.ID} {
		ps, _ := s.ListParticipants(ctx, id)
		for _, p := range ps {
			ids[p.Name] = p.ID
		}
	}
	s.SetParticipantProfile(ctx, tl.ID, owner.ID, ids["Prabski"], Profile{Level: "A", Gender: GenderFemale, Membership: Member})

	do := func(user *User, method, target string, h http.HandlerFunc, vals map[string]string, body *bytes.Buffer, ctype string) *httptest.ResponseRecorder {
		if body == nil {
			body = &bytes.Buffer{}
		}
		r := httptest.NewRequest(method, target, body)
		if ctype != "" {
			r.Header.Set("Content-Type", ctype)
		}
		r.SetPathValue("slug", "club")
		for k, v := range vals {
			r.SetPathValue(k, v)
		}
		if user != nil {
			r = r.WithContext(context.WithValue(r.Context(), userCtxKey, user))
		}
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	get := func(user *User, target string) *httptest.ResponseRecorder {
		return do(user, "GET", target, app.handlePlayers, nil, nil, "")
	}
	post := func(user *User, target string, h http.HandlerFunc, vals map[string]string, form url.Values) *httptest.ResponseRecorder {
		return do(user, "POST", target, h, vals, bytes.NewBufferString(form.Encode()), "application/x-www-form-urlencoded")
	}
	rowNames := regexp.MustCompile(`<span class="pname">([^<]+)<`)
	listed := func(body string) string {
		var out []string
		for _, m := range rowNames.FindAllStringSubmatch(body, -1) {
			out = append(out, html.UnescapeString(strings.TrimSpace(m[1])))
		}
		return strings.Join(out, ",")
	}

	// Filters.
	for _, c := range []struct{ q, want string }{
		{"", "Bahlul,Jacque Oui,Mas Gembul,Prabski,Tante Smash"},
		{"?q=+GEM", "Mas Gembul"},
		{"?status=guest", "Bahlul,Mas Gembul"},
		{"?status=-", "Tante Smash"},
		{"?level=A", "Prabski"},
		{"?level=-&status=member", "Jacque Oui"},
		{"?gender=f", "Prabski"},
		{"?gender=-&q=a", "Bahlul,Jacque Oui,Mas Gembul,Tante Smash"},
		{"?gender=bogus", "Bahlul,Jacque Oui,Mas Gembul,Prabski,Tante Smash"},
	} {
		w := get(owner, "/t/club/players"+c.q)
		if got := listed(w.Body.String()); w.Code != 200 || got != c.want {
			t.Errorf("filter %q: %d %s, want %s", c.q, w.Code, got, c.want)
		}
	}
	body := get(owner, "/t/club/players?status=guest").Body.String()
	for _, want := range []string{"2 dari 5 pemain", `action="/t/club/players/bulk?status=guest"`,
		`action="/t/club/players/` + ids["Bahlul"] + `?status=guest"`, `<option value="guest" selected>`, "Hapus filter", `name="id" value="` + ids["Bahlul"] + `" form="bulk"`} {
		if !strings.Contains(body, want) {
			t.Errorf("filtered Pemain: missing %q", want)
		}
	}
	if body := get(owner, "/t/club/players?q=zzz").Body.String(); !strings.Contains(body, "Tidak ada pemain yang cocok.") || !strings.Contains(body, `id="hubungkan"`) {
		t.Errorf("no match should say so and keep the link card")
	}
	if w := get(member, "/t/club/players?status=guest"); w.Code != http.StatusNotFound {
		t.Errorf("a member on Pemain: %d", w.Code)
	}

	// A per-player action keeps the filter, and reads its fields from the
	// form, not the filter in the URL.
	w := post(owner, "/t/club/players/x?level=A&status=guest", app.handlePlayerAction, map[string]string{"id": ids["Bahlul"]},
		url.Values{"action": {"profile"}, "level": {"B"}, "gender": {"m"}, "membership": {Guest}})
	if loc := w.Header().Get("Location"); w.Code != http.StatusSeeOther || loc != "/t/club/players?level=A&status=guest&ok=player_saved" {
		t.Errorf("profile with a filter: %d %s", w.Code, loc)
	}
	if p := roster(t, s, tl.ID)["Bahlul"]; p.Level != "B" || p.Gender != GenderMale {
		t.Errorf("Bahlul: %+v", p.Profile)
	}

	// Bulk edit.
	bulk := func(user *User, target string, form url.Values) *httptest.ResponseRecorder {
		return post(user, target, app.handleBulkPlayers, nil, form)
	}
	if w := bulk(member, "/", url.Values{"id": {ids["Bahlul"]}, "membership": {Member}}); w.Code != http.StatusNotFound {
		t.Errorf("a member bulk editing: %d", w.Code)
	}
	if w := bulk(owner, "/", url.Values{"membership": {Member}}); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "Centang minimal satu pemain") {
		t.Errorf("bulk with nobody ticked: %d", w.Code)
	}
	w = bulk(owner, "/", url.Values{"id": {ids["Bahlul"], ids["Tante Smash"]}})
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), `name="id" value="`+ids["Tante Smash"]+`" form="bulk" checked`) {
		t.Errorf("bulk with nothing to set should keep the ticks: %d", w.Code)
	}
	if w := bulk(owner, "/", url.Values{"id": {ids["Bahlul"]}, "level": {"Z"}}); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("bulk with an unknown level: %d", w.Code)
	}
	w = bulk(owner, "/t/club/players/bulk?status=guest", url.Values{
		"id":    {ids["Bahlul"], ids["Mas Gembul"], ids["Tante Smash"], ids["Orang Lain"], "not-an-id"},
		"level": {"C"}, "membership": {Member},
	})
	if loc := w.Header().Get("Location"); w.Code != http.StatusSeeOther || loc != "/t/club/players?status=guest&n=3&ok=players_saved" {
		t.Errorf("bulk: %d %s", w.Code, loc)
	}
	r := roster(t, s, tl.ID)
	for _, n := range []string{"Bahlul", "Mas Gembul", "Tante Smash"} {
		if r[n].Level != "C" || r[n].Membership != Member {
			t.Errorf("%s after bulk: %+v", n, r[n].Profile)
		}
	}
	if r["Bahlul"].Gender != GenderMale {
		t.Errorf("bulk should keep the gender")
	}
	if p := roster(t, s, other.ID)["Orang Lain"]; p.Profile != (Profile{}) {
		t.Errorf("bulk changed another tally's player: %+v", p.Profile)
	}
	// Clear the level, keep the status; the same again changes nothing.
	clear := url.Values{"id": {ids["Bahlul"], ids["Mas Gembul"]}, "level": {"-"}}
	if loc := bulk(owner, "/", clear).Header().Get("Location"); !strings.Contains(loc, "n=2") {
		t.Errorf("bulk clear: %s", loc)
	}
	if loc := bulk(owner, "/", clear).Header().Get("Location"); !strings.Contains(loc, "n=0&ok=players_saved") {
		t.Errorf("bulk with no change: %s", loc)
	}
	if r := roster(t, s, tl.ID)["Mas Gembul"]; r.Level != "" || r.Membership != Member {
		t.Errorf("after clearing: %+v", r.Profile)
	}
	var bulks int
	s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE tally_id = $1 AND entity = 'players' AND action = 'update'`, tl.ID).Scan(&bulks)
	if bulks != 2 {
		t.Errorf("bulk audit entries: %d, want 2 (one per change that did something)", bulks)
	}
	req := httptest.NewRequest("GET", "/t/club/players?ok=players_saved&n=3", nil)
	if got := okNotice(req); got != "3 pemain diperbarui." {
		t.Errorf("notice: %q", got)
	}

	// A level can't be named "-", the filters' "not set".
	if w := post(owner, "/", app.handleLevelAction, nil, url.Values{"action": {"add"}, "name": {"-"}}); w.Code != http.StatusUnprocessableEntity {
		t.Errorf(`level "-": %d`, w.Code)
	}

	// Import: upload, preview, confirm.
	sheet := buildXLSX(t, map[string]string{
		"A1": "Nama", "B1": "Level", "C1": "L/P", "D1": "Status",
		"A2": "BAHLUL", "B2": "a", "C2": "", "D2": "", // level only: gender and status stay
		"A3": "Prabski", "B3": "A", "C3": "P", "D3": "Anggota", // already so
		"A4": "Si Lob", "B4": "B+", "C4": "L", "D4": "Tamu", // new
		"A5": "Smash Kencang", "C5": "?", // skipped
	})
	upload := func(user *User, data []byte) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("sheet", "anggota.xlsx")
		fw.Write(data)
		mw.Close()
		return do(user, "POST", "/", app.handleRosterImportPreview, nil, &buf, mw.FormDataContentType())
	}
	if w := upload(member, sheet); w.Code != http.StatusNotFound {
		t.Errorf("a member importing: %d", w.Code)
	}
	if w := do(owner, "GET", "/", app.handleRosterImportForm, nil, nil, ""); w.Code != 200 || !strings.Contains(html.UnescapeString(w.Body.String()), "A+, A, B+, B, C") {
		t.Errorf("import form: %d", w.Code)
	}
	// The sample file reads back cleanly: header plus three players, nothing skipped.
	if w := do(member, "GET", "/", app.handleRosterSample, nil, nil, ""); w.Code != http.StatusNotFound {
		t.Errorf("a member downloading the sample: %d", w.Code)
	}
	sample := do(owner, "GET", "/", app.handleRosterSample, nil, nil, "")
	if sample.Code != 200 || !strings.Contains(sample.Header().Get("Content-Disposition"), `filename="club-contoh-pemain.xlsx"`) {
		t.Errorf("sample: %d %s", sample.Code, sample.Header().Get("Content-Disposition"))
	}
	g, err := readFirstSheet(sample.Body.Bytes())
	if err != nil {
		t.Fatalf("reading the sample: %v", err)
	}
	if pr := parseRosterSheet(g, []string{"A+", "A", "B+", "B", "C"}); pr.Err != "" || len(pr.Rows) != 3 || len(pr.Skipped) != 0 || len(pr.Columns) != 4 ||
		pr.Rows[0].Name != "Jacque Oui" || pr.Rows[0].Level != "A+" || pr.Rows[1].Gender != GenderFemale || pr.Rows[2].Membership != Guest {
		t.Errorf("sample parsed: %+v", pr)
	}
	if w := upload(owner, []byte("not a sheet")); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("not an xlsx: %d", w.Code)
	}
	if w := upload(owner, buildXLSX(t, map[string]string{"A1": "Siapa", "A2": "Bahlul"})); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "Kolom Nama tidak ketemu") {
		t.Errorf("no name column: %d", w.Code)
	}
	w = upload(owner, sheet)
	body = w.Body.String()
	for _, want := range []string{"Si Lob", `class="badge pbadge lvl">B&#43;<`, "Bahlul", "Level: Belum diisi → A", "Baris 5 (Smash Kencang): jenis kelamin &#34;?&#34; tidak dikenal.",
		"Simpan: 1 baru, 1 diperbarui"} {
		if !strings.Contains(body, want) {
			t.Errorf("preview: missing %q", want)
		}
	}
	if w.Code != 200 {
		t.Fatalf("preview: %d", w.Code)
	}
	if n := len(roster(t, s, tl.ID)); n != 5 {
		t.Errorf("the preview wrote players: %d", n)
	}
	payload := html.UnescapeString(regexp.MustCompile(`name="payload" value="([^"]*)"`).FindStringSubmatch(body)[1])
	confirm := func(p string) *httptest.ResponseRecorder {
		return post(owner, "/", app.handleRosterImportConfirm, nil, url.Values{"payload": {p}})
	}
	if w := confirm(`{"Rows":[{"Name":" x"}]}`); w.Code != http.StatusBadRequest {
		t.Errorf("bad payload: %d", w.Code)
	}
	if w := confirm(`{"Rows":[{"Name":"Si Lob","Level":"Z"}]}`); w.Code != http.StatusConflict {
		t.Errorf("payload with a level not on the list: %d", w.Code)
	}
	w = confirm(payload)
	if loc := w.Header().Get("Location"); w.Code != http.StatusSeeOther || loc != "/t/club/players?n=2&ok=players_imported" {
		t.Fatalf("confirm: %d %s", w.Code, loc)
	}
	r = roster(t, s, tl.ID)
	if p := r["Bahlul"].Profile; p != (Profile{Level: "A", Gender: GenderMale, Membership: Member}) {
		t.Errorf("Bahlul after import: %+v", p)
	}
	if p := r["Si Lob"].Profile; p != (Profile{Level: "B+", Gender: GenderMale, Membership: Guest}) || !r["Si Lob"].Active {
		t.Errorf("Si Lob after import: %+v", r["Si Lob"])
	}
	if _, ok := r["Smash Kencang"]; ok || len(r) != 6 {
		t.Errorf("import players: %d", len(r))
	}
	var after string
	s.pool.QueryRow(ctx, `SELECT after::text FROM audit_log WHERE tally_id = $1 AND entity = 'players' AND action = 'import'`, tl.ID).Scan(&after)
	var a struct {
		File    string
		Added   []rosterEntry
		Changed []rosterEntry
	}
	if err := json.Unmarshal([]byte(after), &a); err != nil || a.File != "anggota.xlsx" || len(a.Added) != 1 || len(a.Changed) != 1 {
		t.Errorf("import audit: %s", after)
	}
	// The same file again changes nothing.
	if body := upload(owner, sheet).Body.String(); !strings.Contains(body, "Tidak ada yang perlu diubah") {
		t.Errorf("second preview should have nothing to do")
	}
}

func roster(t *testing.T, s *Store, tallyID string) map[string]Participant {
	t.Helper()
	ps, err := s.ListRoster(context.Background(), tallyID)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]Participant{}
	for _, p := range ps {
		m[p.Name] = p
	}
	return m
}
