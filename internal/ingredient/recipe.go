package ingredient

import "github.com/ddombrow/malachi-recipes/internal/recipe"

// Fill parses every ingredient's Raw text into its structured fields.
func Fill(r *recipe.Recipe) {
	for i := range r.Ingredients {
		in := &r.Ingredients[i]
		p := Parse(in.Raw)
		in.Quantity, in.QuantityMax, in.Unit, in.Item, in.Note = p.Quantity, p.QuantityMax, p.Unit, p.Item, p.Note
	}
}

// ScaleRecipe returns a copy of r with every ingredient scaled by factor. Raw text is rewritten
// (keeping its wording) and the parsed quantities are multiplied.
func ScaleRecipe(r *recipe.Recipe, factor float64) *recipe.Recipe {
	out := *r
	out.Ingredients = make([]recipe.Ingredient, len(r.Ingredients))
	for i, in := range r.Ingredients {
		in.Raw = Scale(in.Raw, factor)
		if in.Quantity > 0 {
			// Re-read the scaled line: scaling may have changed the unit (0.04 cup -> 2 tsp).
			if p := Parse(in.Raw); p.Quantity > 0 {
				in.Quantity, in.QuantityMax, in.Unit = p.Quantity, p.QuantityMax, p.Unit
			} else {
				in.Quantity *= factor
				in.QuantityMax *= factor
			}
		}
		out.Ingredients[i] = in
	}
	if r.Servings > 0 {
		out.Servings = r.Servings * factor
		out.ServingsText = Scale(r.ServingsText, factor) // keeps ranges: "4–6" ×2 = "8–12"
	}
	return &out
}
