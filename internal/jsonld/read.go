package jsonld

import (
	"encoding/json"
	"html"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ddombrow/malachi-recipes/internal/ingredient"
	"github.com/ddombrow/malachi-recipes/internal/recipe"
)

// Parse finds every schema.org Recipe in a JSON-LD document and converts it. It accepts what
// sites actually publish: a bare object, an array, an @graph, a Recipe nested under another
// entity (mainEntity of a WebPage), strings where lists belong and lists where strings belong,
// and HTML inside text. Source and SourceID are left for the caller to set.
func Parse(data []byte) ([]*recipe.Recipe, error) {
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	var out []*recipe.Recipe
	for _, m := range findRecipes(doc, nil) {
		out = append(out, toRecipe(m))
	}
	return out, nil
}

func findRecipes(v any, acc []map[string]any) []map[string]any {
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			acc = findRecipes(e, acc)
		}
	case map[string]any:
		if hasType(v, "Recipe") {
			return append(acc, v)
		}
		for _, e := range v {
			acc = findRecipes(e, acc)
		}
	}
	return acc
}

// hasType reports whether m's @type is (or includes) name, with or without a schema prefix.
func hasType(m map[string]any, name string) bool {
	for _, t := range strs(m["@type"]) {
		if i := strings.LastIndexAny(t, "/:"); i >= 0 {
			t = t[i+1:]
		}
		if t == name {
			return true
		}
	}
	return false
}

func toRecipe(m map[string]any) *recipe.Recipe {
	r := &recipe.Recipe{
		Title:       first(texts(m["name"])),
		Description: first(texts(m["description"])),
		ImageURL:    image(m["image"]),
		Author:      strings.Join(names(m["author"]), ", "),
		Attribution: first(texts(m["creditText"])),
	}
	r.SourceURL = firstURL(m["url"], m["isBasedOn"], m["mainEntityOfPage"], m["@id"])
	r.License = first(strs(m["license"]))
	for name, u := range licenses {
		if strings.TrimRight(r.License, "/") == strings.TrimRight(u, "/") {
			r.License = name
		}
	}

	r.PrepMinutes = ParseDuration(first(strs(m["prepTime"])))
	r.CookMinutes = ParseDuration(first(strs(m["cookTime"])))
	r.TotalMinutes = ParseDuration(first(strs(m["totalTime"])))
	if r.TotalMinutes == 0 && r.PrepMinutes+r.CookMinutes > 0 && (r.PrepMinutes == 0) == (r.CookMinutes == 0) {
		r.TotalMinutes = r.PrepMinutes + r.CookMinutes
	}
	yields := texts(m["recipeYield"])
	if len(yields) == 0 {
		yields = texts(m["yield"])
	}
	readYield(r, yields)

	// Repeats are real here: a recipe in parts can need "1 egg" in two of them.
	ings := cleanAll(m["recipeIngredient"])
	if len(ings) == 0 {
		ings = cleanAll(m["ingredients"])
	}
	for _, s := range ings {
		r.Ingredients = append(r.Ingredients, recipe.Ingredient{Raw: tidyIngredient(s)})
	}
	ingredient.Fill(r)

	var tips []string
	readInstructions(m["recipeInstructions"], "", r, &tips)
	r.Notes = strings.Join(tips, "\n\n")

	tags := map[recipe.Tag]bool{}
	add := func(kind, name string) {
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "" && !tags[recipe.Tag{Kind: kind, Name: name}] {
			tags[recipe.Tag{Kind: kind, Name: name}] = true
			r.Tags = append(r.Tags, recipe.Tag{Kind: kind, Name: name})
		}
	}
	for _, c := range splitList(m["recipeCategory"]) {
		for _, part := range reAltSep.Split(c, -1) {
			add(recipe.TagCategory, part)
		}
	}
	for _, c := range splitList(m["recipeCuisine"]) {
		for _, part := range reAltSep.Split(c, -1) {
			add(recipe.TagCuisine, part)
		}
	}
	for _, d := range strs(m["suitableForDiet"]) {
		if i := strings.LastIndexAny(d, "/:"); i >= 0 {
			d = d[i+1:]
		}
		for tag, v := range diets {
			if strings.EqualFold(d, v) {
				add(recipe.TagDiet, tag)
			}
		}
	}
	for _, k := range splitList(m["keywords"]) {
		switch lk := strings.ToLower(k); {
		case keywordDiets[lk]:
			add(recipe.TagDiet, lk)
		case tags[recipe.Tag{Kind: recipe.TagCategory, Name: lk}], tags[recipe.Tag{Kind: recipe.TagCuisine, Name: lk}]:
		default:
			add(TagKeyword, lk)
		}
	}
	return r
}

