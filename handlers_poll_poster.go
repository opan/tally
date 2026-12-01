package main

import (
	"net/http"
	"unicode/utf8"
)

// maxPollPosterRunners caps the runners-up on the winner poster; ties at
// second or third place can make more than two.
const maxPollPosterRunners = 6

// pollPosterVM is a closed poll's winner poster (RFC-010 §4.6): the tally's
// branding, the poll title, the winner(s) and the runners-up to third place.
// Who voted for whom is never on it.
type pollPosterVM struct {
	tallyCtx
	Poll     *Poll
	Period   *Period
	Title1   string
	Title2   string
	Badge    string
	Footer   string
	Winners  []string
	LongName bool // a winner's name is long, so every winner's is set smaller (ties keep one size)
	WinVotes int
	Runners  []PollNominee
	PollURL  string
	Filename string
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
	b := tc.Tally.Branding
	vm := pollPosterVM{tallyCtx: tc, Poll: d.Poll, Period: d.Period, Title1: b.Title1, Title2: b.Title2, Badge: b.Badge, Footer: b.Footer,
		Winners: names, WinVotes: votes, PollURL: tallyPath(tc.Tally, "/polls/"+d.Poll.ID)}
	if vm.Title1 == "" && vm.Title2 == "" {
		vm.Title1, vm.Title2 = splitTitle(tc.Tally.Name)
	}
	for _, n := range names {
		if utf8.RuneCountInString(n) > 16 {
			vm.LongName = true
		}
	}
	for _, n := range d.Nominees {
		if n.Rank > 1 && n.Rank <= 3 && n.Votes > 0 && len(vm.Runners) < maxPollPosterRunners {
			vm.Runners = append(vm.Runners, n)
		}
	}
	vm.Filename = tc.Tally.Slug
	for _, part := range []string{normalizeSlug(d.Poll.Title), normalizeSlug(d.Period.Name)} {
		if part != "" {
			vm.Filename += "-" + part
		}
	}
	vm.Filename += ".png"
	a.render(w, r, "poll_poster", vm)
}
