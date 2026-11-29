// Package ingredient parses ingredient lines ("2 ¼ cups (290 g) all-purpose flour, sifted")
// into quantity, unit, item, and note, and scales them.
package ingredient

import (
	"sort"
	"strings"
)

// unitInfo describes a canonical unit.
type unitInfo struct {
	Name      string // canonical name, e.g. "tbsp"
	Metric    bool   // rounds to whole numbers when scaled, not fractions
	Container bool   // "can", "package": a parenthesized size describes one container and doesn't scale
	Whole     bool   // counted one by one ("2 cloves", "3 eggs"): scaled amounts round to whole numbers
	Singular  string // full-word forms for re-pluralizing after scaling ("" for abbreviations)
	Plural    string
}

var units = map[string]unitInfo{}

// unitAliases maps every spelling (lowercase, without a trailing period) to its canonical unit.
var unitAliases = map[string]string{}

// aliasesByLength lists aliases longest first, so "fluid ounces" wins over "ounces".
var aliasesByLength []string

func addUnit(u unitInfo, aliases ...string) {
	units[u.Name] = u
	unitAliases[u.Name] = u.Name
	for _, a := range aliases {
		unitAliases[a] = u.Name
	}
}

func init() {
	word := func(name, singular, plural string, aliases ...string) {
		addUnit(unitInfo{Name: name, Singular: singular, Plural: plural}, append(aliases, singular, plural)...)
	}
	container := func(name, singular, plural string, aliases ...string) {
		addUnit(unitInfo{Name: name, Singular: singular, Plural: plural, Container: true, Whole: true}, append(aliases, singular, plural)...)
	}
	counted := func(name, singular, plural string, aliases ...string) {
		addUnit(unitInfo{Name: name, Singular: singular, Plural: plural, Whole: true}, append(aliases, singular, plural)...)
	}
	metric := func(name string, aliases ...string) {
		addUnit(unitInfo{Name: name, Metric: true}, aliases...)
	}

	// Volume
	word("tsp", "teaspoon", "teaspoons", "tsps", "tsp", "t")
	word("tbsp", "tablespoon", "tablespoons", "tbsps", "tbs", "tbl", "tblsp", "tbsp", "T")
	word("cup", "cup", "cups", "c")
	word("fl oz", "fluid ounce", "fluid ounces", "fl oz", "fl. oz", "floz", "fl.oz")
	word("pt", "pint", "pints", "pts")
	word("qt", "quart", "quarts", "qts")
	word("gal", "gallon", "gallons", "gals")
	metric("ml", "milliliter", "milliliters", "millilitre", "millilitres", "mls", "mL")
	metric("cl", "centiliter", "centiliters", "centilitre", "centilitres")
	metric("dl", "deciliter", "deciliters", "decilitre", "decilitres")
	metric("l", "liter", "liters", "litre", "litres", "ltr", "L")

	// Mass
	metric("g", "gram", "grams", "gr", "grs", "gm", "gms")
	metric("kg", "kilogram", "kilograms", "kilo", "kilos", "kgs")
	metric("mg", "milligram", "milligrams")
	word("oz", "ounce", "ounces", "oz", "ozs")
	word("lb", "pound", "pounds", "lbs", "lb")

	// Small amounts and counted things
	counted("pinch", "pinch", "pinches")
	counted("dash", "dash", "dashes")
	counted("drop", "drop", "drops")
	counted("clove", "clove", "cloves")
	counted("slice", "slice", "slices")
	counted("piece", "piece", "pieces", "pcs", "pc")
	word("stick", "stick", "sticks")
	word("bunch", "bunch", "bunches")
	counted("sprig", "sprig", "sprigs")
	counted("head", "head", "heads")
	counted("stalk", "stalk", "stalks")
	word("handful", "handful", "handfuls")
	counted("sheet", "sheet", "sheets")
	counted("leaf", "leaf", "leaves")
	counted("cube", "cube", "cubes")
	counted("spoonful", "spoonful", "spoonfuls")
	counted("scoop", "scoop", "scoops")
	word("knob", "knob", "knobs")
	word("inch", "inch", "inches", "in")
	metric("cm", "centimeter", "centimeters", "centimetre", "centimetres")

	// Containers
	container("can", "can", "cans", "tin", "tins")
	container("package", "package", "packages", "pkg", "pkgs", "pack", "packs")
	container("packet", "packet", "packets", "sachet", "sachets", "envelope", "envelopes")
	container("jar", "jar", "jars")
	container("bottle", "bottle", "bottles")
	container("box", "box", "boxes")
	container("bag", "bag", "bags")
	container("carton", "carton", "cartons")

	units[""] = unitInfo{Whole: true} // no unit: "3 eggs", "1 pie shell"

	for a := range unitAliases {
		aliasesByLength = append(aliasesByLength, a)
	}
	sort.Slice(aliasesByLength, func(i, j int) bool {
		if len(aliasesByLength[i]) != len(aliasesByLength[j]) {
			return len(aliasesByLength[i]) > len(aliasesByLength[j])
		}
		return aliasesByLength[i] < aliasesByLength[j]
	})
}

