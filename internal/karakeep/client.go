// Package karakeep is a thin client for Karakeep, the Bookmarker, which keeps
// the saved links and their readable copies (ADR-0019). The Evening Set lists
// Bookmarks, fetches one and archives one (reading.go); the ownership
// migration saves links and looks them up. No Enrichment crosses this seam
// (ADR-0005).
//
// Karakeep is optional. A Client made without an address or a key is usable:
// every call answers ErrNotConfigured. When Karakeep is down, slow or refuses
// the key, every call answers ErrUnavailable. The caller shows its own words
// for both and never the error's text, which can name the private host.
//
// # Untrusted content
//
// Everything in a Bookmark but its ID and date comes from other people's web
// pages. This package passes it on as it is, so the caller must:
//
//   - Never turn UntrustedHTML into template.HTML unsanitised.
//     eveningset.Readable is the repo's sanitiser: an allowlist of reading tags
//     with no attribute but a link's href, so no script, style, form, frame or
//     image gets through.
//   - Allow http and https only in the URL, and give links to it
//     rel="noopener noreferrer".
//   - Leave Title, Description, Note and URL to html/template's escaping.
package karakeep

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/ownership"
)

const defaultTimeout = 10 * time.Second

var (
	// ErrNotConfigured: no KARAKEEP_ADDRESS or no KARAKEEP_API_KEY. Nothing
	// was sent.
	ErrNotConfigured = errors.New("karakeep is not configured")
	// ErrUnavailable: Karakeep gave no usable answer: down, too slow, broken,
	// or refusing the key. Trying again later may work. The cause is wrapped.
	ErrUnavailable = errors.New("karakeep is unavailable")
	// ErrDown comes with ErrUnavailable when no other call would do better:
	// nobody answers at the address, or the key is refused. Without it, the
	// fault may be one Bookmark's.
	ErrDown = errors.New("karakeep is down or refuses the key")
	// ErrNotFound: Karakeep answered that it has no Bookmark with this ID.
	ErrNotFound = errors.New("karakeep has no such bookmark")
)

type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

// New takes the Karakeep origin (e.g. https://karakeep.example.com); the
// /api/v1 prefix is this package's business, not the caller's. The timeout
// bounds each call; zero is the default. A blank address or key makes a Client
// that answers ErrNotConfigured.
func New(address, apiKey string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	return &Client{
		baseURL: strings.TrimRight(address, "/"),
		apiKey:  apiKey,
		http:    &http.Client{Timeout: timeout},
	}
}

type checkURLResponse struct {
	// BookmarkID is null for a URL Karakeep does not have.
	BookmarkID string `json:"bookmarkId"`
}

// bookmark is Karakeep's own shape. Content differs by type: a link has url,
// a text or an asset may have sourceUrl.
type bookmark struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"createdAt"`
	Content   struct {
		URL         string `json:"url"`
		SourceURL   string `json:"sourceUrl"`
		Title       string `json:"title"`
		Description string `json:"description"`
		HTMLContent string `json:"htmlContent"`
	} `json:"content"`
}

// title prefers the bookmark's own title over the crawler's, matching what the
// Pile shows.
func (b bookmark) title() string {
	if strings.TrimSpace(b.Title) != "" {
		return b.Title
	}
	return b.Content.Title
}

// Ping proves the address and API key are good before anything is written.
func (c *Client) Ping(ctx context.Context) error {
	response, err := c.do(ctx, http.MethodGet, "/api/v1/users/me", nil)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return statusError("users/me", response)
	}
	return nil
}

// Create saves a link Bookmark. Callers check Lookup first — whether that is
// for idempotency or for a dry run is the caller's business, not this
// client's.
func (c *Client) Create(ctx context.Context, link, title string) error {
	body, err := json.Marshal(map[string]string{"type": "link", "url": link, "title": title})
	if err != nil {
		return err
	}
	response, err := c.do(ctx, http.MethodPost, "/api/v1/bookmarks", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusCreated {
		return statusError("create bookmark", response)
	}
	return nil
}

// Lookup reports whether Karakeep already has this URL, and what it holds for
// it. It answers both "should this be saved?" before a write and "what
// landed?" after one.
func (c *Client) Lookup(ctx context.Context, link string) (ownership.BookmarkImport, bool, error) {
	found, err := c.find(ctx, link)
	if err != nil || found == nil {
		return ownership.BookmarkImport{URL: link}, false, err
	}
	return ownership.BookmarkImport{URL: link, Title: found.title()}, true, nil
}

func (c *Client) find(ctx context.Context, link string) (*bookmark, error) {
	// "Not bookmarked" is a 200 with a null id, never a 404. Any other answer
	// is an error and must not be read as "not there", which would silently
	// duplicate every Bookmark on a rerun.
	var checked checkURLResponse
	if err := c.call(ctx, http.MethodGet, "check-url", "/api/v1/bookmarks/check-url?url="+url.QueryEscape(link), nil, &checked); err != nil {
		return nil, err
	}
	if checked.BookmarkID == "" {
		return nil, nil
	}
	var found bookmark
	if err := c.callOne(ctx, http.MethodGet, "get bookmark", checked.BookmarkID, "", nil, &found); err != nil {
		return nil, err
	}
	return &found, nil
}

// call decodes a 200 into out; anything else is an error.
func (c *Client) call(ctx context.Context, method, operation, path string, body io.Reader, out any) error {
	response, err := c.do(ctx, method, path, body)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	return decode(operation, response, out)
}

// callOne is call on one Bookmark, where a 404 is ErrNotFound. Elsewhere a 404
// means the address is wrong.
func (c *Client) callOne(ctx context.Context, method, operation, id, query string, body io.Reader, out any) error {
	response, err := c.do(ctx, method, "/api/v1/bookmarks/"+url.PathEscape(id)+query, body)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%w: %s %s", ErrNotFound, operation, id)
	}
	return decode(operation, response, out)
}

func decode(operation string, response *http.Response, out any) error {
	if response.StatusCode != http.StatusOK {
		return statusError(operation, response)
	}
	if err := json.NewDecoder(response.Body).Decode(out); err != nil {
		return fmt.Errorf("%w: decode %s: %w", ErrUnavailable, operation, err)
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	if c.baseURL == "" || c.apiKey == "" {
		return nil, ErrNotConfigured
	}
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, fmt.Errorf("%w: %s %s: %w", ErrUnavailable, method, path, err)
	}
	request.Header.Set("Authorization", "Bearer "+c.apiKey)
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if timeout := net.Error(nil); err != nil && !(errors.As(err, &timeout) && timeout.Timeout()) && ctx.Err() == nil {
		return nil, fmt.Errorf("%w: %w: %s %s: %w", ErrUnavailable, ErrDown, method, path, err)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %s %s: %w", ErrUnavailable, method, path, err)
	}
	return response, nil
}

func statusError(operation string, response *http.Response) error {
	detail, _ := io.ReadAll(io.LimitReader(response.Body, 512))
	kind := ErrUnavailable
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		kind = fmt.Errorf("%w: %w", ErrUnavailable, ErrDown)
	}
	return evidence.FromStatus(fmt.Errorf("%w: %s returned %s: %s", kind, operation, response.Status, strings.TrimSpace(string(detail))), response.StatusCode)
}
