package ingredient

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var reMeasureNum = regexp.MustCompile(`(` + numPat + `)(\s*)([A-Za-z][A-Za-z. ]*)?`)

// Scale rewrites the amounts in an ingredient line by factor, keeping the original wording:
//
//	Scale("¾ cup (175 g) butter, cold", 2)      = "1½ cups (350 g) butter, cold"
//	Scale("2 (14 oz) cans diced tomatoes", 0.5)  = "1 (14 oz) can diced tomatoes"
//	Scale("salt to taste", 2)                    = "salt to taste"
func Scale(raw string, factor float64) string {
	if factor <= 0 || math.Abs(factor-1) < 1e-9 {
		return raw
	}
	lead := len(raw) - len(strings.TrimLeft(raw, " "))
	s := raw[lead:]

	var lo, hi float64
	var qtyEnd int
	var prefix string
	if m := reQty.FindStringSubmatchIndex(s); m != nil {
		v, ok := ParseNumber(s[m[6]:m[7]])
		if !ok {
			return raw
		}
		lo, qtyEnd = v, m[1]
		if m[8] >= 0 {
			hi, _ = ParseNumber(s[m[8]:m[9]])
		}
		switch {
		case m[2] >= 0:
			prefix = s[m[2]:m[3]] + " "
		case m[4] >= 0:
			prefix = "~"
		}
	} else if m := reWordQty.FindStringSubmatch(s); m != nil {
		word := strings.ToLower(strings.TrimSpace(m[1]))
		if u, _ := matchUnit(skipSize(s[len(m[0]):])); u == "" && (word == "a" || word == "an") {
			return raw
		}
		lo, qtyEnd = wordNumbers[word], len(m[0])
		// Keep the separating space that the word pattern swallowed.
		if qtyEnd > 0 && s[qtyEnd-1] == ' ' {
			qtyEnd--
		}
	} else {
		return raw
	}

	rest := s[qtyEnd:]
	// Find the unit (after any container-size parenthesis and size words) to pick rounding and
	// fix its plural.
	containerParen := false
	unitStart, unitLen, unit := -1, 0, ""
	probe := strings.TrimLeft(rest, " ")
	offset := len(rest) - len(probe)
	if pm := reParen.FindStringIndex(probe); pm != nil && pm[0] == 0 {
		after := strings.TrimLeft(probe[pm[1]:], " ")
		if u, _ := matchUnit(after); u != "" {
			containerParen = true
			offset += len(probe) - len(after)
			probe = after
		}
	}
	for {
		w, r := firstWord(probe)
		if !sizeWords[strings.ToLower(w)] || r == "" {
			break
		}
		skip := len(probe) - len(r)
		offset += skip
		probe = probe[skip:]
	}
	if u, n := matchUnit(probe); u != "" {
		unit, unitStart = u, offset
		// n may include a trailing " of"; the unit word itself is the leading run of letters.
		word := probe[:n]
		if i := strings.IndexAny(word, " ."); i >= 0 {
			word = word[:i]
		}
		unitLen = len(word)
	}
	info := units[unit]

	newLo, newHi := lo*factor, hi*factor
	newUnit := unit
	if unitStart >= 0 {
		newUnit, newLo, newHi = convertVolume(unit, newLo, newHi)
	}
	// Counted things round to whole numbers, at least one: nobody cracks ⅔ of an egg. When
	// that moves the amount noticeably, the line says what the exact figure was.
	var roundNote string
	if units[newUnit].Whole {
		exact := max(newLo, newHi)
		newLo = max(math.Round(newLo), 1)
		if hi > 0 {
			newHi = max(math.Round(newHi), 1)
		}
		collapsed := hi > 0 && newHi == newLo
		if collapsed {
			newHi = 0 // "1–1 eggs" is just 1 egg
		}
		got := max(newLo, newHi)
		// A range is already approximate; only one squeezed to a single number gets a note.
		if (hi == 0 || collapsed) && math.Abs(got-exact)/exact > 0.15 {
			dir := "up"
			if got < exact {
				dir = "down"
			}
			from := FormatQuantity(exact, "cup")
			if strings.Contains(from, ".") {
				// Quarters are plenty for saying how far off the count is ("0.38" says nothing more).
				from = FormatQuantity(max(math.Round(exact*4)/4, 0.25), "cup")
			}
			roundNote = " (rounded " + dir + " from " + from + ")"
		}
	}
	origHi := hi
	if newHi == 0 {
		hi = 0
	}
	qty := prefix + FormatQuantity(newLo, newUnit)
	if hi > 0 {
		qty = prefix + FormatQuantity(newLo, newUnit) + "–" + FormatQuantity(newHi, newUnit)
	}

	// Re-pluralize full-word units: "1 cup" -> "2 cups", "2 cans" -> "1 can". A converted
	// unit keeps the original's style: "cup" becomes "tablespoon", "c" becomes "tbsp".
	if unitStart >= 0 {
		amount := newLo
		if hi > 0 {
			amount = newHi
		}
		word := rest[unitStart : unitStart+unitLen]
		if newUnit != unit {
			word = respell(word, unit, newUnit)
		}
		rest = rest[:unitStart] + inflect(word, newUnit, amount) + rest[unitStart+unitLen:]
	} else if units[newUnit].Whole {
		// No unit: the item itself is counted, so its noun follows the amount ("4 eggs" ×¼ is
		// "1 egg").
		rest = inflectItem(rest, offset, max(lo, origHi), max(newLo, newHi))
	}

	// Scale measurements in parentheses ("(175 g)", "(1 cup / 150 g)"), except a container's
	// own size: in "1 can (14 oz)" or "2 (14 oz) cans" the 14 oz is per can.
	if !containerParen && !info.Container {
		rest = reParen.ReplaceAllStringFunc(rest, func(p string) string {
			inner := p[1 : len(p)-1]
			if !reMeasure.MatchString(inner) || strings.Contains(strings.ToLower(inner), "each") {
				return p
			}
			return "(" + reMeasureNum.ReplaceAllStringFunc(inner, func(m string) string {
				sm := reMeasureNum.FindStringSubmatch(m)
				v, ok := ParseNumber(sm[1])
				if !ok {
					return m
				}
				word := strings.TrimRight(sm[3], " ")
				u, _ := matchUnit(word)
				if u != "" {
					// Only the unit word itself is inflected; "cup/150" keeps the rest.
					w := word
					if i := strings.IndexAny(w, " ."); i >= 0 {
						w = w[:i]
					}
					word = inflect(w, u, v*factor) + word[len(w):]
				}
				return FormatQuantity(v*factor, u) + sm[2] + word + sm[3][len(strings.TrimRight(sm[3], " ")):]
			}) + ")"
		})
	}
	return raw[:lead] + qty + rest + roundNote
}

