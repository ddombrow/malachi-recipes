package ingredient

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Confidence says how much to trust a parse. Low-confidence lines are candidates for an
// LLM fallback; the raw text is always kept and displayed either way.
type Confidence int

const (
	Low Confidence = iota
	Medium
	High
)

func (c Confidence) String() string {
	return [...]string{"low", "medium", "high"}[c]
}

// Parsed is a structured ingredient line.
type Parsed struct {
	Quantity    float64 // 0 when absent ("salt to taste")
	QuantityMax float64 // upper bound of a range ("3–4"), else 0
	Unit        string  // canonical unit ("cup", "tbsp", "g"), "" for counts
	Item        string  // what you'd buy: "all-purpose flour"
	Note        string  // everything else: "sifted; 290 g"
	Confidence  Confidence
}

var vulgar = map[rune]float64{
	'½': 0.5, '¼': 0.25, '¾': 0.75, '⅓': 1.0 / 3, '⅔': 2.0 / 3, '⅛': 0.125, '⅜': 0.375, '⅝': 0.625,
	'⅞': 0.875, '⅕': 0.2, '⅖': 0.4, '⅗': 0.6, '⅘': 0.8, '⅙': 1.0 / 6, '⅚': 5.0 / 6,
}

const (
	vulgarClass = `½¼¾⅓⅔⅛⅜⅝⅞⅕⅖⅗⅘⅙⅚`
	numPat      = `\d+\s*[` + vulgarClass + `]|[` + vulgarClass + `]|\d+\s+\d+\s*/\s*\d+|\d+\s*/\s*\d+|\d+(?:[.,]\d+)?`
)

var (
	// Leading quantity with an optional range: "2", "1 1/2", "2¼", "3–4", "1 to 2", "½-1".
	reQty = regexp.MustCompile(`^(?:((?i:about|approx\.?|approximately|roughly|around|nearly|up to|at least|circa|ca\.|c\.))\s+|(~)\s*)?` +
		`(` + numPat + `)(?:\s*(?:-|–|—|to|or)\s*(` + numPat + `))?(?:\s*x\b)?`)
	reWordQty = regexp.MustCompile(`(?i)^(a|an|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|` +
		`half|a half|half a|a dozen|dozen|a couple of|a couple|couple of)\b\s*`)
	reParen   = regexp.MustCompile(`\(([^()]*)\)`)
	reMeasure = regexp.MustCompile(`^\s*(?:about\s+|approx\.?\s+)?(?:` + numPat + `)`)
	reSpaces  = regexp.MustCompile(`\s+`)
	// "/2¼ lb" right after a unit; the unit must be followed by a space so "/2 lb" isn't "/2 large".
	reSlashMeasure = regexp.MustCompile(`^/\s*(?:` + numPat + `)\s*[A-Za-z.]+\b`)
	// " or 1 egg", " OR 60 ml": an alternative that brings its own amount.
	reOrAmount = regexp.MustCompile(`\s(?:or|OR|Or)\s+(?:` + numPat + `|a\s|an\s)`)
)

var wordNumbers = map[string]float64{
	"a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7,
	"eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12, "half": 0.5, "a half": 0.5,
	"half a": 0.5, "a dozen": 12, "dozen": 12, "a couple of": 2, "a couple": 2, "couple of": 2,
}

// ParseNumber parses "2", "2.5", "1/2", "1 1/2", "½", "2½", "2 ¼".
func ParseNumber(s string) (float64, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	if s == "" {
		return 0, false
	}
	runes := []rune(s)
	if f, ok := vulgar[runes[len(runes)-1]]; ok {
		head := strings.TrimSpace(string(runes[:len(runes)-1]))
		if head == "" {
			return f, true
		}
		w, err := strconv.ParseFloat(head, 64)
		return w + f, err == nil
	}
	if i := strings.Index(s, "/"); i >= 0 {
		left, right := strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:])
		whole := 0.0
		if sp := strings.LastIndex(left, " "); sp >= 0 {
			w, err := strconv.ParseFloat(left[:sp], 64)
			if err != nil {
				return 0, false
			}
			whole, left = w, strings.TrimSpace(left[sp:])
		}
		n, err1 := strconv.ParseFloat(left, 64)
		d, err2 := strconv.ParseFloat(right, 64)
		if err1 != nil || err2 != nil || d == 0 {
			return 0, false
		}
		return whole + n/d, true
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

