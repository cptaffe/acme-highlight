// Package anchor implements the anchor model for acme-highlight.
//
// Each anchor encodes a highlighted span as a W3C Text Fragment URL-compatible
// structure: style, optional prefix context, text start, optional text end,
// and optional suffix context.  During a live editing session the resolved
// rune positions (Q0, Q1) are the source of truth; after a Get the anchors are
// re-resolved by searching the new body for the stored text+context strings.
//
// Wire format (one line in the highlight file):
//
//	<style> [prefix-,]textStart[,textEnd][,-suffix]
//
// Escaping within each component: \\ → \, \, → ,, \n → newline.
package anchor

import (
	"fmt"
	"net/url"
	"strings"
)

// Anchor represents one highlight span.
type Anchor struct {
	Style     string // acme-styles palette name, e.g. "h"
	Prefix    string // context before the match (unescaped)
	TextStart string // first (or only) part of the highlighted text (unescaped)
	TextEnd   string // last part for long spans; empty for short spans (unescaped)
	Suffix    string // context after the match (unescaped)

	// Q0, Q1 are rune offsets in the current body.  Valid only when Resolved.
	Q0, Q1   int
	Resolved bool
}

// Encode serialises a to the wire format:
//
//	<style> [prefix-,]textStart[,textEnd][,-suffix]
func Encode(a Anchor) string {
	var sb strings.Builder
	sb.WriteString(a.Style)
	sb.WriteByte(' ')
	if a.Prefix != "" {
		sb.WriteString(escapeComponent(a.Prefix))
		sb.WriteString("-,")
	}
	sb.WriteString(escapeComponent(a.TextStart))
	if a.TextEnd != "" {
		sb.WriteByte(',')
		sb.WriteString(escapeComponent(a.TextEnd))
	}
	if a.Suffix != "" {
		sb.WriteString(",-")
		sb.WriteString(escapeComponent(a.Suffix))
	}
	return sb.String()
}

// Decode parses a single line in the wire format.  Returns an error if the
// line is malformed or empty.  The returned Anchor is always unresolved.
func Decode(line string) (Anchor, error) {
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return Anchor{}, fmt.Errorf("anchor: empty line")
	}

	// Split style from fragment body.
	sp := strings.IndexByte(line, ' ')
	if sp < 0 {
		return Anchor{}, fmt.Errorf("anchor: missing space separator in %q", line)
	}
	style := line[:sp]
	if style == "" {
		return Anchor{}, fmt.Errorf("anchor: empty style in %q", line)
	}

	// Parse positional shorthand: "style q0 q1"
	// Detected by the presence of two integers after the first space.
	rest := line[sp+1:]
	if a, ok := decodePositional(style, rest); ok {
		return a, nil
	}

	// Text fragment form.
	frag := rest

	var prefix, suffix string

	// Step 1: extract prefix (everything before the first unescaped "-,").
	if idx := findUnescaped(frag, "-,"); idx >= 0 {
		prefix = unescape(frag[:idx])
		frag = frag[idx+2:]
	}

	// Step 2: extract suffix (everything after the last unescaped ",-").
	if idx := findLastUnescaped(frag, ",-"); idx >= 0 {
		suffix = unescape(frag[idx+2:])
		frag = frag[:idx]
	}

	// Step 3: split textStart and optional textEnd on first unescaped ",".
	var textStart, textEnd string
	if idx := findUnescaped(frag, ","); idx >= 0 {
		textStart = unescape(frag[:idx])
		textEnd = unescape(frag[idx+1:])
	} else {
		textStart = unescape(frag)
	}

	if textStart == "" {
		return Anchor{}, fmt.Errorf("anchor: empty textStart in %q", line)
	}

	return Anchor{
		Style:     style,
		Prefix:    prefix,
		TextStart: textStart,
		TextEnd:   textEnd,
		Suffix:    suffix,
	}, nil
}

// decodePositional attempts to parse "q0 q1" from rest.
func decodePositional(style, rest string) (Anchor, bool) {
	var q0, q1 int
	if n, err := fmt.Sscanf(rest, "%d %d", &q0, &q1); n == 2 && err == nil {
		// Make sure there's nothing after the two integers (or only whitespace).
		parts := strings.Fields(rest)
		if len(parts) == 2 {
			return Anchor{Style: style, Q0: q0, Q1: q1, Resolved: true}, true
		}
	}
	return Anchor{}, false
}