// TagKeyword is the kind Parse gives tags taken from keywords. Recipe sites fill keywords for
// search engines ("how to make pancakes", the author's name), so callers decide whether to keep
// them; FromRecipe writes ingredient tags there.
const TagKeyword = "keyword"

var (
	reCommaNote    = regexp.MustCompile(`\s*\(\s*,\s*([^()]*(?:\([^()]*\)[^()]*)*)\)`)
	reDoubleParens = regexp.MustCompile(`\(\(([^()]*)\)\)`)
	reParenSpace   = regexp.MustCompile(`\(\s+|\s+\)`)
)

// tidyIngredient repairs the ingredient text that WordPress recipe plugins generate by gluing
// amount, unit, name, and notes together: "180g (6oz ) chicken (, thinly sliced)" becomes
// "180g (6oz) chicken, thinly sliced", and "((optional))" becomes "(optional)".
func tidyIngredient(s string) string {
	s = reDoubleParens.ReplaceAllString(s, "($1)")
	s = reCommaNote.ReplaceAllString(s, ", $1")
	s = reParenSpace.ReplaceAllStringFunc(s, strings.TrimSpace)
	return strings.Join(strings.Fields(s), " ")
}

// reAltSep splits a category like "Desserts or Baked Goods" into its parts. Not "and": "Pies
// and Tarts" is one category.
var reAltSep = regexp.MustCompile(`(?i)\s+or\s+`)

// keywordDiets are diets without a schema.org value, which FromRecipe writes as keywords.
var keywordDiets = map[string]bool{"pescatarian": true, "raw": true}

// readInstructions flattens recipeInstructions into steps (with HowToSection names as their
// section) and collects HowToTips.
func readInstructions(v any, section string, r *recipe.Recipe, tips *[]string) {
	switch v := v.(type) {
	case string:
		for _, s := range splitSteps(v) {
			r.Steps = append(r.Steps, recipe.Step{Section: section, Text: s})
		}
	case []any:
		for _, e := range v {
			readInstructions(e, section, r, tips)
		}
	case map[string]any:
		switch {
		case hasType(v, "HowToSection"):
			name := first(texts(v["name"]))
			if name == "" {
				name = section
			}
			readInstructions(v["itemListElement"], name, r, tips)
		case hasType(v, "HowToTip"):
			if t := first(texts(v["text"])); t != "" {
				*tips = append(*tips, t)
			}
		case v["text"] != nil:
			for _, s := range splitSteps(textOf(v["text"])) {
				r.Steps = append(r.Steps, recipe.Step{Section: section, Text: s})
			}
		case v["itemListElement"] != nil: // ItemList, or a HowToStep made of HowToDirections
			readInstructions(v["itemListElement"], section, r, tips)
		case v["name"] != nil:
			readInstructions(textOf(v["name"]), section, r, tips)
		}
	}
}

var (
	reBlockTag = regexp.MustCompile(`(?i)<\s*(?:br|/?p|/?li|/?div|/?ol|/?ul|/?h[1-6])\b[^>]*>`)
	reTag      = regexp.MustCompile(`<[^>]*>`)
	reSpace    = regexp.MustCompile(`[ \t\r\f\v\x{a0}]+`)
	reBlank    = regexp.MustCompile(`\n\s*\n+`)
)

