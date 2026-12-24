package search

import (
	"strings"
	"unicode"

	"chalaoshi-backend/internal/normalize"
	"chalaoshi-backend/internal/security"

	"github.com/mozillazg/go-pinyin"
)

var primaryPinyinArgs = func() pinyin.Args {
	a := pinyin.NewArgs()
	a.Style = pinyin.Normal
	return a
}()

// curatedPolyphones lists genuine modern Mandarin polyphone characters used in real Chinese names
// and course titles, avoiding archaic Unihan heteronyms (e.g. 邓->shan, 银->yan, 汤->shang) that
// cause false-positive search matches.
var curatedPolyphones = map[rune][]string{
	'曾': {"zeng", "ceng"},
	'单': {"shan", "dan"},
	'仇': {"qiu", "chou"},
	'解': {"xie", "jie"},
	'区': {"ou", "qu"},
	'查': {"zha", "cha"},
	'乐': {"yue", "le"},
	'盖': {"ge", "gai"},
	'朴': {"piao", "pu"},
	'缪': {"miao", "miu"},
	'种': {"chong", "zhong"},
	'柏': {"bo", "bai"},
	'折': {"she", "zhe"},
	'翟': {"di", "zhai"},
	'覃': {"qin", "tan"},
	'繁': {"po", "fan"},
	'任': {"ren"},
	'沈': {"shen"},
	'华': {"hua"},
	'宁': {"ning"},
	'纪': {"ji"},
	'曲': {"qu"},
	'盛': {"sheng", "cheng"},
	'应': {"ying"},
	'俞': {"yu"},
	'於': {"yu", "wu"},
	'褚': {"chu"},
	'佘': {"she"},
	'谌': {"chen", "shen"},
	'秘': {"bi", "mi"},
	'员': {"yun", "yuan"},
	'祭': {"zhai", "ji"},
	'黑': {"he", "hei"},
	'乜': {"nie", "mie"},
	'薄': {"bo", "bao"},
	'藏': {"zang", "cang"},
	'重': {"chong", "zhong"},
	'长': {"chang", "zhang"},
	'朝': {"chao", "zhao"},
	'行': {"xing", "hang"},
	'茜': {"qian", "xi"},
	'娜': {"na", "nuo"},
	'筠': {"yun", "jun"},
	'蔚': {"wei", "yu"},
	'劲': {"jin", "jing"},
	'校': {"xiao", "jiao"},
	'调': {"diao", "tiao"},
	'数': {"shu"},
	'传': {"chuan", "zhuan"},
	'模': {"mo", "mu"},
	'系': {"xi", "ji"},
	'率': {"lv", "shuai"},
	'强': {"qiang"},
	'宿': {"su"},
	'尉': {"yu", "wei"},
	'万': {"wan"},
	'过': {"guo"},
	'都': {"du"},
	'贾': {"jia"},
	'费': {"fei"},
	'葛': {"ge"},
	'陆': {"lu"},
}

// PinyinInfo holds pre-computed multi-pronunciation pinyin representations for fast matching.
type PinyinInfo struct {
	Syllables         [][]string // per token/Hanzi, primary reading first
	FullVariants      []string   // concatenated lowercase full pinyin variants (capped)
	FuzzyFullVariants []string   // fuzzy-normalized full pinyin variants
	InitialVariants   []string   // initial-letter variants (capped)
	PrimaryFull       string
	PrimaryInitials   string
}

func isHan(r rune) bool {
	return unicode.Is(unicode.Han, r)
}

func isASCIIAlphaNum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func isASCIIAlpha(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func containsHan(s string) bool {
	for _, r := range s {
		if isHan(r) {
			return true
		}
	}
	return false
}

func isPureLatinOrDigit(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !isASCIIAlphaNum(r) {
			return false
		}
	}
	return true
}

