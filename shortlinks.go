package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Short links (RFC-013): /s/{code} redirects to a page of one tally. A link
// stores a path inside that tally, never a full URL, so it can't lead anywhere
// else; the page it opens checks access as usual.

const (
	shortCodeLen   = 7
	shortCodeABC   = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	shortCodeTries = 5
)

func newShortCode() (string, error) {
	b := make([]byte, shortCodeLen)
	max := big.NewInt(int64(len(shortCodeABC)))
	for i := range b {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = shortCodeABC[n.Int64()]
	}
	return string(b), nil
}

// validShortCode keeps junk out of the database lookup.
func validShortCode(code string) bool {
	if len(code) != shortCodeLen {
		return false
	}
	for _, c := range code {
		if !strings.ContainsRune(shortCodeABC, c) {
			return false
		}
	}
	return true
}

// inTally reports whether path is a page of tally t: /t/{slug} itself, or
// below it, or with a query.
func inTally(t *Tally, path string) bool {
	base := tallyPath(t, "")
	if !strings.HasPrefix(path, base) {
		return false
	}
	rest := path[len(base):]
	return rest == "" || rest[0] == '/' || rest[0] == '?'
}

// ShortLink returns the code for a page of the tally, making one the first
// time. userID may be "".
func (s *Store) ShortLink(ctx context.Context, t *Tally, userID, path string) (code string, created bool, err error) {
	if !inTally(t, path) {
		return "", false, fmt.Errorf("short link: %q is not a page of tally %s", path, t.Slug)
	}
	var by *string
	if userID != "" {
		by = &userID
	}
	for range shortCodeTries {
		err = s.pool.QueryRow(ctx, `SELECT code FROM short_links WHERE tally_id = $1 AND path = $2`, t.ID, path).Scan(&code)
		if err == nil {
			return code, false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", false, err
		}
		if code, err = newShortCode(); err != nil {
			return "", false, err
		}
		tag, err := s.pool.Exec(ctx,
			`INSERT INTO short_links (code, tally_id, path, created_by) VALUES ($1, $2, $3, $4)
			 ON CONFLICT (tally_id, path) DO NOTHING`, code, t.ID, path, by)
		var pg *pgconn.PgError
		switch {
		case errors.As(err, &pg) && pg.Code == "23505":
			continue // the code is taken: try another
		case err != nil:
			return "", false, err
		case tag.RowsAffected() == 1:
			return code, true, nil
		}
		// Someone else made this page's link just now: read theirs.
	}
	return "", false, errors.New("short link: no free code")
}

// ShortLinkPath is where a code leads.
func (s *Store) ShortLinkPath(ctx context.Context, code string) (string, error) {
	var path string
	err := s.pool.QueryRow(ctx, `SELECT path FROM short_links WHERE code = $1`, code).Scan(&path)
	return path, err
}

func (a *App) handleShortLink(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	path := ""
	var err error
	if validShortCode(code) {
		path, err = a.store.ShortLinkPath(r.Context(), code)
	}
	switch {
	case err != nil && !isNotFound(err):
		internalError(w, "short link", err)
		return
	case path == "":
		recordShortLink(r.Context(), "unknown")
		a.notFound(w, r)
		return
	}
	recordShortLink(r.Context(), "opened")
	http.Redirect(w, r, path, http.StatusFound)
}

// shareURL is the link a share box shows for a page of this tally: the short
// one for admins (who are the only ones shown share boxes, so viewers never
// make links), else, or when making it fails, the full one.
func (a *App) shareURL(r *http.Request, tc tallyCtx, path string) string {
	long := baseURL(r) + path
	if !tc.IsAdmin() {
		return long
	}
	userID := ""
	if u := currentUser(r); u != nil {
		userID = u.ID
	}
	code, created, err := a.store.ShortLink(r.Context(), tc.Tally, userID, path)
	if err != nil {
		log.Printf("short link for %s: %v", path, err)
		return long
	}
	if created {
		recordShortLink(r.Context(), "created")
	}
	return baseURL(r) + "/s/" + code
}
