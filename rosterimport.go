package main

import (
	"strings"
	"unicode"
)

// Member list import (RFC-006 §5.3): the first sheet of an .xlsx with a
// header row naming the columns: Nama (required), Level, Gender or L/P,
// Status. Other columns are ignored, so a club's own spreadsheet works as it
// is. An empty cell never clears a value.

const rosterHeaderRows = 10 // how far down the header row may be

// Column names, compared lowercased with everything but letters and digits
// removed ("L/P" is "lp", "Jenis Kelamin" is "jeniskelamin").
var rosterHeaders = map[string]string{
	"nama": "name", "name": "name", "namapemain": "name", "pemain": "name", "player": "name", "playername": "name", "namalengkap": "name", "fullname": "name",
	"level": "level", "lvl": "level", "tingkat": "level", "grade": "level",
	"gender": "gender", "jeniskelamin": "gender", "kelamin": "gender", "jk": "gender", "lp": "gender", "sex": "gender", "mf": "gender",
	"status": "status", "keanggotaan": "status", "membership": "status", "anggotatamu": "status", "memberguest": "status",
}

var rosterGenders = map[string]string{
	"l": GenderMale, "lk": GenderMale, "laki": GenderMale, "lakilaki": GenderMale, "pria": GenderMale, "cowok": GenderMale, "cowo": GenderMale,
	"m": GenderMale, "male": GenderMale, "man": GenderMale,
	"p": GenderFemale, "pr": GenderFemale, "perempuan": GenderFemale, "wanita": GenderFemale, "cewek": GenderFemale, "cewe": GenderFemale,
	"w": GenderFemale, "f": GenderFemale, "female": GenderFemale, "woman": GenderFemale,
}

var rosterStatuses = map[string]string{
	"anggota": Member, "member": Member,
	"tamu": Guest, "guest": Guest, "nonmember": Guest, "nonanggota": Guest, "bukananggota": Guest,
}

func rosterWord(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// rosterSkip is a row the import can't use, with the reason as a locale key
// under "roster.skip_" and its arguments.
type rosterSkip struct {
	Row  int
	Name string
	Key  string
	Args []any
}

type rosterParse struct {
	Rows    []RosterRow
	Skipped []rosterSkip
	Columns []string // fields found: "name", "level", "gender", "status"
	Err     string   // a locale key under "roster.err_" when the sheet can't be used at all
}

// parseRosterSheet reads a member list. Levels are matched to the tally's,
// ignoring case, and stored as the tally spells them.
func parseRosterSheet(g *sheetGrid, levels []string) *rosterParse {
	out := &rosterParse{}
	head, cols := 0, map[string]int{}
	for r := 1; r <= min(g.Rows, rosterHeaderRows) && head == 0; r++ {
		found := map[string]int{}
		for c := 1; c <= g.Cols; c++ {
			if f, ok := rosterHeaders[rosterWord(g.Cell(r, c))]; ok {
				if _, dup := found[f]; !dup {
					found[f] = c
				}
			}
		}
		if _, ok := found["name"]; ok {
			head, cols = r, found
		}
	}
	if head == 0 {
		out.Err = "no_name"
		return out
	}
	for _, f := range []string{"name", "level", "gender", "status"} {
		if _, ok := cols[f]; ok {
			out.Columns = append(out.Columns, f)
		}
	}
	if g.Rows-head > maxRosterBatch {
		out.Err = "too_many"
		return out
	}
	cell := func(r int, f string) string {
		if c, ok := cols[f]; ok {
			return strings.TrimSpace(g.Cell(r, c))
		}
		return ""
	}
	seen := map[string]int{}
	for r := head + 1; r <= g.Rows; r++ {
		name := normName(cell(r, "name"))
		lvl, gen, st := cell(r, "level"), cell(r, "gender"), cell(r, "status")
		skip := func(key string, args ...any) {
			out.Skipped = append(out.Skipped, rosterSkip{Row: r, Name: name, Key: key, Args: args})
		}
		if name == "" {
			if lvl != "" || gen != "" || st != "" {
				skip("no_name")
			}
			continue
		}
		if tooLong(name, maxPlayerNameLen) {
			skip("name_long", maxPlayerNameLen)
			continue
		}
		key := strings.ToLower(name)
		if first, ok := seen[key]; ok {
			skip("duplicate", first)
			continue
		}
		row := RosterRow{Name: name}
		if lvl != "" {
			i := levelIndex(levels, cleanLevel(lvl))
			if i < 0 {
				if len(levels) == 0 {
					skip("no_levels", lvl)
				} else {
					skip("level", lvl, strings.Join(levels, ", "))
				}
				continue
			}
			row.Level = levels[i]
		}
		if gen != "" {
			v, ok := rosterGenders[rosterWord(gen)]
			if !ok {
				skip("gender", gen)
				continue
			}
			row.Gender = v
		}
		if st != "" {
			v, ok := rosterStatuses[rosterWord(st)]
			if !ok {
				skip("status", st)
				continue
			}
			row.Membership = v
		}
		seen[key] = r
		out.Rows = append(out.Rows, row)
	}
	if len(out.Rows) == 0 && len(out.Skipped) == 0 {
		out.Err = "no_rows"
	}
	return out
}

// checkRosterRows re-checks rows coming back from the preview form; levels
// are checked by the store against the tally.
func checkRosterRows(rows []RosterRow) bool {
	if len(rows) == 0 || len(rows) > maxRosterBatch {
		return false
	}
	seen := map[string]bool{}
	for _, row := range rows {
		key := strings.ToLower(row.Name)
		if row.Name == "" || normName(row.Name) != row.Name || tooLong(row.Name, maxPlayerNameLen) || seen[key] ||
			!validGender(row.Gender) || !validMembership(row.Membership) || tooLong(row.Level, maxLevelLen) {
			return false
		}
		seen[key] = true
	}
	return true
}