// Parse splits an ingredient line into its parts. It never fails; check Confidence.
func Parse(raw string) Parsed {
	var p Parsed
	var notes []string
	s := strings.TrimSpace(reSpaces.ReplaceAllString(raw, " "))
	s = strings.TrimLeft(s, "-•*·– ")

	// Quantity.
	qtyFound := false
	if m := reQty.FindStringSubmatchIndex(s); m != nil {
		if v, ok := ParseNumber(s[m[6]:m[7]]); ok {
			p.Quantity, qtyFound = v, true
			if m[8] >= 0 {
				if hi, ok := ParseNumber(s[m[8]:m[9]]); ok && hi > v {
					p.QuantityMax = hi
				}
			}
			if m[2] >= 0 || m[4] >= 0 {
				notes = append(notes, "about")
			}
			s = strings.TrimSpace(s[m[1]:])
		}
	}
	if !qtyFound {
		if m := reWordQty.FindStringSubmatch(s); m != nil {
			rest := s[len(m[0]):]
			word := strings.ToLower(strings.TrimSpace(m[1]))
			// "a"/"an" only count with a unit ("a pinch of salt"), not "a few sprigs".
			if u, _ := matchUnit(skipSize(rest)); u != "" || (word != "a" && word != "an") {
				p.Quantity, qtyFound = wordNumbers[word], true
				s = rest
			}
		}
	}

	// A parenthesis right after the quantity, before a container unit, is the container's size:
	// "2 (14 oz) cans tomatoes".
	if qtyFound {
		if m := reParen.FindStringSubmatchIndex(s); m != nil && m[0] == 0 {
			rest := strings.TrimSpace(s[m[1]:])
			if u, _ := matchUnit(rest); u != "" {
				notes = append(notes, strings.TrimSpace(s[m[2]:m[3]])+" each")
				s = rest
			}
		}
	}

	// Size words and unit: "2 large cloves garlic", "1 large onion".
	if qtyFound {
		var sizes []string
		for {
			w, rest := firstWord(s)
			if !sizeWords[strings.ToLower(w)] {
				break
			}
			sizes = append(sizes, strings.ToLower(w))
			s = rest
		}
		if u, n := matchUnit(s); u != "" {
			p.Unit = u
			s = strings.TrimSpace(s[n:])
			// "1 kg/2¼ lb potatoes": the equivalent after the slash is a note.
			if strings.HasPrefix(s, "/") {
				if m := reSlashMeasure.FindStringIndex(s); m != nil {
					notes = append(notes, strings.TrimSpace(s[1:m[1]]))
					s = strings.TrimSpace(s[m[1]:])
				}
			}
		} else if w, rest := firstWord(s); strings.EqualFold(strings.TrimSuffix(w, "."), "ea") || strings.EqualFold(w, "each") {
			s = rest // "3–4 ea. apples": a count
		}
		for { // sizes can also follow the unit: "3 ea. large apples"
			w, rest := firstWord(s)
			if !sizeWords[strings.ToLower(w)] || rest == "" {
				break
			}
			sizes = append(sizes, strings.ToLower(w))
			s = rest
		}
		notes = append(notes, sizes...)
	}

	// Parentheticals: measurements ("175 g", "1 cup / 150 g") and remarks ("optional").
	for {
		m := reParen.FindStringSubmatchIndex(s)
		if m == nil {
			break
		}
		inner := strings.TrimSpace(s[m[2]:m[3]])
		if inner != "" {
			notes = append(notes, inner)
		}
		s = strings.TrimSpace(s[:m[0]] + " " + s[m[1]:])
	}
	s = reSpaces.ReplaceAllString(s, " ")

	// An alternative with its own amount goes to the note: "flour OR 1 egg" -> item "flour".
	var alt string
	if m := reOrAmount.FindStringIndex(s); m != nil && m[0] > 0 {
		alt = strings.TrimSpace(s[m[0]:])
		s = strings.TrimSpace(s[:m[0]])
	}

	// Everything after the first comma is a note ("butter, softened"), unless the commas list
	// alternatives: "Butter, margarine, or cooking oil".
	item, after, hasComma := strings.Cut(s, ",")
	alternatives := hasComma && isAlternatives(s)
	if alternatives {
		item, hasComma = s, false
	}
	if hasComma {
		if a := strings.TrimSpace(after); a != "" {
			notes = append(notes, a)
		}
	}
	item = strings.TrimSpace(item)

	// Trailing phrases: "salt to taste", "parsley for garnish".
	for changed := true; changed; {
		changed = false
		low := strings.ToLower(item)
		for _, t := range trailingNotes {
			if strings.HasSuffix(low, " "+t) || low == t {
				notes = append(notes, t)
				item = strings.TrimSpace(item[:len(item)-len(t)])
				changed = true
				break
			}
		}
	}

	// Leading preparation words: "finely chopped onion" -> item "onion", note "finely chopped".
	var prep []string
	for {
		w, rest := firstWord(item)
		lw := strings.ToLower(strings.Trim(w, ","))
		base := lw
		if i := strings.Index(lw, "-"); i > 0 { // "coarsely-chopped"
			base = lw[:i]
			if !prepWords[lw[i+1:]] {
				base = ""
			}
		}
		if !prepWords[base] || rest == "" {
			break
		}
		prep = append(prep, lw)
		item = rest
	}
	if len(prep) > 0 {
		notes = append([]string{strings.Join(prep, " ")}, notes...)
	}

	item = strings.TrimSpace(strings.TrimRight(item, " .;:"))
	if strings.HasPrefix(strings.ToLower(item), "of ") {
		item = strings.TrimSpace(item[3:])
	}
	p.Item = item
	p.Note = joinNotes(strings.Join(notes, "; "), alt)
	p.Confidence = confidence(p, qtyFound, alternatives)
	return p
}

