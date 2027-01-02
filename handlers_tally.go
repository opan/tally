package main

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	maxTallyNameLen  = 80
	maxTallyDescLen  = 500
	maxPlayerNameLen = 40
	maxPlayersPerAdd = 200
	maxPeriodNameLen = 60
)

func tooLong(s string, max int) bool { return utf8.RuneCountInString(s) > max }

func tr(r *http.Request, key string, args ...any) string {
	return translate(requestLang(r), key, args...)
}

// trErr localizes a ScoreError, or falls back to treating err's text as a key.
func trErr(r *http.Request, err error) string {
	var se *ScoreError
	if errors.As(err, &se) {
		return tr(r, se.Key, se.Args...)
	}
	return tr(r, err.Error())
}

// requireUser returns the logged-in user, or redirects to login and returns nil.
func (a *App) requireUser(w http.ResponseWriter, r *http.Request) *User {
	u := currentUser(r)
	if u == nil {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
	}
	return u
}

func baseURL(r *http.Request) string {
	if b := strings.TrimRight(env("BASE_URL", ""), "/"); b != "" {
		return b
	}
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// tallyCtx is the shared part of every /t/{slug} page's view model.
type tallyCtx struct {
	Tally  *Tally
	Boards []Leaderboard // the default first
	Board  *Leaderboard  // the one this page shows: ?board=, its season's, or the default
	Role   string
	Tab    string
	Notice string
	Err    string
	MeID   string // the viewer's linked player in this tally (RFC-002), or ""
	Fees   bool   // a play day has a fee, so the Iuran page shows (RFC-004)
}

func (c tallyCtx) IsAdmin() bool { return c.Role != "" }
func (c tallyCtx) IsOwner() bool { return c.Role == RoleOwner }

// MultiBoard reports whether the tally has several leaderboards, so pages
// show the switcher and links name the leaderboard.
func (c tallyCtx) MultiBoard() bool { return len(c.Boards) > 1 }

// BoardPath is tallyPath for a page that shows one leaderboard (board, Main,
// Seasons, poster): with several leaderboards it names this page's in
// ?board=, so the link stays on it even after the list is reordered. A
// one-leaderboard tally keeps its plain links.
func (c tallyCtx) BoardPath(sub string) string {
	if !c.MultiBoard() || c.Board == nil {
		return tallyPath(c.Tally, sub)
	}
	return withQuery(tallyPath(c.Tally, sub), "board="+url.QueryEscape(c.Board.Slug))
}

// SwitchPath is the current tab's page on leaderboard b, for the switcher.
func (c tallyCtx) SwitchPath(b Leaderboard) string {
	sub := ""
	switch c.Tab {
	case "play":
		sub = "/play"
	case "periods":
		sub = "/periods"
	case "iuran":
		sub = "/iuran"
	case "penghargaan":
		sub = "/penghargaan"
	}
	return withQuery(tallyPath(c.Tally, sub), "board="+url.QueryEscape(b.Slug))
}

// guidePath opens the guide with this tally's menu (see guideTally).
func (c tallyCtx) guidePath() string {
	q := "t=" + url.QueryEscape(c.Tally.Slug)
	if c.MultiBoard() && c.Board != nil {
		q += "&board=" + url.QueryEscape(c.Board.Slug)
	}
	return withQuery("/panduan", q)
}

// menuItem is one entry of a tally's menu (RFC-005 step 3): the sidebar on a
// wide screen; on a phone the bottom bar, or its Lainnya sheet when not Bar.
type menuItem struct {
	Tab   string
	Href  string
	Label string // locale key
	Icon  string // a "menuicon" name
	Bar   bool
	On    bool
}

// Menu is the tally's menu for its admins; members and visitors get none.
func (c tallyCtx) Menu() []menuItem {
	if !c.IsAdmin() || c.Tally == nil {
		return nil
	}
	play := "tab.play"
	if c.Board != nil && c.Board.Preset().IsCounter() {
		play = "tab.record"
	}
	items := []menuItem{
		{Tab: "overview", Href: c.BoardPath(""), Label: "tab.overview", Icon: "trophy", Bar: true},
		{Tab: "play", Href: c.BoardPath("/play"), Label: play, Icon: "play", Bar: true},
		{Tab: "periods", Href: c.BoardPath("/periods"), Label: "tab.periods", Icon: "calendar", Bar: true},
	}
	if c.Fees { // once a play day has a fee; on a phone in Lainnya (opan's pick)
		items = append(items, menuItem{Tab: "iuran", Href: c.BoardPath("/iuran"), Label: "tab.payments", Icon: "wallet"})
	}
	items = append(items, []menuItem{
		{Tab: "players", Href: tallyPath(c.Tally, "/players"), Label: "tab.players", Icon: "people", Bar: true},
		{Tab: "penghargaan", Href: c.BoardPath("/penghargaan"), Label: "tab.awards", Icon: "medal"},
		{Tab: tabTournaments, Href: tallyPath(c.Tally, "/turnamen"), Label: "tab.tournaments", Icon: "bracket"},
		{Tab: "settings", Href: tallyPath(c.Tally, "/settings"), Label: "tab.settings", Icon: "gear"},
		{Tab: "guide", Href: c.guidePath(), Label: "guide.title", Icon: "book"},
	}...)
	for i := range items {
		items[i].On = items[i].Tab == c.Tab
	}
	return items
}

// withQuery adds q to path's query string, before any #fragment.
func withQuery(path, q string) string {
	frag := ""
	if i := strings.IndexByte(path, '#'); i >= 0 {
		path, frag = path[:i], path[i:]
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + q + frag
}

// boardOf switches the page to the leaderboard p belongs to.
func (c *tallyCtx) boardOf(p *Period) {
	for i := range c.Boards {
		if c.Boards[i].ID == p.LeaderboardID {
			c.Board = &c.Boards[i]
		}
	}
}

// loadBoards fills tc.Boards and picks tc.Board from ?board= (the slug), else
// the default. ok is false for an unknown slug.
func (a *App) loadBoards(r *http.Request, tc *tallyCtx) (ok bool, err error) {
	if tc.Boards, err = a.store.ListLeaderboards(r.Context(), tc.Tally.ID); err != nil {
		return false, err
	}
	if len(tc.Boards) == 0 {
		return false, errors.New("tally has no leaderboard")
	}
	slug := r.URL.Query().Get("board")
	if slug == "" {
		tc.Board = &tc.Boards[0]
		return true, nil
	}
	for i := range tc.Boards {
		if tc.Boards[i].Slug == slug {
			tc.Board = &tc.Boards[i]
			return true, nil
		}
	}
	return false, nil
}

// loadTally resolves /t/{slug} and the viewer's role. Private tallies look
// like 404s to everyone but admins and linked players, who get read-only
// pages. ok is false once a response has been written.
func (a *App) loadTally(w http.ResponseWriter, r *http.Request, tab string) (tc tallyCtx, ok bool) {
	t, err := a.store.TallyBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, pgx.ErrNoRows) {
		a.notFound(w, r)
		return tc, false
	}
	if err != nil {
		internalError(w, "load tally", err)
		return tc, false
	}
	tc = tallyCtx{Tally: t, Tab: tab, Notice: okNotice(r)}
	if u := currentUser(r); u != nil {
		if tc.Role, err = a.store.RoleFor(r.Context(), t.ID, u.ID); err != nil {
			internalError(w, "load role", err)
			return tc, false
		}
		if tc.MeID, err = a.store.LinkedPlayerID(r.Context(), t.ID, u.ID); err != nil {
			internalError(w, "load linked player", err)
			return tc, false
		}
	}
	if t.Visibility == VisibilityPrivate && !tc.IsAdmin() && tc.MeID == "" {
		a.notFound(w, r)
		return tc, false
	}
	if tc.Fees, err = a.store.HasFees(r.Context(), t.ID); err != nil {
		internalError(w, "load fees", err)
		return tc, false
	}
	if found, err := a.loadBoards(r, &tc); err != nil {
		internalError(w, "load leaderboards", err)
		return tc, false
	} else if !found {
		a.notFound(w, r)
		return tc, false
	}
	return tc, true
}

// adminTally is loadTally for pages only admins may use.
func (a *App) adminTally(w http.ResponseWriter, r *http.Request, tab string) (tallyCtx, *User, bool) {
	u := a.requireUser(w, r)
	if u == nil {
		return tallyCtx{}, nil, false
	}
	tc, ok := a.loadTally(w, r, tab)
	if !ok {
		return tc, nil, false
	}
	if !tc.IsAdmin() {
		a.notFound(w, r)
		return tc, nil, false
	}
	return tc, u, true
}

// okNotices are the success messages a redirect may ask for with ?ok=.
var okNotices = map[string]bool{
	"tally_created": true, "settings_saved": true, "admin_added": true, "admin_removed": true, "owner_transferred": true,
	"branding_saved": true, "player_renamed": true, "player_activated": true, "player_deactivated": true, "player_deleted": true,
	"board_added": true, "board_saved": true, "board_moved": true, "board_deleted": true,
	"period_created": true, "period_saved": true, "season_archived": true, "season_unarchived": true,
	"invite_sent": true, "invite_cancelled": true, "player_unlinked": true,
	"invite_accept": true, "invite_decline": true, "invite_mute": true, "unmuted": true, "link_removed": true,
	"fee_saved": true, "payment_saved": true, "payment_undone": true,
	"poll_created": true, "poll_saved": true, "poll_opened": true, "poll_closed": true, "poll_reopened": true, "poll_deleted": true,
	"season_award_saved": true, "season_award_deleted": true, "season_award_recounted": true,
	"tournament_saved": true, "tournament_deleted": true, "category_saved": true, "category_deleted": true,
	"tour_players_saved": true, "tour_teams_saved": true, "tour_swapped": true, "tour_teams_fixed": true, "tour_teams_unfixed": true,
	"vote_next": true, "vote_all_done": true, "vote_saved": true, "vote_changed": true,
	"player_saved": true, "players_saved": true, "players_imported": true, "levels_added": true, "level_added": true, "level_renamed": true, "level_moved": true, "level_deleted": true,
	"round_saved": true, "round_kind_saved": true, "awards_saved": true, "award_deleted": true, "score_saved": true, "score_deleted": true, "import_done": true, "match_saved": true, "match_deleted": true, "match_cancelled": true,
}

// countNotices say how many players a change touched when ?n= is set.
var countNotices = map[string]bool{"level_renamed": true, "level_deleted": true, "players_saved": true, "players_imported": true, "poll_saved": true}

func okNotice(r *http.Request) string {
	q := r.URL.Query()
	k := q.Get("ok")
	if !okNotices[k] {
		return ""
	}
	if n, err := strconv.Atoi(q.Get("n")); err == nil && n > 0 && countNotices[k] {
		return tr(r, "ok."+k+"_n", n)
	}
	return tr(r, "ok."+k)
}

func redirectOK(w http.ResponseWriter, r *http.Request, path, key string) {
	http.Redirect(w, r, withQuery(path, "ok="+key), http.StatusSeeOther)
}

func tallyPath(t *Tally, sub string) string { return "/t/" + t.Slug + sub }

// --- Dashboard & create ---

type dashboardVM struct {
	Invites   []IncomingInvite // RFC-002: invites to be a player
	Mine      []MyPlayer       // "Mabar saya": players linked to this account
	Polls     []OpenPoll       // RFC-010: open polls waiting for this account's vote
	Muted     []MutedTally
	Notice    string
	InviteErr string
	Cards     []TallyCard
	Presets   []Preset
	Err       string
	FName     string
	FSlug     string
	FDesc     string
	FTemplate string
	FSideSize string
}

func (a *App) renderDashboard(w http.ResponseWriter, r *http.Request, vm dashboardVM, status int) {
	ctx, u := r.Context(), currentUser(r)
	cards, err := a.store.TalliesForUser(ctx, u.ID)
	if err != nil {
		internalError(w, "list tallies", err)
		return
	}
	vm.Cards = cards
	if vm.Invites, err = a.store.IncomingInvites(ctx, u); err != nil {
		internalError(w, "list invites", err)
		return
	}
	if vm.Mine, err = a.store.MyPlayers(ctx, u.ID); err != nil {
		internalError(w, "list my players", err)
		return
	}
	if vm.Polls, err = a.store.PollsToVote(ctx, u.ID); err != nil {
		internalError(w, "list polls to vote", err)
		return
	}
	if vm.Muted, err = a.store.MutedTallies(ctx, u.ID); err != nil {
		internalError(w, "list muted tallies", err)
		return
	}
	if vm.Err == "" && vm.InviteErr == "" {
		vm.Notice = okNotice(r)
	}
	vm.Presets = presets
	if vm.FTemplate == "" {
		vm.FTemplate = presets[0].ID
	}
	if vm.FSideSize == "" {
		vm.FSideSize = "5"
	}
	a.renderStatus(w, r, "dashboard", vm, status)
}

func (a *App) handleCreateTally(w http.ResponseWriter, r *http.Request) {
	u := a.requireUser(w, r)
	if u == nil {
		return
	}
	limitBody(w, r, maxFormBytes)
	done, ok := a.claimSubmit(w, r, "/")
	if !ok {
		return
	}
	saved := false
	defer done(&saved)
	name := strings.TrimSpace(r.FormValue("name"))
	desc := strings.TrimSpace(r.FormValue("description"))
	tmpl := r.FormValue("template")
	slug := normalizeSlug(r.FormValue("slug"))
	if slug == "" {
		slug = normalizeSlug(name)
	}
	fail := func(key string, args ...any) {
		a.renderDashboard(w, r, dashboardVM{Err: tr(r, key, args...), FName: name, FSlug: r.FormValue("slug"), FDesc: desc, FTemplate: tmpl, FSideSize: r.FormValue("side_size")}, http.StatusUnprocessableEntity)
	}
	switch {
	case name == "":
		fail("err.name_required")
		return
	case tooLong(name, maxTallyNameLen):
		fail("err.name_long", maxTallyNameLen)
		return
	case tooLong(desc, maxTallyDescLen):
		fail("err.desc_long", maxTallyDescLen)
		return
	}
	if key := validateSlug(slug); key != "" {
		fail(key)
		return
	}
	if _, ok := presetByID(tmpl); !ok {
		fail("err.template")
		return
	}

	preset, _ := presetByID(tmpl)
	var sideSize *int
	if len(preset.TeamSizes) > 0 {
		n, err := strconv.Atoi(r.FormValue("side_size"))
		if err != nil || !preset.AllowsTeamSize(n) {
			fail("err.team_size")
			return
		}
		sideSize = &n
	}
	t, err := a.store.CreateTally(r.Context(), u.ID, Tally{Slug: slug, Name: name, Description: desc, Visibility: VisibilityLink},
		Leaderboard{Template: tmpl, SideSizeSet: sideSize})
	if errors.Is(err, ErrSlugTaken) {
		fail("err.slug_taken")
		return
	}
	if err != nil {
		internalError(w, "create tally", err)
		return
	}
	saved = true
	recordTallyCreated(r.Context(), tmpl)
	redirectOK(w, r, tallyPath(t, "/players"), "tally_created")
}

// --- Players ---

type playersVM struct {
	tallyCtx
	Players     []Participant
	Active      int
	Added       []string
	Skipped     []string
	FNames      string
	FMembership string // "Tambah sebagai" as last chosen (RFC-006)
	JustCreated bool
	Levels      []string // the tally's level scale; nil hides the level picker

	// RFC-006 PR 2: search, filters and the bulk bar.
	Filter      playerFilter
	QS          string // the filter as "?q=…" for form actions, or ""
	Total       int    // players before filtering
	Selected    map[string]bool
	FBulkLevel  string
	FBulkStatus string

	// RFC-002: linking players to accounts.
	Links       map[string]PlayerLink // by player id
	LinkNames   []string              // players the invite form suggests: no account yet
	FLinkPlayer string
	FLinkUser   string
	OpenLink    bool // keep the invite form open (after an error)
	InviteDays  int
}

func (a *App) renderPlayers(w http.ResponseWriter, r *http.Request, vm playersVM, status int) {
	players, err := a.store.ListRoster(r.Context(), vm.Tally.ID)
	if err != nil {
		internalError(w, "list players", err)
		return
	}
	vm.Filter = readPlayerFilter(r)
	vm.QS, vm.Total = vm.Filter.Query(), len(players)
	if vm.Levels, err = a.store.TallyLevels(r.Context(), vm.Tally.ID); err != nil {
		internalError(w, "tally levels", err)
		return
	}
	if vm.Links, err = a.store.PlayerLinks(r.Context(), vm.Tally.ID); err != nil {
		internalError(w, "player links", err)
		return
	}
	for _, p := range players {
		if p.Active {
			vm.Active++
		}
		if l, ok := vm.Links[p.ID]; !ok || !l.Linked {
			vm.LinkNames = append(vm.LinkNames, p.Name)
		}
		if vm.Filter.match(p) {
			vm.Players = append(vm.Players, p)
		}
	}
	ttl, _ := a.inviteLimits()
	vm.InviteDays = int(ttl / (24 * time.Hour))
	vm.OpenLink = vm.OpenLink || r.URL.Query().Get("ok") == "invite_sent"

	vm.JustCreated = r.URL.Query().Get("ok") == "tally_created"
	a.renderStatus(w, r, "players", vm, status)
}

func (a *App) handlePlayers(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := a.adminTally(w, r, "players")
	if !ok {
		return
	}
	a.renderPlayers(w, r, playersVM{tallyCtx: tc}, http.StatusOK)
}

var listMarkerRe = regexp.MustCompile(`^\s*(?:\d+\s*[.)]|[-*•])\s*`)

// splitNames turns a pasted list into clean, unique names. It accepts one name
// per line (or comma-separated) and strips list markers like "1." or "-",
// so a roll call copied from a chat works as-is.
func splitNames(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.FieldsFunc(raw, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' }) {
		name := strings.Join(strings.Fields(listMarkerRe.ReplaceAllString(line, "")), " ")
		key := strings.ToLower(name)
		if name == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, name)
	}
	return out
}

