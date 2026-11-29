package ingredient

import "testing"

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		qty, max float64
		unit     string
		item     string
		note     string
		conf     Confidence
	}{
		{"¾ cup (175 g) Butter, cold", 0.75, 0, "cup", "Butter", "175 g; cold", High},
		{"2 ¼ cups (600 ml / 290 g) all-purpose flour", 2.25, 0, "cup", "all-purpose flour", "600 ml / 290 g", High},
		{"1 1/2 tsp baking soda", 1.5, 0, "tsp", "baking soda", "", High},
		{"2½ tablespoons olive oil", 2.5, 0, "tbsp", "olive oil", "", High},
		{"3–4 ea. Large apples", 3, 4, "", "apples", "large", High},
		{"½–1 cup white granulated sugar", 0.5, 1, "cup", "white granulated sugar", "", High},
		{"1 to 2 cloves garlic, minced", 1, 2, "clove", "garlic", "minced", High},
		{"4 eggs", 4, 0, "", "eggs", "", High},
		{"2 large eggs, beaten", 2, 0, "", "eggs", "large; beaten", High},
		{"3 pinches of salt", 3, 0, "pinch", "salt", "", High},
		{"a pinch of nutmeg", 1, 0, "pinch", "nutmeg", "", High},
		{"Salt to taste", 0, 0, "", "Salt", "to taste", Medium},
		{"Flour", 0, 0, "", "Flour", "", Medium},
		{"fresh parsley for garnish", 0, 0, "", "fresh parsley", "for garnish", Medium},
		{"1 package (8 oz) sliced mushrooms", 1, 0, "package", "mushrooms", "sliced; 8 oz", High},
		{"2 (14 oz) cans diced tomatoes, drained", 2, 0, "can", "tomatoes", "diced; 14 oz each; drained", High},
		{"8 oz wide egg noodles (figures are for yolk-free noodles)", 8, 0, "oz", "wide egg noodles", "figures are for yolk-free noodles", High},
		{"1 large (1 cup/150 g) coarsely-chopped onion", 1, 0, "", "onion", "coarsely-chopped; large; 1 cup/150 g", High},
		{"about 3 pounds chicken cutlets", 3, 0, "lb", "chicken cutlets", "about", High},
		{"2 sticks (½ lb / 225 g / 1 cup) butter, softened", 2, 0, "stick", "butter", "½ lb / 225 g / 1 cup; softened", High},
		{"1 teaspoon dry ground lemon or orange peel (optional)", 1, 0, "tsp", "dry ground lemon or orange peel", "optional", Low},
		{"500 g minced beef", 500, 0, "g", "beef", "minced", High},
		{"1 T sugar", 1, 0, "tbsp", "sugar", "", High},
		{"1 t salt", 1, 0, "tsp", "salt", "", High},
		{"1 c flour", 1, 0, "cup", "flour", "", High},
		{"2 carrots", 2, 0, "", "carrots", "", High},
		{"1 instant yeast packet", 1, 0, "", "instant yeast packet", "", High},
		{"1 fl oz lemon juice", 1, 0, "fl oz", "lemon juice", "", High},
		{"2 bay leaves", 2, 0, "", "bay leaves", "", High},
		{"one onion", 1, 0, "", "onion", "", High},
		{"a few sprigs of thyme", 0, 0, "", "a few sprigs of thyme", "", Low},
		{"About 1 cup water", 1, 0, "cup", "water", "about", High},
		{"~3 cups milk", 3, 0, "cup", "milk", "about", High},
		{"c. 6 cups (800 g, 100%) Flour", 6, 0, "cup", "Flour", "about; 800 g, 100%", High},
		{"2 tablespoons flour OR 1 egg", 2, 0, "tbsp", "flour", "OR 1 egg", High},
		{"100 g tomato paste or 4 medium ripe tomatoes, finely diced", 100, 0, "g", "tomato paste", "or 4 medium ripe tomatoes, finely diced", High},
		{"Butter, margarine, or cooking oil", 0, 0, "", "Butter, margarine, or cooking oil", "", Medium},
		{"About 1 kg/2¼ lb starchy (floury) potatoes", 1, 0, "kg", "starchy potatoes", "about; 2¼ lb; floury", High},
	} {
		p := Parse(tc.raw)
		if p.Quantity != tc.qty || p.QuantityMax != tc.max || p.Unit != tc.unit || p.Item != tc.item ||
			p.Note != tc.note || p.Confidence != tc.conf {
			t.Errorf("Parse(%q)\n got  qty=%v max=%v unit=%q item=%q note=%q conf=%v\n want qty=%v max=%v unit=%q item=%q note=%q conf=%v",
				tc.raw, p.Quantity, p.QuantityMax, p.Unit, p.Item, p.Note, p.Confidence,
				tc.qty, tc.max, tc.unit, tc.item, tc.note, tc.conf)
		}
	}
}

