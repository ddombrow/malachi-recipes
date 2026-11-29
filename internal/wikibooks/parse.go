package wikibooks

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/ddombrow/malachi-recipes/internal/recipe"
)

const (
	SourceName = "wikibooks"
	License    = "CC BY-SA 4.0"
	siteURL    = "https://en.wikibooks.org/wiki/"
)

// Page is a raw Wikibooks page.
type Page struct {
	ID       int64
	Title    string // including the "Cookbook:" prefix
	RevID    int64
	Wikitext string
}

// ErrNotRecipe means the page parsed fine but isn't a recipe (an index, technique, or
// ingredient page, or a recipe stub with no ingredients or steps).
var ErrNotRecipe = fmt.Errorf("not a recipe page")

type sectionKind int

const (
	kindOther sectionKind = iota
	kindIngredients
	kindSteps
	kindNotes
)

var (
	reHeading  = regexp.MustCompile(`^(={1,6})\s*(.*?)\s*={1,6}\s*$`)
	reCategory = regexp.MustCompile(`(?i)\[\[\s*category\s*:\s*([^|\]]+)`)
	reImage    = regexp.MustCompile(`(?i)\[\[\s*(?:file|image)\s*:\s*([^|\]]+)`)
	reListItem = regexp.MustCompile(`^([*#:;]+)\s*(.*)$`)
)

func classify(title string) sectionKind {
	t := strings.ToLower(title)
	switch {
	case strings.Contains(t, "note"), strings.Contains(t, "tip"), strings.Contains(t, "variation"),
		strings.Contains(t, "warning"), strings.Contains(t, "serving suggestion"):
		return kindNotes
	case strings.Contains(t, "ingredient"):
		return kindIngredients
	case strings.Contains(t, "procedure"), strings.Contains(t, "direction"), strings.Contains(t, "method"),
		strings.Contains(t, "instruction"), strings.Contains(t, "preparation"), t == "steps",
		strings.HasPrefix(t, "how to"):
		return kindSteps
	}
	return kindOther
}

// pageState collects what template expansion discovers about a page.
type pageState struct {
	summary    map[string]string
	incomplete bool
}

func (ps *pageState) expand(name string, args []string) string {
	pos, named := templateArgs(args)
	switch name {
	case "recipesummary", "recipe summary", "recipe":
		if ps.summary == nil {
			ps.summary = map[string]string{}
		}
		for k, v := range named {
			if _, seen := ps.summary[k]; !seen && v != "" {
				ps.summary[k] = v
			}
		}
		return ""
	case "incomplete recipe", "incomplete", "cleanup", "stub":
		ps.incomplete = true
		return ""
	case "convert", "cvt":
		return expandConvert(pos)
	case "#invoke:temperature":
		if len(pos) >= 2 {
			return pos[1] + "°" + strings.ToUpper(pos[0])
		}
	case "frac", "fraction", "sfrac":
		switch len(pos) {
		case 1:
			return "1/" + pos[0]
		case 2:
			return pos[0] + "/" + pos[1]
		case 3:
			return pos[0] + " " + pos[1] + "/" + pos[2]
		}
	case "nowrap", "nobr", "small", "big", "lang", "nowiki", "w", "wp", "wikipedia":
		if len(pos) > 0 {
			return pos[len(pos)-1]
		}
	case "!":
		return "|"
	}
	return ""
}

var convertUnits = map[string]string{
	"F": "°F", "C": "°C", "USoz": "fl oz", "floz": "fl oz", "USfloz": "fl oz", "impoz": "fl oz",
	"USgal": "gal", "USqt": "qt", "USpt": "pt", "USc": "cups", "cup": "cup", "in": "in", "cm": "cm",
}

