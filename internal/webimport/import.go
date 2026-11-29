package webimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/html/charset"

	"github.com/ddombrow/malachi-recipes/internal/jsonld"
	"github.com/ddombrow/malachi-recipes/internal/recipe"
	"github.com/ddombrow/malachi-recipes/internal/store"
)

// SourceName is the source of recipes imported from web pages.
const SourceName = "url"

// DefaultUserAgent identifies the importer honestly. It carries no contact details: unlike
// Wikimedia, recipe sites don't ask for them, and they'd leak to every site imported from.
const DefaultUserAgent = "malachi-recipes/0.1 (personal recipe importer)"

const maxPageBytes = 10 << 20

// Fetcher downloads recipe pages.
type Fetcher struct {
	Client    *http.Client
	UserAgent string
}

// NewFetcher returns a Fetcher that refuses to connect to loopback, private, and link-local
// addresses unless allowPrivate is set. The URL usually comes from a model, so a page that
// talks it into "importing" http://192.168.1.1/ or a cloud metadata address must not work.
func NewFetcher(userAgent string, allowPrivate bool) *Fetcher {
	if userAgent == "" {
		userAgent = DefaultUserAgent
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if !allowPrivate {
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
				ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
				return fmt.Errorf("refusing to fetch from local or private address %s", host)
			}
			return nil
		}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = dialer.DialContext
	transport.Proxy = nil // a proxy would dial the private address on our behalf
	return &Fetcher{
		Client:    &http.Client{Transport: transport, Timeout: 30 * time.Second},
		UserAgent: userAgent,
	}
}