func (a *App) handleAddPlayers(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, "players")
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	raw, membership := r.FormValue("names"), r.FormValue("membership")
	names := splitNames(raw)
	fail := func(key string, args ...any) {
		tc.Err = tr(r, key, args...)
		a.renderPlayers(w, r, playersVM{tallyCtx: tc, FNames: raw, FMembership: membership}, http.StatusUnprocessableEntity)
	}
	switch {
	case !validMembership(membership):
		fail("err.profile")
		return
	case len(names) == 0:
		fail("err.players_required")
		return
	case len(names) > maxPlayersPerAdd:
		fail("err.players_too_many", maxPlayersPerAdd)
		return
	}
	for _, n := range names {
		if tooLong(n, maxPlayerNameLen) {
			fail("err.player_name_long", n, maxPlayerNameLen)
			return
		}
	}
	added, skipped, err := a.store.AddParticipantsAs(r.Context(), tc.Tally.ID, u.ID, names, membership)
	if err != nil {
		internalError(w, "add players", err)
		return
	}
	recordPlayersAdded(r.Context(), len(added))
	a.renderPlayers(w, r, playersVM{tallyCtx: tc, Added: added, Skipped: skipped, FMembership: membership}, http.StatusOK)
}

func (a *App) handlePlayerAction(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, "players")
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	ctx, id, back := r.Context(), r.PathValue("id"), playersBack(tc, r)
	fail := func(key string, args ...any) {
		tc.Err = tr(r, key, args...)
		a.renderPlayers(w, r, playersVM{tallyCtx: tc}, http.StatusUnprocessableEntity)
	}

	// Form actions carry the page's filter in the URL (?level=…), so the
	// form's own fields are read from the body only.
	var err error
	var okKey string
	switch r.PostFormValue("action") {
	case "rename":
		name := strings.Join(strings.Fields(r.PostFormValue("name")), " ")
		if name == "" {
			fail("err.players_required")
			return
		}
		if tooLong(name, maxPlayerNameLen) {
			fail("err.player_name_long", name, maxPlayerNameLen)
			return
		}
		err, okKey = a.store.RenameParticipant(ctx, tc.Tally.ID, u.ID, id, name), "player_renamed"
	case "profile":
		err, okKey = a.store.SetParticipantProfile(ctx, tc.Tally.ID, u.ID, id, Profile{
			Level: r.PostFormValue("level"), Gender: r.PostFormValue("gender"), Membership: r.PostFormValue("membership"),
		}), "player_saved"
	case "activate":
		err, okKey = a.store.SetParticipantActive(ctx, tc.Tally.ID, u.ID, id, true), "player_activated"
	case "deactivate":
		err, okKey = a.store.SetParticipantActive(ctx, tc.Tally.ID, u.ID, id, false), "player_deactivated"
	case "delete":
		err, okKey = a.store.DeleteParticipant(ctx, tc.Tally.ID, u.ID, id), "player_deleted"
	case "cancel_invite":
		err, okKey = a.store.CancelInvite(ctx, tc.Tally.ID, u.ID, id), "invite_cancelled"
	case "unlink":
		err, okKey = a.store.UnlinkPlayer(ctx, tc.Tally.ID, u.ID, id, ""), "player_unlinked"
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
		return
	}
	switch {
	case isNotFound(err):
		a.notFound(w, r)
	case errors.Is(err, ErrNameTaken):
		fail("err.player_exists")
	case errors.Is(err, ErrInUse):
		fail("err.player_in_use")
	case errors.Is(err, ErrBadProfile), errors.Is(err, ErrUnknownLevel):
		fail("err.profile")
	case err != nil:
		internalError(w, "player action", err)
	default:
		switch okKey {
		case "invite_cancelled":
			recordInviteEvent(ctx, "cancelled")
		case "player_unlinked":
			recordInviteEvent(ctx, "unlinked")
		}
		redirectOK(w, r, back, okKey)
	}
}