func TestScale(t *testing.T) {
	for _, tc := range []struct {
		raw    string
		factor float64
		want   string
	}{
		{"¾ cup (175 g) butter, cold", 2, "1½ cups (350 g) butter, cold"},
		{"2 cups flour", 0.5, "1 cup flour"},
		{"1 Cup milk", 3, "3 Cups milk"},
		{"3–4 large apples", 2, "6–8 large apples"},
		{"1 1/2 tsp salt", 2, "1 tbsp salt"},
		{"2 (14 oz) cans diced tomatoes", 0.5, "1 (14 oz) can diced tomatoes"},
		{"1 can (10.75 oz) condensed soup", 2, "2 cans (10.75 oz) condensed soup"},
		{"1 large (1 cup/150 g) onion", 2, "2 large (2 cups/300 g) onion"},
		{"500 g beef", 1.5, "750 g beef"},
		{"Salt to taste", 2, "Salt to taste"},
		{"a pinch of salt", 2, "2 pinches of salt"},
		{"about 3 pounds chicken", 0.5, "about 1½ pounds chicken"},
		{"~3 cups milk", 2, "~6 cups milk"},
		{"1 egg", 1, "1 egg"},
		{"4 eggs", 0.25, "1 egg"},
		{"2 large eggs, beaten", 1.0 / 3, "1 large egg, beaten (rounded up from 2/3)"},
		{"1 unbaked 9-inch pie shell", 1.0 / 3, "1 unbaked 9-inch pie shell (rounded up from 1/3)"},
		{"1 large onion, diced", 2, "2 large onions, diced"},
		{"3 eggs", 1.5, "5 eggs"}, // 4.5 → 5, close enough not to need a note
		{"2 eggs", 0.75, "2 eggs (rounded up from 1½)"},
		{"1 cherry tomato", 3, "3 cherry tomatoes"},
		{"2 cloves garlic, minced", 0.25, "1 clove garlic, minced (rounded up from ½)"},
		{"3 bay leaves", 0.5, "2 bay leaves (rounded up from 1½)"},
		{"2 peaches", 0.5, "1 peach"},
		{"2 dried red chillies", 0.5, "1 dried red chilli"},
		{"4 mini pies", 0.25, "1 mini pie"},
		{"2 spoonfuls vinegar", 0.5, "1 spoonful vinegar"},
		{"1 spoonful mustard", 3, "3 spoonfuls mustard"},
		{"1½ large onions, diced", 0.25, "1 large onion, diced (rounded up from ½)"},
		{"4 strawberries", 0.25, "1 strawberry"},
		{"2–3 carrots", 0.5, "1–2 carrots"},
		{"1–2 eggs", 0.25, "1 egg (rounded up from ½)"},
		{"2 (14 oz) cans diced tomatoes", 0.25, "1 (14 oz) can diced tomatoes (rounded up from ½)"},
		{"⅛ cup (30 g) sugar", 1.0 / 3, "2 teaspoons (10 g) sugar"},
		{"1/4 cup oil", 0.5, "2 tablespoons oil"},
		{"1/4 Cup oil", 0.5, "2 Tablespoons oil"},
		{"1/2 c sugar", 0.25, "2 tbsp sugar"},
		{"1 tablespoon vinegar", 0.5, "1½ teaspoons vinegar"},
		{"2 tsp salt", 6, "¼ cup salt"},
		{"1 tsp salt", 3, "1 tbsp salt"},
		{"1 tbsp butter", 5, "5 tbsp butter"},
		{"1 tbsp butter", 8, "½ cup butter"},
		{"1–2 tbsp honey", 0.5, "½–1 tbsp honey"},
		{"1–2 tbsp honey", 0.25, "¾–1½ tsp honey"},
		{"2 tsp salt", 2, "4 tsp salt"},
	} {
		if got := Scale(tc.raw, tc.factor); got != tc.want {
			t.Errorf("Scale(%q, %v) = %q, want %q", tc.raw, tc.factor, got, tc.want)
		}
	}
}

func TestFormatQuantity(t *testing.T) {
	for _, tc := range []struct {
		v    float64
		unit string
		want string
	}{
		{0.5, "cup", "½"}, {1.5, "cup", "1½"}, {0.333, "cup", "1/3"}, {1.333, "cup", "1 1/3"}, {0.125, "tsp", "1/8"}, {0.08, "tsp", "1/8"}, {0.17, "tsp", "1/8"}, {0.2, "tsp", "¼"}, {2, "", "2"}, {1.98, "tbsp", "2"},
		{0.6, "tsp", "0.6"}, {12.4, "", "12"}, {347, "g", "345"}, {12.6, "ml", "13"}, {2.5, "g", "2.5"},
		{4.05, "oz", "4"}, {4.25, "oz", "4¼"}, {3.4, "lb", "3½"},
	} {
		if got := FormatQuantity(tc.v, tc.unit); got != tc.want {
			t.Errorf("FormatQuantity(%v, %q) = %q, want %q", tc.v, tc.unit, got, tc.want)
		}
	}
}
