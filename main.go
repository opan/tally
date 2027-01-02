package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"image/jpeg"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	_ "time/tzdata" // embed the tz database so Asia/Jakarta always resolves

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed templates
var tmplFS embed.FS

//go:embed static
var staticEmbed embed.FS

//go:embed schema.sql
var schemaSQL string

func main() {
	loadDotenv(".env") // local-dev convenience; Docker uses compose env_file

	dsn := env("DATABASE_URL", "postgres://tally:tally@localhost:5432/tally?sslmode=disable")
	port := env("PORT", "8080")

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatalf("connect db: %v", err)
	}
	defer pool.Close()

	if err := waitForDB(ctx, pool); err != nil {
		log.Fatalf("database not ready: %v", err)
	}
	if _, err := pool.Exec(ctx, schemaSQL); err != nil {
		log.Fatalf("apply schema: %v", err)
	}
	log.Print("database ready, schema applied")

	otelShutdown, otelOn := initOTel(ctx)
	if otelOn {
		registerBusinessMetrics(&Store{pool: pool})
		log.Print("otel metrics: enabled (OTLP export)")
	} else {
		log.Print("otel metrics: disabled (set OTEL_EXPORTER_OTLP_ENDPOINT to enable)")
	}

	aio, err := NewAioAuthFromEnv()
	if err != nil {
		log.Fatalf("login config: %v", err)
	}
	if aio.Enabled() {
		log.Printf("login: through all-in-one (%s)", aio.issuer)
	} else {
		log.Print("login: local username/password (set AUTH_PROVIDER=aio to log in through all-in-one)")
	}

	app := &App{store: &Store{pool: pool}, aio: aio, tmpl: buildTemplates(), guideVer: guideVersion(), guideSizes: guideImageSizes(), guard: newSubmitGuard(24 * time.Hour), assetVer: assetVersion("static/style.css", "static/app.js", "static/poster.js", "static/vendor/html-to-image.js")}

	app.inviteTTL, app.invitesPerDay = inviteSettings()

	staticFS, err := fs.Sub(staticEmbed, "static")
	if err != nil {
		log.Fatalf("static fs: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", app.handleHome)
	mux.HandleFunc("GET /lang/{lang}", app.handleSetLang)
	mux.HandleFunc("GET /theme/{mode}", app.handleSetTheme)
	mux.HandleFunc("GET /register", app.handleRegisterForm)
	mux.HandleFunc("POST /register", app.handleRegister)
	mux.HandleFunc("GET /login", app.handleLoginForm)
	mux.HandleFunc("POST /login", app.handleLogin)
	mux.HandleFunc("POST /logout", app.handleLogout)
	mux.HandleFunc("GET /auth/login", app.handleAuthLogin)
	mux.HandleFunc("GET /auth/callback", app.handleAuthCallback)
	mux.HandleFunc("GET /akun", app.handleAccount)
	// Read-only site admin pages; aio decides who is an admin on every request.
	mux.HandleFunc("GET /admin", app.handleAdminUsers)
	mux.HandleFunc("GET /admin/users/{id}", app.handleAdminUser)
	mux.HandleFunc("GET /admin/tallies/{id}", app.handleAdminTally)
	mux.HandleFunc("GET /admin/tallies/{id}/seasons/{pid}", app.handleAdminSeason)
	mux.HandleFunc("GET /admin/tallies/{id}/players/{pid}", app.handleAdminPlayer)
	mux.HandleFunc("GET /admin/tallies/{id}/days/{rid}", app.handleAdminDay)
	// Player links (RFC-002): the invited user's side.
	mux.HandleFunc("POST /invites/{id}", app.handleInviteAnswer)
	mux.HandleFunc("POST /mutes/{tid}/delete", app.handleUnmute)
	mux.HandleFunc("POST /links/{pid}/unlink", app.handleUnlinkSelf)
	mux.HandleFunc("GET /panduan", app.handleGuide)
	mux.HandleFunc("GET /guide", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/panduan", http.StatusMovedPermanently)
	})
	mux.HandleFunc("POST /tallies", app.handleCreateTally)
	mux.HandleFunc("GET /t/{slug}", app.handleTally)
	mux.HandleFunc("GET /t/{slug}/players", app.handlePlayers)
	mux.HandleFunc("POST /t/{slug}/players", app.handleAddPlayers)
	mux.HandleFunc("POST /t/{slug}/players/{id}", app.handlePlayerAction)
	mux.HandleFunc("POST /t/{slug}/players/bulk", app.handleBulkPlayers)
	mux.HandleFunc("GET /t/{slug}/players/import", app.handleRosterImportForm)
	mux.HandleFunc("POST /t/{slug}/players/import", app.handleRosterImportPreview)
	mux.HandleFunc("GET /t/{slug}/players/import/sample", app.handleRosterSample)
	mux.HandleFunc("POST /t/{slug}/players/import/confirm", app.handleRosterImportConfirm)
	mux.HandleFunc("POST /t/{slug}/invites", app.handleSendInvite)
	mux.HandleFunc("GET /t/{slug}/periods", app.handlePeriods)
	mux.HandleFunc("POST /t/{slug}/periods", app.handleCreatePeriod)
	mux.HandleFunc("GET /t/{slug}/periods/{id}", app.handlePeriodDetail)
	mux.HandleFunc("GET /t/{slug}/periods/{id}/edit", app.handleEditPeriodForm)
	mux.HandleFunc("GET /t/{slug}/periods/{id}/import", app.handleImportForm)
	mux.HandleFunc("POST /t/{slug}/periods/{id}/import", app.handleImportPreview)
	mux.HandleFunc("POST /t/{slug}/periods/{id}/import/confirm", app.handleImportConfirm)
	mux.HandleFunc("POST /t/{slug}/periods/{id}", app.handleEditPeriod)
	mux.HandleFunc("GET /t/{slug}/penghargaan", app.handleSeasonAwards)
	mux.HandleFunc("POST /t/{slug}/penghargaan", app.handleCreateSeasonAward)
	mux.HandleFunc("GET /t/{slug}/penghargaan/new", app.handleNewSeasonAwardForm)
	mux.HandleFunc("GET /t/{slug}/penghargaan/{aid}", app.handleSeasonAward)
	mux.HandleFunc("GET /t/{slug}/penghargaan/{aid}/edit", app.handleEditSeasonAwardForm)
	mux.HandleFunc("POST /t/{slug}/penghargaan/{aid}/edit", app.handleEditSeasonAward)
	mux.HandleFunc("POST /t/{slug}/penghargaan/{aid}/delete", app.handleDeleteSeasonAward)
	mux.HandleFunc("POST /t/{slug}/penghargaan/{aid}/recount", app.handleRecountSeasonAward)
	mux.HandleFunc("GET /t/{slug}/penghargaan/{aid}/poster", app.handleSeasonAwardPoster)
	mux.HandleFunc("GET /t/{slug}/turnamen", app.handleTournaments)
	mux.HandleFunc("POST /t/{slug}/turnamen", app.handleCreateTournament)
	mux.HandleFunc("GET /t/{slug}/turnamen/new", app.handleNewTournament)
	mux.HandleFunc("GET /t/{slug}/turnamen/{tid}", app.handleTournament)
	mux.HandleFunc("GET /t/{slug}/turnamen/{tid}/edit", app.handleEditTournamentForm)
	mux.HandleFunc("POST /t/{slug}/turnamen/{tid}/edit", app.handleEditTournament)
	mux.HandleFunc("POST /t/{slug}/turnamen/{tid}/delete", app.handleDeleteTournament)
	mux.HandleFunc("GET /t/{slug}/turnamen/{tid}/k/new", app.handleNewCategory)
	mux.HandleFunc("POST /t/{slug}/turnamen/{tid}/k", app.handleCreateCategory)
	mux.HandleFunc("GET /t/{slug}/turnamen/{tid}/k/{cid}/edit", app.handleEditCategoryForm)
	mux.HandleFunc("POST /t/{slug}/turnamen/{tid}/k/{cid}/edit", app.handleEditCategory)
	mux.HandleFunc("POST /t/{slug}/turnamen/{tid}/k/{cid}/delete", app.handleDeleteCategory)
	mux.HandleFunc("GET /t/{slug}/turnamen/{tid}/k/{cid}/atur", app.handleCategorySetup)
	mux.HandleFunc("POST /t/{slug}/turnamen/{tid}/k/{cid}/pemain", app.handleAddCategoryPlayers)
	mux.HandleFunc("POST /t/{slug}/turnamen/{tid}/k/{cid}/pemain/simpan", app.handleSaveCategoryPlayers)
	mux.HandleFunc("POST /t/{slug}/turnamen/{tid}/k/{cid}/tim/jumlah", app.handleTeamCount)
	mux.HandleFunc("POST /t/{slug}/turnamen/{tid}/k/{cid}/tim", app.handleSaveTeams)
	mux.HandleFunc("POST /t/{slug}/turnamen/{tid}/k/{cid}/undi", app.handleDrawTeams)
	mux.HandleFunc("GET /t/{slug}/turnamen/{tid}/k/{cid}/undi", app.handleDrawReveal)
	mux.HandleFunc("POST /t/{slug}/turnamen/{tid}/k/{cid}/tukar", app.handleSwapPlayers)
	mux.HandleFunc("POST /t/{slug}/turnamen/{tid}/k/{cid}/tetapkan", app.handleFixTeams)
	mux.HandleFunc("GET /t/{slug}/periods/{id}/polls/new", app.handleNewPollForm)
	mux.HandleFunc("POST /t/{slug}/periods/{id}/polls/new", app.handleCreatePoll)
	mux.HandleFunc("GET /t/{slug}/polls/{pid}", app.handlePoll)
	mux.HandleFunc("GET /t/{slug}/polls/{pid}/poster", app.handlePollPoster)
	mux.HandleFunc("POST /t/{slug}/polls/{pid}/vote", app.handleVote)
	mux.HandleFunc("GET /t/{slug}/polls/{pid}/edit", app.handleEditPollForm)
	mux.HandleFunc("POST /t/{slug}/polls/{pid}/edit", app.handleEditPoll)
	mux.HandleFunc("POST /t/{slug}/polls/{pid}/status", app.handlePollStatus)
	mux.HandleFunc("POST /t/{slug}/polls/{pid}/delete", app.handleDeletePoll)
	mux.HandleFunc("POST /t/{slug}/periods/{id}/archive", app.handleArchivePeriod)
	mux.HandleFunc("GET /t/{slug}/play", app.handlePlay)
	mux.HandleFunc("GET /s/{code}", app.handleShortLink)
	mux.HandleFunc("POST /t/{slug}/rounds", app.handleCreateRound)
	mux.HandleFunc("GET /t/{slug}/rounds/{rid}", app.handleRound)
	mux.HandleFunc("POST /t/{slug}/rounds/{rid}/setup", app.handleRoundSetup)
	mux.HandleFunc("POST /t/{slug}/rounds/{rid}/kind", app.handleRoundKind)
	mux.HandleFunc("POST /t/{slug}/rounds/{rid}/shuffle", app.handleShuffle)
	mux.HandleFunc("POST /t/{slug}/rounds/{rid}/matches", app.handleAddMatch)
	mux.HandleFunc("POST /t/{slug}/rounds/{rid}/awards", app.handleAddAwards)
	mux.HandleFunc("POST /t/{slug}/rounds/{rid}/scores", app.handleAddScore)
	mux.HandleFunc("POST /t/{slug}/rounds/{rid}/extras", app.handleAddExtra)
	mux.HandleFunc("POST /t/{slug}/awards/{aid}/delete", app.handleDeleteAward)
	mux.HandleFunc("POST /t/{slug}/rounds/{rid}/fee", app.handleSetFee)
	mux.HandleFunc("POST /t/{slug}/rounds/{rid}/payments", app.handleAddPayment)
	mux.HandleFunc("POST /t/{slug}/payments/{id}/delete", app.handleUndoPayment)
	mux.HandleFunc("GET /t/{slug}/iuran", app.handlePayments)
	mux.HandleFunc("GET /t/{slug}/players/{pid}", app.handlePlayer)
	mux.HandleFunc("GET /t/{slug}/matches/{mid}/edit", app.handleEditMatchForm)
	mux.HandleFunc("POST /t/{slug}/matches/{mid}", app.handleMatchAction)
	mux.HandleFunc("GET /t/{slug}/poster", app.handlePoster)
	mux.HandleFunc("GET /t/{slug}/logo", app.handleLogo)
	mux.HandleFunc("POST /t/{slug}/branding", app.handleSaveBranding)
	mux.HandleFunc("GET /t/{slug}/settings", app.handleSettings)
	mux.HandleFunc("POST /t/{slug}/settings", app.handleSaveSettings)
	mux.HandleFunc("POST /t/{slug}/levels", app.handleLevelAction)
	mux.HandleFunc("POST /t/{slug}/boards", app.handleCreateBoard)
	mux.HandleFunc("POST /t/{slug}/boards/{id}", app.handleBoardAction)
	mux.HandleFunc("POST /t/{slug}/admins", app.handleAddAdmin)
	mux.HandleFunc("POST /t/{slug}/admins/{uid}/remove", app.handleRemoveAdmin)
	mux.HandleFunc("POST /t/{slug}/admins/{uid}/owner", app.handleTransferOwner)
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheStatic(http.FileServerFS(staticFS))))
	mux.HandleFunc("/", app.notFound)

	go pruneSessions(pool)

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           logRequests(securityHeaders(aio.origin(), app.withUser(otelMiddleware(mux)))),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server: %v", err)
		}
	}()
	log.Printf("tally listening on http://localhost:%s", port)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Print("shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
	_ = otelShutdown(shutCtx)
}