// --- Periods ---

// periodForm holds the raw form values so a failed submit re-renders as typed.
type periodForm struct {
	Name       string
	StartsOn   string
	EndsOn     string
	Format     string
	Target     string
	GameTarget string
	WinBonus   string
	WinPts     string
	DrawPts    string
	LossPts    string
}

func periodFormFrom(p Period) periodForm {
	f := periodForm{
		Name:     p.Name,
		StartsOn: p.StartsOn.Format(dateLayout),
		EndsOn:   p.EndsOn.Format(dateLayout),
		Format:   p.Scoring.Format,
		WinBonus: strconv.Itoa(p.Scoring.WinBonus),
	}
	// Prefill every format's fields so switching format keeps sane values.
	f.Target = strconv.Itoa(DefaultContinuous.Target)
	f.GameTarget = strconv.Itoa(DefaultReset.GameTarget)
	o := DefaultOutcome
	switch p.Scoring.Format {
	case FormatContinuous:
		f.Target = strconv.Itoa(p.Scoring.Target)
	case FormatReset:
		f.GameTarget = strconv.Itoa(p.Scoring.GameTarget)
	case FormatOutcome:
		o = p.Scoring
	}
	f.WinPts, f.DrawPts, f.LossPts = strconv.Itoa(o.WinPts), strconv.Itoa(o.DrawPts), strconv.Itoa(o.LossPts)
	return f
}

