// Package webimport imports a recipe from a web page: it fetches the page, finds the
// schema.org Recipe JSON-LD that recipe sites embed for search engines, and fills gaps from the
// page's own metadata.
package webimport

import (
	"bytes"
	"io"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Page is what an import needs from an HTML page.
// It is also what's cached of an imported page, as JSON, so imports can be rebuilt with a
// better reader without fetching again.
type Page struct {
	URL         string    `json:"url"`                   // where the page was fetched from, after redirects
	Canonical   string    `json:"canonical,omitempty"`   // <link rel="canonical">, or og:url
	SiteName    string    `json:"site_name,omitempty"`   // og:site_name, or "" (callers fall back to the host)
	Title       string    `json:"title,omitempty"`       // og:title, or <title>
	Description string    `json:"description,omitempty"` // og:description, or <meta name="description">
	Image       string    `json:"image,omitempty"`       // og:image
	JSONLD      []string  `json:"jsonld"`                // each <script type="application/ld+json">, as served (maybe invalid)
	FetchedAt   time.Time `json:"fetched_at"`
}

// Extract reads an HTML page. base resolves relative URLs in its metadata.
func Extract(r io.Reader, base *url.URL) (*Page, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return nil, err
	}
	p := &Page{URL: base.String(), FetchedAt: time.Now().UTC()}
	meta := map[string]string{}
	var title string
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.DataAtom {
			case atom.Script:
				if strings.Contains(strings.ToLower(attr(n, "type")), "ld+json") && n.FirstChild != nil {
					var b bytes.Buffer
					for c := n.FirstChild; c != nil; c = c.NextSibling {
						b.WriteString(c.Data)
					}
					p.JSONLD = append(p.JSONLD, b.String())
				}
				return
			case atom.Meta:
				key := strings.ToLower(attr(n, "property"))
				if key == "" {
					key = strings.ToLower(attr(n, "name"))
				}
				if v := strings.TrimSpace(attr(n, "content")); key != "" && v != "" && meta[key] == "" {
					meta[key] = v
				}
			case atom.Link:
				if p.Canonical == "" && hasToken(attr(n, "rel"), "canonical") {
					p.Canonical = resolve(base, attr(n, "href"))
				}
			case atom.Title:
				if title == "" && n.FirstChild != nil {
					title = strings.TrimSpace(n.FirstChild.Data)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)

	if p.Canonical == "" {
		p.Canonical = resolve(base, meta["og:url"])
	}
	p.SiteName = meta["og:site_name"]
	p.Title = firstNonEmpty(meta["og:title"], title)
	p.Description = firstNonEmpty(meta["og:description"], meta["description"])
	p.Image = resolve(base, firstNonEmpty(meta["og:image:secure_url"], meta["og:image"], meta["twitter:image"]))
	return p, nil
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func hasToken(list, tok string) bool {
	for _, f := range strings.Fields(strings.ToLower(list)) {
		if f == tok {
			return true
		}
	}
	return false
}

// resolve makes ref absolute against base, keeping only http(s) URLs.
func resolve(base *url.URL, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	u, err := base.Parse(ref)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return u.String()
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

// sanitizeJSON repairs the most common defects in sites' JSON-LD: an HTML comment or CDATA
// wrapper, and raw control characters (usually line breaks) inside strings, which JSON forbids.
func sanitizeJSON(b []byte) []byte {
	s := strings.TrimSpace(string(b))
	for _, w := range [][2]string{{"<!--", "-->"}, {"<![CDATA[", "]]>"}, {"//<![CDATA[", "//]]>"}} {
		if strings.HasPrefix(s, w[0]) && strings.HasSuffix(s, w[1]) {
			s = strings.TrimSpace(s[len(w[0]) : len(s)-len(w[1])])
		}
	}
	var out strings.Builder
	inString, escaped := false, false
	for _, r := range s {
		switch {
		case escaped:
			escaped = false
		case inString && r == '\\':
			escaped = true
		case r == '"':
			inString = !inString
		case inString && r < 0x20:
			switch r {
			case '\n':
				out.WriteString(`\n`)
			case '\t':
				out.WriteString(`\t`)
			case '\r':
			default:
				out.WriteByte(' ')
			}
			continue
		}
		out.WriteRune(r)
	}
	return []byte(out.String())
}