// Resolve attempts to locate the anchor in body by searching for
// prefix + textStart [+ textEnd] + suffix.  On success it sets Q0, Q1, and
// Resolved, and returns true.  On failure it returns false without modifying
// the anchor.
//
// The strategy is to try progressively shorter prefix/suffix context until a
// unique match is found.  If even a context-free search yields multiple
// matches, the anchor remains unresolved.
func Resolve(body []byte, a *Anchor) bool {
	runes := []rune(string(body))
	prefixRunes := []rune(a.Prefix)
	suffixRunes := []rune(a.Suffix)

	pLen := len(prefixRunes)
	sLen := len(suffixRunes)

	for {
		prefix := string(prefixRunes[len(prefixRunes)-pLen:])
		suffix := string(suffixRunes[:sLen])

		if q0, q1, ok := findUniqueMatch(runes, prefix, a.TextStart, a.TextEnd, suffix); ok {
			a.Q0, a.Q1, a.Resolved = q0, q1, true
			return true
		}

		if pLen == 0 && sLen == 0 {
			return false
		}
		// Alternate: shrink the longer side (prefix-first when equal).
		if pLen >= sLen && pLen > 0 {
			pLen--
		} else if sLen > 0 {
			sLen--
		} else {
			pLen--
		}
	}
}

// findUniqueMatch returns (q0, q1, true) if there is exactly one occurrence
// of the pattern (prefix+textStart[...textEnd]+suffix) in runes.
func findUniqueMatch(runes []rune, prefix, textStart, textEnd, suffix string) (q0, q1 int, ok bool) {
	pRunes := []rune(prefix)
	tsRunes := []rune(textStart)
	teRunes := []rune(textEnd)
	sRunes := []rune(suffix)

	var matches [][2]int

	if textEnd == "" {
		// Short span: look for prefix+textStart+suffix as one string.
		needle := concat(pRunes, tsRunes, sRunes)
		for i := 0; i <= len(runes)-len(needle); i++ {
			if runesEqual(runes[i:i+len(needle)], needle) {
				start := i + len(pRunes)
				end := start + len(tsRunes)
				matches = append(matches, [2]int{start, end})
			}
		}
	} else {
		// Long span: find prefix+textStart, then first textEnd+suffix after it.
		startNeedle := concat(pRunes, tsRunes)
		endNeedle := concat(teRunes, sRunes)
		for i := 0; i <= len(runes)-len(startNeedle); i++ {
			if !runesEqual(runes[i:i+len(startNeedle)], startNeedle) {
				continue
			}
			spanQ0 := i + len(pRunes)
			// Search for endNeedle starting at spanQ0 + len(tsRunes).
			for j := spanQ0 + len(tsRunes); j <= len(runes)-len(endNeedle); j++ {
				if runesEqual(runes[j:j+len(endNeedle)], endNeedle) {
					spanQ1 := j + len(teRunes)
					matches = append(matches, [2]int{spanQ0, spanQ1})
					break // first occurrence of endNeedle wins
				}
			}
		}
	}

	if len(matches) == 1 {
		return matches[0][0], matches[0][1], true
	}
	return 0, 0, false
}

func concat(slices ...[]rune) []rune {
	var total int
	for _, s := range slices {
		total += len(s)
	}
	out := make([]rune, 0, total)
	for _, s := range slices {
		out = append(out, s...)
	}
	return out
}

