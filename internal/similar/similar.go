// Package similar finds texts about the same matter, by the words they share. Rare words count more
// than common ones. It runs here, no text leaves the house.
package similar

import (
	"math"
	"sort"
	"strings"
	"unicode"
)

// Doc is a text to compare with.
type Doc struct {
	Title string
	Text  string
}

// Match is a similar text.
type Match struct {
	Index int
	Score float64 // 0 to 1
}

var stop = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`aber alle allem allen aller alles also andere anderen auch bitte beim bereits danke dann dass deine deinen denn dich diese diesem diesen dieser dieses doch dort durch
		eine einem einen einer eines einfach etwas euch frau freundlichen geht gerade gern gruß grüße guten haben habe hallo hatte heute herr hier ihnen ihre ihrem ihren ihrer immer ist jemand jetzt kann kein keine
		keinen können lange leider mehr meine meinen mich mit morgen muss müssen nach nicht nichts noch nur oder ohne schon sehr seit sich sind soll sollte tag über unser unsere unserem unseren unter viele vielen
		vom vor war waren warum was weil weiter welche wenn werden wieder wird wurde zum zur zwei problem ticket mail`) {
		m[w] = true
	}
	return m
}()

// terms cuts a text into words. Endings are cut off, so that "Drucker" and "Druckers" are one.
func terms(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		r := []rune(w)
		if len(r) < 3 || stop[w] {
			continue
		}
		if len(r) > 7 {
			r = r[:7]
		} else if len(r) > 5 {
			r = r[:5]
		}
		out = append(out, string(r))
	}
	return out
}

func weights(d Doc) map[string]float64 {
	m := map[string]float64{}
	for _, t := range terms(d.Title) {
		m[t] += 3
	}
	for _, t := range terms(d.Text) {
		m[t]++
	}
	for t, v := range m {
		m[t] = 1 + math.Log(v)
	}
	return m
}

// Find returns the docs most like query, the best first, at most limit.
func Find(query Doc, docs []Doc, limit int) []Match {
	const enough = 0.18
	all := make([]map[string]float64, len(docs))
	seen := map[string]int{}
	for i, d := range docs {
		all[i] = weights(d)
		for t := range all[i] {
			seen[t]++
		}
	}
	rare := func(t string) float64 { return math.Log(1 + float64(len(docs)+1)/float64(seen[t]+1)) }
	length := func(m map[string]float64) float64 {
		sum := 0.0
		for t, v := range m {
			sum += v * rare(t) * v * rare(t)
		}
		return math.Sqrt(sum)
	}
	q := weights(query)
	size := length(q)
	var out []Match
	for i, d := range all {
		sum, shared := 0.0, 0
		for t, v := range q {
			if w, ok := d[t]; ok {
				sum += v * w * rare(t) * rare(t)
				shared++
			}
		}
		if n := size * length(d); shared >= 2 && n > 0 && sum/n >= enough {
			out = append(out, Match{i, sum / n})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out[:min(len(out), limit)]
}