func uniqueReadings(list []string, limit int) []string {
	out := make([]string, 0, len(list))
	seen := make(map[string]struct{}, len(list))
	for _, item := range list {
		item = strings.ToLower(strings.TrimSpace(item))
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// BuildPinyin computes polyphone-aware syllables, full pinyin variants, fuzzy variants, and initials.
func BuildPinyin(text string, isPersonName bool) PinyinInfo {
	return buildPinyin(text, isPersonName, true)
}

// BuildQueryPinyin computes pinyin variants for a user query token without dropping ASCII parts
// (so mixed queries like "陈jianhai" stay "chenjianhai" rather than degrading to "chen").
func BuildQueryPinyin(text string) PinyinInfo {
	return buildPinyin(text, true, false)
}

func buildPinyin(text string, isPersonName bool, includeHanOnly bool) PinyinInfo {
	var syllables [][]string
	var hanOnlySyllables [][]string
	var latinWord strings.Builder
	seenHan := false

	flushLatin := func() {
		if latinWord.Len() == 0 {
			return
		}
		w := latinWord.String()
		latinWord.Reset()
		syllables = append(syllables, []string{w})
	}

	for _, r := range text {
		if isHan(r) {
			flushLatin()
			var readings []string
			if isPersonName && !seenHan {
				if ov, ok := security.SurnamePinyin[r]; ok {
					readings = append(readings, ov)
				}
			}
			if poly, ok := curatedPolyphones[r]; ok {
				readings = append(readings, poly...)
			} else {
				py := pinyin.SinglePinyin(r, primaryPinyinArgs)
				readings = append(readings, py...)
			}
			readings = uniqueReadings(readings, 3)
			seenHan = true
			if len(readings) > 0 {
				syllables = append(syllables, readings)
				hanOnlySyllables = append(hanOnlySyllables, readings)
			}
		} else if isASCIIAlphaNum(r) {
			latinWord.WriteRune(unicode.ToLower(r))
		} else {
			flushLatin()
		}
	}
	flushLatin()

	const maxVariants = 8
	fulls, inis := expandVariants(syllables, maxVariants)
	// For bilingual indexed names like "WU FULAN（武福兰）", also index CJK-only full & initials ("wufulan", "wfl").
	if includeHanOnly && len(hanOnlySyllables) > 0 && len(hanOnlySyllables) < len(syllables) {
		hFulls, hInis := expandVariants(hanOnlySyllables, 4)
		fulls = appendUniqueStrings(fulls, hFulls, maxVariants+4)
		inis = appendUniqueStrings(inis, hInis, maxVariants+4)
	}

	fuzzySet := make([]string, 0, len(fulls))
	for _, f := range fulls {
		fz := NormalizeFuzzyPinyin(f)
		if fz != "" {
			fuzzySet = appendUniqueString(fuzzySet, fz)
		}
	}

	info := PinyinInfo{
		Syllables:         syllables,
		FullVariants:      fulls,
		FuzzyFullVariants: fuzzySet,
		InitialVariants:   inis,
	}
	if len(fulls) > 0 {
		info.PrimaryFull = fulls[0]
	}
	if len(inis) > 0 {
		info.PrimaryInitials = inis[0]
	}
	return info
}

func expandVariants(syllables [][]string, maxCount int) ([]string, []string) {
	if len(syllables) == 0 {
		return nil, nil
	}
	// Limit branching to keep course titles with many characters fast.
	fullAcc := []string{""}
	iniAcc := []string{""}
	for _, choices := range syllables {
		if len(choices) == 0 {
			continue
		}
		if len(fullAcc) >= maxCount {
			// Only extend with primary reading once variant budget is reached.
			c := choices[0]
			for i := range fullAcc {
				fullAcc[i] += c
			}
			for i := range iniAcc {
				iniAcc[i] += c[:1]
			}
			continue
		}
		nextFull := make([]string, 0, len(fullAcc)*len(choices))
		for _, prefix := range fullAcc {
			for _, c := range choices {
				nextFull = append(nextFull, prefix+c)
				if len(nextFull) >= maxCount {
					break
				}
			}
			if len(nextFull) >= maxCount {
				break
			}
		}
		fullAcc = nextFull

		// Deduplicate initials per step
		iniChoices := make([]string, 0, len(choices))
		for _, c := range choices {
			iniChoices = appendUniqueString(iniChoices, c[:1])
		}
		nextIni := make([]string, 0, len(iniAcc)*len(iniChoices))
		for _, prefix := range iniAcc {
			for _, ic := range iniChoices {
				nextIni = append(nextIni, prefix+ic)
				if len(nextIni) >= maxCount {
					break
				}
			}
			if len(nextIni) >= maxCount {
				break
			}
		}
		iniAcc = nextIni
	}
	return uniqueReadings(fullAcc, maxCount), uniqueReadings(iniAcc, maxCount)
}

func appendUniqueString(dst []string, v string) []string {
	for _, item := range dst {
		if item == v {
			return dst
		}
	}
	return append(dst, v)
}

func appendUniqueStrings(dst, src []string, limit int) []string {
	for _, s := range src {
		if limit > 0 && len(dst) >= limit {
			break
		}
		dst = appendUniqueString(dst, s)
	}
	return dst
}

// NormalizeFuzzyPinyin collapses common Mandarin pronunciation confusions
// (zh/z, ch/c, sh/s, ing/in, eng/en, ang/an, l/n) for forgiving pinyin & homophone recall.
func NormalizeFuzzyPinyin(s string) string {
	if s == "" {
		return ""
	}
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "zh", "z")
	s = strings.ReplaceAll(s, "ch", "c")
	s = strings.ReplaceAll(s, "sh", "s")
	s = strings.ReplaceAll(s, "ing", "in")
	s = strings.ReplaceAll(s, "eng", "en")
	s = strings.ReplaceAll(s, "ang", "an")
	s = strings.ReplaceAll(s, "l", "n")
	return s
}

// MatchSyllableChain tests whether a lowercased Latin query matches a sequence of syllables
// via full syllables, initials, or digraph initials (zh/ch/sh), e.g.:
//   - "cjh", "chjh", "chenjh", "chenjianh", "cjhai" against [[chen],[jian],[hai]].
//
// Return values:
//   - 3: starts at syllable 0 and covers all syllables
//   - 2: starts at syllable 0 (prefix of full name)
//   - 1: starts after syllable 0 (e.g. given name match "jianhai" or "jh")
//   - 0: no match
func MatchSyllableChain(syllables [][]string, q string) int {
	if q == "" || len(syllables) == 0 {
		return 0
	}
	n := len(syllables)
	if n > 12 {
		n = 12
		syllables = syllables[:n]
	}

	var dfs func(idx int, rem string) (matched bool, reachedEnd bool)
	dfs = func(idx int, rem string) (bool, bool) {
		if rem == "" {
			return true, idx >= n
		}
		if idx >= n {
			return false, false
		}
		bestEnd := false
		found := false
		for _, syl := range syllables[idx] {
			if syl == "" {
				continue
			}
			// Remaining query is a prefix of the current syllable (terminal match)
			if strings.HasPrefix(syl, rem) {
				found = true
				if idx == n-1 {
					bestEnd = true
					return true, true
				}
			}
			// Consume full syllable
			if len(rem) > len(syl) && strings.HasPrefix(rem, syl) {
				if ok, end := dfs(idx+1, rem[len(syl):]); ok {
					found = true
					if end {
						return true, true
					}
				}
			}
			// Consume initial digraph (zh/ch/sh)
			if len(syl) >= 2 && len(rem) >= 2 && syl[1] == 'h' &&
				(syl[0] == 'z' || syl[0] == 'c' || syl[0] == 's') &&
				rem[0] == syl[0] && rem[1] == 'h' {
				if ok, end := dfs(idx+1, rem[2:]); ok {
					found = true
					if end {
						return true, true
					}
				}
			}
			// Consume single initial letter
			if rem[0] == syl[0] {
				if ok, end := dfs(idx+1, rem[1:]); ok {
					found = true
					if end {
						return true, true
					}
				}
			}
		}
		return found, bestEnd
	}

	if ok, end := dfs(0, q); ok {
		if end {
			return 3
		}
		return 2
	}
	// Try matching starting from later syllables (e.g., given name "jh" or "jianhai")
	if len(q) >= 2 {
		for start := 1; start < n; start++ {
			if ok, _ := dfs(start, q); ok {
				return 1
			}
		}
	}
	return 0
}

var romanUnicodeToArabic = map[rune]string{
	'Ⅰ': "1", 'Ⅱ': "2", 'Ⅲ': "3", 'Ⅳ': "4", 'Ⅴ': "5",
	'Ⅵ': "6", 'Ⅶ': "7", 'Ⅷ': "8", 'Ⅸ': "9", 'Ⅹ': "10",
	'ⅰ': "1", 'ⅱ': "2", 'ⅲ': "3", 'ⅳ': "4", 'ⅴ': "5",
	'ⅵ': "6", 'ⅶ': "7", 'ⅷ': "8", 'ⅸ': "9", 'ⅹ': "10",
}

var romanASCIIToArabic = map[string]string{
	"I":    "1",
	"II":   "2",
	"III":  "3",
	"IV":   "4",
	"V":    "5",
	"VI":   "6",
	"VII":  "7",
	"VIII": "8",
	"IX":   "9",
	"X":    "10",
}

func isRomanASCII(r rune) bool {
	return r == 'I' || r == 'V' || r == 'X' || r == 'i' || r == 'v' || r == 'x'
}

// SearchKey builds an aggressive punctuation-free lowercase key with Roman->Arabic numeral folding
// so "微积分（甲）Ⅰ", "微积分(甲)I", and "微积分甲1" all normalize to "微积分甲1".
// Hyphenated tokens like "RISC-V" are preserved as "riscv" (not "risc5").
func SearchKey(s string) string {
	s = normalize.NormalizeSpaces(s)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(s))

	for i := 0; i < len(runes); {
		r := runes[i]
		if rep, ok := romanUnicodeToArabic[r]; ok {
			b.WriteString(rep)
			i++
			continue
		}
		// Standalone ASCII Roman numeral (I/II/III/IV/V/VI)
		if isRomanASCII(r) {
			j := i
			for j < len(runes) && isRomanASCII(runes[j]) {
				j++
			}
			prevOK := i == 0 || (!isASCIIAlpha(runes[i-1]) && runes[i-1] != '-' && runes[i-1] != '－' && runes[i-1] != '—')
			nextOK := j == len(runes) || !isASCIIAlpha(runes[j])
			if prevOK && nextOK {
				upper := strings.ToUpper(string(runes[i:j]))
				if rep, ok := romanASCIIToArabic[upper]; ok {
					// Avoid converting a lone single-letter ASCII "I" inside an English-only sentence
					// unless preceded by CJK or paren/space after CJK or at end of string.
					if upper != "I" || containsHan(s) || j == len(runes) {
						b.WriteString(rep)
						i = j
						continue
					}
				}
			}
			for k := i; k < j; k++ {
				b.WriteRune(unicode.ToLower(runes[k]))
			}
			i = j
			continue
		}
		if isHan(r) || unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
		i++
	}
	return b.String()
}

