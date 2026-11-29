package wikibooks

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var vulgar = map[rune]float64{
	'½': 0.5, '¼': 0.25, '¾': 0.75, '⅓': 1.0 / 3, '⅔': 2.0 / 3, '⅛': 0.125, '⅜': 0.375, '⅝': 0.625, '⅞': 0.875,
}

const numPattern = `\d+\s+\d+/\d+|\d+/\d+|\d*\s?[½¼¾⅓⅔⅛⅜⅝⅞]|\d+(?:[.,]\d+)?`

var (
	reNumber   = regexp.MustCompile(numPattern)
	reDuration = regexp.MustCompile(`(?i)(` + numPattern + `)\+?(?:\s*(?:-|–|—|to)\s*(` + numPattern + `))?\+?\s*` +
		`(months?|weeks?|wks?|days?|hours?|hrs?|h|minutes?|mins?|m)\b`)
	reAndHalf   = regexp.MustCompile(`(?i)(\d+)\s+and\s+(?:a\s+)?half\b`)
	reTimeLabel = regexp.MustCompile(`(?i)\b(prep(?:aration)?|cook(?:ing)?|bak(?:e|ing)|total|chill(?:ing)?|` +
		`rest(?:ing)?|marinat\w*|ris(?:e|ing)|proof\w*|freez\w*|refrigerat\w*)\b(?:\s*time)?\s*:?`)
	reWordTimes = strings.NewReplacer("half an hour", "30 minutes", "Half an hour", "30 minutes",
		"an hour", "1 hour", "An hour", "1 hour", "one hour", "1 hour", "One hour", "1 hour")
)

// parseNumber parses "2", "2.5", "1/2", "1 1/2", "½", "2½".
func parseNumber(s string) (float64, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	if s == "" {
		return 0, false
	}
	var whole float64
	runes := []rune(s)
	if f, ok := vulgar[runes[len(runes)-1]]; ok {
		head := strings.TrimSpace(string(runes[:len(runes)-1]))
		if head != "" {
			w, err := strconv.ParseFloat(head, 64)
			if err != nil {
				return 0, false
			}
			whole = w
		}
		return whole + f, true
	}
	if w, frac, ok := strings.Cut(s, " "); ok {
		wv, err := strconv.ParseFloat(w, 64)
		if err != nil {
			return 0, false
		}
		fv, ok := parseNumber(frac)
		return wv + fv, ok
	}
	if n, d, ok := strings.Cut(s, "/"); ok {
		nv, err1 := strconv.ParseFloat(n, 64)
		dv, err2 := strconv.ParseFloat(d, 64)
		if err1 != nil || err2 != nil || dv == 0 {
			return 0, false
		}
		return nv / dv, true
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

// firstNumber returns the first number in s, or 0.
func firstNumber(s string) float64 {
	if m := reNumber.FindString(s); m != "" {
		v, _ := parseNumber(m)
		return v
	}
	return 0
}

// parseMinutes sums every duration in s ("1 hour 30 minutes" -> 90). Ranges use the upper bound.
func parseMinutes(s string) int {
	s = reAndHalf.ReplaceAllString(reWordTimes.Replace(s), "$1.5")
	var total float64
	for _, m := range reDuration.FindAllStringSubmatch(s, -1) {
		v, ok := parseNumber(m[1])
		if !ok {
			continue
		}
		if m[2] != "" {
			if hi, ok := parseNumber(m[2]); ok && hi > v {
				v = hi
			}
		}
		switch u := strings.ToLower(m[3]); {
		case strings.HasPrefix(u, "mo"):
			total += v * 30 * 24 * 60
		case strings.HasPrefix(u, "w"):
			total += v * 7 * 24 * 60
		case strings.HasPrefix(u, "d"):
			total += v * 24 * 60
		case strings.HasPrefix(u, "h"):
			total += v * 60
		default:
			total += v
		}
	}
	return int(math.Round(total))
}

// parseTimeText reads a free-form time field such as "Prep: 20 minutes Cooking: 12 minutes
// Total: 32 minutes" or just "45 minutes". Unlabeled text counts as the total.
func parseTimeText(s string) (prep, cook, total int) {
	if s == "" {
		return 0, 0, 0
	}
	labels := reTimeLabel.FindAllStringSubmatchIndex(s, -1)
	if len(labels) == 0 {
		return 0, 0, parseMinutes(s)
	}
	other := parseMinutes(s[:labels[0][0]])
	for i, l := range labels {
		end := len(s)
		if i+1 < len(labels) {
			end = labels[i+1][0]
		}
		mins := parseMinutes(s[l[1]:end])
		switch label := strings.ToLower(s[l[2]:l[3]]); {
		case strings.HasPrefix(label, "prep"):
			prep += mins
		case strings.HasPrefix(label, "cook"), strings.HasPrefix(label, "bak"):
			cook += mins
		case label == "total":
			total = mins
		default:
			other += mins
		}
	}
	if total == 0 {
		total = prep + cook + other
	}
	return prep, cook, total
}