func readPeriodForm(r *http.Request) periodForm {
	return periodForm{
		Name:       strings.TrimSpace(r.FormValue("name")),
		StartsOn:   r.FormValue("starts_on"),
		EndsOn:     r.FormValue("ends_on"),
		Format:     r.FormValue("format"),
		Target:     strings.TrimSpace(r.FormValue("target")),
		GameTarget: strings.TrimSpace(r.FormValue("game_target")),
		WinBonus:   strings.TrimSpace(r.FormValue("win_bonus")),
		WinPts:     strings.TrimSpace(r.FormValue("win_pts")),
		DrawPts:    strings.TrimSpace(r.FormValue("draw_pts")),
		LossPts:    strings.TrimSpace(r.FormValue("loss_pts")),
	}
}

// parse validates the form against what the tally's preset allows. On
// failure it returns a localized message.
func (f periodForm) parse(r *http.Request, preset Preset) (Period, string) {
	p := Period{Name: f.Name}
	switch {
	case f.Name == "":
		return p, tr(r, "err.name_required")
	case tooLong(f.Name, maxPeriodNameLen):
		return p, tr(r, "err.name_long", maxPeriodNameLen)
	}
	var ok1, ok2 bool
	p.StartsOn, ok1 = parseDate(f.StartsOn)
	p.EndsOn, ok2 = parseDate(f.EndsOn)
	if !ok1 || !ok2 {
		return p, tr(r, "err.date")
	}
	if p.EndsOn.Before(p.StartsOn) {
		return p, tr(r, "err.date_order")
	}

	num := func(s string) (int, bool) {
		if s == "" {
			return 0, true
		}
		n, err := strconv.Atoi(s)
		return n, err == nil
	}
	bonus, okB := num(f.WinBonus)
	target, okT := num(f.Target)
	gameTarget, okG := num(f.GameTarget)
	winPts, okW := num(f.WinPts)
	drawPts, okD := num(f.DrawPts)
	lossPts, okL := num(f.LossPts)
	if !okB || !okT || !okG || !okW || !okD || !okL {
		return p, tr(r, "err.number")
	}
	if !preset.AllowsFormat(f.Format) {
		return p, tr(r, "score.err.format")
	}
	switch f.Format {
	case FormatOutcome:
		p.Scoring = ScoringConfig{Format: FormatOutcome, WinPts: winPts, DrawPts: drawPts, LossPts: lossPts}
	case FormatCounter:
		p.Scoring = DefaultCounter
	case FormatContinuous:
		p.Scoring = ScoringConfig{Format: FormatContinuous, Target: target, WinBonus: bonus}
	case FormatReset:
		p.Scoring = ScoringConfig{Format: FormatReset, Games: DefaultReset.Games, GameTarget: gameTarget, WinBonus: bonus}
	default:
		p.Scoring = ScoringConfig{Format: f.Format}
	}
	if err := p.Scoring.Validate(); err != nil {
		return p, trErr(r, err)
	}
	return p, ""
}

