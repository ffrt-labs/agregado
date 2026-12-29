package eveningset

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

const original = "https://blog.example.com/posts/one"

// hostile are pages that try to run a script, call out, or take over the page
// they are shown in.
var hostile = map[string]string{
	"script":               `<p>ok</p><script>alert(1)</script>`,
	"script in capitals":   `<p>ok</p><ScRiPt src=//evil.example/x.js></sCrIpT>`,
	"unclosed script":      `<p>ok</p><script>alert(1)`,
	"split script":         `<p>ok</p><scr<script>ipt>alert(1)</scr</script>ipt>`,
	"event handler":        `<p onclick="alert(1)" onmouseover=alert(1)>ok</p>`,
	"handler after slash":  `<p>ok</p><img/src=x/onerror=alert(1)>`,
	"image":                `<p>ok</p><img src="https://track.example/p.gif" srcset="https://track.example/2x.gif 2x">`,
	"picture and video":    `<p>ok</p><picture><source srcset="https://track.example/a"></picture><video poster="https://track.example/b" src=x></video><audio src=x></audio>`,
	"javascript link":      `<p>ok <a href="javascript:alert(1)">x</a></p>`,
	"spaced javascript":    "<p>ok <a href=\" jav\tascript:alert(1)\">x</a><a href=\"java\nscript:alert(1)\">x</a></p>",
	"entity javascript":    `<p>ok <a href="&#106;avascript&colon;alert(1)">x</a></p>`,
	"control characters":   "<p>ok <a href=\"\x01javascript:alert(1)\">x</a></p>",
	"data and vbscript":    `<p>ok <a href="data:text/html,<script>alert(1)</script>">x</a><a href="vbscript:x">x</a></p>`,
	"file and intent":      `<p>ok <a href="file:///etc/passwd">x</a><a href="intent://x#Intent;end">x</a></p>`,
	"svg":                  `<p>ok</p><svg onload=alert(1)><script>alert(1)</script><a xlink:href="javascript:alert(1)"><text>x</text></a></svg>`,
	"math namespace":       `<p>ok</p><math><mtext><table><mglyph><style><!--</style><img title="--&gt;&lt;img src=1 onerror=alert(1)&gt;">`,
	"noscript":             `<p>ok</p><noscript><p title="</noscript><img src=x onerror=alert(1)>"></noscript>`,
	"template":             `<p>ok</p><template><img src=x onerror=alert(1)></template>`,
	"style":                `<style>body{background:url(https://track.example/)}</style><p style="position:fixed;inset:0" class="bar" id="main">ok</p>`,
	"frame":                `<p>ok</p><iframe src="https://evil.example" srcdoc="<script>alert(1)</script>"></iframe><object data=x></object><embed src=x>`,
	"form":                 `<p>ok</p><form action="https://evil.example"><input name=q autofocus onfocus=alert(1)><button formaction=x>Sign in</button></form>`,
	"base, meta, link":     `<base href="https://evil.example/"><meta http-equiv=refresh content="0;url=https://evil.example"><link rel=stylesheet href=https://evil.example/x.css><p>ok</p>`,
	"closing the page":     `<p>ok</p></article></main></body></html><p>more</p>`,
	"comment":              `<p>ok</p><!--[if IE]><script>alert(1)</script><![endif]--><!--><img src=x onerror=alert(1)>-->`,
	"attributes on a link": `<p>ok <a href="https://ok.example/" onclick="x()" target="_top" ping="https://track.example" style="x" rel="opener" download>x</a></p>`,
	"form in the page":     `<p>ok</p><form method=post action=/evening/2026-12-29/1/done><button>x</button></form>`,
	"null byte":            "<p>ok</p><scr\x00ipt>alert(1)</scr\x00ipt>",
	"processing":           `<p>ok</p><?xml version="1.0"?><![CDATA[<script>alert(1)</script>]]>`,
}