// itemEnd marks where an item's name stops: its head noun is the last word before these.
var reItemEnd = regexp.MustCompile(`[,;(]| or | for | to | and |$`)

// inflectItem fixes the number of the item noun in rest (which starts its name at offset) when
// the amount crosses one: "large eggs, beaten" for 1 becomes "large egg, beaten".
func inflectItem(rest string, offset int, oldAmt, newAmt float64) string {
	if offset > len(rest) || (oldAmt > 1) == (newAmt > 1) {
		return rest
	}
	name := rest[offset:]
	end := reItemEnd.FindStringIndex(name)[0]
	phrase := strings.TrimRight(name[:end], " ")
	start := strings.LastIndexByte(phrase, ' ') + 1
	head := phrase[start:]
	var repl string
	if newAmt > 1 {
		repl = pluralize(head)
	} else {
		repl = singularize(head)
	}
	if repl == "" {
		return rest
	}
	at := offset + start
	return rest[:at] + repl + rest[at+len(head):]
}

var irregularPlurals = map[string]string{
	"leaf": "leaves", "loaf": "loaves", "half": "halves", "knife": "knives", "potato": "potatoes",
	"tomato": "tomatoes", "mango": "mangoes", "child": "children",
	// -ie nouns, which the -ies → -y rule would get wrong ("pies" → "py").
	"pie": "pies", "cookie": "cookies", "brownie": "brownies", "chilli": "chillies", "chili": "chilies",
	"calorie": "calories", "movie": "movies", "veggie": "veggies", "smoothie": "smoothies",
}

