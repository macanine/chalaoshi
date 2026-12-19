package normalize

import (
	"strings"
	"unicode"
)

// NormalizeSpaces removes invisible formatting characters, replaces fullwidth/NBSP/tab/newline
// whitespace with standard ASCII spaces, collapses consecutive spaces, and trims ends.
func NormalizeSpaces(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	prevSpace := true // trims leading spaces
	for _, r := range s {
		switch r {
		case '\u200b', '\u200c', '\u200d', '\u200e', '\u200f', '\ufeff':
			continue
		case ' ', '\t', '\r', '\n', '\u00a0', '\u3000':
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
		default:
			b.WriteRune(r)
			prevSpace = false
		}
	}
	return strings.TrimRight(b.String(), " ")
}

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r)
}

func containsCJK(s string) bool {
	for _, r := range s {
		if isCJK(r) {
			return true
		}
	}
	return false
}

func hasMixedParens(s string) bool {
	hasCN := strings.ContainsAny(s, "（）")
	hasEN := strings.ContainsAny(s, "()")
	return hasCN && hasEN
}

var romanUnicodeToASCII = map[rune]string{
	'Ⅰ': "I", 'Ⅱ': "II", 'Ⅲ': "III", 'Ⅳ': "IV", 'Ⅴ': "V",
	'Ⅵ': "VI", 'Ⅶ': "VII", 'Ⅷ': "VIII", 'Ⅸ': "IX", 'Ⅹ': "X",
	'ⅰ': "i", 'ⅱ': "ii", 'ⅲ': "iii", 'ⅳ': "iv", 'ⅴ': "v",
	'ⅵ': "vi", 'ⅶ': "vii", 'ⅷ': "viii", 'ⅸ': "ix", 'ⅹ': "x",
}

var romanASCIIToUnicode = map[string]rune{
	"I":    'Ⅰ',
	"II":   'Ⅱ',
	"III":  'Ⅲ',
	"IV":   'Ⅳ',
	"V":    'Ⅴ',
	"VI":   'Ⅵ',
	"VII":  'Ⅶ',
	"VIII": 'Ⅷ',
	"IX":   'Ⅸ',
	"X":    'Ⅹ',
}

func isRomanASCIIByte(r rune) bool {
	return r == 'I' || r == 'V' || r == 'X'
}

