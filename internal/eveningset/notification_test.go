package eveningset_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/eveningset/eveningsettest"
	"github.com/felipeafreitas/agregado/internal/karakeep/karakeepfake"
)

// notifyRig is a rig and its Notifier.
type notifyRig struct {
	*rig
	settings *eveningsettest.Settings
	notifier *eveningset.Notifier
}

func newNotifyRig(t *testing.T, baseURL string) *notifyRig {
	settings := &eveningsettest.Settings{}
	r := newRig(t)
	return &notifyRig{rig: r, settings: settings, notifier: eveningset.NewNotifier(r.service, r.store, settings, baseURL)}
}

func (r *notifyRig) saveSetting(now time.Time, at string, on bool) {
	r.t.Helper()
	parsed, err := eveningset.ParseNotifyAt(at)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.notifier.Save(ctx, parsed, on, now); err != nil {
		r.t.Fatal(err)
	}
}

func (r *notifyRig) claim(now time.Time) eveningset.Notification {
	r.t.Helper()
	n, err := r.notifier.Claim(ctx, now)
	if err != nil {
		r.t.Fatalf("Claim(%s): %v", now.UTC().Format(time.RFC3339), err)
	}
	return n
}

// poll asks every five minutes, as n8n does, and lists when the answer was
// yes and for which evening.
func (r *notifyRig) poll(from, until string) []string {
	r.t.Helper()
	yes := []string{}
	for now := utc(r.t, from); now.Before(utc(r.t, until)); now = now.Add(5 * time.Minute) {
		if n := r.claim(now); n.Due {
			yes = append(yes, now.UTC().Format("2006-01-02T15:04Z")+" for "+n.Evening)
		}
	}
	return yes
}

func utc(t *testing.T, s string) time.Time {
	t.Helper()
	at, err := time.Parse("2006-01-02T15:04Z", s)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// Berlin is one hour ahead of UTC in winter and two in summer.
func TestAMessageInTheMorningAndAReminderAtSix(t *testing.T) {
	for _, c := range []struct {
		name, at, from, until string
		want                  []string
	}{
		{"in winter", "", "2026-12-29T07:15Z", "2026-12-30T07:15Z", []string{"2026-12-29T07:15Z for 2026-12-29", "2026-12-29T17:00Z for 2026-12-29"}},
		{"in summer", "", "2027-07-01T06:15Z", "2027-07-02T06:15Z", []string{"2027-07-01T06:15Z for 2027-07-01", "2027-07-01T16:00Z for 2027-07-01"}},
		{"the day the clocks went forward", "", "2027-03-28T06:15Z", "2027-03-29T06:15Z", []string{"2027-03-28T06:15Z for 2027-03-28", "2027-03-28T16:00Z for 2027-03-28"}},
		{"the day the clocks went back", "", "2026-10-25T07:15Z", "2026-10-26T07:15Z", []string{"2026-10-25T07:15Z for 2026-10-25", "2026-10-25T17:00Z for 2026-10-25"}},
		{"at another time", "12:30", "2026-12-29T07:15Z", "2026-12-30T07:15Z", []string{"2026-12-29T11:30Z for 2026-12-29", "2026-12-29T17:00Z for 2026-12-29"}},
		{"at the latest there is", "17:00", "2026-12-29T07:15Z", "2026-12-30T07:15Z", []string{"2026-12-29T16:00Z for 2026-12-29", "2026-12-29T17:00Z for 2026-12-29"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newNotifyRig(t, "")
			r.save("a", 0, created(utc(t, c.from))) // recent, so not Expired
			if c.at != "" {
				r.saveSetting(utc(t, c.from), c.at, true)
			}
			if got := r.poll(c.from, c.until); !slices.Equal(got, c.want) {
				t.Errorf("due at %q, want %q", got, c.want)
			}
		})
	}
}

func TestTheReminderIsOnlyForASetNobodyUsed(t *testing.T) {
	morning, six := utc(t, "2026-12-29T07:15Z"), utc(t, "2026-12-29T17:00Z")
	for name, c := range map[string]struct {
		use  func(*notifyRig, eveningset.Set)
		want bool
	}{
		"untouched": {func(*notifyRig, eveningset.Set) {}, true},
		"opened":    {func(r *notifyRig, set eveningset.Set) { _ = r.service.Shown(ctx, set, morning) }, false},
		"one read offline, sent later": {func(r *notifyRig, set eveningset.Set) {
			_ = r.service.Act(ctx, eveningset.ItemID{Evening: set.Evening, Position: 1}, eveningset.Done, morning)
		}, false},
		"turned off since": {func(r *notifyRig, _ eveningset.Set) { r.saveSetting(morning, "08:15", false) }, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newNotifyRig(t, "")
			r.save("a", 1)
			r.save("b", 2)
			if n := r.claim(morning); !n.Due || strings.Contains(n.Text, "Reminder") {
				t.Fatalf("in the morning = %+v", n)
			}
			c.use(r, r.tonight(morning).Set)
			n := r.claim(six)
			if n.Due != c.want || c.want && n.Text != "Reminder: 2 things to read are waiting, about 2 minutes." {
				t.Errorf("at six = %+v", n)
			}
			if r.claim(six.Add(5 * time.Minute)).Due {
				t.Error("reminded twice")
			}
		})
	}
}

