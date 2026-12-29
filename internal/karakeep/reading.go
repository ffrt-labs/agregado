package karakeep

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// pageSize is the most Karakeep returns in one page.
const pageSize = 100

// Bookmark is what the Evening Set needs of a Bookmark. All of it but ID and
// CreatedAt is untrusted (package doc).
type Bookmark struct {
	ID string
	// URL is the original. Blank for a text or a file saved without one.
	URL string
	// Title is the Bookmark's own, else the page's. May be blank.
	Title       string
	Description string
	// Note is as stored, the todoist: marker lines of n8n included.
	Note      string
	CreatedAt time.Time
	// UntrustedHTML is the readable copy, from Bookmark only. Blank when
	// Karakeep has none. Sanitise it before it reaches a page (package doc).
	UntrustedHTML string
}

// Page is one page of a list, newest Bookmark first.
type Page struct {
	Bookmarks []Bookmark
	// NextCursor fetches the next page; blank on the last one.
	NextCursor string
}

// Unarchived lists the Bookmarks not archived in Karakeep, newest first,
// without their readable copy. A blank cursor starts at the newest.
func (c *Client) Unarchived(ctx context.Context, cursor string) (Page, error) {
	query := url.Values{
		"archived":       {"false"},
		"sortOrder":      {"desc"},
		"includeContent": {"false"},
		"limit":          {strconv.Itoa(pageSize)},
	}
	if cursor != "" {
		query.Set("cursor", cursor)
	}
	var listed struct {
		Bookmarks  []bookmark `json:"bookmarks"`
		NextCursor string     `json:"nextCursor"`
	}
	if err := c.call(ctx, http.MethodGet, "list bookmarks", "/api/v1/bookmarks?"+query.Encode(), nil, &listed); err != nil {
		return Page{}, err
	}
	page := Page{NextCursor: listed.NextCursor}
	for _, b := range listed.Bookmarks {
		page.Bookmarks = append(page.Bookmarks, b.export())
	}
	return page, nil
}

// Bookmark fetches one Bookmark with its readable copy, archived or not.
func (c *Client) Bookmark(ctx context.Context, id string) (Bookmark, error) {
	var found bookmark
	if err := c.callOne(ctx, http.MethodGet, "get bookmark", id, "?includeContent=true", nil, &found); err != nil {
		return Bookmark{}, err
	}
	return found.export(), nil
}

// Archive marks a Bookmark as read in Karakeep and changes nothing else.
// Archiving it again succeeds.
func (c *Client) Archive(ctx context.Context, id string) error {
	var updated struct {
		Archived bool `json:"archived"`
	}
	err := c.callOne(ctx, http.MethodPatch, "archive bookmark", id, "", strings.NewReader(`{"archived":true}`), &updated)
	if err != nil {
		return err
	}
	// A redirect turns the PATCH into a GET that answers 200.
	if !updated.Archived {
		return fmt.Errorf("%w: archive bookmark: still unarchived; is KARAKEEP_ADDRESS redirected?", ErrUnavailable)
	}
	return nil
}

func (b bookmark) export() Bookmark {
	return Bookmark{
		ID:          b.ID,
		URL:         cmp.Or(b.Content.URL, b.Content.SourceURL),
		Title:       b.title(),
		Description: b.Content.Description,
		Note:        b.Note,
		CreatedAt:   b.CreatedAt,

		UntrustedHTML: b.Content.HTMLContent,
	}
}
