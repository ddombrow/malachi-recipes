package wikibooks

import (
	"html"
	"regexp"
	"strings"
)

// This is a deliberately small wikitext reader: just enough MediaWiki syntax to turn
// Cookbook pages into clean text. It is not a general-purpose parser.

var (
	reComment   = regexp.MustCompile(`(?s)<!--.*?-->`)
	reRef       = regexp.MustCompile(`(?is)<ref[^>/]*/>|<ref[^>]*>.*?</ref>`)
	reDropBlock = regexp.MustCompile(`(?is)<(math|score|timeline|imagemap)[^>]*>.*?</(math|score|timeline|imagemap)>`)
	reGallery   = regexp.MustCompile(`(?is)<gallery[^>]*>(.*?)</gallery>`)
	reStepNum   = regexp.MustCompile(`^\s*\d+[.)]\s*`)
	reNowiki    = regexp.MustCompile(`(?is)<nowiki>(.*?)</nowiki>`)
	reMagic     = regexp.MustCompile(`(?i)__[A-Z]+__`)
	reBR        = regexp.MustCompile(`(?i)<br\s*/?>`)
	reTag       = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)
	reExtLink   = regexp.MustCompile(`\[(?:https?:)?//[^\s\]]+(?:\s+([^\]]*))?\]`)
	reBareURL   = regexp.MustCompile(`https?://\S+`)
	reSpaces    = regexp.MustCompile(`[ \t\x{00a0}]+`)
	reSpacePunc = regexp.MustCompile(` ([,.;:!?)])`)
	reOpenParen = regexp.MustCompile(`\( `)
	reEmptyPar  = regexp.MustCompile(`\(\s*\)`)
	reLangCode  = regexp.MustCompile(`^[a-z]{2,3}(-[a-z]{2,8})*$`)
)

// preclean removes markup that never carries recipe content.
func preclean(s string) string {
	s = reComment.ReplaceAllString(s, "")
	s = reRef.ReplaceAllString(s, "")
	s = reDropBlock.ReplaceAllString(s, "")
	s = reGallery.ReplaceAllStringFunc(s, galleryCaptions)
	s = reNowiki.ReplaceAllStringFunc(s, func(m string) string {
		// Keep the text but escape it so it isn't read as markup ("|" stays a literal pipe).
		inner := reNowiki.FindStringSubmatch(m)[1]
		return strings.NewReplacer("|", "&#124;", "[", "&#91;", "{", "&#123;").Replace(html.EscapeString(inner))
	})
	s = reMagic.ReplaceAllString(s, "")
	return s
}

// galleryMark prefixes lines that came from <gallery> captions. Procedure sections keep them
// (some recipes are written as photo galleries, one step per photo); everything else drops them.
const galleryMark = "\x01"

// galleryCaptions turns "File:x.jpg|2. Melt the butter." lines into marked caption lines.
func galleryCaptions(block string) string {
	inner := reGallery.FindStringSubmatch(block)[1]
	var out []string
	for _, l := range strings.Split(inner, "\n") {
		_, caption, ok := strings.Cut(l, "|")
		if !ok {
			continue
		}
		parts := splitTop(caption, '|') // drop any per-image options before the caption
		caption = reStepNum.ReplaceAllString(parts[len(parts)-1], "")
		if strings.TrimSpace(caption) != "" {
			out = append(out, galleryMark+caption)
		}
	}
	return strings.Join(out, "\n")
}

// templateFunc expands one template. name is normalized (lowercase, single spaces);
// args are the raw pipe-separated arguments, already free of nested templates.
type templateFunc func(name string, args []string) string

// expandTemplates replaces every {{...}} in s, innermost first, using fn.
func expandTemplates(s string, fn templateFunc) string {
	for guard := 0; guard < 10000; guard++ {
		end := strings.Index(s, "}}")
		if end < 0 {
			return s
		}
		start := strings.LastIndex(s[:end], "{{")
		if start < 0 {
			// Stray "}}" with no opener: neutralize it and keep going.
			s = s[:end] + s[end+2:]
			continue
		}
		inner := s[start+2 : end]
		parts := splitTop(inner, '|')
		name := normalizeName(parts[0])
		s = s[:start] + fn(name, parts[1:]) + s[end+2:]
	}
	return s
}

func normalizeName(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "_", " ")
	s = strings.ToLower(reSpaces.ReplaceAllString(s, " "))
	return strings.TrimPrefix(s, "template:")
}

