package stories

import (
	"net/url"
	"strings"
)

// A Roundup item records the URL it links to (#254). Newsletter links carry
// tracking parameters and differ from an Outlet's canonical URL in small
// ways, so links are normalized before they are stored and compared.
// Click-tracking redirect wrappers are not followed (n8n never follows
// them either): an item behind one simply matches no Article.

// trackingParams are dropped from a link; any utm_* parameter is too.
var trackingParams = map[string]bool{"fbclid": true, "gclid": true, "mc_cid": true, "mc_eid": true, "ref_src": true}

// NormalizeLink is link without tracking parameters, fragment or trailing
// slash, with a lower-case scheme and host. It is "" for anything but an
// absolute http(s) URL.
func NormalizeLink(link string) string {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Host == "" {
		return ""
	}
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	u.Fragment, u.RawFragment = "", ""
	if u.RawQuery != "" {
		q := u.Query()
		for key := range q {
			if strings.HasPrefix(strings.ToLower(key), "utm_") || trackingParams[strings.ToLower(key)] {
				q.Del(key)
			}
		}
		u.RawQuery = q.Encode()
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String()
}

// LinkVariants are the canonical URLs a normalized link matches: with or
// without a trailing slash, over https or http.
func LinkVariants(link string) []string {
	link = NormalizeLink(link)
	if link == "" {
		return nil
	}
	https := "https://" + strings.TrimPrefix(strings.TrimPrefix(link, "https://"), "http://")
	http := "http://" + strings.TrimPrefix(https, "https://")
	return []string{https, slash(https), http, slash(http)}
}

// slash adds a trailing slash to the path; a link with a query keeps it
// before the query.
func slash(link string) string {
	if before, after, ok := strings.Cut(link, "?"); ok {
		return before + "/?" + after
	}
	return link + "/"
}

// SameLink reports whether two links name one page once normalized,
// ignoring the scheme.
func SameLink(a, b string) bool {
	va, vb := LinkVariants(a), LinkVariants(b)
	return va != nil && vb != nil && va[0] == vb[0]
}
