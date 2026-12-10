package main

import "net/http"

// themeCookie holds the viewer's chosen colour theme. With no cookie the
// page follows the device's light or dark setting (prefers-color-scheme).
const themeCookie = "tally_theme"

// requestTheme is "light" or "dark" when the viewer chose one, else "" to
// follow the device.
func requestTheme(r *http.Request) string {
	if c, err := r.Cookie(themeCookie); err == nil && (c.Value == "light" || c.Value == "dark") {
		return c.Value
	}
	return ""
}

// handleSetTheme stores the theme picked in the header (light, dark, or auto
// to follow the device again) and goes back to the page it was picked on.
func (a *App) handleSetTheme(w http.ResponseWriter, r *http.Request) {
	c := &http.Cookie{
		Name:     themeCookie,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r),
	}
	switch mode := r.PathValue("mode"); mode {
	case "light", "dark":
		c.Value, c.MaxAge = mode, 365*24*3600
	default: // "auto", or anything else: forget the choice
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
	http.Redirect(w, r, nextOrHome(r.URL.Query().Get("next")), http.StatusSeeOther)
}
