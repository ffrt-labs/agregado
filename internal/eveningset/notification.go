package eveningset

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"time"
)

// notifyWithin is how long after its time a message is still sent. When n8n or
// Karakeep was down for longer, that message is left out.
const notifyWithin = time.Hour

// MaxIgnored is how many evenings in a row can be ignored before the
// notification turns itself off.
const MaxIgnored = 7

// ErrNotClaimed: nobody was told to send that evening's notification.
var ErrNotClaimed = errors.New("no notification was due that evening")

var (
	// DefaultNotifyAt is when the notification is sent unless Settings says
	// otherwise: as soon as there is a set.
	DefaultNotifyAt = Rollover
	// RemindAt is when a set nobody opened is brought up once more.
	RemindAt = TimeOfDay{18, 0}
	// latestNotifyAt keeps the notification's hour clear of the reminder's.
	latestNotifyAt = TimeOfDay{17, 0}
)

func (t TimeOfDay) String() string { return fmt.Sprintf("%02d:%02d", t.Hour, t.Minute) }

// ErrNotifyAt: the text is no time a notification can be sent at.
var ErrNotifyAt = errors.New("choose a time from 08:15 to 17:00")

// ParseNotifyAt reads a time for the notification, "08:15".
func ParseNotifyAt(s string) (TimeOfDay, error) {
	at, err := time.Parse("15:04", s)
	t := TimeOfDay{at.Hour(), at.Minute()}
	if err != nil || t.before(Rollover) || latestNotifyAt.before(t) {
		return TimeOfDay{}, ErrNotifyAt
	}
	return t, nil
}

// NotificationSettings are what the reader chose.
type NotificationSettings struct {
	At TimeOfDay
	On bool
	// Since is when it was last turned on again. Evenings ignored before that
	// do not count.
	Since time.Time
}

// DefaultNotificationSettings are those of a reader who chose nothing yet.
var DefaultNotificationSettings = NotificationSettings{At: DefaultNotifyAt, On: true}

// NotificationSettingsStore keeps them (storage.SettingsRepo).
type NotificationSettingsStore interface {
	EveningNotification(ctx context.Context) (NotificationSettings, error)
	SetEveningNotification(ctx context.Context, s NotificationSettings) error
}

// NotificationStore keeps which evenings were notified (storage.EveningSetRepo).
// eveningsettest.StoreContract says how it behaves.
type NotificationStore interface {
	// ClaimNotification takes the evening's one notification, or says that it
	// is taken or that the evening has no set.
	ClaimNotification(ctx context.Context, evening, at time.Time) (bool, error)
	// ClaimReminder does the same for the evening's one reminder, and uses the
	// notification up if nobody claimed it.
	ClaimReminder(ctx context.Context, evening, at time.Time) (bool, error)
	// NotificationSent records that a claimed notification or reminder went
	// out, or is ErrNotClaimed. The first time counts.
	NotificationSent(ctx context.Context, evening, at time.Time) error
	// IgnoredInARow counts the latest evenings notified since a moment and
	// before an evening, back to the last one of them on which the set was
	// opened or something was done with it.
	IgnoredInARow(ctx context.Context, since, before time.Time) (int, error)
}

// Notifier decides on each evening's notification (CONTEXT.md, ADR-0019). It
// neither schedules nor sends: n8n asks every few minutes, and sends when told
// to.
type Notifier struct {
	service  *Service
	store    NotificationStore
	settings NotificationSettingsStore
	baseURL  string
}

// NewNotifier makes a Notifier. baseURL is the PWA's public origin.
func NewNotifier(service *Service, store NotificationStore, settings NotificationSettingsStore, baseURL string) *Notifier {
	return &Notifier{service: service, store: store, settings: settings, baseURL: baseURL}
}

// Notification is the answer to n8n. When Due is false, only Reason can be
// there too.
type Notification struct {
	Due bool `json:"due"`
	// Reason is why it cannot be told yet: Karakeep is down. n8n asks again
	// anyway.
	Reason string `json:"reason,omitempty"`
	// Evening is its date, "2026-12-29", for Sent.
	Evening string `json:"evening,omitempty"`
	Title   string `json:"title,omitempty"`
	// Text is what to send, with the link in it: the channel promises plain
	// text only.
	Text string `json:"text,omitempty"`
	// Link opens the Evening Set. It is "" when there is no public address.
	Link string `json:"link,omitempty"`
}