// expandConvert renders {{convert|8|oz|g|abbr=on}} as "8 oz" and {{convert|8|-|10|oz}} as "8–10 oz".
func expandConvert(pos []string) string {
	if len(pos) < 2 {
		return strings.Join(pos, " ")
	}
	num, unitIdx := pos[0], 1
	if len(pos) >= 4 {
		switch pos[1] {
		case "-", "–", "to", "and", "or", "x", "×", "by":
			sep := "–"
			if pos[1] != "-" && pos[1] != "–" {
				sep = " " + pos[1] + " "
			}
			num, unitIdx = pos[0]+sep+pos[2], 3
		}
	}
	unit := pos[unitIdx]
	if u, ok := convertUnits[unit]; ok {
		unit = u
	}
	if strings.HasPrefix(unit, "°") {
		return num + unit
	}
	return num + " " + unit
}

type line struct {
	path  []string // heading titles, outermost first
	text  string
	owner string // the heading that put this line in its section kind
}

// Parse converts a Cookbook page to a recipe, or returns ErrNotRecipe. tax may be nil, in
// which case no cuisine tags are assigned.
func Parse(p Page, tax *Taxonomy) (*recipe.Recipe, error) {
	raw := preclean(p.Wikitext)
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(raw)), "#REDIRECT") {
		return nil, ErrNotRecipe
	}

	categories := map[string]bool{}
	var categoryList []string
	for _, m := range reCategory.FindAllStringSubmatch(raw, -1) {
		c := strings.TrimSpace(m[1])
		if !categories[c] {
			categories[c] = true
			categoryList = append(categoryList, c)
		}
	}

	ps := &pageState{}
	text := expandTemplates(raw, ps.expand)
	text = reBR.ReplaceAllString(text, " ")

	// Walk lines, tracking the heading path so each line knows which section it's in.
	var lines []line
	var stack []struct {
		level int
		title string
	}
	for _, l := range strings.Split(text, "\n") {
		if m := reHeading.FindStringSubmatch(l); m != nil && len(m[1]) >= 2 {
			level := len(m[1])
			for len(stack) > 0 && stack[len(stack)-1].level >= level {
				stack = stack[:len(stack)-1]
			}
			stack = append(stack, struct {
				level int
				title string
			}{level, cleanInline(m[2])})
			continue
		}
		path := make([]string, len(stack))
		for i, h := range stack {
			path[i] = h.title
		}
		lines = append(lines, line{path: path, text: l})
	}

	r := &recipe.Recipe{
		Title:      strings.TrimPrefix(p.Title, "Cookbook:"),
		Source:     SourceName,
		SourceID:   strconv.FormatInt(p.ID, 10),
		SourceURL:  pageURL(p.Title),
		License:    License,
		Author:     "Wikibooks contributors",
		Incomplete: ps.incomplete,
	}
	r.Attribution = fmt.Sprintf("“%s” from the Wikibooks Cookbook (%s?oldid=%d) by Wikibooks contributors, "+
		"licensed %s. Adapted: wiki markup removed and reformatted.", r.Title, r.SourceURL, p.RevID, License)

	var lead []line
	var notes []string
	groups := map[sectionKind][]line{}
	for _, l := range lines {
		if len(l.path) == 0 {
			lead = append(lead, l)
			continue
		}
		// The outermost recognized heading decides the kind, so "Notes > Ingredients" stays a note.
		kind, idx := kindOther, -1
		for i, h := range l.path {
			if k := classify(h); k != kindOther {
				kind, idx = k, i
				break
			}
		}
		if kind == kindOther {
			continue
		}
		// The group label is every heading on the path except the one that set the kind.
		var label []string
		for i, h := range l.path {
			if i != idx {
				label = append(label, h)
			}
		}
		groups[kind] = append(groups[kind], line{path: label, text: l.text, owner: l.path[idx]})
	}
	// A page with several sections of one kind ("Procedure (brief)" and "Procedure (detailed)")
	// keeps those headings as group labels so the parts don't run together.
	for kind, ls := range groups {
		owners := map[string]bool{}
		for _, l := range ls {
			owners[l.owner] = true
		}
		if len(owners) > 1 && kind != kindNotes {
			for i := range ls {
				ls[i].path = append([]string{ls[i].owner}, ls[i].path...)
			}
		}
	}

	lead = dropGallery(lead)
	groups[kindIngredients] = dropGallery(groups[kindIngredients])
	groups[kindNotes] = dropGallery(groups[kindNotes])
	r.Ingredients = parseIngredients(groups[kindIngredients])
	r.Steps = parseSteps(groups[kindSteps])
	// A label shared by every item ("Procedure (brief)" when the other procedure was only a
	// photo gallery) says nothing, so drop it.
	if len(r.Ingredients) > 0 && allSame(len(r.Ingredients), func(i int) string { return r.Ingredients[i].Section }) {
		for i := range r.Ingredients {
			r.Ingredients[i].Section = ""
		}
	}
	if len(r.Steps) > 0 && allSame(len(r.Steps), func(i int) string { return r.Steps[i].Section }) {
		for i := range r.Steps {
			r.Steps[i].Section = ""
		}
	}
	if len(r.Ingredients) == 0 || len(r.Steps) == 0 {
		return nil, ErrNotRecipe
	}

	r.Description = parseLead(lead)
	notes = parseNotes(groups[kindNotes])
	r.Notes = strings.Join(notes, "\n")

	applySummary(r, ps.summary)
	if r.ImageURL == "" {
		if m := reImage.FindStringSubmatch(raw); m != nil {
			r.ImageURL = imageURL(m[1])
		}
	}
	r.Tags = buildTags(categoryList, ps.summary, tax)
	return r, nil
}

