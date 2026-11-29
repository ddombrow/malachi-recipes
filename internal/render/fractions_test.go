package render

import "testing"

func TestFractions(t *testing.T) {
	for in, want := range map[string]string{
		"⅛ cup (30 g) sugar": "1/8 cup (30 g) sugar",
		"1⅓ cups flour":      "1 1/3 cups flour",
		"1 ⅔ cups milk":      "1 2/3 cups milk",
		"½ tsp salt, ¾ cup":  "½ tsp salt, ¾ cup",
		"3⁄4 cup":            "3/4 cup",
		"puréed – no change": "puréed – no change",
	} {
		if got := Fractions(in); got != want {
			t.Errorf("Fractions(%q) = %q, want %q", in, got, want)
		}
	}
}