type periodsVM struct {
	tallyCtx
	Periods   []Period // active seasons
	Archived  []Period
	Form      periodForm
	Editing   *Period // nil on the list page
	HasScored bool    // Editing has scored matches: format locked, rule changes rescore
}

func (a *App) renderPeriods(w http.ResponseWriter, r *http.Request, vm periodsVM, status int) {
	ctx := r.Context()
	periods, err := a.store.ListPeriods(ctx, vm.Tally.ID, vm.Board.ID)
	if err != nil {
		internalError(w, "list periods", err)
		return
	}
	for _, p := range periods {
		if p.Archived() {
			vm.Archived = append(vm.Archived, p)
		} else {
			vm.Periods = append(vm.Periods, p)
		}
	}
	if vm.Form == (periodForm{}) {
		vm.Form = a.newPeriodDefaults(r, vm.Board, periods)
	}
	page := "periods"
	if vm.Editing != nil {
		page = "period_edit"
		if vm.HasScored, err = a.store.PeriodHasMatches(ctx, vm.Editing.ID); err != nil {
			internalError(w, "period has matches", err)
			return
		}
	}
	a.renderStatus(w, r, page, vm, status)
}

// newPeriodDefaults suggests the next season: numbered after the existing
// ones, starting the day after the latest one ends (or today), three months
// long, with the latest season's rule (or the preset's). existing are the
// leaderboard's seasons.
func (a *App) newPeriodDefaults(r *http.Request, b *Leaderboard, existing []Period) periodForm {
	p := Period{
		Name:     tr(r, "period.default_name", len(existing)+1),
		StartsOn: today(),
		Scoring:  b.Preset().Scoring,
	}
	if len(existing) > 0 {
		latest := existing[0]
		p.Scoring = latest.Scoring
		if next := latest.EndsOn.AddDate(0, 0, 1); next.After(p.StartsOn) {
			p.StartsOn = next
		}
	}
	p.EndsOn = p.StartsOn.AddDate(0, 3, -1)
	return periodFormFrom(p)
}

