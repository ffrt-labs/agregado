package happenings

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// weekdaySet is a set of time.Weekday.
type weekdaySet uint8

func (s weekdaySet) has(d time.Weekday) bool { return s&(1<<d) != 0 }

func (s *weekdaySet) add(d time.Weekday) { *s |= 1 << d }

// namedDate is a date as the words spell it out: a day and month, a year
// (0 when left out) and the weekdays beside it.
type namedDate struct {
	day      int
	month    time.Month
	year     int
	weekdays weekdaySet
}

func (n namedDate) is(d time.Time) bool {
	return d.Day() == n.day && d.Month() == n.month && (n.year == 0 || d.Year() == n.year)
}

// within is n as a day from from to until.
func (n namedDate) within(from, until time.Time) (time.Time, bool) {
	for year := from.Year(); year <= until.Year(); year++ {
		d := time.Date(year, n.month, n.day, 0, 0, 0, 0, time.UTC)
		if n.is(d) && !d.Before(from) && !d.After(until) {
			return d, true
		}
	}
	return time.Time{}, false
}

func (n namedDate) String() string {
	if n.year == 0 {
		return fmt.Sprintf("%d %s", n.day, n.month)
	}
	return fmt.Sprintf("%d %s %d", n.day, n.month, n.year)
}

// words are the dates and weekdays read from an entry's date words, German
// or English.
type words struct {
	dates []namedDate
	// all are every weekday named. Of those not beside a date, opening are
	// the days it is on ("Fr, Sa, So - bis 3.1."), and last is the day it
	// ends ("bis So").
	all, opening, last weekdaySet
	// maybeDate marks digits that could be a date ("Sa 20.12").
	maybeDate bool
}

// onlyWeekdays reports whether weekdays are all the words say of when.
func (w words) onlyWeekdays() bool { return w.all != 0 && len(w.dates) == 0 && !w.maybeDate }

// loose are the weekdays not beside a date.
func (w words) loose() weekdaySet { return w.opening | w.last }

const monthNames = `jan(?:uary|uar)?|feb(?:ruary|ruar)?|mar(?:ch)?|märz?|maerz|apr(?:il)?|may|mai|june?|juni|july?|juli|` +
	`aug(?:ust)?|sept?(?:ember)?|oct(?:ober)?|okt(?:ober)?|nov(?:ember)?|dec(?:ember)?|dez(?:ember)?`

