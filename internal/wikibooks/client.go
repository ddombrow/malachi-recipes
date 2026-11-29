package wikibooks

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultEndpoint  = "https://en.wikibooks.org/w/api.php"
	defaultUserAgent = "recipe-importer/0.1 (Go; personal recipe collection)"
	cookbookNS       = 102
)

// Client talks to the MediaWiki Action API. Requests are sequential and politely spaced,
// as Wikimedia's API etiquette asks.
type Client struct {
	HTTP      *http.Client
	Endpoint  string
	UserAgent string        // Wikimedia asks for a descriptive UA, ideally with contact info
	Delay     time.Duration // pause between requests
}

// NewClient returns a client paced for Wikimedia's API rate limits
// (https://www.mediawiki.org/wiki/Wikimedia_APIs/Rate_limits): clients whose User-Agent
// carries contact info (an email or URL) get 200 requests/minute; anything else is
// "unidentified" and gets 10/minute.
func NewClient(userAgent string) *Client {
	if userAgent == "" {
		userAgent = defaultUserAgent
	}
	delay := 6500 * time.Millisecond // just under 10/min
	if HasContactInfo(userAgent) {
		delay = 350 * time.Millisecond // just under 200/min
	}
	return &Client{
		HTTP:      &http.Client{Timeout: 60 * time.Second},
		Endpoint:  defaultEndpoint,
		UserAgent: userAgent,
		Delay:     delay,
	}
}

// HasContactInfo reports whether a User-Agent identifies its operator the way Wikimedia asks.
func HasContactInfo(ua string) bool {
	return strings.Contains(ua, "@") || strings.Contains(ua, "http://") || strings.Contains(ua, "https://")
}

// PageInfo is a page's identity and latest revision.
type PageInfo struct {
	ID    int64
	Title string
	RevID int64
}

type apiResponse struct {
	Continue map[string]any `json:"continue"`
	Error    *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
	Query struct {
		Pages []struct {
			PageID       int64 `json:"pageid"`
			CategoryInfo *struct {
				Subcats int `json:"subcats"`
			} `json:"categoryinfo"`
			Title     string `json:"title"`
			LastRevID int64  `json:"lastrevid"`
			Missing   bool   `json:"missing"`
			Revisions []struct {
				RevID int64 `json:"revid"`
				Slots struct {
					Main struct {
						Content string `json:"content"`
					} `json:"main"`
				} `json:"slots"`
			} `json:"revisions"`
		} `json:"pages"`
	} `json:"query"`
}

func (c *Client) get(ctx context.Context, params url.Values) (*apiResponse, error) {
	params.Set("format", "json")
	params.Set("formatversion", "2")
	params.Set("maxlag", "5")
	u := c.Endpoint + "?" + params.Encode()

	backoff := 5 * time.Second
	for attempt := 0; ; attempt++ {
		if c.Delay > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(c.Delay):
			}
		}
		resp, err := c.do(ctx, u)
		if err == nil && resp.Error != nil && resp.Error.Code == "maxlag" {
			err = errRetry{error: fmt.Errorf("server lagged: %s", resp.Error.Info)}
		}
		if err == nil {
			if resp.Error != nil {
				return nil, fmt.Errorf("api error %s: %s", resp.Error.Code, resp.Error.Info)
			}
			return resp, nil
		}
		re, retry := err.(errRetry)
		if !retry || attempt >= 6 {
			return nil, err
		}
		wait := backoff
		if re.after > wait {
			wait = re.after
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
		backoff *= 2
	}
}

// errRetry marks a transient failure; after is the server's Retry-After, if it sent one.
type errRetry struct {
	error
	after time.Duration
}

func (c *Client) do(ctx context.Context, u string) (*apiResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent) // net/http adds and decodes gzip itself
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, errRetry{error: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		io.Copy(io.Discard, resp.Body)
		var after time.Duration
		if secs, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil {
			after = time.Duration(secs) * time.Second
		}
		return nil, errRetry{error: fmt.Errorf("http %d", resp.StatusCode), after: after}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http %d", resp.StatusCode)
	}
	var out apiResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &out, nil
}

