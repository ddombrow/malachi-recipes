// Package recipe defines the domain types shared by importers, storage, and rendering.
package recipe

// Recipe is a normalized recipe, independent of where it came from.
type Recipe struct {
	ID          int64  `json:"id,omitempty"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`

	// Source identifies the importer ("wikibooks", "url", "manual"); SourceID is
	// that importer's stable key for the recipe (page id, canonical URL, ...).
	Source      string `json:"source"`
	SourceID    string `json:"source_id,omitempty"`
	SourceURL   string `json:"source_url,omitempty"`
	Author      string `json:"author,omitempty"` // who wrote it, as credited by the source
	License     string `json:"license,omitempty"`
	Attribution string `json:"attribution,omitempty"`

	Servings     float64 `json:"servings,omitempty"`      // numeric, for scaling; 0 = unknown
	ServingsText string  `json:"servings_text,omitempty"` // as written, e.g. "4–6"
	Yield        string  `json:"yield,omitempty"`

	PrepMinutes  int    `json:"prep_minutes,omitempty"`
	CookMinutes  int    `json:"cook_minutes,omitempty"`
	TotalMinutes int    `json:"total_minutes,omitempty"`
	TimeText     string `json:"time_text,omitempty"`

	Difficulty int    `json:"difficulty,omitempty"` // 1–5, 0 = unknown
	ImageURL   string `json:"image_url,omitempty"`
	Notes      string `json:"notes,omitempty"` // markdown
	Incomplete bool   `json:"incomplete,omitempty"`

	Ingredients []Ingredient `json:"ingredients"`
	Steps       []Step       `json:"steps"`
	Tags        []Tag        `json:"tags,omitempty"`
}

// Ingredient is one ingredient line. Raw is always what the source said and is
// what gets displayed; the parsed fields are best-effort and may be empty.
type Ingredient struct {
	Section     string  `json:"section,omitempty"` // e.g. "For the sauce"
	Raw         string  `json:"raw"`
	Quantity    float64 `json:"quantity,omitempty"`
	QuantityMax float64 `json:"quantity_max,omitempty"`
	Unit        string  `json:"unit,omitempty"`
	Item        string  `json:"item,omitempty"`
	Note        string  `json:"note,omitempty"`
}

// Step is one instruction.
type Step struct {
	Section string `json:"section,omitempty"`
	Text    string `json:"text"`
}

// Tag kinds.
const (
	TagCategory   = "category"   // course, dish type, technique, occasion, ...
	TagIngredient = "ingredient" // main ingredients ("beef", "garlic")
	TagCuisine    = "cuisine"
	TagDiet       = "diet"
)

// Tag is a typed label used for browsing and filtering.
type Tag struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// Summary is the lightweight form returned by search and list.
type Summary struct {
	ID           int64    `json:"id"`
	Slug         string   `json:"slug"`
	Title        string   `json:"title"`
	Description  string   `json:"description,omitempty"`
	Source       string   `json:"source"`
	TotalMinutes int      `json:"total_minutes,omitempty"`
	ServingsText string   `json:"servings_text,omitempty"`
	Tags         []string `json:"tags,omitempty"`
}