func TestATimeForTheNotification(t *testing.T) {
	for _, s := range []string{"08:15", "12:00", "17:00"} {
		if at, err := eveningset.ParseNotifyAt(s); err != nil || at.String() != s {
			t.Errorf("ParseNotifyAt(%q) = %s, %v", s, at, err)
		}
	}
	// Before 08:15 there is no set yet, and after 17:00 the reminder is near.
	for _, s := range []string{"", "9am", "24:00", "12:60", "08:14", "17:01", "21:00", "00:00"} {
		if _, err := eveningset.ParseNotifyAt(s); !errors.Is(err, eveningset.ErrNotifyAt) {
			t.Errorf("ParseNotifyAt(%q) = %v", s, err)
		}
	}
}

func TestAMessageIsNoMoreThanAnHourLate(t *testing.T) {
	for from, want := range map[string]int{"2026-12-29T08:10Z": 2, "2026-12-29T08:15Z": 1, "2026-12-29T17:55Z": 1, "2026-12-29T18:00Z": 0} {
		r := newNotifyRig(t, "")
		r.save("a", 1)
		if got := r.poll(from, "2026-12-30T07:15Z"); len(got) != want {
			t.Errorf("n8n back at %s: due at %q", from, got)
		}
	}
}

func TestBeforeTheNotificationIsDueNothingIsBuilt(t *testing.T) {
	r := newNotifyRig(t, "")
	r.karakeep.SetDown(true) // a build would fail
	r.poll("2026-12-29T00:00Z", "2026-12-29T07:15Z")
	// Karakeep being down is an answer, not a failure: n8n alerts of those.
	for now := utc(t, "2026-12-29T07:15Z"); now.Before(utc(t, "2026-12-29T08:05Z")); now = now.Add(5 * time.Minute) {
		if n := r.claim(now); n.Due || n.Reason != eveningset.ErrUnavailable.Error() {
			t.Errorf("when due, with Karakeep down: %+v", n)
		}
	}
	// It used nothing up: the notification goes out once Karakeep is back.
	r.karakeep.SetDown(false)
	r.save("a", 1)
	if !r.claim(utc(t, "2026-12-29T08:10Z")).Due {
		t.Error("not due after Karakeep came back")
	}
}

func TestItIsSilentWhenThereIsNothingToSay(t *testing.T) {
	due := utc(t, "2026-12-29T07:15Z")
	for name, arrange := range map[string]func(*notifyRig){
		"nothing saved": func(r *notifyRig) {},
		"all read or skipped before": func(r *notifyRig) {
			r.save("a", 1)
			r.save("b", 2)
			set := r.tonight(due).Set
			_ = r.service.Act(ctx, eveningset.ItemID{Evening: set.Evening, Position: 1}, eveningset.Done, due)
			_ = r.service.Act(ctx, eveningset.ItemID{Evening: set.Evening, Position: 2}, eveningset.Skip, due)
		},
		"turned off": func(r *notifyRig) {
			r.save("a", 1)
			r.saveSetting(due, "08:15", false)
		},
		"Karakeep not set up": func(r *notifyRig) {
			service := eveningset.New(eveningset.Config{Store: r.store, Goals: r.goals})
			r.notifier = eveningset.NewNotifier(service, r.store, r.settings, "")
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newNotifyRig(t, "")
			arrange(r)
			if got := r.poll("2026-12-29T07:15Z", "2026-12-30T07:15Z"); len(got) != 0 {
				t.Errorf("due at %q", got)
			}
		})
	}
}