func (a *App) handlePeriods(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := a.adminTally(w, r, "periods")
	if !ok {
		return
	}
	a.renderPeriods(w, r, periodsVM{tallyCtx: tc}, http.StatusOK)
}

func (a *App) handleCreatePeriod(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, "periods")
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	done, ok := a.claimSubmit(w, r, withQuery(tc.BoardPath("/periods"), "ok=period_created"))
	if !ok {
		return
	}
	saved := false
	defer done(&saved)
	f := readPeriodForm(r)
	p, msg := f.parse(r, tc.Board.Preset())
	if msg != "" {
		tc.Err = msg
		a.renderPeriods(w, r, periodsVM{tallyCtx: tc, Form: f}, http.StatusUnprocessableEntity)
		return
	}
	p.TallyID, p.LeaderboardID = tc.Tally.ID, tc.Board.ID
	if _, err := a.store.CreatePeriod(r.Context(), u.ID, p); err != nil {
		internalError(w, "create period", err)
		return
	}
	saved = true
	recordSeasonEvent(r.Context(), "created")
	redirectOK(w, r, tc.BoardPath("/periods"), "period_created")
}

func (a *App) editablePeriod(w http.ResponseWriter, r *http.Request) (tallyCtx, *User, *Period, bool) {
	tc, u, ok := a.adminTally(w, r, "periods")
	if !ok {
		return tc, nil, nil, false
	}
	p, err := a.store.PeriodByID(r.Context(), tc.Tally.ID, r.PathValue("id"))
	if isNotFound(err) {
		a.notFound(w, r)
		return tc, nil, nil, false
	}
	if err != nil {
		internalError(w, "load period", err)
		return tc, nil, nil, false
	}
	tc.boardOf(p)
	return tc, u, p, true
}

// seasonWeek is one week of the month inside a season (days 1–7, 8–14, …,
// 29–end), with its play days.
type seasonWeek struct {
	Week     int
	From, To time.Time
	Days     []seasonDay
}

type seasonDay struct {
	Round Round
	Stats DayStats
}

type seasonMonth struct {
	Month time.Time // first of the month
	Weeks []seasonWeek
}

type periodVM struct {
	tallyCtx
	Period    *Period
	Months    []seasonMonth
	PlayDays  int
	Players   int
	Plays     int
	Points    int
	CanImport bool // points can be imported from a sheet into this season
	Admin     bool // the site admin's read-only view
}

// AwardsPath links the season's Penghargaan and Voting (RFC-011).
func (v periodVM) AwardsPath() string {
	return withQuery(v.BoardPath("/penghargaan"), "season="+v.Period.ID)
}

// RoundHref links a play day: the admin page in the site admin's view.
func (v periodVM) RoundHref(id string) string {
	if v.Admin {
		return "/admin/tallies/" + v.Tally.ID + "/days/" + id
	}
	return tallyPath(v.Tally, "/rounds/"+id)
}

func (v periodVM) BackHref() string {
	if v.Admin {
		return "/admin/tallies/" + v.Tally.ID
	}
	return tallyPath(v.Tally, "/periods")
}