// Fetch downloads and extracts a page.
func (f *Fetcher) Fetch(ctx context.Context, rawURL string) (*Page, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%q is not an http(s) URL", rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", f.UserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5")
	req.Header.Set("Accept-Language", "en;q=0.9,*;q=0.5")
	resp, err := f.Client.Do(req)
	if err != nil {
		var dnsErr *net.DNSError
		var opErr *net.OpError
		if (errors.As(err, &dnsErr) || errors.As(err, &opErr)) && !strings.Contains(err.Error(), "private address") {
			return nil, fmt.Errorf("fetch %s: %w (if this server runs in a sandbox, its network access "+
				"may be off; in malachi, turn it on with /network on)", u.Host, err)
		}
		return nil, fmt.Errorf("fetch %s: %w", u.Host, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return nil, fmt.Errorf("%s refused the request (HTTP %d); some sites block automated fetches",
			u.Host, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%s returned HTTP %d", u.Host, resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if mt, _, _ := mime.ParseMediaType(ct); mt != "" && !strings.Contains(mt, "html") {
		return nil, fmt.Errorf("%s is %s, not a web page", u, mt)
	}
	body, err := charset.NewReader(io.LimitReader(resp.Body, maxPageBytes), ct)
	if err != nil {
		return nil, err
	}
	return Extract(body, resp.Request.URL)
}

// FromPage builds a recipe from a page's JSON-LD and metadata.
func FromPage(p *Page) (*recipe.Recipe, error) {
	var found []*recipe.Recipe
	bad := 0
	for _, block := range p.JSONLD {
		rs, err := jsonld.Parse([]byte(block))
		if err != nil {
			if rs, err = jsonld.Parse(sanitizeJSON([]byte(block))); err != nil {
				bad++
				continue
			}
		}
		found = append(found, rs...)
	}
	if len(found) == 0 {
		why := "the page has no schema.org Recipe data"
		if bad > 0 {
			why = "the page's structured data is malformed"
		}
		return nil, fmt.Errorf("no recipe found at %s: %s (the site may not publish it, or may build "+
			"the page with JavaScript)", p.URL, why)
	}
	// A page can describe several recipes (a roundup, or related recipes); the first with
	// ingredients is the page's own.
	r := found[0]
	for _, c := range found {
		if len(c.Ingredients) > 0 {
			r = c
			break
		}
	}
	if len(r.Ingredients) == 0 && len(r.Steps) == 0 {
		return nil, fmt.Errorf("the recipe data at %s has no ingredients or steps", p.URL)
	}

	// Keywords are search-engine fodder on most sites; the categories, cuisines, and diets the
	// recipe declares are the tags worth keeping.
	r.Tags = slices.DeleteFunc(r.Tags, func(t recipe.Tag) bool { return t.Kind == jsonld.TagKeyword })

	if r.Title == "" {
		r.Title = p.Title
	}
	if r.Title == "" {
		r.Title = "Untitled recipe"
	}
	if r.Description == "" {
		r.Description = p.Description
	}
	if r.ImageURL == "" {
		r.ImageURL = p.Image
	}
	r.SourceURL = pickURL(p, r.SourceURL)
	r.Source = SourceName
	r.SourceID = Key(r.SourceURL)

	site := p.SiteName
	if site == "" {
		if u, err := url.Parse(r.SourceURL); err == nil {
			site = strings.TrimPrefix(u.Hostname(), "www.")
		}
	}
	credit := fmt.Sprintf("“%s”", r.Title)
	if r.Author != "" {
		credit += " by " + r.Author
	}
	r.Attribution = fmt.Sprintf("%s, from %s (%s). Saved for personal use; the original's copyright applies.",
		credit, site, r.SourceURL)
	r.License = ""
	return r, nil
}

// pickURL chooses the recipe's address: the page's canonical URL when it plausibly names this
// page (same site, not the home page), else the URL in its data when that is on the same site,
// else where it was fetched from.
func pickURL(p *Page, dataURL string) string {
	fetched, err := url.Parse(p.URL)
	if err != nil {
		return p.URL
	}
	for _, cand := range []string{p.Canonical, dataURL} {
		u, err := url.Parse(cand)
		home := u.Path == "" || u.Path == "/"
		if err != nil || cand == "" || !sameSite(u, fetched) || (home && fetched.Path != u.Path) {
			continue
		}
		return u.String()
	}
	return p.URL
}

func sameSite(a, b *url.URL) bool {
	return strings.TrimPrefix(strings.ToLower(a.Hostname()), "www.") ==
		strings.TrimPrefix(strings.ToLower(b.Hostname()), "www.")
}

// Key is a URL's identity for de-duplication: scheme, "www.", fragment, tracking parameters,
// and a trailing slash don't make a different recipe.
func Key(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	for k := range q {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "utm_") || lk == "fbclid" || lk == "gclid" || lk == "mc_cid" || lk == "mc_eid" || lk == "ref" {
			q.Del(k)
		}
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if port := u.Port(); port != "" {
		host += ":" + port
	}
	key := host + strings.TrimRight(u.EscapedPath(), "/")
	if enc := q.Encode(); enc != "" {
		key += "?" + enc
	}
	return key
}

// Import fetches rawURL and stores its recipe, replacing an earlier import of the same page.
// It reports whether the recipe was already in the collection.
func Import(ctx context.Context, f *Fetcher, st *store.Store, rawURL string) (*recipe.Recipe, bool, error) {
	p, err := f.Fetch(ctx, rawURL)
	if err != nil {
		return nil, false, err
	}
	r, err := FromPage(p)
	if err != nil {
		return nil, false, err
	}
	existed, err := st.Exists(ctx, r.Source, r.SourceID)
	if err != nil {
		return nil, false, err
	}
	if _, err := st.Upsert(ctx, r); err != nil {
		return nil, false, err
	}
	cached, err := json.Marshal(p)
	if err != nil {
		return nil, false, err
	}
	if err := st.PutWebPage(ctx, r.SourceID, cached); err != nil {
		return nil, false, err
	}
	stored, err := st.Get(ctx, r.Slug)
	if errors.Is(err, store.ErrNotFound) {
		return nil, false, fmt.Errorf("stored recipe %q vanished", r.Slug)
	}
	return stored, existed, err
}

// ReparseResult is what Reparse did.
type ReparseResult struct {
	Updated int
	// Failed lists pages the reader can no longer get a recipe from; their recipes are kept as
	// they were.
	Failed map[string]error
	// Uncached counts imported recipes with no cached page (imported before pages were kept),
	// which only a fresh import can rebuild.
	Uncached int
}

// Reparse rebuilds every imported recipe from its cached page, applying the current reader
// without fetching anything.
func Reparse(ctx context.Context, st *store.Store) (ReparseResult, error) {
	res := ReparseResult{Failed: map[string]error{}}
	var rebuilt []*recipe.Recipe
	cached := map[string]bool{}
	err := st.EachWebPage(ctx, func(key string, data []byte) error {
		cached[key] = true
		var p Page
		if err := json.Unmarshal(data, &p); err != nil {
			res.Failed[key] = err
			return nil
		}
		r, err := FromPage(&p)
		if err != nil {
			res.Failed[p.URL] = err
			return nil
		}
		if r.SourceID != key {
			// The key rules changed; keep the recipe under the key it was stored with.
			r.SourceID = key
		}
		rebuilt = append(rebuilt, r)
		return nil
	})
	if err != nil {
		return res, err
	}
	if err := st.UpsertMany(ctx, rebuilt); err != nil {
		return res, err
	}
	res.Updated = len(rebuilt)
	keys, err := st.SourceIDs(ctx, SourceName)
	if err != nil {
		return res, err
	}
	for _, k := range keys {
		if !cached[k] {
			res.Uncached++
		}
	}
	return res, nil
}
