// Package karakeep is a thin client for the Bookmarker's REST API, scoped to
// what the ownership migration needs: check whether a URL is already saved,
// and save it. Nothing here reads or writes Enrichment — a Save carries a URL
// and a title and nothing else (ADR-0005).
package karakeep

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/felipeafreitas/agregado/internal/ownership"
)

const defaultTimeout = 30 * time.Second

type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

// New takes the Karakeep origin (e.g. https://karakeep.example.com); the
// /api/v1 prefix is this package's business, not the caller's.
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

type bookmark struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Content struct {
		URL   string `json:"url"`
		Title string `json:"title"`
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
// Without it, a misconfigured client answers every existence check with 404 —
// "not bookmarked" — and a rerun would duplicate the whole Pile rather than
// skip it. Cheap insurance against the one failure mode that is silent.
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
	if err := c.get(ctx, "check-url", "/api/v1/bookmarks/check-url?url="+url.QueryEscape(link), &checked); err != nil {
		return nil, err
	}
	if checked.BookmarkID == "" {
		return nil, nil
	}
	var found bookmark
	if err := c.get(ctx, "get bookmark", "/api/v1/bookmarks/"+url.PathEscape(checked.BookmarkID), &found); err != nil {
		return nil, err
	}
	return &found, nil
}

func (c *Client) get(ctx context.Context, operation, path string, out any) error {
	response, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return statusError(operation, response)
	}
	if err := json.NewDecoder(response.Body).Decode(out); err != nil {
		return fmt.Errorf("karakeep: decode %s: %w", operation, err)
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+c.apiKey)
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("karakeep: %s %s: %w", method, path, err)
	}
	return response, nil
}

func statusError(operation string, response *http.Response) error {
	detail, _ := io.ReadAll(io.LimitReader(response.Body, 512))
	return fmt.Errorf("karakeep: %s returned %s: %s", operation, response.Status, strings.TrimSpace(string(detail)))
}