func dropGallery(ls []line) []line {
	out := ls[:0:0]
	for _, l := range ls {
		if !strings.HasPrefix(l.text, galleryMark) {
			out = append(out, l)
		}
	}
	return out
}

func allSame(n int, at func(int) string) bool {
	for i := 1; i < n; i++ {
		if at(i) != at(0) {
			return false
		}
	}
	return true
}

func pageURL(title string) string {
	return siteURL + strings.ReplaceAll(url.PathEscape(strings.ReplaceAll(title, " ", "_")), "%3A", ":")
}

func imageURL(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	return siteURL + "Special:FilePath/" + url.PathEscape(strings.ReplaceAll(name, " ", "_")) + "?width=640"
}

func groupName(path []string, inline string) string {
	parts := append([]string{}, path...)
	if inline != "" {
		parts = append(parts, inline)
	}
	return strings.Join(parts, " – ")
}

// headerLine recognizes sub-headers written as text rather than headings:
// ";For the sauce", "”'For the dough:”'", or "Topping:".
func headerLine(raw string) (string, bool) {
	t := strings.TrimSpace(raw)
	if strings.HasPrefix(t, ";") {
		return strings.TrimSuffix(cleanInline(t[1:]), ":"), true
	}
	if strings.HasPrefix(t, "'''") && strings.HasSuffix(strings.TrimSuffix(t, ":"), "'''") {
		return strings.TrimSuffix(cleanInline(t), ":"), true
	}
	c := cleanInline(t)
	if strings.HasSuffix(c, ":") && len(c) < 60 && !strings.HasPrefix(t, "*") && !strings.HasPrefix(t, "#") {
		return strings.TrimSuffix(c, ":"), true
	}
	return "", false
}

func isTableLine(t string) bool {
	t = strings.TrimSpace(t)
	return strings.HasPrefix(t, "{|") || strings.HasPrefix(t, "|") || strings.HasPrefix(t, "!")
}