// singularize returns the singular of an English plural noun, or "" if word doesn't look plural.
func singularize(word string) string {
	lw := strings.ToLower(word)
	for sg, pl := range irregularPlurals {
		if lw == pl {
			return matchCase(word, sg)
		}
	}
	switch {
	case len(lw) < 3 || !strings.HasSuffix(lw, "s") || strings.HasSuffix(lw, "ss") || strings.HasSuffix(lw, "us"):
		return ""
	case strings.HasSuffix(lw, "ies"):
		return word[:len(word)-3] + matchCase(word[len(word)-3:], "y")
	case strings.HasSuffix(lw, "ches"), strings.HasSuffix(lw, "shes"), strings.HasSuffix(lw, "sses"), strings.HasSuffix(lw, "xes"):
		return word[:len(word)-2]
	default:
		return word[:len(word)-1]
	}
}

// pluralize returns the plural of an English singular noun, or "" if word already looks plural.
func pluralize(word string) string {
	lw := strings.ToLower(word)
	if pl, ok := irregularPlurals[lw]; ok {
		return matchCase(word, pl)
	}
	switch {
	case lw == "" || (strings.HasSuffix(lw, "s") && !strings.HasSuffix(lw, "ss")) || !isLetter(lw[len(lw)-1]):
		return ""
	case strings.HasSuffix(lw, "y") && len(lw) > 1 && !strings.ContainsRune("aeiou", rune(lw[len(lw)-2])):
		return word[:len(word)-1] + matchCase(word[len(word)-1:], "ies")
	case strings.HasSuffix(lw, "ch"), strings.HasSuffix(lw, "sh"), strings.HasSuffix(lw, "ss"), strings.HasSuffix(lw, "x"):
		return word + matchCase(word[len(word)-1:], "es")
	default:
		return word + matchCase(word[len(word)-1:], "s")
	}
}

func isLetter(b byte) bool { return b >= 'a' && b <= 'z' }

// matchCase returns repl in upper case if like is all upper case, or with a capital first
// letter if like has one.
func matchCase(like, repl string) string {
	switch {
	case like == strings.ToUpper(like) && len(like) > 1:
		return strings.ToUpper(repl)
	case like != "" && like[0] >= 'A' && like[0] <= 'Z':
		return strings.ToUpper(repl[:1]) + repl[1:]
	}
	return repl
}

// inflect returns word in the singular or plural form that fits amount, if word is a full-word
// spelling of unit ("cup", "Cups"); abbreviations come back unchanged.
func inflect(word, unit string, amount float64) string {
	info := units[unit]
	if info.Singular == "" || word == "" {
		return word
	}
	var repl string
	switch {
	case amount > 1 && strings.EqualFold(word, info.Singular):
		repl = info.Plural
	case amount <= 1 && strings.EqualFold(word, info.Plural):
		repl = info.Singular
	default:
		return word
	}
	if word[0] >= 'A' && word[0] <= 'Z' {
		repl = strings.ToUpper(repl[:1]) + repl[1:]
	}
	return repl
}

var fractions = []struct {
	v float64
	s string
}{
	// Only the fractions measuring sets have; ⅝ cup isn't something a cook measures. Thirds
	// and eighths are ASCII: models relaying the text garble those characters (see
	// render.Fractions).
	{0, ""}, {0.125, "1/8"}, {0.25, "¼"}, {1.0 / 3, "1/3"}, {0.5, "½"}, {2.0 / 3, "2/3"}, {0.75, "¾"}, {1, ""},
}