func runesEqual(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ToURL converts a to a W3C Text Fragment URL fragment.
func ToURL(a Anchor) string {
	var sb strings.Builder
	sb.WriteString("#:~:text=")
	if a.Prefix != "" {
		sb.WriteString(url.QueryEscape(a.Prefix))
		sb.WriteString("-,")
	}
	sb.WriteString(url.QueryEscape(a.TextStart))
	if a.TextEnd != "" {
		sb.WriteByte(',')
		sb.WriteString(url.QueryEscape(a.TextEnd))
	}
	if a.Suffix != "" {
		sb.WriteString(",-")
		sb.WriteString(url.QueryEscape(a.Suffix))
	}
	return sb.String()
}

// FromURL parses a W3C Text Fragment URL fragment (starting with "#:~:text=")
// and returns the corresponding Anchor with the given style.
func FromURL(style, fragment string) (Anchor, error) {
	const prefix = "#:~:text="
	if !strings.HasPrefix(fragment, prefix) {
		return Anchor{}, fmt.Errorf("anchor: not a text fragment URL: %q", fragment)
	}
	raw := fragment[len(prefix):]

	var pfx, textStart, textEnd, sfx string

	if idx := findUnescaped([]rune(raw), "-,"); idx >= 0 {
		dec, err := url.QueryUnescape(raw[:idx])
		if err != nil {
			return Anchor{}, fmt.Errorf("anchor: decode prefix: %w", err)
		}
		pfx = dec
		raw = raw[idx+2:]
	}

	if idx := findLastUnescaped([]rune(raw), ",-"); idx >= 0 {
		dec, err := url.QueryUnescape(raw[idx+2:])
		if err != nil {
			return Anchor{}, fmt.Errorf("anchor: decode suffix: %w", err)
		}
		sfx = dec
		raw = raw[:idx]
	}

	if idx := findUnescaped([]rune(raw), ","); idx >= 0 {
		var err error
		textStart, err = url.QueryUnescape(raw[:idx])
		if err != nil {
			return Anchor{}, fmt.Errorf("anchor: decode textStart: %w", err)
		}
		textEnd, err = url.QueryUnescape(raw[idx+1:])
		if err != nil {
			return Anchor{}, fmt.Errorf("anchor: decode textEnd: %w", err)
		}
	} else {
		var err error
		textStart, err = url.QueryUnescape(raw)
		if err != nil {
			return Anchor{}, fmt.Errorf("anchor: decode textStart: %w", err)
		}
	}

	return Anchor{
		Style:     style,
		Prefix:    pfx,
		TextStart: textStart,
		TextEnd:   textEnd,
		Suffix:    sfx,
	}, nil
}

// ---- escaping ----

// escapeComponent escapes a text component for the wire format.
// \ → \\, , → \,, newline → \n
func escapeComponent(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch r {
		case '\\':
			sb.WriteString(`\\`)
		case ',':
			sb.WriteString(`\,`)
		case '\n':
			sb.WriteString(`\n`)
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// unescape reverses escapeComponent.
func unescape(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var sb strings.Builder
	i := 0
	runes := []rune(s)
	for i < len(runes) {
		if runes[i] == '\\' && i+1 < len(runes) {
			switch runes[i+1] {
			case '\\':
				sb.WriteByte('\\')
				i += 2
				continue
			case ',':
				sb.WriteByte(',')
				i += 2
				continue
			case 'n':
				sb.WriteByte('\n')
				i += 2
				continue
			}
		}
		sb.WriteRune(runes[i])
		i++
	}
	return sb.String()
}

// findUnescaped returns the byte (rune) index of the first occurrence of
// delimiter in s that is not preceded by a backslash.  Returns -1 if not
// found.  Accepts both string and []rune inputs via overloaded helpers below.
func findUnescaped(s interface{}, delimiter string) int {
	switch v := s.(type) {
	case string:
		return findUnescapedString(v, delimiter)
	case []rune:
		return findUnescapedRunes(v, []rune(delimiter))
	}
	return -1
}

func findUnescapedString(s, delimiter string) int {
	delRunes := []rune(delimiter)
	runes := []rune(s)
	return findUnescapedRunes(runes, delRunes)
}

func findUnescapedRunes(runes, delimiter []rune) int {
	n := len(delimiter)
	for i := 0; i <= len(runes)-n; i++ {
		if runesEqual(runes[i:i+n], delimiter) {
			// Count preceding backslashes.
			bs := 0
			for j := i - 1; j >= 0 && runes[j] == '\\'; j-- {
				bs++
			}
			if bs%2 == 0 { // even number of backslashes → not escaped
				return i
			}
		}
	}
	return -1
}

// findLastUnescaped returns the last unescaped occurrence of delimiter.
func findLastUnescaped(s interface{}, delimiter string) int {
	switch v := s.(type) {
	case string:
		runes := []rune(v)
		return findLastUnescapedRunes(runes, []rune(delimiter))
	case []rune:
		return findLastUnescapedRunes(v, []rune(delimiter))
	}
	return -1
}

func findLastUnescapedRunes(runes, delimiter []rune) int {
	n := len(delimiter)
	last := -1
	for i := 0; i <= len(runes)-n; i++ {
		if runesEqual(runes[i:i+n], delimiter) {
			bs := 0
			for j := i - 1; j >= 0 && runes[j] == '\\'; j-- {
				bs++
			}
			if bs%2 == 0 {
				last = i
			}
		}
	}
	return last
}
