package happenings

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/felipeafreitas/agregado/internal/stories"
)

// Several issues announcing one thing are one Happening (#290, ADR-0018).
// The rules here pick the stored Happenings an entry could be; a model
// confirms each, and Merge joins the two.

// Stored is a stored Happening with every original headline it was
// announced under, oldest issue first.
type Stored struct {
	Happening
	Headlines []string
}

// MaxCandidates caps the model calls one entry can cost.
const MaxCandidates = 5

// Candidates are the stored Happenings entry could be: at the same venue, on
// overlapping dates. Those with its link or its headline come first. An entry
// that is date unclear, or whose venue is not known, has none.
func Candidates(entry Happening, stored []Stored) []Stored {
	at := readVenue(entry.Venue)
	var out []Stored
	for _, s := range stored {
		if entry.When.overlaps(s.When) && at.same(readVenue(s.Venue)) {
			out = append(out, s)
		}
	}
	unlikely := func(s Stored) int {
		sameHeadline := func(h string) bool { return h != "" && strings.EqualFold(h, entry.Announced.Headline) }
		switch {
		case stories.SameLink(s.URL, entry.URL):
			return 0
		case slices.ContainsFunc(s.Headlines, sameHeadline):
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b Stored) int { return unlikely(a) - unlikely(b) })
	return out[:min(len(out), MaxCandidates)]
}

// Merge is the stored Happening once entry, confirmed to be the same, has
// announced it too. It keeps what is stored and fills in what is missing.
// Its dates are those of both: a stated opening or end takes the place of one
// the other issue does not state, an issue that gives no end, or an earlier
// one, never shortens a run with a stated end, and one that names a later end
// extends it.
func Merge(stored Stored, entry Happening) Happening {
	h := stored.Happening
	h.Description = cmp.Or(h.Description, entry.Description)
	h.Venue = cmp.Or(h.Venue, entry.Venue)
	h.District = cmp.Or(h.District, entry.District)
	h.URL = cmp.Or(h.URL, entry.URL)
	h.Time = cmp.Or(h.Time, entry.Time)
	h.When = h.When.and(entry.When)
	h.Announced = entry.Announced
	return h
}

// overlaps reports whether both are on on some day.
func (w When) overlaps(o When) bool {
	switch {
	case w.Unclear() || o.Unclear():
		return false
	case w.Run() && o.Run():
		return !w.Start.After(o.End) && !o.Start.After(w.End)
	case w.Run():
		return o.overlaps(w)
	}
	return slices.ContainsFunc(w.Days, func(d time.Time) bool {
		if o.Run() {
			return Period{Start: o.Start, End: o.End}.holds(d)
		}
		return slices.ContainsFunc(o.Days, d.Equal)
	})
}

// and is every day of w and of o. What only one of them states, when it opens
// or that it ends, is that one's: the other's is a guess from its issue's
// period.
func (w When) and(o When) When {
	start, noStart := w.Start, w.NoStart && o.NoStart
	if (w.NoStart && !o.NoStart) || (w.NoStart == o.NoStart && o.Start.Before(start)) {
		start = o.Start
	}
	days := slices.Concat(w.Days, o.Days)
	days = slices.DeleteFunc(days, func(d time.Time) bool { return d.Before(start) })
	slices.SortFunc(days, time.Time.Compare)
	days = slices.Compact(days)
	if !w.Run() && !o.Run() {
		both := on(days)
		both.NoStart = noStart
		both.NoEnd = w.NoEnd && o.NoEnd && !both.Run()
		return both
	}

	end, noEnd := w.End, w.NoEnd && o.NoEnd
	if (w.NoEnd && !o.NoEnd) || (w.NoEnd == o.NoEnd && o.End.After(end)) {
		end = o.End
	}
	if n := len(days); n > 0 {
		end = later(end, days[n-1]) // it is on that day, whatever its end
	}
	both := When{Start: start, End: end, NoStart: noStart, NoEnd: noEnd}
	if !noEnd && end.Before(start.AddDate(0, 0, MaxDays)) {
		for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
			both.Days = append(both.Days, d)
		}
	}
	return both
}

// venue is a venue as written, as the names it gives: "Großer Saal,
// Philharmonie" is two, and each narrows down the other.
type venue []venueName

// venueName is a name without spaces, accents, filler words, or the parts of
// the city, which are kept apart in quarters.
type venueName struct {
	name     string
	words    []string // name's, in order
	quarters []string
}