// SubsequenceScore checks if needle is an ordered subsequence of haystack and returns a compactness
// score in (0, 1]. Returns 0 if not a match or too sparse.
func SubsequenceScore(haystack, needle []rune) float64 {
	nLen := len(needle)
	hLen := len(haystack)
	if nLen < 2 || nLen > hLen {
		return 0
	}
	bestSpan := 0
	bestStart := 0
	for start := 0; start <= hLen-nLen; start++ {
		if haystack[start] != needle[0] {
			continue
		}
		ni := 1
		pos := start
		for hi := start + 1; hi < hLen && ni < nLen; hi++ {
			if haystack[hi] == needle[ni] {
				ni++
				pos = hi
			}
		}
		if ni == nLen {
			span := pos - start + 1
			if bestSpan == 0 || span < bestSpan {
				bestSpan = span
				bestStart = start
			}
		}
	}
	if bestSpan == 0 {
		return 0
	}
	// Reject overly noisy matches where characters are scattered far apart.
	maxSpan := nLen*4 + 3
	if bestSpan > maxSpan {
		return 0
	}
	compactness := float64(nLen) / float64(bestSpan)
	if bestStart == 0 {
		compactness = 0.65 + 0.35*compactness
	} else {
		compactness = 0.35 + 0.55*compactness
	}
	return compactness
}

