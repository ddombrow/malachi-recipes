// Package render formats recipes for display.
package render

import (
	"fmt"
	"strings"

	"github.com/ddombrow/malachi-recipes/internal/recipe"
)

// Minutes formats a duration in minutes as "1 hr 15 min".
func Minutes(m int) string {
	switch {
	case m <= 0:
		return ""
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m%60 == 0:
		return fmt.Sprintf("%d hr", m/60)
	default:
		return fmt.Sprintf("%d hr %d min", m/60, m%60)
	}
}

// Markdown renders a full recipe.
func Markdown(r *recipe.Recipe) string { return markdown(r, "") }

// ScaledMarkdown renders a recipe whose ingredients were scaled from orig by factor, with a note
// saying so (steps may still mention the original amounts, pan sizes, and times).
func ScaledMarkdown(scaled, orig *recipe.Recipe, factor float64) string {
	what := fmt.Sprintf("×%s", strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", factor), "0"), "."))
	if orig.Servings > 0 {
		what = fmt.Sprintf("for %s servings (original serves %s)", scaled.ServingsText, orig.ServingsText)
	}
	note := "> Ingredients scaled " + what + ". Steps, pan sizes, and cooking times are unchanged from the original; " +
		"adjust them as needed.\n\n"
	return markdown(scaled, note)
}

func markdown(r *recipe.Recipe, banner string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", r.Title)
	b.WriteString(banner)
	if r.ImageURL != "" {
		fmt.Fprintf(&b, "![%s](%s)\n\n", r.Title, r.ImageURL)
	}

	var facts []string
	// Sites often give yield twice, ["36", "36 cookies"]: then "Makes 36 cookies" says it all.
	if r.ServingsText != "" && !strings.HasPrefix(trimLabel(r.Yield, "makes"), r.ServingsText+" ") {
		facts = append(facts, "**Serves** "+trimLabel(r.ServingsText, "serves"))
	}
	if r.Yield != "" {
		facts = append(facts, "**Makes** "+trimLabel(r.Yield, "makes"))
	}
	if t := Minutes(r.PrepMinutes); t != "" {
		facts = append(facts, "**Prep** "+t)
	}
	if t := Minutes(r.CookMinutes); t != "" {
		facts = append(facts, "**Cook** "+t)
	}
	if t := Minutes(r.TotalMinutes); t != "" {
		facts = append(facts, "**Total** "+t)
	} else if r.TimeText != "" {
		facts = append(facts, "**Time** "+r.TimeText)
	}
	if r.Difficulty > 0 {
		facts = append(facts, fmt.Sprintf("**Difficulty** %d/5", r.Difficulty))
	}
	if len(facts) > 0 {
		b.WriteString(strings.Join(facts, " · ") + "\n\n")
	}
	if r.Description != "" {
		b.WriteString(r.Description + "\n\n")
	}

	b.WriteString("## Ingredients\n\n")
	section := ""
	for _, in := range r.Ingredients {
		if in.Section != section {
			section = in.Section
			if section != "" {
				fmt.Fprintf(&b, "\n**%s**\n\n", section)
			}
		}
		fmt.Fprintf(&b, "- %s\n", in.Raw)
	}

	b.WriteString("\n## Steps\n\n")
	section, n := "", 0
	for _, st := range r.Steps {
		if st.Section != section {
			section, n = st.Section, 0
			if section != "" {
				fmt.Fprintf(&b, "\n**%s**\n\n", section)
			}
		}
		n++
		fmt.Fprintf(&b, "%d. %s\n", n, st.Text)
	}

	if r.Notes != "" {
		fmt.Fprintf(&b, "\n## Notes\n\n%s\n", r.Notes)
	}

	var tags []string
	for _, t := range r.Tags {
		if t.Kind != recipe.TagIngredient {
			tags = append(tags, t.Name)
		}
	}
	if len(tags) > 0 {
		fmt.Fprintf(&b, "\n*Tags: %s*\n", strings.Join(tags, ", "))
	}
	if r.Incomplete {
		b.WriteString("\n> ⚠️ The source marks this recipe as incomplete; quantities or steps may be missing.\n")
	}
	if r.Attribution != "" {
		fmt.Fprintf(&b, "\n---\n*%s*\n", r.Attribution)
	} else if r.SourceURL != "" {
		fmt.Fprintf(&b, "\n---\n*Source: %s*\n", r.SourceURL)
	}
	return b.String()
}

// trimLabel drops a leading label the text already carries, so "Makes 12" isn't shown as
// "Makes Makes 12".
func trimLabel(s, label string) string {
	if len(s) > len(label) && strings.EqualFold(s[:len(label)], label) && s[len(label)] == ' ' {
		return strings.TrimSpace(s[len(label):])
	}
	return s
}

// SummaryList renders search results as a compact list.
func SummaryList(items []recipe.Summary, total, offset int) string {
	if len(items) == 0 {
		return "No recipes found."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Showing %d–%d of %d recipes:\n\n", offset+1, offset+len(items), total)
	for _, s := range items {
		fmt.Fprintf(&b, "- **%s** (`%s`)", s.Title, s.Slug)
		var meta []string
		if t := Minutes(s.TotalMinutes); t != "" {
			meta = append(meta, t)
		}
		if s.ServingsText != "" {
			meta = append(meta, "serves "+trimLabel(s.ServingsText, "serves"))
		}
		if len(s.Tags) > 0 {
			meta = append(meta, strings.Join(s.Tags, ", "))
		}
		if len(meta) > 0 {
			b.WriteString(" — " + strings.Join(meta, " · "))
		}
		b.WriteString("\n")
		if d := firstSentence(s.Description, 160); d != "" {
			fmt.Fprintf(&b, "  %s\n", d)
		}
	}
	return b.String()
}

func firstSentence(s string, max int) string {
	s, _, _ = strings.Cut(s, "\n")
	if i := strings.Index(s, ". "); i > 0 && i < max {
		return s[:i+1]
	}
	if len([]rune(s)) > max {
		return string([]rune(s)[:max]) + "…"
	}
	return s
}
