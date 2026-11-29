package wikibooks

import (
	"sort"
	"strings"
)

// OriginRoot is the Wikibooks category whose subtree defines cuisines.
const OriginRoot = "Recipes by origin"

// Branches of the origin tree that aren't cuisines.
var notCuisine = map[string]bool{
	"family heritage recipes": true,
}

// CategoryEdge says Child is a subcategory of Parent (names without the "Category:" prefix).
type CategoryEdge struct {
	Child, Parent string
}

// Taxonomy maps Wikibooks categories to cuisines using the "Recipes by origin" tree, so
// "Nigerian recipes" becomes the cuisine tags nigerian, west african, and african.
type Taxonomy struct {
	byCategory map[string][]string // normalized category name -> cuisine labels, most specific first
	byLabel    map[string][]string // cuisine label -> itself plus ancestor labels
}

// NewTaxonomy builds a taxonomy from the subcategory edges under OriginRoot.
func NewTaxonomy(edges []CategoryEdge) *Taxonomy {
	parents := map[string][]string{}
	for _, e := range edges {
		c, p := normCategory(e.Child), normCategory(e.Parent)
		parents[c] = append(parents[c], p)
	}
	root := normCategory(OriginRoot)

	t := &Taxonomy{byCategory: map[string][]string{}, byLabel: map[string][]string{}}
	for cat := range parents {
		labels, ok := t.ancestry(cat, root, parents, map[string]bool{})
		if !ok || len(labels) == 0 {
			continue
		}
		t.byCategory[cat] = labels
		t.byLabel[labels[0]] = labels
	}
	return t
}

// ancestry returns cat's cuisine label followed by its ancestors' labels. ok is false if every
// path to the root passes through a non-cuisine branch.
func (t *Taxonomy) ancestry(cat, root string, parents map[string][]string, seen map[string]bool) ([]string, bool) {
	if cat == root {
		return nil, true
	}
	if seen[cat] || notCuisine[cat] {
		return nil, false
	}
	seen[cat] = true // tracks the current path only, so diamond-shaped trees resolve both ways
	defer delete(seen, cat)
	var labels []string
	found := false
	for _, p := range parents[cat] {
		up, ok := t.ancestry(p, root, parents, seen)
		if !ok {
			continue
		}
		found = true
		for _, l := range up {
			if !contains(labels, l) {
				labels = append(labels, l)
			}
		}
	}
	if !found {
		return nil, false
	}
	if l := cuisineLabel(cat); l != "" {
		labels = append([]string{l}, labels...)
	}
	return labels, true
}

// CategoryCuisines returns the cuisine labels for a recipe category, or nil if it isn't one.
func (t *Taxonomy) CategoryCuisines(category string) []string {
	if t == nil {
		return nil
	}
	return t.byCategory[normCategory(category)]
}

// MatchCuisine maps free text from a recipe summary ("Igbo cuisine", "Southeastern Nigeria",
// "Italy") to known cuisine labels. Unknown text matches nothing, rather than inventing a cuisine.
func (t *Taxonomy) MatchCuisine(text string) []string {
	if t == nil {
		return nil
	}
	v := strings.ToLower(strings.TrimSpace(text))
	v = strings.TrimSuffix(strings.TrimSuffix(v, " cuisine"), " food")
	if l, ok := t.byLabel[v]; ok {
		return l
	}
	// Word by word, so "Southeastern Nigeria" finds "nigerian" and "Germany" finds "german".
	var keys []string
	for k := range t.byLabel {
		if !strings.Contains(k, " ") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, w := range strings.FieldsFunc(v, func(r rune) bool { return r == ' ' || r == ',' || r == '/' || r == '-' }) {
		if len(w) < 4 {
			continue
		}
		for _, k := range keys {
			if k == w || (strings.HasPrefix(k, w) && len(k)-len(w) <= 2) || (strings.HasPrefix(w, k) && len(w)-len(k) <= 2) {
				return t.byLabel[k]
			}
		}
	}
	return nil
}

func normCategory(s string) string {
	s = strings.TrimPrefix(strings.TrimSpace(s), "Category:")
	return strings.ToLower(strings.ReplaceAll(s, "_", " "))
}

// cuisineLabel turns "West African recipes" into "west african".
func cuisineLabel(cat string) string {
	l := strings.TrimSuffix(cat, " recipes")
	l = strings.TrimPrefix(l, "recipes from ")
	l = strings.TrimSuffix(l, " cuisine")
	return strings.TrimSpace(l)
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}
