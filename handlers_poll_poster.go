package main

import (
	"net/http"
	"unicode/utf8"
)

// maxPollPosterRunners caps the runners-up on the winner poster; ties at
// second or third place can make more than two.
const maxPollPosterRunners = 6

// posterRunner is a runner-up on a winner poster.
type posterRunner struct {
	Rank  int
	Name  string
	Value string
}

// winPosterVM is a winner poster: a closed poll's (RFC-010 §4.6) or a fixed
// award's (RFC-011 §5.4). The tally's branding, the title, the winner(s), and
// the runners-up to third place. Who voted for whom is never on it.
type winPosterVM struct {
	tallyCtx
	Period    *Period
	DayLabel  string // a mabar award's play day, in place of the season's months
	Title     string // the poll title or the award name
	Title1    string
	Title2    string
	Badge     string
	Footer    string
	Winners   []string
	LongName  bool // a winner's name is long, so every winner's is set smaller (ties keep one size)
	WinValue  string
	Runners   []posterRunner
	BackURL   string
	BackLabel string
	Filename  string
	// Provisional stamps an award's preview poster (RFC-014); AsOf is its
	// "standings as of" line.
	Provisional bool
	AsOf        string
}

// newWinPoster fills in the branding, the name sizing and the file name
// (<tally>-<parts...>.png).
func newWinPoster(tc tallyCtx, p *Period, title string, winners []string, parts ...string) winPosterVM {
	b := tc.Tally.Branding
	vm := winPosterVM{tallyCtx: tc, Period: p, Title: title, Title1: b.Title1, Title2: b.Title2, Badge: b.Badge, Footer: b.Footer, Winners: winners}
	if vm.Title1 == "" && vm.Title2 == "" {
		vm.Title1, vm.Title2 = splitTitle(tc.Tally.Name)
	}
	for _, n := range winners {
		if utf8.RuneCountInString(n) > 16 {
			vm.LongName = true
		}
	}
	vm.Filename = tc.Tally.Slug
	for _, part := range parts {
		if part = normalizeSlug(part); part != "" {
			vm.Filename += "-" + part
		}
	}
	vm.Filename += ".png"
	return vm
}

func votesLabel(r *http.Request, n int) string {
	if n == 1 {
		return tr(r, "poll.votes_one", n)
	}
	return tr(r, "poll.votes_n", n)
}

// handlePollPoster draws the winner poster. Open polls have none, even with
// live results, so a winner is never announced early; neither do polls
// that closed without votes.
func (a *App) handlePollPoster(w http.ResponseWriter, r *http.Request) {
	tc, ok := a.loadTally(w, r, "overview")
	if !ok {
		return
	}
	d, ok := a.loadPoll(w, r, tc)
	if !ok {
		return
	}
	names, votes := winners(d.Nominees)
	if !d.Poll.Closed() || len(names) == 0 {
		a.notFound(w, r)
		return
	}
	tc.boardOf(d.Period)
	vm := newWinPoster(tc, d.Period, d.Poll.Title, names, d.Poll.Title, d.Period.Name)
	vm.WinValue = votesLabel(r, votes)
	vm.BackURL, vm.BackLabel = tallyPath(tc.Tally, "/polls/"+d.Poll.ID), d.Poll.Title
	for _, n := range d.Nominees {
		if n.Rank > 1 && n.Rank <= 3 && n.Votes > 0 && len(vm.Runners) < maxPollPosterRunners {
			vm.Runners = append(vm.Runners, posterRunner{Rank: n.Rank, Name: n.Name, Value: votesLabel(r, n.Votes)})
		}
	}
	a.render(w, r, "poll_poster", vm)
}