func parseIngredients(ls []line) []recipe.Ingredient {
	var out []recipe.Ingredient
	// When the section has lists or tables, loose prose lines are commentary, not ingredients.
	hasList := false
	for _, l := range ls {
		t := strings.TrimSpace(l.text)
		if strings.HasPrefix(t, "{|") || (reListItem.MatchString(t) && !strings.HasPrefix(t, ";")) {
			hasList = true
			break
		}
	}

	inline := ""
	var lastPath string
	for i := 0; i < len(ls); i++ {
		l := ls[i]
		if p := strings.Join(l.path, "\x00"); p != lastPath {
			inline, lastPath = "", p
		}
		t := strings.TrimSpace(l.text)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "{|") {
			// Collect the whole table.
			j := i
			var rows []string
			for ; j < len(ls); j++ {
				rows = append(rows, ls[j].text)
				if strings.HasPrefix(strings.TrimSpace(ls[j].text), "|}") {
					break
				}
			}
			for _, row := range tableIngredients(rows) {
				if row.header != "" {
					inline = row.header
					continue
				}
				out = append(out, recipe.Ingredient{Section: groupName(l.path, inline), Raw: row.raw})
			}
			i = j
			continue
		}
		if h, ok := headerLine(t); ok {
			inline = h
			continue
		}
		m := reListItem.FindStringSubmatch(t)
		if m == nil && hasList {
			continue // prose between list items, e.g. "You will need:"
		}
		item := t
		if m != nil {
			item = m[2]
		}
		c := cleanInline(item)
		if c == "" {
			continue
		}
		// "* Spices:" followed by nested "** ..." items acts as a sub-header.
		if strings.HasSuffix(c, ":") && i+1 < len(ls) && strings.HasPrefix(strings.TrimSpace(ls[i+1].text), m0(m)+"*") {
			inline = strings.TrimSuffix(c, ":")
			continue
		}
		out = append(out, recipe.Ingredient{Section: groupName(l.path, inline), Raw: c})
	}
	return out
}

func m0(m []string) string {
	if m == nil {
		return "\x00"
	}
	return m[1]
}

type tableRow struct {
	header string // set for a full-width row that labels the rows below it
	raw    string
}

// tableIngredients flattens a wikitable of ingredients. The "Ingredient" column (or the first
// column) is the name; other non-empty cells are quantities: "4 cups (400 g) Abacha".
// A row made of one colspan cell ("Streusel") becomes a section header.
func tableIngredients(rows []string) []tableRow {
	type cell struct {
		text    string
		colspan bool
	}
	var header []string
	var cur []cell
	var table [][]cell
	flush := func() {
		if len(cur) > 0 {
			table = append(table, cur)
		}
		cur = nil
	}
	for _, r := range rows {
		t := strings.TrimSpace(r)
		switch {
		case strings.HasPrefix(t, "{|"), strings.HasPrefix(t, "|+"):
		case strings.HasPrefix(t, "|}"), strings.HasPrefix(t, "|-"):
			flush()
		case strings.HasPrefix(t, "!"):
			for _, c := range strings.Split(strings.TrimPrefix(t, "!"), "!!") {
				header = append(header, strings.ToLower(cleanInline(cellText(c))))
			}
		case strings.HasPrefix(t, "|"):
			for _, c := range strings.Split(strings.TrimPrefix(t, "|"), "||") {
				attrs := ""
				if parts := splitTop(c, '|'); len(parts) > 1 {
					attrs = parts[0]
				}
				cur = append(cur, cell{text: cleanInline(cellText(c)), colspan: strings.Contains(attrs, "colspan")})
			}
		default:
			// Continuation of the previous cell's text.
			if n := len(cur); n > 0 {
				cur[n-1].text = strings.TrimSpace(cur[n-1].text + " " + cleanInline(t))
			}
		}
	}
	flush()

	nameCol := 0
	for i, h := range header {
		if strings.Contains(h, "ingredient") || h == "item" || h == "name" {
			nameCol = i
		}
	}
	var out []tableRow
	for _, row := range table {
		if len(row) == 1 && (row[0].colspan || len(header) > 1) {
			if h := strings.TrimSuffix(row[0].text, ":"); h != "" {
				out = append(out, tableRow{header: h})
			}
			continue
		}
		if nameCol >= len(row) || row[nameCol].text == "" {
			continue
		}
		var qty []string
		for i, c := range row {
			if i != nameCol && c.text != "" && c.text != "–" && c.text != "-" && c.text != "—" {
				qty = append(qty, c.text)
			}
		}
		s := row[nameCol].text
		switch len(qty) {
		case 0:
		case 1:
			s = qty[0] + " " + s
		default:
			s = qty[0] + " (" + strings.Join(qty[1:], ", ") + ") " + s
		}
		out = append(out, tableRow{raw: s})
	}
	return out
}

// cellText drops a cell's attribute prefix: `style="x" | text` -> `text`.
func cellText(c string) string {
	parts := splitTop(c, '|')
	return parts[len(parts)-1]
}