// applyContinue copies a "continue" block into the next request's params.
func applyContinue(params url.Values, cont map[string]any) {
	for k, v := range cont {
		switch v := v.(type) {
		case string:
			params.Set(k, v)
		case float64:
			params.Set(k, strconv.FormatInt(int64(v), 10))
		}
	}
}

// ListCookbookPages returns every non-redirect page in the Cookbook namespace.
func (c *Client) ListCookbookPages(ctx context.Context, progress func(n int)) ([]PageInfo, error) {
	params := url.Values{
		"action":         {"query"},
		"generator":      {"allpages"},
		"gapnamespace":   {strconv.Itoa(cookbookNS)},
		"gapfilterredir": {"nonredirects"},
		"gaplimit":       {"max"},
		"prop":           {"info"},
	}
	var out []PageInfo
	for {
		resp, err := c.get(ctx, params)
		if err != nil {
			return nil, err
		}
		for _, p := range resp.Query.Pages {
			out = append(out, PageInfo{ID: p.PageID, Title: p.Title, RevID: p.LastRevID})
		}
		if progress != nil {
			progress(len(out))
		}
		if resp.Continue == nil {
			return out, nil
		}
		applyContinue(params, resp.Continue)
	}
}

// FetchPages fetches the current wikitext of up to 50 pages by id.
func (c *Client) FetchPages(ctx context.Context, ids []int64) ([]Page, error) {
	if len(ids) > 50 {
		return nil, fmt.Errorf("at most 50 pages per request, got %d", len(ids))
	}
	strs := make([]string, len(ids))
	for i, id := range ids {
		strs[i] = strconv.FormatInt(id, 10)
	}
	params := url.Values{
		"action":  {"query"},
		"pageids": {strings.Join(strs, "|")},
		"prop":    {"revisions"},
		"rvprop":  {"ids|content"},
		"rvslots": {"main"},
	}
	byID := map[int64]Page{}
	for {
		resp, err := c.get(ctx, params)
		if err != nil {
			return nil, err
		}
		// Large batches may come back split across continuations, each carrying some content.
		for _, p := range resp.Query.Pages {
			if p.Missing || len(p.Revisions) == 0 {
				continue
			}
			rev := p.Revisions[0]
			byID[p.PageID] = Page{ID: p.PageID, Title: p.Title, RevID: rev.RevID, Wikitext: rev.Slots.Main.Content}
		}
		if resp.Continue == nil {
			break
		}
		applyContinue(params, resp.Continue)
	}
	out := make([]Page, 0, len(byID))
	for _, id := range ids {
		if p, ok := byID[id]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

// CategoryTree walks the subcategories under root (breadth-first, up to maxDepth levels) and
// returns every child→parent edge. Only categories that have subcategories cost a request.
func (c *Client) CategoryTree(ctx context.Context, root string, maxDepth int) ([]CategoryEdge, error) {
	type node struct {
		name  string
		depth int
	}
	queue := []node{{root, 0}}
	visited := map[string]bool{root: true}
	var edges []CategoryEdge
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		params := url.Values{
			"action":    {"query"},
			"generator": {"categorymembers"},
			"gcmtitle":  {"Category:" + n.name},
			"gcmtype":   {"subcat"},
			"gcmlimit":  {"max"},
			"prop":      {"categoryinfo"},
		}
		for {
			resp, err := c.get(ctx, params)
			if err != nil {
				return nil, fmt.Errorf("category %q: %w", n.name, err)
			}
			for _, p := range resp.Query.Pages {
				child := strings.TrimPrefix(p.Title, "Category:")
				edges = append(edges, CategoryEdge{Child: child, Parent: n.name})
				if visited[child] {
					continue
				}
				visited[child] = true
				if p.CategoryInfo != nil && p.CategoryInfo.Subcats > 0 && n.depth+1 < maxDepth {
					queue = append(queue, node{child, n.depth + 1})
				}
			}
			if resp.Continue == nil {
				break
			}
			applyContinue(params, resp.Continue)
		}
	}
	return edges, nil
}
