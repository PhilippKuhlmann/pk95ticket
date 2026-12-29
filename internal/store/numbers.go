package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// A ticket gets its number when it is made and keeps it for good: customers answer with it. The settings
// say what the numbers of new tickets look like; no number is used twice.

// firstNumber is added to the id where the count never begins anew: the first ticket is T-1001.
const firstNumber = 1000

// DefaultNumber is the format of a number, unless the owner wants another one.
const DefaultNumber = "T-{NR}"

const maxNumber = 30 // characters of a number

// NumberParts are the places in a format, with the digits each of them takes.
var numberParts = map[string]string{"{JAHR}": "2006", "{JJ}": "06", "{MONAT}": "01", "{TAG}": "02"}

var numberLiteral = regexp.MustCompile(`^[A-Za-z0-9._-]*$`)

// CheckNumber says what is wrong with a format, "" = nothing.
func CheckNumber(format, restart string, digits int) string {
	rest := format
	for part := range numberParts {
		rest = strings.ReplaceAll(rest, part, "")
	}
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(format, p) {
				return true
			}
		}
		return false
	}
	year, month, day := has("{JAHR}", "{JJ}"), has("{MONAT}"), has("{TAG}")
	switch {
	case strings.Count(format, "{NR}") != 1:
		return "Genau einmal muss {NR} vorkommen, die laufende Nummer."
	case !numberLiteral.MatchString(strings.ReplaceAll(rest, "{NR}", "")):
		return "Erlaubt sind Buchstaben ohne Umlaute, Ziffern, Punkt, Binde- und Unterstrich und die Platzhalter."
	case strings.ContainsAny(format[:1]+format[len(format)-1:], "._-"):
		return "Am Anfang und am Ende muss ein Buchstabe, eine Ziffer oder ein Platzhalter stehen."
	case len(formatNumber(format, time.Now(), 1, max(digits, 6))) > maxNumber:
		return fmt.Sprintf("Das wird zu lang, höchstens %d Zeichen.", maxNumber)
	case restart == "year" && !year, restart == "month" && !(year && month), restart == "day" && !(year && month && day):
		return "Beginnt die Zählung neu, muss das Datum so weit in der Nummer stehen. Sonst gäbe es Nummern doppelt."
	}
	return ""
}

func formatNumber(format string, at time.Time, n int64, digits int) string {
	for part, layout := range numberParts {
		format = strings.ReplaceAll(format, part, at.Format(layout))
	}
	return strings.ReplaceAll(format, "{NR}", fmt.Sprintf("%0*d", digits, n))
}

// NumberPattern finds numbers in a text, for the browser: the usual ones and those of the format. A format
// of nothing but digits is left out, it would find every number.
func (set Settings) NumberPattern() string {
	out := `T-\d{4,9}`
	if set.NumberFormat == DefaultNumber || strings.Trim(set.NumberFormat, "0123456789") == "{NR}" {
		return out
	}
	own := regexp.QuoteMeta(set.NumberFormat)
	for part, layout := range numberParts {
		own = strings.ReplaceAll(own, regexp.QuoteMeta(part), fmt.Sprintf(`\d{%d}`, len(layout)))
	}
	return strings.ReplaceAll(own, regexp.QuoteMeta("{NR}"), `\d+`) + "|" + out
}

// numberPeriods are how long a count goes on before it begins anew.
var numberPeriods = map[string]string{"year": "2006", "month": "2006-01", "day": time.DateOnly}

type numberCount struct {
	Period string `json:"period"`
	Last   int64  `json:"last"`
}

// giveNumber gives a new ticket its number.
func (s *Store) giveNumber(ctx context.Context, q querier, id int64) error {
	set, err := s.settings(ctx, q)
	if err != nil {
		return err
	}
	now, n := s.now(), id+firstNumber
	layout := numberPeriods[set.NumberRestart]
	var count numberCount
	if layout != "" {
		if _, err := readValue(ctx, q, "ticket.count", &count); err != nil {
			return err
		}
		if period := set.NumberRestart + " " + now.Format(layout); count.Period != period {
			count = numberCount{Period: period}
		}
		n = count.Last + 1
	}
	number := formatNumber(set.NumberFormat, now, n, set.NumberDigits)
	for try := 2; ; try++ { // taken only if the format was another one before
		var taken bool
		if err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM tickets WHERE number = ? COLLATE NOCASE)", number).Scan(&taken); err != nil {
			return err
		}
		if !taken {
			break
		}
		if layout != "" {
			n++
			number = formatNumber(set.NumberFormat, now, n, set.NumberDigits)
		} else {
			number = fmt.Sprintf("%s-%d", formatNumber(set.NumberFormat, now, n, set.NumberDigits), try)
		}
	}
	if layout != "" {
		count.Last = n
		if err := s.setValue(ctx, q, "ticket.count", count); err != nil {
			return err
		}
	}
	_, err = q.ExecContext(ctx, "UPDATE tickets SET number = ? WHERE id = ?", number, id)
	return err
}

// Number is the number of a ticket, "" if there is no such ticket.
func (s *Store) Number(ctx context.Context, id int64) string {
	var number string
	_ = s.db.QueryRowContext(ctx, "SELECT number FROM tickets WHERE id = ?", id).Scan(&number)
	return number
}

// ByNumber finds a ticket by its number, 0 = none.
func (s *Store) ByNumber(ctx context.Context, number string) (id int64, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT id FROM tickets WHERE number = ? COLLATE NOCASE AND number <> ''", number).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// NextNumbers are what {NR} would be for the next ticket, by when the count begins anew.
func (s *Store) NextNumbers(ctx context.Context) (map[string]int64, error) {
	var id int64
	if err := s.db.QueryRowContext(ctx, "SELECT "+nextID).Scan(&id); err != nil {
		return nil, err
	}
	var count numberCount
	if _, err := readValue(ctx, s.db, "ticket.count", &count); err != nil {
		return nil, err
	}
	out := map[string]int64{"": id + firstNumber}
	for restart, layout := range numberPeriods {
		out[restart] = 1
		if count.Period == restart+" "+s.now().Format(layout) {
			out[restart] = count.Last + 1
		}
	}
	return out, nil
}