// seasonMonths lays out every week of the month that overlaps the season,
// month by month, and puts each play day in its week.
func seasonMonths(p *Period, rounds []Round, stats map[string]DayStats) []seasonMonth {
	var out []seasonMonth
	for m := time.Date(p.StartsOn.Year(), p.StartsOn.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(p.EndsOn); m = m.AddDate(0, 1, 0) {
		sm := seasonMonth{Month: m}
		last := m.AddDate(0, 1, -1).Day()
		for w := 1; (w-1)*7+1 <= last; w++ {
			from := m.AddDate(0, 0, (w-1)*7)
			to := m.AddDate(0, 0, min(w*7, last)-1)
			if to.Before(p.StartsOn) || from.After(p.EndsOn) {
				continue
			}
			sw := seasonWeek{Week: w, From: from, To: to}
			for i := len(rounds) - 1; i >= 0; i-- { // rounds are newest first
				rd := rounds[i]
				if !rd.PlayedOn.Before(from) && !rd.PlayedOn.After(to) {
					sw.Days = append(sw.Days, seasonDay{Round: rd, Stats: stats[rd.ID]})
				}
			}
			sm.Weeks = append(sm.Weeks, sw)
		}
		out = append(out, sm)
	}
	return out
}

func (a *App) handlePeriodDetail(w http.ResponseWriter, r *http.Request) {
	tc, _, p, ok := a.editablePeriod(w, r)
	if !ok {
		return
	}
	a.periodPage(w, r, periodVM{tallyCtx: tc, Period: p})
}

// periodPage fills in and renders a season's page; shared with the site
// admin's read-only view (vm.Admin).
func (a *App) periodPage(w http.ResponseWriter, r *http.Request, vm periodVM) {
	ctx, tc, p := r.Context(), vm.tallyCtx, vm.Period
	rounds, err := a.store.RoundsForPeriod(ctx, p.ID)
	if err != nil {
		internalError(w, "list rounds", err)
		return
	}
	stats, players, err := a.store.SeasonDayStats(ctx, p.ID)
	if err != nil {
		internalError(w, "season stats", err)
		return
	}
	vm.Months, vm.PlayDays, vm.Players = seasonMonths(p, rounds, stats), len(rounds), players
	_, vm.CanImport = scoreLimit(tc.Board, p)
	vm.CanImport = vm.CanImport && !vm.Admin
	for _, s := range stats {
		vm.Plays += s.Plays
		vm.Points += s.Points
	}
	a.render(w, r, "period", vm)
}

// openPeriod is editablePeriod for changes: an archived season is read-only,
// so it sends the admin to the season's page instead.
func (a *App) openPeriod(w http.ResponseWriter, r *http.Request) (tallyCtx, *User, *Period, bool) {
	tc, u, p, ok := a.editablePeriod(w, r)
	if ok && p.Archived() {
		http.Redirect(w, r, tallyPath(tc.Tally, "/periods/"+p.ID), http.StatusSeeOther)
		return tc, nil, nil, false
	}
	return tc, u, p, ok
}

// handleArchivePeriod archives (archived=1) or unarchives a season.
func (a *App) handleArchivePeriod(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, "periods")
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	archive := r.FormValue("archived") == "1"
	id := r.PathValue("id")
	err := a.store.SetPeriodArchived(r.Context(), tc.Tally.ID, u.ID, id, archive)
	if err != nil && !isNotFound(err) {
		internalError(w, "archive period", err)
		return
	}
	if isNotFound(err) {
		// No such season, or a second tap on the same button.
		if _, err := a.store.PeriodByID(r.Context(), tc.Tally.ID, id); err != nil {
			a.notFound(w, r)
			return
		}
	}
	key := "season_archived"
	if !archive {
		key = "season_unarchived"
	}
	if err == nil {
		recordSeasonEvent(r.Context(), strings.TrimPrefix(key, "season_"))
	}
	redirectOK(w, r, tallyPath(tc.Tally, "/periods/"+id), key)
}

func (a *App) handleEditPeriodForm(w http.ResponseWriter, r *http.Request) {
	tc, _, p, ok := a.openPeriod(w, r)
	if !ok {
		return
	}
	a.renderPeriods(w, r, periodsVM{tallyCtx: tc, Editing: p, Form: periodFormFrom(*p)}, http.StatusOK)
}