func TestACopyKeepsOnlyReadingTagsAndSafeLinks(t *testing.T) {
	allowed := []string{"p", "br", "hr", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "li", "dl", "dt", "dd", "blockquote", "pre", "code",
		"em", "strong", "b", "i", "s", "sub", "sup", "a", "div", "table", "thead", "tbody", "tfoot", "tr", "th", "td", "caption"}
	for name, page := range hostile {
		t.Run(name, func(t *testing.T) {
			copied := Readable(page, original)
			if !strings.Contains(string(copied.HTML), "ok") {
				t.Errorf("the reading text is gone: %s", copied.HTML)
			}
			// Read as the browser will read it.
			nodes, err := html.ParseFragment(strings.NewReader(string(copied.HTML)), nil)
			if err != nil {
				t.Fatal(err)
			}
			var check func(*html.Node)
			check = func(n *html.Node) {
				switch n.Type {
				case html.CommentNode, html.DoctypeNode:
					t.Errorf("kept %q in %s", n.Data, copied.HTML)
				case html.TextNode:
					if strings.Contains(n.Data, "alert(") && name != "processing" && name != "null byte" && name != "split script" {
						t.Errorf("a script shows as text: %s", copied.HTML)
					}
				case html.ElementNode:
					if n.Data != "html" && n.Data != "head" && n.Data != "body" && !slices.Contains(allowed, n.Data) {
						t.Errorf("kept <%s> in %s", n.Data, copied.HTML)
					}
					for _, a := range n.Attr {
						switch {
						case n.Data == "a" && a.Key == "href":
							if u, err := url.Parse(a.Val); err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
								t.Errorf("kept the link %q", a.Val)
							}
						case n.Data == "a" && a.Key == "rel":
							if strings.Contains(" "+a.Val+" ", " opener ") {
								t.Errorf("rel = %q", a.Val)
							}
						case n.Data == "a" && a.Key == "target" && a.Val == "_blank":
						default:
							t.Errorf("kept %s=%q on <%s>", a.Key, a.Val, n.Data)
						}
					}
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					check(c)
				}
			}
			for _, n := range nodes {
				check(n)
			}
		})
	}
}

func TestACopyReadsAsThePageDid(t *testing.T) {
	copied := Readable(`<article><header><h1>Title</h1></header><section><p>One <em>two</em> <span>th</span>ree &amp; &lt;four&gt;.</p></section>`+
		`<section>Five<figure><img src=x><figcaption>A photo</figcaption></figure></section><pre><code>if a &lt; b {
	go()
}</code></pre></article>`, original)
	// The page's own h1 is the item's title, so the copy's is one below. A
	// caption without its image goes too.
	want := `<div><div><h2>Title</h2></div><div><p>One <em>two</em> three &amp; &lt;four&gt;.</p></div>` +
		`<div>Five<div></div></div><pre><code>if a &lt; b {
	go()
}</code></pre></div>`
	if string(copied.HTML) != want {
		t.Errorf("got  %s\nwant %s", copied.HTML, want)
	}
}

func TestLinksInACopyLeadWhereTheOriginalsDid(t *testing.T) {
	for href, want := range map[string]string{
		"https://other.example/x?a=1&b=2": "https://other.example/x?a=1&b=2",
		"/about":                          "https://blog.example.com/about",
		"two":                             "https://blog.example.com/posts/two",
		"//cdn.example/x":                 "https://cdn.example/x",
		"#note-1":                         "https://blog.example.com/posts/one#note-1",
	} {
		copied := Readable(`<p><a href="`+strings.ReplaceAll(href, "&", "&amp;")+`">x</a></p>`, original)
		link := `<a href="` + strings.ReplaceAll(want, "&", "&amp;") + `"`
		if !strings.Contains(string(copied.HTML), link) {
			t.Errorf("%s: %s, want %s", href, copied.HTML, link)
		}
		for _, rel := range []string{"noopener", "noreferrer"} {
			if !strings.Contains(string(copied.HTML), rel) {
				t.Errorf("%s: %s lacks %s", href, copied.HTML, rel)
			}
		}
	}
	// With no original to resolve against, a relative link is only its text.
	if got := Readable(`<p><a href="/about">x</a></p>`, "").HTML; got != "<p>x</p>" {
		t.Errorf("without an original: %s", got)
	}
}

func TestReadingTimeIsRoundedUpToAMinute(t *testing.T) {
	words := func(n int) string { return "<p>" + strings.Repeat("word ", n) + "</p>" }
	for _, c := range []struct {
		page string
		want int
	}{
		{words(1), 1}, {words(220), 1}, {words(221), 2}, {words(2200), 10},
		{words(220) + "<script>" + strings.Repeat("no ", 900) + "</script>", 1},
	} {
		if got := Readable(c.page, original).Minutes; got != c.want {
			t.Errorf("%.20s… (%d bytes) = %d minutes, want %d", c.page, len(c.page), got, c.want)
		}
	}
}

func TestAPageWithNoTextHasNoCopy(t *testing.T) {
	for _, page := range []string{"", "  \n", `<div><img src="x"></div>`, `<script>x()</script>`, "<p>&nbsp;</p>"} {
		if got := Readable(page, original); got.HTML != "" || got.Minutes != 0 {
			t.Errorf("Readable(%q) = %+v, want none", page, got)
		}
	}
}
