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

// VerifiedBilingualTID maps ZJU-verified bilingual parenthesized teacher match keys
// (e.g. "Chen Ji（吉晨）") to their canonical upstream teacher TID.
var VerifiedBilingualTID = map[string]int64{
	"chenji吉晨":         6994,  // 吉晨 · 信息与电子工程学院
	"leechoonghyun李忠贤": 8875,  // 李忠贤 · 信息与电子工程学院
	"leekang李康":        10696, // 李康（Kang Lee）· 心理与行为科学系
	"lohpeisun罗佩珊":     4321,  // 罗佩珊 · 海洋学院
	"狄大卫daweidi":       5446,  // 狄大卫 · 光电科学与工程学院
}

// CollegeFamily normalizes historical ZJU college renames and split units so homonym
// disambiguation works accurately across 2002–2027 teaching records.
func CollegeFamily(c string) string {
	c = CollegeDisplayName(c)
	if c == "" {
		return ""
	}
	switch {
	case strings.Contains(c, "物理"):
		return "物理"
	case strings.Contains(c, "数学"):
		return "数学"
	case strings.Contains(c, "化学工程") || strings.Contains(c, "化工"):
		return "化工"
	case strings.Contains(c, "高分子"):
		return "高分子"
	case strings.Contains(c, "化学系") || c == "化学":
		return "化学"
	case strings.Contains(c, "外语") || strings.Contains(c, "外国语"):
		return "外语"
	case strings.Contains(c, "文学院") || strings.Contains(c, "历史") || strings.Contains(c, "哲学") || strings.Contains(c, "人文") || strings.Contains(c, "艺术与考古"):
		return "人文"
	case strings.Contains(c, "体育") || strings.Contains(c, "教育学院"):
		return "体教"
	case strings.Contains(c, "计算机") || strings.Contains(c, "软件学院") || strings.Contains(c, "人工智能"):
		return "计软"
	case strings.Contains(c, "医学") || strings.Contains(c, "脑科学") || strings.Contains(c, "口腔") || strings.Contains(c, "公共卫生") || strings.HasPrefix(c, "附属"):
		return "医学"
	case strings.Contains(c, "地科") || strings.Contains(c, "地球科学"):
		return "地科"
	case strings.Contains(c, "心理健康教育") || strings.Contains(c, "学生工作") || c == "学工部":
		return "学工"
	case strings.Contains(c, "心理"):
		return "心理"
	case strings.Contains(c, "生命科学"):
		return "生科"
	case strings.Contains(c, "马克思主义") || strings.Contains(c, "思想政治理论"):
		return "马院"
	case strings.Contains(c, "法学院"):
		return "法学"
	case strings.Contains(c, "机械") && !strings.Contains(c, "能源"):
		return "机械"
	case strings.Contains(c, "能源") && !strings.Contains(c, "机械"):
		return "能源"
	case strings.Contains(c, "信息与电子") || strings.Contains(c, "微电子"):
		return "信电"
	case strings.Contains(c, "光电"):
		return "光电"
	case strings.Contains(c, "控制"):
		return "控制"
	case strings.Contains(c, "电气"):
		return "电气"
	case strings.Contains(c, "材料") && !strings.Contains(c, "化学"):
		return "材料"
	case strings.Contains(c, "建筑工程"):
		return "建工"
	case strings.Contains(c, "环境与资源"):
		return "环资"
	case strings.Contains(c, "农业与生物技术"):
		return "农学"
	case strings.Contains(c, "动物科学"):
		return "动科"
	case strings.Contains(c, "生物系统工程"):
		return "生工食品"
	case strings.Contains(c, "生物医学工程"):
		return "生仪"
	case strings.Contains(c, "航空航天"):
		return "航院"
	case strings.Contains(c, "海洋"):
		return "海洋"
	case strings.Contains(c, "药学"):
		return "药学"
	case strings.Contains(c, "传媒"):
		return "传媒"
	case strings.Contains(c, "经济学院"):
		return "经济"
	default:
		return c
	}
}

// IsCoreTeachingCollege reports whether a ZJU unit is a current degree-granting teaching
// college rather than an administrative unit, cross-school hub, or obsolete pre-2009
// umbrella college (where faculty from other departments routinely teach).
func IsCoreTeachingCollege(c string) bool {
	c = CollegeDisplayName(c)
	if c == "" {
		return false
	}
	for _, exact := range []string{
		"理学院", "信息科学与工程学院", "材料与化学工程学院", "机械与能源工程学院",
		"国际教育学院", "国际联合学院", "继续教育学院", "城市学院", "宁波理工学院",
	} {
		if c == exact {
			return false
		}
	}
	for _, nonCore := range []string{
		"学工部", "学生工作", "团委", "人武部", "心理健康教育与咨询中心",
		"就业指导", "创新创业学院", "本科生院", "求是学院", "竺可桢学院",
		"党委", "校长办公室", "图书馆", "信息技术中心", "研究院",
	} {
		if strings.Contains(c, nonCore) {
			return false
		}
	}
	return true
}