func parseSteps(ls []line) []recipe.Step {
	var out []recipe.Step
	inline := ""
	var lastPath string
	for _, l := range ls {
		if p := strings.Join(l.path, "\x00"); p != lastPath {
			inline, lastPath = "", p
		}
		if cap, ok := strings.CutPrefix(l.text, galleryMark); ok {
			if c := cleanInline(cap); c != "" {
				out = append(out, recipe.Step{Section: groupName(l.path, inline), Text: c})
			}
			continue
		}
		t := strings.TrimSpace(l.text)
		if t == "" || isTableLine(t) {
			continue
		}
		if h, ok := headerLine(t); ok {
			inline = h
			continue
		}
		if m := reListItem.FindStringSubmatch(t); m != nil {
			t = m[2]
		}
		if c := cleanInline(t); c != "" {
			out = append(out, recipe.Step{Section: groupName(l.path, inline), Text: c})
		}
	}
	return out
}

func parseNotes(ls []line) []string {
	var out []string
	var lastPath string
	for _, l := range ls {
		if p := strings.Join(l.path, " – "); p != lastPath {
			lastPath = p
			if p != "" {
				if len(out) > 0 {
					out = append(out, "")
				}
				out = append(out, "**"+p+"**")
			}
		}
		t := strings.TrimSpace(l.text)
		if t == "" || isTableLine(t) {
			continue
		}
		bullet := false
		if m := reListItem.FindStringSubmatch(t); m != nil {
			t, bullet = m[2], true
		}
		c := cleanInline(t)
		if c == "" {
			continue
		}
		if bullet {
			c = "- " + c
		}
		out = append(out, c)
	}
	return out
}

func parseLead(ls []line) string {
	var paras []string
	var cur []string
	flush := func() {
		if len(cur) > 0 {
			paras = append(paras, strings.Join(cur, " "))
			cur = nil
		}
	}
	for _, l := range ls {
		t := strings.TrimSpace(l.text)
		if t == "" {
			flush()
			continue
		}
		if isTableLine(t) || reListItem.MatchString(t) {
			continue
		}
		if isNavLine(t) {
			continue
		}
		if c := cleanInline(t); c != "" {
			cur = append(cur, c)
		}
	}
	flush()
	return strings.Join(paras, "\n\n")
}

// isNavLine recognizes breadcrumb lines such as "| [[Cookbook:Cuisine of Germany|Germany]] |
// [[Cookbook:Dessert|Dessert]]": nothing but links and separators.
func isNavLine(raw string) bool {
	if !strings.Contains(raw, "[[") {
		return false
	}
	rest := html.UnescapeString(replaceLinks(raw, func(string) string { return "" }))
	rest = strings.Trim(rest, " \t|·•-–—:'")
	return rest == ""
}

func applySummary(r *recipe.Recipe, s map[string]string) {
	if s == nil {
		return
	}
	get := func(keys ...string) string {
		for _, k := range keys {
			if v := cleanInline(s[k]); v != "" {
				return v
			}
		}
		return ""
	}
	r.Yield = get("yield", "yields", "makes")
	r.ServingsText = get("servings", "serves")
	r.Servings = firstNumber(r.ServingsText)
	if d := firstNumber(get("difficulty")); d >= 1 && d <= 5 {
		r.Difficulty = int(d)
	}

	r.TimeText = get("time", "totaltime")
	r.PrepMinutes = parseMinutes(get("preptime", "prep"))
	r.CookMinutes = parseMinutes(get("cooktime", "cookingtime", "cook"))
	prep, cook, total := parseTimeText(r.TimeText)
	if r.PrepMinutes == 0 {
		r.PrepMinutes = prep
	}
	if r.CookMinutes == 0 {
		r.CookMinutes = cook
	}
	r.TotalMinutes = total
	if r.TotalMinutes == 0 {
		r.TotalMinutes = r.PrepMinutes + r.CookMinutes
	}

	if img := s["image"]; img != "" {
		if m := reImage.FindStringSubmatch(img); m != nil {
			r.ImageURL = imageURL(m[1])
		} else if name := cleanInline(img); strings.Contains(name, ".") {
			r.ImageURL = imageURL(name)
		}
	}
}