var (
	isoDateRe     = regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})\b`)
	numericDateRe = regexp.MustCompile(`\b(\d{1,2})\.\s?(\d{1,2})\.(?:\s?(\d{4})\b|(\d{2})\b)?`)
	dayMonthRe    = regexp.MustCompile(`(?i)\b(\d{1,2})(?:\.|st|nd|rd|th)?\s*(?:of\s+)?(` + monthNames + `)\b\.?(?:\s+(\d{4})\b)?`)
	monthDayRe    = regexp.MustCompile(`(?i)\b(` + monthNames + `)\b\.?\s+(\d{1,2})(?:st|nd|rd|th)?\b(?:,?\s+(\d{4})\b)?`)
	maybeDateRe   = regexp.MustCompile(`(?i)\b(\d{1,2})[./](\d{1,2})\b(\s*(?:uhr|h|am|pm)\b)?`)

	// The two-letter German weekdays are also words ("so", "do"), so they
	// count only when capitalised.
	weekdayRe = regexp.MustCompile(`\b(?:(Mo|MO|Di|DI|Mi|MI|Do|DO|Fr|FR|Sa|SA|So|SO)\b|` +
		`(?i:(montag|dienstag|mittwoch|donnerstag|freitag|samstag|sonnabend|sonntag|` +
		`monday|tuesday|wednesday|thursday|friday|saturday|sunday)\p{L}*|` +
		`(mon|tues?|wed|thu(?:rs?)?|fri|sat|sun)\b))\.?`)

	// closedRe marks weekdays as closing days, which say nothing about the
	// days it is on.
	closedRe = regexp.MustCompile(`(?i)außer|ausser|geschlossen|ruhetag|except|closed`)

	listedRe    = regexp.MustCompile(`(?i)^[\s,/+&]*(?:und|and|oder|or|u\.)?\s*$`)
	throughRe   = regexp.MustCompile(`(?i)^\s*(?:-|bis|to|through|till|until)\s*$`)
	besideRe    = regexp.MustCompile(`(?i)^[\s,]*(?:(?:den|der|dem|the|am|on)\s+)?(?:the\s+)?$`)
	untilRe     = regexp.MustCompile(`(?i)\b(?:bis|until|till|through|to)\s+(?:einschließlich\s+|zum\s+)?$`)
	fromRe      = regexp.MustCompile(`(?i)\b(?:ab|from|since|seit|starting)\s+$`)
	parenRe     = regexp.MustCompile(`^\s*\(\s*$`)
	weekdayKeys = map[string]time.Weekday{
		"mo": time.Monday, "di": time.Tuesday, "tu": time.Tuesday, "mi": time.Wednesday, "we": time.Wednesday,
		"do": time.Thursday, "th": time.Thursday, "fr": time.Friday, "sa": time.Saturday, "so": time.Sunday, "su": time.Sunday,
	}
	monthKeys = map[string]time.Month{
		"jan": 1, "feb": 2, "mar": 3, "mär": 3, "mae": 3, "apr": 4, "may": 5, "mai": 5, "jun": 6, "jul": 7,
		"aug": 8, "sep": 9, "oct": 10, "okt": 10, "nov": 11, "dec": 12, "dez": 12,
	}
)

// token is one date or one group of weekdays in the words, by its bytes.
type token struct {
	start, end int
	weekdays   weekdaySet
	date       *namedDate
}

// readWords reads the dates and weekdays quote names. A weekday belongs to
// the date beside it ("So, 20.12.", "20.12. (So)"); "Fr-So" names the days
// between too.
func readWords(quote string) words {
	quote = plain(quote)
	var out words
	tokens, rest := dateTokens(quote)
	for _, m := range maybeDateRe.FindAllStringSubmatch(rest, -1) {
		day, _ := strconv.Atoi(m[1])
		month, _ := strconv.Atoi(m[2])
		out.maybeDate = out.maybeDate || (m[3] == "" && realDay(day, month))
	}
	if !closedRe.MatchString(quote) {
		tokens = append(tokens, weekdayTokens(quote)...)
	}
	slices.SortFunc(tokens, func(a, b token) int { return a.start - b.start })

	// used marks weekdays that belong to a date.
	used := make([]bool, len(tokens))
	for i := range tokens {
		if tokens[i].date == nil {
			continue
		}
		if i > 0 && tokens[i-1].date == nil && besideRe.MatchString(quote[tokens[i-1].end:tokens[i].start]) {
			tokens[i].date.weekdays, used[i-1] = tokens[i-1].weekdays, true
		} else if i+1 < len(tokens) && tokens[i+1].date == nil && parenRe.MatchString(quote[tokens[i].end:tokens[i+1].start]) {
			tokens[i].date.weekdays, used[i+1] = tokens[i+1].weekdays, true
		}
	}
	for i, t := range tokens {
		if t.date != nil {
			out.dates = append(out.dates, *t.date)
			continue
		}
		out.all |= t.weekdays
		switch before := quote[:t.start]; {
		case used[i], fromRe.MatchString(before):
		case untilRe.MatchString(before):
			out.last |= t.weekdays
		default:
			out.opening |= t.weekdays
		}
	}
	return out
}

// dateTokens finds the dates spelled out in quote, and returns it with them
// blanked.
func dateTokens(quote string) ([]token, string) {
	var tokens []token
	rest := quote
	find := func(re *regexp.Regexp, read func(m []string) namedDate) {
		for _, at := range re.FindAllStringSubmatchIndex(rest, -1) {
			m := make([]string, len(at)/2)
			for i := range m {
				if at[2*i] >= 0 {
					m[i] = rest[at[2*i]:at[2*i+1]]
				}
			}
			n := read(m)
			if !realDay(n.day, int(n.month)) {
				continue
			}
			tokens = append(tokens, token{start: at[0], end: at[1], date: &n})
			rest = rest[:at[0]] + strings.Repeat(" ", at[1]-at[0]) + rest[at[1]:]
		}
	}
	num := func(s string) int { n, _ := strconv.Atoi(s); return n }
	month := func(s string) time.Month { return monthKeys[string([]rune(strings.ToLower(s))[:3])] }

	find(isoDateRe, func(m []string) namedDate {
		return namedDate{year: num(m[1]), month: time.Month(num(m[2])), day: num(m[3])}
	})
	find(numericDateRe, func(m []string) namedDate {
		n := namedDate{day: num(m[1]), month: time.Month(num(m[2])), year: num(m[3])}
		if m[4] != "" {
			n.year = 2000 + num(m[4])
		}
		return n
	})
	find(dayMonthRe, func(m []string) namedDate { return namedDate{day: num(m[1]), month: month(m[2]), year: num(m[3])} })
	find(monthDayRe, func(m []string) namedDate { return namedDate{day: num(m[2]), month: month(m[1]), year: num(m[3])} })
	return tokens, rest
}

func realDay(day, month int) bool { return day >= 1 && day <= 31 && month >= 1 && month <= 12 }

// weekdayTokens finds the weekdays in quote, those listed together ("Fr, Sa
// + So", "Fr-So") as one.
func weekdayTokens(quote string) []token {
	var tokens []token
	var last time.Weekday
	for _, at := range weekdayRe.FindAllStringSubmatchIndex(quote, -1) {
		day := weekdayKeys[strings.ToLower(quote[at[0]:at[0]+2])]
		t := token{start: at[0], end: at[1]}
		t.weekdays.add(day)
		if len(tokens) > 0 {
			group := &tokens[len(tokens)-1]
			between := quote[group.end:t.start]
			through := throughRe.MatchString(between)
			if through || listedRe.MatchString(between) {
				for d := last; through && d != day; d = (d + 1) % 7 {
					group.weekdays.add(d)
				}
				group.weekdays.add(day)
				group.end, last = t.end, day
				continue
			}
		}
		tokens, last = append(tokens, t), day
	}
	return tokens
}

var (
	// layoutRe is Markdown's own marks: emphasis, code and escapes.
	layoutRe = regexp.MustCompile("[*_`\\\\|]")
	dashRe   = regexp.MustCompile(`[‐‑‒–—−]`)
)

// plain is s without its layout: Markdown marks dropped, any dash a hyphen,
// any white space one space.
func plain(s string) string {
	s = strings.ReplaceAll(s, "\u00ad", "") // soft hyphen
	s = dashRe.ReplaceAllString(layoutRe.ReplaceAllString(s, ""), "-")
	return strings.Join(strings.Fields(s), " ")
}

// quoted reports whether quote is in issue, layout and case aside.
func quoted(quote, issue string) bool {
	quote = plain(quote)
	return quote != "" && strings.Contains(strings.ToLower(plain(issue)), strings.ToLower(quote))
}