// Claim says whether a message about the set is to be sent now: the notification
// at its time, or at RemindAt the reminder, if the set was not used by then. It
// says yes once an evening at most to each, so whoever is told yes must send it.
func (n *Notifier) Claim(ctx context.Context, now time.Time) (Notification, error) {
	status, err := n.Status(ctx, now)
	if err != nil {
		return Notification{}, err
	}
	evening := Evening(now)
	due := func(t TimeOfDay) bool {
		at := time.Date(evening.Year(), evening.Month(), evening.Day(), t.Hour, t.Minute, 0, 0, berlin)
		return !now.Before(at) && now.Before(at.Add(notifyWithin))
	}
	reminding := due(RemindAt)
	if !status.On || !reminding && !due(status.At) {
		return Notification{}, nil
	}
	tonight, err := n.service.Tonight(ctx, now)
	if errors.Is(err, ErrUnavailable) {
		return Notification{Reason: ErrUnavailable.Error()}, nil
	}
	if err != nil || len(tonight.Set.Waiting()) == 0 || reminding && tonight.Set.Used() {
		return Notification{}, err
	}
	// The build goes on without its asker. A yes nobody hears would use up
	// the evening's one, so the next poll gets it.
	if err := ctx.Err(); err != nil {
		return Notification{}, err
	}
	claim, text := n.store.ClaimNotification, waitingText(tonight.Set)
	if reminding {
		claim, text = n.store.ClaimReminder, "Reminder: "+text
	}
	claimed, err := claim(ctx, evening, now)
	if err != nil || !claimed {
		return Notification{}, err
	}
	link := n.link()
	if link != "" {
		text += "\n" + link
	}
	return Notification{Due: true, Evening: evening.Format(time.DateOnly), Title: "To Read", Text: text, Link: link}, nil
}

// waitingText says how many things wait and how long they take, and no titles: it is shown on a locked phone.
func waitingText(set Set) string {
	waiting, minutes := set.Waiting(), set.MinutesWaiting()
	text := fmt.Sprintf("%d things to read are waiting", len(waiting))
	if len(waiting) == 1 {
		text = "1 thing to read is waiting"
	}
	if minutes == 0 {
		return text + "."
	}
	about, unit := "about", "minutes"
	if slices.ContainsFunc(waiting, func(i Item) bool { return i.Minutes == 0 }) {
		about = "at least"
	}
	if minutes == 1 {
		unit = "minute"
	}
	return fmt.Sprintf("%s, %s %d %s.", text, about, minutes, unit)
}

// link is the page's address, or "" when the PWA's public one is not set: it
// is then this machine's (config.Digest.BaseURL), which a phone cannot open.
func (n *Notifier) link() string {
	u, err := url.Parse(webURL(n.baseURL))
	if err != nil || u.Host == "" || u.Hostname() == "localhost" {
		return ""
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && ip.IsLoopback() {
		return ""
	}
	return u.JoinPath("evening").String()
}

// Sent records that a claimed notification went out. Until then the evening
// does not count as ignored: a send that failed is not the reader's doing.
func (n *Notifier) Sent(ctx context.Context, evening, now time.Time) error {
	return n.store.NotificationSent(ctx, evening, now)
}

// NotificationStatus is what Settings shows.
type NotificationStatus struct {
	At TimeOfDay
	// On says whether it is sent, Ignored that it turned itself off.
	On, Ignored bool
}

// Status is the reader's choice and whether the notification has turned
// itself off since. That is worked out, never stored: something done offline
// on the last evening can still arrive and show it was not ignored.
func (n *Notifier) Status(ctx context.Context, now time.Time) (NotificationStatus, error) {
	return notificationStatus(ctx, n.settings, n.store, now)
}

func notificationStatus(ctx context.Context, settings NotificationSettingsStore, store NotificationStore, now time.Time) (NotificationStatus, error) {
	s, err := settings.EveningNotification(ctx)
	if err != nil || !s.On {
		return NotificationStatus{At: s.At}, err
	}
	ignored, err := store.IgnoredInARow(ctx, s.Since, Evening(now))
	off := ignored >= MaxIgnored
	return NotificationStatus{At: s.At, On: !off, Ignored: off}, err
}

// Save stores the reader's choice. Turning the notification on, from either
// kind of off, starts the count of ignored evenings again.
func (n *Notifier) Save(ctx context.Context, at TimeOfDay, on bool, now time.Time) error {
	s, err := n.settings.EveningNotification(ctx)
	if err != nil {
		return err
	}
	was, err := n.Status(ctx, now)
	if err != nil {
		return err
	}
	s.At = at
	switch {
	case on && !was.On:
		s.On, s.Since = true, now
	case !on && !was.Ignored: // else it stays off, and Settings goes on saying why
		s.On = false
	}
	return n.settings.SetEveningNotification(ctx, s)
}