// isAlternatives recognizes "a, b, or c" / "a, b and c" lists of short items.
func isAlternatives(s string) bool {
	parts := strings.Split(s, ",")
	if len(parts) < 2 {
		return false
	}
	last := strings.TrimSpace(parts[len(parts)-1])
	low := strings.ToLower(last)
	if !strings.HasPrefix(low, "or ") && !strings.HasPrefix(low, "and ") {
		return false
	}
	for _, p := range parts {
		w := strings.Fields(p)
		if len(w) == 0 || len(w) > 4 {
			return false
		}
	}
	return true
}

func joinNotes(a, b string) string {
	if b == "" {
		return a
	}
	if a == "" {
		return b
	}
	return a + "; " + b
}

func confidence(p Parsed, qtyFound, alternatives bool) Confidence {
	words := len(strings.Fields(p.Item))
	if alternatives {
		words = len(strings.Fields(strings.Split(p.Item, ",")[0])) // judge by the first option
	}
	if p.Item == "" || words > 8 {
		return Low
	}
	hasDigit := strings.IndexFunc(p.Item, unicode.IsDigit) >= 0
	if hasDigit {
		return Low
	}
	if qtyFound && words <= 5 {
		return High
	}
	if !qtyFound && words <= 4 {
		return Medium // "salt to taste", "flour"
	}
	return Low
}

func firstWord(s string) (string, string) {
	s = strings.TrimSpace(s)
	w, rest, _ := strings.Cut(s, " ")
	return w, strings.TrimSpace(rest)
}

func skipSize(s string) string {
	for {
		w, rest := firstWord(s)
		if !sizeWords[strings.ToLower(w)] {
			return s
		}
		s = rest
	}
}