// n8n gave up while the set was built: a yes would reach nobody.
func TestAClaimNobodyWaitsForIsLeftForTheNextPoll(t *testing.T) {
	r := newNotifyRig(t, "")
	r.save("a", 1)
	r.goals.set("a")
	waiting, leave := context.WithCancel(ctx)
	r.matcher.before = func(context.Context) { leave() }
	if n, err := r.notifier.Claim(waiting, utc(t, "2026-12-29T07:15Z")); n.Due || err == nil {
		t.Errorf("Claim = %+v, %v", n, err)
	}
	if !r.claim(utc(t, "2026-12-29T07:20Z")).Due {
		t.Error("the next poll was told no")
	}
}

func TestTheTextCountsWhatWaitsAndLinksToTheSet(t *testing.T) {
	due := utc(t, "2026-12-29T07:15Z")
	words := func(n int) func(*karakeepfake.Bookmark) {
		return func(b *karakeepfake.Bookmark) { b.HTML = "<p>" + strings.Repeat("word ", n) + "</p>" }
	}
	nothing := func(b *karakeepfake.Bookmark) { b.HTML = "" }
	for _, c := range []struct {
		name string
		save func(*notifyRig)
		base string
		want eveningset.Notification
	}{
		{"several", func(r *notifyRig) { r.save("a", 1, words(1200)); r.save("b", 2, words(1200)) }, "https://agregado.example/",
			eveningset.Notification{Text: "2 things to read are waiting, about 12 minutes.\nhttps://agregado.example/evening", Link: "https://agregado.example/evening"}},
		{"one, of a minute", func(r *notifyRig) { r.save("a", 1) }, "https://agregado.example",
			eveningset.Notification{Text: "1 thing to read is waiting, about 1 minute.\nhttps://agregado.example/evening", Link: "https://agregado.example/evening"}},
		{"one without a copy", func(r *notifyRig) { r.save("a", 1, words(1200)); r.save("b", 2, nothing) }, "https://agregado.example",
			eveningset.Notification{Text: "2 things to read are waiting, at least 6 minutes.\nhttps://agregado.example/evening", Link: "https://agregado.example/evening"}},
		{"none with a copy", func(r *notifyRig) { r.save("a", 1, nothing) }, "https://agregado.example",
			eveningset.Notification{Text: "1 thing to read is waiting.\nhttps://agregado.example/evening", Link: "https://agregado.example/evening"}},
		// A link to this machine opens nothing on the phone.
		{"no address set", func(r *notifyRig) { r.save("a", 1) }, "", eveningset.Notification{Text: "1 thing to read is waiting, about 1 minute."}},
		{"the default address", func(r *notifyRig) { r.save("a", 1) }, "http://localhost:8080", eveningset.Notification{Text: "1 thing to read is waiting, about 1 minute."}},
		{"a loopback address", func(r *notifyRig) { r.save("a", 1) }, "http://127.0.0.2", eveningset.Notification{Text: "1 thing to read is waiting, about 1 minute."}},
		{"no web address", func(r *notifyRig) { r.save("a", 1) }, "agregado.example", eveningset.Notification{Text: "1 thing to read is waiting, about 1 minute."}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newNotifyRig(t, c.base)
			c.save(r)
			c.want.Due, c.want.Evening, c.want.Title = true, "2026-12-29", "To Read"
			if got := r.claim(due); got != c.want {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestWhatIsAlreadyReadIsNotCounted(t *testing.T) {
	r := newNotifyRig(t, "")
	r.save("a", 1)
	r.save("b", 2)
	due := utc(t, "2026-12-29T07:15Z")
	set := r.tonight(due).Set
	_ = r.service.Act(ctx, eveningset.ItemID{Evening: set.Evening, Position: 1}, eveningset.Done, due)
	if n := r.claim(due); !strings.HasPrefix(n.Text, "1 thing to read is waiting") {
		t.Errorf("text = %q", n.Text)
	}
}

// morning is 08:15 in Berlin on a day of December.
func morning(day int) time.Time { return berlin(day, 8).Add(15 * time.Minute) }

// evening asks in the morning and, when told to, sends. It says whether it was.
func (r *notifyRig) evening(day int) bool {
	r.t.Helper()
	n := r.claim(morning(day))
	if n.Due {
		if err := r.notifier.Sent(ctx, day0(day), morning(day)); err != nil {
			r.t.Fatal(err)
		}
	}
	return n.Due
}

func day0(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }

func (r *notifyRig) open(day int) {
	r.t.Helper()
	if err := r.service.Shown(ctx, r.tonight(morning(day)).Set, morning(day).Add(time.Minute)); err != nil {
		r.t.Fatal(err)
	}
}

func (r *notifyRig) wantStatus(now time.Time, on, ignored bool) {
	r.t.Helper()
	got, err := r.notifier.Status(ctx, now)
	if err != nil || got.On != on || got.Ignored != ignored {
		r.t.Errorf("status on %s = %+v, %v; want on %v, ignored %v", now.Format(time.DateOnly), got, err, on, ignored)
	}
}

func TestItTurnsItselfOffAfterSevenIgnoredEvenings(t *testing.T) {
	r := newNotifyRig(t, "")
	r.save("a", 1)
	for d := 1; d <= 7; d++ {
		if !r.evening(d) {
			t.Fatalf("evening %d: not sent", d)
		}
	}
	// The seventh can still be opened until the next one.
	r.wantStatus(berlin(8, 8), true, false)
	r.wantStatus(morning(8), false, true)
	if r.evening(8) || r.evening(9) {
		t.Error("sent after seven ignored evenings")
	}

	// A new time alone does not turn it on, nor hide why it is off.
	r.saveSetting(berlin(9, 22), "10:00", false)
	r.wantStatus(berlin(9, 22), false, true)

	// Turned on again it counts from nothing.
	r.saveSetting(berlin(9, 23), "08:15", true)
	r.wantStatus(berlin(9, 23), true, false)
	for d := 10; d <= 16; d++ {
		if !r.evening(d) {
			t.Fatalf("evening %d, after turning it on: not sent", d)
		}
	}
	if r.evening(17) {
		t.Error("sent after seven more")
	}
}

func TestOnlyEveningsInARowThatWereNotifiedCount(t *testing.T) {
	t.Run("opening the set starts the count again", func(t *testing.T) {
		r := newNotifyRig(t, "")
		r.save("a", 1)
		for d := 1; d <= 13; d++ {
			if !r.evening(d) {
				t.Fatalf("evening %d: not sent", d)
			}
			if d == 6 {
				r.open(d)
			}
		}
		if r.evening(14) {
			t.Error("sent after seven ignored since")
		}
	})
	t.Run("an action made offline shows the set was used", func(t *testing.T) {
		r := newNotifyRig(t, "")
		r.save("a", 1)
		for d := 1; d <= 7; d++ {
			r.evening(d)
		}
		if err := r.service.Act(ctx, eveningset.ItemID{Evening: day0(7), Position: 1}, eveningset.OpenOriginal, berlin(8, 12)); err != nil {
			t.Fatal(err)
		}
		if !r.evening(8) {
			t.Error("not sent")
		}
	})
	t.Run("a send that failed does not count", func(t *testing.T) {
		r := newNotifyRig(t, "")
		r.save("a", 1)
		for d := 1; d <= 9; d++ {
			if !r.claim(morning(d)).Due {
				t.Fatalf("evening %d: not due", d)
			}
		}
	})
	t.Run("nor does an evening without a notification", func(t *testing.T) {
		r := newNotifyRig(t, "")
		r.save("a", 1)
		for d := 1; d <= 12; d++ {
			if d%2 == 0 {
				r.tonight(morning(d)) // built, but n8n was down
			} else if !r.evening(d) {
				t.Fatalf("evening %d: not sent", d)
			}
		}
		if !r.evening(13) {
			t.Error("not sent, after six ignored")
		}
		r.wantStatus(morning(14), false, true)
	})
}

func TestTurnedOffByTheReaderIsNotIgnored(t *testing.T) {
	r := newNotifyRig(t, "")
	r.saveSetting(berlin(1, 12), "10:30", false)
	r.wantStatus(berlin(1, 12), false, false)
	if s, _ := r.notifier.Status(ctx, berlin(1, 12)); s.At.String() != "10:30" {
		t.Errorf("at %s", s.At)
	}
}

// A second yes for one evening is the one thing that must not happen.
func TestANewTimeDoesNotNotifyTheSameEveningAgain(t *testing.T) {
	r := newNotifyRig(t, "")
	r.save("a", 1)
	if !r.evening(1) {
		t.Fatal("not sent")
	}
	r.saveSetting(berlin(1, 9), "10:00", false)
	r.saveSetting(berlin(1, 9), "10:00", true)
	if r.claim(berlin(1, 10)).Due {
		t.Error("sent twice for one set")
	}
}

func TestSentNeedsAClaim(t *testing.T) {
	r := newNotifyRig(t, "")
	if err := r.notifier.Sent(ctx, day0(1), morning(1)); !errors.Is(err, eveningset.ErrNotClaimed) {
		t.Errorf("Sent = %v", err)
	}
}