// caseSensitive aliases: "T" is tablespoon and "t" teaspoon; "L" is liter but "l" alone is too
// ambiguous to accept lowercase-insensitively alongside the others, so these match exactly.
var caseSensitive = map[string]bool{"T": true, "t": true, "L": true, "mL": true, "c": true}

// matchUnit finds a unit at the start of s. It returns the canonical unit and the number of bytes
// consumed (including a trailing period and "of"), or "", 0.
func matchUnit(s string) (string, int) {
	for _, a := range aliasesByLength {
		if len(s) < len(a) {
			continue
		}
		head := s[:len(a)]
		if caseSensitive[a] {
			if head != a {
				continue
			}
		} else if !strings.EqualFold(head, a) {
			continue
		}
		n := len(a)
		if n < len(s) && s[n] == '.' {
			n++
		}
		// Must end at a word boundary: "c" must not match "carrots", "in" not "instant".
		if n < len(s) {
			r := s[n]
			if r != ' ' && r != ',' && r != ')' && r != '/' && r != '\t' {
				continue
			}
		}
		// Single letters are only units when something follows: "1 c flour", not "Vitamin C".
		if len(a) == 1 && n >= len(s) {
			continue
		}
		rest := s[n:]
		trimmed := strings.TrimLeft(rest, " ")
		if strings.HasPrefix(strings.ToLower(trimmed), "of ") {
			n += len(rest) - len(trimmed) + 3
		}
		return unitAliases[a], n
	}
	return "", 0
}

// Size words describe the item, not the amount: "2 large eggs".
var sizeWords = map[string]bool{
	"small": true, "medium": true, "large": true, "big": true, "extra-large": true, "jumbo": true,
	"heaping": true, "heaped": true, "level": true, "scant": true, "generous": true, "rounded": true,
	"medium-sized": true, "large-sized": true, "small-sized": true,
}

// Preparation words that lead an item ("sliced mushrooms") move to the note so the item is
// the thing you'd buy. Words that name a different product ("ground beef", "dried figs") stay.
var prepWords = map[string]bool{
	"chopped": true, "sliced": true, "diced": true, "minced": true, "grated": true, "shredded": true,
	"crushed": true, "melted": true, "softened": true, "beaten": true, "peeled": true, "cubed": true,
	"halved": true, "quartered": true, "julienned": true, "mashed": true, "sifted": true,
	"trimmed": true, "rinsed": true, "drained": true, "deseeded": true, "seeded": true, "pitted": true,
	"cooked": true, "uncooked": true, "packed": true, "firmly": true, "loosely": true, "finely": true,
	"coarsely": true, "roughly": true, "thinly": true, "thickly": true, "freshly": true, "lightly": true,
	"well": true, "very": true, "and": false,
}

// Phrases that end an item and belong in the note: "salt to taste".
var trailingNotes = []string{
	"to taste", "as needed", "as required", "or to taste", "for garnish", "for garnishing",
	"for serving", "to serve", "for frying", "for deep frying", "for greasing", "for dusting",
	"for decoration", "optional",
}