// FormatQuantity renders an amount the way a cook would write it: fractions for cups and
// spoons ("1½"), whole numbers for grams and milliliters ("350").
func FormatQuantity(v float64, unit string) string {
	if v <= 0 {
		return "0"
	}
	if units[unit].Metric {
		switch {
		case v >= 100:
			return strconv.Itoa(int(math.Round(v/5) * 5))
		case v >= 10:
			return strconv.Itoa(int(math.Round(v)))
		default:
			return strings.TrimSuffix(strings.TrimRight(strconv.FormatFloat(v, 'f', 1, 64), "0"), ".")
		}
	}
	if unit == "tsp" && v < 0.25 {
		v = max(math.Round(v*8)/8, 0.125) // the smallest spoon is ⅛ tsp; "0.08 tsp" isn't measurable
	}
	if v >= 3 && v < 10 {
		v = math.Round(v*4) / 4 // "4.05 oz" reads as 4 oz; nobody measures 4.05
	}
	whole := math.Floor(v)
	frac := v - whole
	best, bestErr := fractions[0], math.Inf(1)
	for _, f := range fractions {
		if e := math.Abs(frac - f.v); e < bestErr {
			best, bestErr = f, e
		}
	}
	if best.v == 1 {
		whole++
	}
	if bestErr > 0.04 && v < 10 {
		// Not near a familiar fraction: use a short decimal.
		return strings.TrimSuffix(strings.TrimRight(strconv.FormatFloat(v, 'f', 2, 64), "0"), ".")
	}
	if v >= 10 {
		return strconv.Itoa(int(math.Round(v)))
	}
	switch {
	case whole == 0 && best.s == "":
		return "0"
	case whole == 0:
		return best.s
	case strings.Contains(best.s, "/"):
		return strconv.Itoa(int(whole)) + " " + best.s // "1 1/3", not "11/3"
	default:
		return strconv.Itoa(int(whole)) + best.s
	}
}

// US volume ladder: 1 cup = 16 tbsp, 1 tbsp = 3 tsp.
var volumeUp = map[string]struct {
	unit string
	per  float64
}{"tsp": {"tbsp", 3}, "tbsp": {"cup", 16}}

var volumeDown = map[string]struct {
	unit string
	per  float64
	min  float64
}{"cup": {"tbsp", 16, 0.25}, "tbsp": {"tsp", 3, 1}}

// convertVolume moves a scaled cup/tbsp/tsp amount to the unit a cook would measure it in. It
// steps down when the amount gets small ("0.04 cup" is 2 tsp) and up only when the bigger unit
// gives a clean measure (12 tsp is ¼ cup, but 5 tbsp stays 5 tbsp). A range's larger end
// decides, so both ends share a unit.
func convertVolume(unit string, lo, hi float64) (string, float64, float64) {
	top := func() float64 { return max(lo, hi) }
	for {
		d, ok := volumeDown[unit]
		if !ok || top() >= d.min {
			break
		}
		unit, lo, hi = d.unit, lo*d.per, hi*d.per
	}
	for {
		u, ok := volumeUp[unit]
		// Going up must not land below where going down would start again.
		if !ok || top()/u.per < volumeDown[u.unit].min ||
			!cleanMeasure(lo/u.per, u.unit) || (hi > 0 && !cleanMeasure(hi/u.per, u.unit)) {
			break
		}
		unit, lo, hi = u.unit, lo/u.per, hi/u.per
	}
	return unit, lo, hi
}

// cleanSteps are the fractions a unit's measuring set has: cups come in ¼ and ⅓, while
// tablespoons go by halves (⅓ tbsp is a teaspoon, so it reads better as one).
var cleanSteps = map[string][]float64{
	"cup":  {0, 0.25, 1.0 / 3, 0.5, 2.0 / 3, 0.75, 1},
	"tbsp": {0, 0.5, 1},
}

// cleanMeasure reports whether v lands on one of unit's measuring-set fractions.
func cleanMeasure(v float64, unit string) bool {
	frac := v - math.Floor(v)
	for _, f := range cleanSteps[unit] {
		if math.Abs(frac-f) < 0.01 {
			return true
		}
	}
	return false
}

// respell gives the unit word for to in the style of word, a spelling of from: a full word
// ("Cups") becomes a full word ("Tablespoons"), an abbreviation ("c", "T") the short name.
func respell(word, from, to string) string {
	fi, ti := units[from], units[to]
	if ti.Singular == "" || !(strings.EqualFold(word, fi.Singular) || strings.EqualFold(word, fi.Plural)) {
		return to
	}
	repl := ti.Singular
	if strings.EqualFold(word, fi.Plural) {
		repl = ti.Plural
	}
	if word[0] >= 'A' && word[0] <= 'Z' {
		repl = strings.ToUpper(repl[:1]) + repl[1:]
	}
	return repl
}