func isASCIIAlpha(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func isDigit(r rune) bool {
	return r >= '0' && r <= '9'
}

// CourseCanonicalKey returns a deterministic lowercase lookup/grouping key for courses:
//   - collapses/strips all whitespace (including fullwidth & NBSP)
//   - unifies fullwidth/halfwidth brackets, colons, commas, semicolons, and dashes
//   - converts Unicode Roman numerals (Ⅰ-Ⅹ / ⅰ-ⅹ) to ASCII (I-X)
//   - lowercases ASCII letters
//
// It never mutates the upstream raw course name; use it only for grouping, search, and dedup.
func CourseCanonicalKey(s string) string {
	s = NormalizeSpaces(s)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "——", "-")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if rep, ok := romanUnicodeToASCII[r]; ok {
			b.WriteString(strings.ToLower(rep))
			continue
		}
		switch r {
		case ' ':
			continue
		case '（':
			b.WriteByte('(')
		case '）':
			b.WriteByte(')')
		case '［':
			b.WriteByte('[')
		case '］':
			b.WriteByte(']')
		case '：':
			b.WriteByte(':')
		case '，':
			b.WriteByte(',')
		case '；':
			b.WriteByte(';')
		case '—', '–', '－':
			b.WriteByte('-')
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// isStandaloneRomanBoundaryBefore returns true when a Roman numeral token may begin after prev.
// Hyphens are intentionally excluded so terms like "RISC-V" remain untouched.
func isStandaloneRomanBoundaryBefore(prev rune, hasPrev bool) bool {
	if !hasPrev {
		return false
	}
	if isCJK(prev) || prev == ' ' || prev == '（' || prev == '）' || prev == '：' || prev == '—' {
		return true
	}
	return false
}

// isStandaloneRomanBoundaryAfter returns true when a Roman numeral token may end before next.
func isStandaloneRomanBoundaryAfter(next rune, hasNext bool) bool {
	if !hasNext {
		return true
	}
	if isCJK(next) || next == ' ' || next == '）' || next == '（' || next == '：' || next == '-' || next == '—' {
		return true
	}
	return false
}

// CourseDisplayName normalizes course titles to the unified Chinese typography standard:
// fullwidth parentheses （） + Unicode Roman numerals Ⅰ Ⅱ Ⅲ Ⅳ Ⅴ...
// Purely English/ASCII course names without mixed parentheses are preserved cleanly.
func CourseDisplayName(s string) string {
	s = NormalizeSpaces(s)
	if s == "" {
		return ""
	}
	cjk := containsCJK(s)
	if !cjk && !hasMixedParens(s) {
		return s
	}

	// Step 1: unify parentheses and fullwidth colon between/beside CJK, and trim spaces around parens.
	runes := []rune(s)
	step1 := make([]rune, 0, len(runes))
	for i, r := range runes {
		switch r {
		case '(':
			r = '（'
		case ')':
			r = '）'
		case ':':
			var prev, next rune
			if i > 0 {
				prev = runes[i-1]
			}
			if i+1 < len(runes) {
				next = runes[i+1]
			}
			if isCJK(prev) || isCJK(next) {
				r = '：'
			}
		}
		if r == '（' {
			// Remove trailing space before opening fullwidth paren
			if n := len(step1); n > 0 && step1[n-1] == ' ' {
				step1 = step1[:n-1]
			}
		}
		if r == ' ' && len(step1) > 0 && step1[len(step1)-1] == '（' {
			// Remove leading space right after opening fullwidth paren
			continue
		}
		if r == '）' {
			// Remove trailing space before closing fullwidth paren
			if n := len(step1); n > 0 && step1[n-1] == ' ' {
				step1 = step1[:n-1]
			}
		}
		step1 = append(step1, r)
	}

	if !cjk {
		return string(step1)
	}

	// Step 2: convert standalone ASCII Roman numerals to Unicode Ⅰ-Ⅹ
	// and tighten extraneous spaces between CJK and Roman numerals (e.g. "代数学 I" -> "代数学Ⅰ").
	out := make([]rune, 0, len(step1))
	for i := 0; i < len(step1); {
		r := step1[i]
		// Tighten " <roman-unicode>" when preceded by CJK, e.g. "中国画创作 Ⅱ" -> "中国画创作Ⅱ".
		if r == ' ' && len(out) > 0 && isCJK(out[len(out)-1]) && i+1 < len(step1) {
			next := step1[i+1]
			if _, isUniRoman := romanUnicodeToASCII[next]; isUniRoman {
				i++
				continue
			}
		}

		// Detect ASCII Roman numeral run
		if isRomanASCIIByte(r) {
			j := i
			for j < len(step1) && isRomanASCIIByte(step1[j]) {
				j++
			}
			token := string(step1[i:j])
			uni, ok := romanASCIIToUnicode[token]
			hasPrev := i > 0
			var prev rune
			if hasPrev {
				prev = step1[i-1]
			}
			hasNext := j < len(step1)
			var next rune
			if hasNext {
				next = step1[j]
			}
			// Guard against English phrases like "Analysis I" vs Chinese phrases with trailing letters.
			if ok && !isASCIIAlpha(prev) && !isDigit(prev) && !isASCIIAlpha(next) && !isDigit(next) &&
				isStandaloneRomanBoundaryBefore(prev, hasPrev) && isStandaloneRomanBoundaryAfter(next, hasNext) {
				// Tighten single space between CJK and this Roman numeral, e.g. "代数学 I" -> "代数学Ⅰ"
				if len(out) >= 2 && out[len(out)-1] == ' ' && isCJK(out[len(out)-2]) {
					out = out[:len(out)-1]
				}
				out = append(out, uni)
				i = j
				continue
			}
			out = append(out, step1[i:j]...)
			i = j
			continue
		}

		out = append(out, r)
		i++
	}

	return string(out)
}

// TeacherDisplayName cleans whitespace (including fullwidth spaces) and unifies mixed parentheses
// to fullwidth （） when CJK characters or mixed brackets are present.
func TeacherDisplayName(s string) string {
	s = NormalizeSpaces(s)
	if s == "" {
		return ""
	}
	if !containsCJK(s) && !hasMixedParens(s) {
		return s
	}
	runes := []rune(s)
	out := make([]rune, 0, len(runes))
	for _, r := range runes {
		switch r {
		case '(':
			r = '（'
		case ')':
			r = '）'
		}
		if r == '（' || r == '）' {
			if n := len(out); n > 0 && out[n-1] == ' ' {
				out = out[:n-1]
			}
		}
		if r == ' ' && len(out) > 0 && out[len(out)-1] == '（' {
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

// TeacherMatchKey returns an aggressive whitespace/bracket-free lowercase key for safely linking
// unlinked teacher_courses rows (e.g. "NAOKOKUMADA" <-> "NAOKO KUMADA", "李康（KangLee)" <-> "李康（Kang Lee)").
func TeacherMatchKey(s string) string {
	s = NormalizeSpaces(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case ' ', '（', '）', '(', ')':
			continue
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// CollegeDisplayName normalizes whitespace and unifies brackets to fullwidth （）.
func CollegeDisplayName(s string) string {
	return TeacherDisplayName(s)
}