var (
	venueSeparatorRe = regexp.MustCompile(`[,;|/()·•\n]|\s[-–—]\s`)
	// foldLetters writes ä, ae and a alike, so an English issue's "Koepenick"
	// is "Köpenick".
	foldLetters = strings.NewReplacer("ä", "a", "ö", "o", "ü", "u", "ß", "ss", "ae", "a", "oe", "o", "ue", "u",
		"é", "e", "è", "e", "ê", "e", "á", "a", "à", "a", "â", "a", "ó", "o", "ô", "o", "í", "i", "ç", "c", "ñ", "n")
	venueFiller = wordSet("the at in of der die das dem den des am an im zu zum zur berlin berliner")
	// quarterNames are Berlin's boroughs and the quarters newsletters name.
	quarterNames = wordSet("mitte friedrichshain kreuzberg pankow charlottenburg wilmersdorf spandau steglitz zehlendorf " +
		"tempelhof schöneberg neukölln treptow köpenick marzahn hellersdorf lichtenberg reinickendorf prenzlauerberg " +
		"wedding moabit tiergarten weißensee gesundbrunnen friedenau lichtenrade dahlem wannsee adlershof tegel " +
		"rummelsburg schöneweide oberschöneweide niederschöneweide karlshorst hohenschönhausen grunewald westend britz rixdorf")
	// genericWords say what kind of place a venue is, or where, not which.
	genericWords = wordSet("theater theatre bühne stage kino cinema museum museen galerie gallery kunsthalle ausstellung halle hall " +
		"haus house saal säle raum studio studios atelier ateliers werkstatt club klub bar kneipe pub café restaurant biergarten hotel " +
		"kirche church dom kathedrale cathedral kapelle chapel kloster synagoge moschee tempel rathaus schloss palais palast palace burg " +
		"turm tower bibliothek library bücherei buchhandlung schule school universität university akademie academy institut institute " +
		"zentrum center centre kulturhaus kulturzentrum forum arena stadion stadium oper opera konzerthaus philharmonic " +
		"park garten garden wald see lake insel island ufer kanal hafen hof yard platz square straße street allee brücke bridge markt " +
		"market markthalle flohmarkt weihnachtsmarkt bahnhof station s u kiez freibad strandbad schwimmbad zoo sankt st saint " +
		"alt alte altes alter neu neue neues neuer new old groß große großes großer klein kleine kleines kleiner great small " +
		"nord süd ost west north south east nördlich südlich open air freilichtbühne online verschiedene orte various venues locations " +
		"für for und and vor bei unter " +
		// Localities that quarterNames leaves out.
		"schmargendorf halensee friedrichsfelde plänterwald frohnau kaulsdorf mahlsdorf biesdorf marienfelde mariendorf lankwitz " +
		"lichterfelde siemensstadt haselhorst gatow kladow staaken buckow rudow gropiusstadt hermsdorf waidmannslust wittenau " +
		"heiligensee müggelheim grünau altglienicke bohnsdorf johannisthal baumschulenweg karow blankenburg heinersdorf " +
		"niederschönhausen rosenthal fennpfuhl malchow wartenberg falkenberg nikolassee hansaviertel borsigwalde lübars " +
		"konradshöhe alexanderplatz")
)

func wordSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(words) {
		set[foldLetters.Replace(w)] = true
	}
	return set
}

// readVenue reads the names a venue is written with. A part that is only a
// place in the city, or an address after the first part, names nothing.
func readVenue(s string) venue {
	var v venue
	for i, part := range venueSeparatorRe.Split(s, -1) {
		if i > 0 && strings.ContainsFunc(part, unicode.IsNumber) {
			continue
		}
		if n := readVenueName(part); n.name != "" {
			v = append(v, n)
		}
	}
	return v
}

func readVenueName(s string) venueName {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1 // the accent of a decomposed letter
		}
		return unicode.ToLower(r)
	}, s)
	words := strings.FieldsFunc(foldLetters.Replace(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	var n venueName
	for i := 0; i < len(words); i++ {
		word := words[i]
		if i+1 < len(words) && quarterNames[word+words[i+1]] {
			word += words[i+1] // "Prenzlauer Berg"
			i++
		}
		switch {
		case quarterNames[word]:
			n.quarters = append(n.quarters, word)
		case !venueFiller[word]:
			n.words = append(n.words, word)
		}
	}
	n.name = strings.Join(n.words, "")
	return n
}

// same reports whether one gives every name the other does.
func (v venue) same(o venue) bool {
	if len(v) > len(o) {
		v, o = o, v
	}
	return len(v) > 0 && !slices.ContainsFunc(v, func(n venueName) bool { return !slices.ContainsFunc(o, n.same) })
}

// same compares two names: one may be the start of the other, as "Volksbühne"
// is of "Volksbühne am Rosa-Luxemburg-Platz". Different quarters tell
// namesakes apart, as in "Rathaus Schöneberg" and "Rathaus Neukölln". A name
// in another language is another name.
func (n venueName) same(o venueName) bool {
	return (n.name == o.name || n.starts(o) || o.starts(n)) && (len(n.quarters) == 0 || len(o.quarters) == 0 ||
		slices.ContainsFunc(n.quarters, func(q string) bool { return slices.Contains(o.quarters, q) }))
}

// starts reports whether o's first words are n, unless n is only generic
// words, which many venues start with.
func (n venueName) starts(o venueName) bool {
	if !slices.ContainsFunc(n.words, func(w string) bool { return !genericWords[w] && strings.ContainsFunc(w, unicode.IsLetter) }) {
		return false
	}
	start := ""
	for _, w := range o.words {
		if start += w; start == n.name {
			return true
		}
	}
	return false
}