// splitTop splits s on sep, ignoring separators inside [[...]] links.
func splitTop(s string, sep byte) []string {
	var parts []string
	depth, last := 0, 0
	for i := 0; i < len(s); i++ {
		switch {
		case strings.HasPrefix(s[i:], "[["):
			depth++
			i++
		case strings.HasPrefix(s[i:], "]]") && depth > 0:
			depth--
			i++
		case s[i] == sep && depth == 0:
			parts = append(parts, s[last:i])
			last = i + 1
		}
	}
	return append(parts, s[last:])
}

// templateArgs separates positional and named template arguments.
// Named keys are lowercased with spaces and underscores removed ("Prep time" -> "preptime").
func templateArgs(args []string) (pos []string, named map[string]string) {
	named = map[string]string{}
	for _, a := range args {
		if k, v, ok := strings.Cut(a, "="); ok && !strings.Contains(k, "[[") {
			key := strings.ToLower(strings.NewReplacer(" ", "", "_", "", "\n", "", "\t", "").Replace(k))
			named[key] = strings.TrimSpace(v)
			continue
		}
		pos = append(pos, strings.TrimSpace(a))
	}
	return pos, named
}

// linkVisitor sees each [[...]] link's inner text. It returns the replacement text.
type linkVisitor func(inner string) string

// replaceLinks replaces [[...]] links (handling nesting, e.g. links inside image captions).
func replaceLinks(s string, fn linkVisitor) string {
	var b strings.Builder
	for {
		start := strings.Index(s, "[[")
		if start < 0 {
			b.WriteString(s)
			return b.String()
		}
		depth, end := 0, -1
		for i := start; i < len(s)-1; i++ {
			if s[i] == '[' && s[i+1] == '[' {
				depth++
				i++
			} else if s[i] == ']' && s[i+1] == ']' {
				depth--
				i++
				if depth == 0 {
					end = i - 1
					break
				}
			}
		}
		if end < 0 { // unclosed: drop the brackets and keep the text
			b.WriteString(s[:start])
			s = s[start+2:]
			continue
		}
		b.WriteString(s[:start])
		b.WriteString(fn(s[start+2 : end]))
		s = s[end+2:]
	}
}

// linkNamespace reports the namespace prefix of a link target ("file", "category", ...), lowercased.
func linkNamespace(target string) string {
	target = strings.TrimPrefix(strings.TrimSpace(target), ":")
	ns, _, ok := strings.Cut(target, ":")
	if !ok {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(ns))
}

// linkText is the display text of an ordinary link: [[Cookbook:Onion|onions]] -> "onions",
// [[Cookbook:Onion]] -> "Onion", [[w:Massachusetts]] -> "Massachusetts".
func linkText(inner string) string {
	target, text, piped := strings.Cut(inner, "|")
	if piped && strings.TrimSpace(text) != "" {
		return text
	}
	target = strings.TrimPrefix(strings.TrimSpace(target), ":")
	if i := strings.LastIndex(target, ":"); i >= 0 {
		target = target[i+1:]
	}
	if i := strings.Index(target, "#"); i >= 0 {
		target = target[:i]
	}
	return strings.TrimSpace(target)
}

// cleanInline turns one line (or a short block) of wikitext into plain text.
// Templates must already be expanded.
func cleanInline(s string) string {
	s = replaceLinks(s, func(inner string) string {
		ns := linkNamespace(inner)
		if reLangCode.MatchString(ns) && !strings.HasPrefix(strings.TrimSpace(inner), ":") {
			return "" // interlanguage link, e.g. [[it:Libro di cucina/Ricette/Apple pie]]
		}
		switch ns {
		case "file", "image", "media", "category":
			if strings.HasPrefix(strings.TrimSpace(inner), ":") {
				return linkText(inner) // [[:Category:Foo|Foo]] is a visible link, not a categorization
			}
			return ""
		}
		return linkText(inner)
	})
	s = reExtLink.ReplaceAllString(s, "$1")
	s = reBareURL.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "'''", "")
	s = strings.ReplaceAll(s, "''", "")
	s = reBR.ReplaceAllString(s, " ")
	s = reTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = reSpaces.ReplaceAllString(s, " ")
	s = reSpacePunc.ReplaceAllString(s, "$1")
	s = reOpenParen.ReplaceAllString(s, "(")
	s = reEmptyPar.ReplaceAllString(s, "")
	return strings.TrimSpace(reSpaces.ReplaceAllString(s, " "))
}