// DamerauLevenshtein computes bounded Optimal String Alignment distance (supports adjacent
// transpositions like "wengaki" <-> "wengkai"). Returns maxDist+1 when distance exceeds maxDist.
func DamerauLevenshtein(a, b []rune, maxDist int) int {
	la, lb := len(a), len(b)
	diff := la - lb
	if diff < 0 {
		diff = -diff
	}
	if diff > maxDist {
		return maxDist + 1
	}
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	// Stack-allocated slices for typical short search tokens (<= 32 runes)
	var prev2Buf, prevBuf, currBuf [40]int
	var prev2, prev, curr []int
	if lb+1 <= len(prevBuf) {
		prev2 = prev2Buf[:lb+1]
		prev = prevBuf[:lb+1]
		curr = currBuf[:lb+1]
	} else {
		prev2 = make([]int, lb+1)
		prev = make([]int, lb+1)
		curr = make([]int, lb+1)
	}

	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		rowMin := curr[0]
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			v := prev[j] + 1 // deletion
			if ins := curr[j-1] + 1; ins < v {
				v = ins
			}
			if sub := prev[j-1] + cost; sub < v {
				v = sub
			}
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				if trans := prev2[j-2] + 1; trans < v {
					v = trans
				}
			}
			curr[j] = v
			if v < rowMin {
				rowMin = v
			}
		}
		if rowMin > maxDist {
			return maxDist + 1
		}
		prev2, prev, curr = prev, curr, prev2
	}
	if prev[lb] > maxDist {
		return maxDist + 1
	}
	return prev[lb]
}