func (a *App) handleEditPeriod(w http.ResponseWriter, r *http.Request) {
	tc, u, before, ok := a.openPeriod(w, r)
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	f := readPeriodForm(r)
	p, msg := f.parse(r, tc.Board.Preset())
	if msg != "" {
		tc.Err = msg
		a.renderPeriods(w, r, periodsVM{tallyCtx: tc, Editing: before, Form: f}, http.StatusUnprocessableEntity)
		return
	}
	err := a.store.UpdatePeriod(r.Context(), u.ID, before, p)
	if errors.Is(err, ErrScoringLocked) || errors.Is(err, ErrRoundsOutside) {
		key := "err.scoring_locked"
		if errors.Is(err, ErrRoundsOutside) {
			key = "err.rounds_outside"
		}
		tc.Err = tr(r, key)
		a.renderPeriods(w, r, periodsVM{tallyCtx: tc, Editing: before, Form: f}, http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		internalError(w, "update period", err)
		return
	}
	recordSeasonEvent(r.Context(), "edited")
	redirectOK(w, r, tc.BoardPath("/periods"), "period_saved")
}

// --- Settings & admins ---

type settingsVM struct {
	tallyCtx
	Admins      []Admin
	ShareURL    string
	FName       string
	FDesc       string
	FVisibility string
	FUsername   string
	typed       bool // F* hold a failed settings submit; don't reset them
	DefTitle1   string
	DefTitle2   string

	// Papan (RFC-003): the leaderboards, and the add form as typed.
	Leaderboards   []LeaderboardRow
	Presets        []Preset
	FBoardName     string
	FBoardTemplate string
	FBoardSide     string
	OpenBoard      bool // show the add form open (it failed)

	// Level (RFC-006): the tally's level scale, and the add field as typed.
	Levels []LevelRow
	FLevel string
}

func (a *App) renderSettings(w http.ResponseWriter, r *http.Request, vm settingsVM, status int) {
	admins, err := a.store.ListAdmins(r.Context(), vm.Tally.ID)
	if err != nil {
		internalError(w, "list admins", err)
		return
	}
	vm.Admins = admins
	if vm.Leaderboards, err = a.store.LeaderboardRows(r.Context(), vm.Tally.ID); err != nil {
		internalError(w, "list leaderboards", err)
		return
	}
	if vm.Levels, err = a.store.LevelRows(r.Context(), vm.Tally.ID); err != nil {
		internalError(w, "list levels", err)
		return
	}
	vm.Presets = presets
	if vm.FBoardTemplate == "" {
		vm.FBoardTemplate, vm.FBoardSide = presets[0].ID, "5"
	}
	vm.DefTitle1, vm.DefTitle2 = splitTitle(vm.Tally.Name)
	vm.ShareURL = baseURL(r) + tallyPath(vm.Tally, "")
	if !vm.typed {
		vm.FName, vm.FDesc, vm.FVisibility = vm.Tally.Name, vm.Tally.Description, vm.Tally.Visibility
	}
	a.renderStatus(w, r, "settings", vm, status)
}

func (a *App) handleSettings(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := a.adminTally(w, r, "settings")
	if !ok {
		return
	}
	a.renderSettings(w, r, settingsVM{tallyCtx: tc}, http.StatusOK)
}

func (a *App) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.adminTally(w, r, "settings")
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	vm := settingsVM{
		tallyCtx:    tc,
		FName:       strings.TrimSpace(r.FormValue("name")),
		FDesc:       strings.TrimSpace(r.FormValue("description")),
		FVisibility: r.FormValue("visibility"),
		typed:       true,
	}
	fail := func(key string, args ...any) {
		vm.Err = tr(r, key, args...)
		a.renderSettings(w, r, vm, http.StatusUnprocessableEntity)
	}
	switch {
	case vm.FName == "":
		fail("err.name_required")
		return
	case tooLong(vm.FName, maxTallyNameLen):
		fail("err.name_long", maxTallyNameLen)
		return
	case tooLong(vm.FDesc, maxTallyDescLen):
		fail("err.desc_long", maxTallyDescLen)
		return
	case vm.FVisibility != VisibilityLink && vm.FVisibility != VisibilityPrivate:
		fail("err.visibility")
		return
	}
	if err := a.store.UpdateTally(r.Context(), u.ID, tc.Tally, vm.FName, vm.FDesc, vm.FVisibility); err != nil {
		internalError(w, "update tally", err)
		return
	}
	redirectOK(w, r, tallyPath(tc.Tally, "/settings"), "settings_saved")
}

// ownerTally is adminTally restricted to the owner (managing admins).
func (a *App) ownerTally(w http.ResponseWriter, r *http.Request) (tallyCtx, *User, bool) {
	tc, u, ok := a.adminTally(w, r, "settings")
	if ok && !tc.IsOwner() {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return tc, nil, false
	}
	return tc, u, ok
}

func (a *App) handleAddAdmin(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.ownerTally(w, r)
	if !ok {
		return
	}
	limitBody(w, r, maxFormBytes)
	username := typedUsername(r.FormValue("username"))
	err := a.store.AddAdmin(r.Context(), tc.Tally.ID, u.ID, username)
	var key string
	switch {
	case errors.Is(err, ErrUserNotFound):
		key = "err.admin_not_found"
	case errors.Is(err, ErrAlreadyAdmin):
		key = "err.admin_exists"
	case err != nil:
		internalError(w, "add admin", err)
		return
	default:
		recordAdminEvent(r.Context(), "added")
		redirectOK(w, r, tallyPath(tc.Tally, "/settings"), "admin_added")
		return
	}
	tc.Err = tr(r, key, username)
	a.renderSettings(w, r, settingsVM{tallyCtx: tc, FUsername: username}, http.StatusUnprocessableEntity)
}

// handleTransferOwner hands the tally to one of its admins (the form asks to
// confirm). The old owner stays on as an admin, so they land back on settings.
func (a *App) handleTransferOwner(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.ownerTally(w, r)
	if !ok {
		return
	}
	err := a.store.TransferOwnership(r.Context(), tc.Tally.ID, u.ID, r.PathValue("uid"))
	switch {
	case errors.Is(err, ErrUserNotFound):
		a.notFound(w, r)
	case errors.Is(err, ErrNotOwner):
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
	case err != nil:
		internalError(w, "transfer owner", err)
	default:
		recordAdminEvent(r.Context(), "owner_transferred")
		redirectOK(w, r, tallyPath(tc.Tally, "/settings"), "owner_transferred")
	}
}

func (a *App) handleRemoveAdmin(w http.ResponseWriter, r *http.Request) {
	tc, u, ok := a.ownerTally(w, r)
	if !ok {
		return
	}
	err := a.store.RemoveAdmin(r.Context(), tc.Tally.ID, u.ID, r.PathValue("uid"))
	if isNotFound(err) {
		a.notFound(w, r)
		return
	}
	if err != nil {
		internalError(w, "remove admin", err)
		return
	}
	recordAdminEvent(r.Context(), "removed")
	redirectOK(w, r, tallyPath(tc.Tally, "/settings"), "admin_removed")
}
