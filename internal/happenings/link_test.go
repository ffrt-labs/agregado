package happenings

import "testing"

func TestALinkLosesItsTrackingAndNothingElse(t *testing.T) {
	for in, want := range map[string]string{
		"https://a.example/orgel?utm_source=weekend&date=20":                    "https://a.example/orgel?date=20",
		"https://a.example/x?b=2&utm_medium=email&a=1&fbclid=abc":               "https://a.example/x?b=2&a=1",
		"https://a.example/?UTM_Source=x&gclid=1&msclkid=2&mc_cid=3&mc_eid=4":   "https://a.example/",
		"https://a.example/x?mtm_campaign=1&_hsenc=2&_hsmi=3&id=7#tickets":      "https://a.example/x?id=7#tickets",
		"https://a.example/x?utm%5Fsource=weekend":                              "https://a.example/x",
		"https://a.example/?utm_source=weekend#/show/12?utm_term=kept":          "https://a.example/#/show/12?utm_term=kept",
		"https://a.example/x?utm_source=1&redirect=https%3A%2F%2Fb.example%2Fy": "https://a.example/x?redirect=https%3A%2F%2Fb.example%2Fy",

		// Nothing known to be tracking: byte for byte.
		"https://App.example/#/events/42":        "https://App.example/#/events/42",
		"https://a.example/AC%2FDC/":             "https://a.example/AC%2FDC/",
		"https://a.example/show?12345":           "https://a.example/show?12345",
		"https://a.example/x?z=1&a=%20+b&&empty": "https://a.example/x?z=1&a=%20+b&&empty",
		"https://a.example/x?ref=home&source=a":  "https://a.example/x?ref=home&source=a",
		"https://a.example/x?bad=%zz&q=1;2":      "https://a.example/x?bad=%zz&q=1;2",
		"https://a.example/x?":                   "https://a.example/x?",
	} {
		if got := CleanLink(in); got != want {
			t.Errorf("CleanLink(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}
