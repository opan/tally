package main

import "slices"

// Day types (RFC-012). A play day is a Mabar unless an admin says otherwise;
// points count the same on every type, and each award picks which types it
// counts. A new type: add it here, to the CHECK on rounds.kind in
// schema.sql, and a day.kind.<type> label in both locales.
const DayMabar = "mabar"

var dayKinds = []string{DayMabar, "sparing"}

func validDayKind(k string) bool { return slices.Contains(dayKinds, k) }

// readDayKind is a form's day type; empty means Mabar.
func readDayKind(v string) (string, bool) {
	if v == "" {
		return DayMabar, true
	}
	return v, validDayKind(v)
}