// DamerauLevenshteinASCII is a zero-allocation bounded OSA distance for lowercase ASCII strings.
func DamerauLevenshteinASCII(a, b string, maxDist int) int {
	la, lb := len(a), len(b)
	diff := la - lb
	if diff < 0 {
		diff = -diff
	}
	if diff > maxDist {
		return maxDist + 1
	}
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	var prev2Buf, prevBuf, currBuf [64]int
	var prev2, prev, curr []int
	if lb+1 <= len(prevBuf) {
		prev2 = prev2Buf[:lb+1]
		prev = prevBuf[:lb+1]
		curr = currBuf[:lb+1]
	} else {
		prev2 = make([]int, lb+1)
		prev = make([]int, lb+1)
		curr = make([]int, lb+1)
	}

	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		rowMin := curr[0]
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			v := prev[j] + 1
			if ins := curr[j-1] + 1; ins < v {
				v = ins
			}
			if sub := prev[j-1] + cost; sub < v {
				v = sub
			}
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				if trans := prev2[j-2] + 1; trans < v {
					v = trans
				}
			}
			curr[j] = v
			if v < rowMin {
				rowMin = v
			}
		}
		if rowMin > maxDist {
			return maxDist + 1
		}
		prev2, prev, curr = prev, curr, prev2
	}
	if prev[lb] > maxDist {
		return maxDist + 1
	}
	return prev[lb]
}

// StripHonorific removes polite Chinese titles like "老师"/"教授" at the end of a query
// (e.g. "翁恺老师" -> "翁恺") when the remaining stem is meaningful.
func StripHonorific(q string) string {
	q = strings.TrimSpace(q)
	for _, suf := range []string{"副教授", "老师", "教授", "讲师", "助教"} {
		if strings.HasSuffix(q, suf) {
			stem := strings.TrimSpace(strings.TrimSuffix(q, suf))
			if len([]rune(stem)) >= 2 || (len([]rune(stem)) == 1 && containsHan(stem)) {
				// Do not strip if the whole query is "查老师" (brand name)
				if q == "查老师" {
					return ""
				}
				return stem
			}
		}
	}
	return ""
}