// splitSteps splits one instructions string into steps: at HTML block tags, else at line breaks.
func splitSteps(s string) []string {
	s = reBlockTag.ReplaceAllString(s, "\n")
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if t := clean(line); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// clean turns a text value into plain text: entities decoded (twice, since some sites
// double-encode), tags dropped, whitespace collapsed. Paragraph breaks survive.
func clean(s string) string {
	s = html.UnescapeString(html.UnescapeString(s))
	s = reBlockTag.ReplaceAllString(s, "\n\n")
	s = reTag.ReplaceAllString(s, "")
	s = reSpace.ReplaceAllString(s, " ")
	s = reBlank.ReplaceAllString(s, "\n\n")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// strs returns v's string values: a string, the strings in a list, or the name/url/@id of an
// object. Numbers are formatted.
func strs(v any) []string {
	switch v := v.(type) {
	case string:
		return []string{v}
	case float64:
		return []string{strconv.FormatFloat(v, 'f', -1, 64)}
	case []any:
		var out []string
		for _, e := range v {
			out = append(out, strs(e)...)
		}
		return out
	case map[string]any:
		for _, k := range []string{"@value", "text", "name", "url", "contentUrl", "@id"} {
			if s := strs(v[k]); len(s) > 0 {
				return s
			}
		}
	}
	return nil
}

// texts is strs, cleaned, without empty or repeated values.
func texts(v any) []string {
	var out []string
	for _, s := range strs(v) {
		if s = clean(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// cleanAll is strs, cleaned, without empty values.
func cleanAll(v any) []string {
	var out []string
	for _, s := range strs(v) {
		if s = clean(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func textOf(v any) string { return strings.Join(strs(v), "\n") }

func first(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

// splitList reads a list-valued field that may also be one comma-separated string.
func splitList(v any) []string {
	var out []string
	for _, s := range texts(v) {
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func image(v any) string {
	for _, s := range strs(v) {
		if strings.HasPrefix(s, "http") {
			return s
		}
	}
	return ""
}

func names(v any) []string {
	var out []string
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			out = append(out, names(e)...)
		}
	case map[string]any:
		if n := first(texts(v["name"])); n != "" {
			out = append(out, n)
		}
	case string:
		if s := clean(v); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func firstURL(vs ...any) string {
	for _, v := range vs {
		for _, s := range strs(v) {
			if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
				return s
			}
		}
	}
	return ""
}

var (
	reServingsWords = regexp.MustCompile(`(?i)\b(?:serves|serving|servings|people|persons|person|portions|portion|about|approx\.?|approximately|up to|or more|to|or)\b|\([^)]*\)|^\s*[<>~]`)
	reServingsOnly  = regexp.MustCompile(`^[\d\s.,½¼¾/–-]+$`)
	reFirstNumber   = regexp.MustCompile(`\d+(?:\.\d+)?`)
)

// readYield sorts recipeYield values into servings ("4", "4–6", "serves 4 people") and a
// yield ("24 cookies"). Sites often repeat one as both ["4", "4 servings"]; the first of each
// kind wins.
func readYield(r *recipe.Recipe, yields []string) {
	for _, y := range yields {
		stripped := strings.TrimSpace(reServingsWords.ReplaceAllString(y, ""))
		isServings := stripped != "" && reServingsOnly.MatchString(stripped) && reFirstNumber.MatchString(stripped)
		switch {
		case isServings && r.ServingsText == "":
			r.ServingsText = y
			if n, err := strconv.ParseFloat(reFirstNumber.FindString(stripped), 64); err == nil {
				r.Servings = n
			}
		case !isServings && r.Yield == "":
			r.Yield = y
		}
	}
}

var reDuration = regexp.MustCompile(`(?i)^P(?:([\d.]+)Y)?(?:([\d.]+)M)?(?:([\d.]+)W)?(?:([\d.]+)D)?(?:T(?:([\d.]+)H)?(?:([\d.]+)M)?(?:([\d.]+)S)?)?$`)

// ParseDuration reads an ISO 8601 duration ("PT1H30M", "P0DT90M", "PT0.5H") as minutes. It
// returns 0 for anything else.
func ParseDuration(s string) int {
	m := reDuration.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	perUnit := []float64{365 * 24 * 60, 30 * 24 * 60, 7 * 24 * 60, 24 * 60, 60, 1, 1.0 / 60}
	var total float64
	for i, f := range perUnit {
		if m[i+1] != "" {
			v, err := strconv.ParseFloat(m[i+1], 64)
			if err != nil {
				return 0
			}
			total += v * f
		}
	}
	return int(math.Round(total))
}