// securityHeaders sets conservative, app-wide response headers. The CSP is
// strict (default-src 'self'); it works because all CSS/JS is same-origin and
// there are no inline scripts/handlers. The favicon is a data: URI (img-src).
// base-uri allows 'self' because the poster export sets a same-origin <base>.
// formActionExtra is an additional origin forms may submit to. Logout posts
// to /logout, which redirects to all-in-one's end_session; browsers apply
// form-action to that redirect too, so with AUTH_PROVIDER=aio the aio origin
// must be listed or logout silently stops at tally.
func securityHeaders(formActionExtra string, next http.Handler) http.Handler {
	formAction := "form-action 'self'"
	if formActionExtra != "" {
		formAction += " " + formActionExtra
	}
	csp := "default-src 'self'; img-src 'self' data:; base-uri 'self'; " + formAction + "; frame-ancestors 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// pruneSessions deletes expired sessions at startup and hourly thereafter.
func pruneSessions(pool *pgxpool.Pool) {
	for {
		if n, err := (&Store{pool: pool}).DeleteExpiredSessions(context.Background()); err != nil {
			log.Printf("session cleanup: %v", err)
		} else if n > 0 {
			log.Printf("session cleanup: removed %d expired", n)
		}
		time.Sleep(time.Hour)
	}
}

func waitForDB(ctx context.Context, pool *pgxpool.Pool) error {
	deadline := time.Now().Add(30 * time.Second)
	for {
		if err := pool.Ping(ctx); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out after 30s")
		}
		time.Sleep(time.Second)
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// assetVersion returns a short content hash of the given embedded static files,
// appended as ?v=... to asset URLs so a deploy busts caches when bytes change.
func assetVersion(paths ...string) string {
	h := sha256.New()
	for _, p := range paths {
		b, err := staticEmbed.ReadFile(p)
		if err != nil {
			log.Printf("asset version: %s: %v", p, err)
			continue
		}
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))[:10]
}

// guideVersion hashes the user guide's screenshots, so regenerating them
// busts browser caches without touching the CSS/JS version.
func guideVersion() string {
	var paths []string
	_ = fs.WalkDir(staticEmbed, "static/guide", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			paths = append(paths, p)
		}
		return err
	})
	return assetVersion(paths...)
}

type imgSize struct{ W, H int }

// guideImageSizes reads each guide screenshot's size from its JPEG header, so
// the guide can reserve the space: lazy images that load while a jump link
// scrolls would otherwise push the target down.
func guideImageSizes() map[string]imgSize {
	sizes := map[string]imgSize{}
	_ = fs.WalkDir(staticEmbed, "static/guide", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".jpg") {
			return err
		}
		f, err := staticEmbed.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		if c, err := jpeg.DecodeConfig(f); err == nil {
			sizes[strings.TrimSuffix(strings.TrimPrefix(p, "static/guide/"), ".jpg")] = imgSize{c.Width, c.Height}
		}
		return nil
	})
	return sizes
}

// cacheStatic marks versioned asset responses (requested with ?v=) as immutable.
func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		next.ServeHTTP(w, r)
	})
}

// loadDotenv reads simple KEY=VALUE lines from a .env file (if present) and sets
// any variables not already in the environment. Missing file is fine.
func loadDotenv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, sw.status, time.Since(start).Round(time.Millisecond))
	})
}
