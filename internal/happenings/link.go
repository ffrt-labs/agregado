package happenings

import (
	"net/url"
	"slices"
	"strings"
)

// Tracking parameters are the known ones only: a name that a site may use for
// its own page ("ref", "source") is not here.
var (
	trackingPrefixes = []string{"utm_", "mc_", "mtm_"}
	trackingParams   = strings.Fields("fbclid gclid gclsrc dclid gbraid wbraid msclkid twclid ttclid yclid igshid igsh li_fat_id " +
		"_hsenc _hsmi __hstc __hssc __hsfp hsctatracking mkt_tok vero_id oly_enc_id oly_anon_id ref_src _ga _gl _openstat " +
		"pk_campaign pk_kwd pk_keyword pk_source pk_medium pk_content pk_cid")
)

// CleanLink is link without the tracking parameters of its query. Everything
// else stays byte for byte, since the reader follows it: a fragment can be the
// page, and "%2F" is not "/". To compare two links, use stories.SameLink.
func CleanLink(link string) string {
	address, fragment, hasFragment := strings.Cut(link, "#")
	page, query, _ := strings.Cut(address, "?")
	params := strings.Split(query, "&")
	var kept []string
	for _, p := range params {
		if !tracking(p) {
			kept = append(kept, p)
		}
	}
	if len(kept) == len(params) {
		return link
	}
	if len(kept) > 0 {
		page += "?" + strings.Join(kept, "&")
	}
	if hasFragment {
		page += "#" + fragment
	}
	return page
}

func tracking(param string) bool {
	name, _, _ := strings.Cut(param, "=")
	if decoded, err := url.QueryUnescape(name); err == nil {
		name = decoded
	}
	name = strings.ToLower(name)
	for _, prefix := range trackingPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return slices.Contains(trackingParams, name)
}
