package render

import (
	"strings"
	"unicode"

	"github.com/ddombrow/malachi-recipes/internal/recipe"
)

// rareFractions are the vulgar-fraction characters spelled out in output. Models relaying a
// recipe copy ½ ¼ ¾ reliably but garble rarer ones (⅛ came back as the mojibake "â…›"), so
// only those three stay as characters.
var rareFractions = map[rune]string{
	'⅓': "1/3", '⅔': "2/3", '⅕': "1/5", '⅖': "2/5", '⅗': "3/5", '⅘': "4/5", '⅙': "1/6", '⅚': "5/6",
	'⅐': "1/7", '⅛': "1/8", '⅜': "3/8", '⅝': "5/8", '⅞': "7/8", '⅑': "1/9", '⅒': "1/10",
}

// Fractions rewrites rare fraction characters as ASCII ("1⅛ cups" → "1 1/8 cups") and the
// fraction slash ⁄ as "/".
func Fractions(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { _, ok := rareFractions[r]; return ok || r == '⁄' }) {
		return s
	}
	var b strings.Builder
	var prev rune
	for _, r := range s {
		if a, ok := rareFractions[r]; ok {
			if unicode.IsDigit(prev) {
				b.WriteByte(' ') // "1⅛" would read as "11/8"
			}
			b.WriteString(a)
		} else if r == '⁄' {
			b.WriteByte('/')
		} else {
			b.WriteRune(r)
		}
		prev = r
	}
	return b.String()
}

// ForOutput returns a copy of r with its display text passed through Fractions.
func ForOutput(r *recipe.Recipe) *recipe.Recipe {
	out := *r
	out.Title, out.Description, out.Notes = Fractions(r.Title), Fractions(r.Description), Fractions(r.Notes)
	out.ServingsText, out.Yield, out.TimeText = Fractions(r.ServingsText), Fractions(r.Yield), Fractions(r.TimeText)
	out.Ingredients = make([]recipe.Ingredient, len(r.Ingredients))
	for i, in := range r.Ingredients {
		in.Raw, in.Item, in.Note, in.Section = Fractions(in.Raw), Fractions(in.Item), Fractions(in.Note), Fractions(in.Section)
		out.Ingredients[i] = in
	}
	out.Steps = make([]recipe.Step, len(r.Steps))
	for i, st := range r.Steps {
		st.Text, st.Section = Fractions(st.Text), Fractions(st.Section)
		out.Steps[i] = st
	}
	return &out
}

// SummariesForOutput passes search results' display text through Fractions, in place.
func SummariesForOutput(items []recipe.Summary) {
	for i := range items {
		s := &items[i]
		s.Title, s.Description, s.ServingsText = Fractions(s.Title), Fractions(s.Description), Fractions(s.ServingsText)
	}
}
