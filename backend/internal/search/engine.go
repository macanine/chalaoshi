package search

import (
	"context"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"chalaoshi-backend/internal/normalize"
	"chalaoshi-backend/internal/store"
)

// SnapshotLoader fetches raw rows to build an immutable search snapshot.
type SnapshotLoader interface {
	LoadSearchSnapshot(ctx context.Context) (*store.SearchSnapshotData, error)
}

type indexedTeacher struct {
	hit           store.TeacherHit
	tid           int64
	tidStr        string
	nameLower     string
	nameKey       string
	nameRunes     []rune
	rawLower      string
	pinyin        PinyinInfo
	college       string
	collegeIdx    int    // index into Snapshot.colleges, or -1
	metaLower     string // title + department + research_areas
	scoreNum      float64
	hasScore      bool
	ratingCount   int
	commentCount  int
	qualityBonus  float64
	courseIndices []int // indices into Snapshot.courses
}

type indexedCourse struct {
	hit               store.CourseHit
	canonicalKey      string
	nameLower         string
	englishLower      string
	searchKey         string
	searchRunes       []rune
	codeLower         string
	codesLower        []string
	collegeLower      string
	categoryLower     string
	generalGroupLower string
	generalBadgeLower string
	certTypesLower    []string
	programTagsLower  []string
	pinyin            PinyinInfo
	aliases           []string
	rawNamesLower     []string
	totalSamples      int
	gpaTeacherCount   int
	excludeFromHot    bool
	qualityBonus      float64
}

type indexedCollege struct {
	stat    store.CollegeStat
	lower   string
	key     string
	pinyin  PinyinInfo
	aliases []string
}

// Snapshot is an immutable, read-only, lock-free in-memory search index.
type Snapshot struct {
	teachers []indexedTeacher
	courses  []indexedCourse
	colleges []indexedCollege
	builtAt  time.Time
}

// Engine serves ultra-fast (<1ms), high-recall search over an atomically swapped Snapshot.
type Engine struct {
	loader SnapshotLoader
	snap   atomic.Pointer[Snapshot]

	mu       sync.Mutex
	closed   bool
	refreshC chan struct{}
	stopC    chan struct{}
	wg       sync.WaitGroup
}

// New creates a search engine. Call RefreshNow once during startup, then Start for background refresh.
func New(loader SnapshotLoader) *Engine {
	return &Engine{
		loader:   loader,
		refreshC: make(chan struct{}, 1),
		stopC:    make(chan struct{}),
	}
}

// NewFromData creates a static engine directly from in-memory data (ideal for unit tests & benchmarks).
func NewFromData(data *store.SearchSnapshotData) *Engine {
	e := &Engine{}
	e.snap.Store(BuildSnapshot(data))
	return e
}

// Ready reports whether a snapshot has been built and loaded.
func (e *Engine) Ready() bool {
	return e != nil && e.snap.Load() != nil
}

// RefreshNow synchronously reloads the search snapshot from PostgreSQL.
func (e *Engine) RefreshNow(ctx context.Context) error {
	if e == nil || e.loader == nil {
		return nil
	}
	start := time.Now()
	data, err := e.loader.LoadSearchSnapshot(ctx)
	if err != nil {
		return err
	}
	snap := BuildSnapshot(data)
	e.snap.Store(snap)
	log.Printf("[search] snapshot ready: teachers=%d courses=%d colleges=%d in %s",
		len(snap.teachers), len(snap.courses), len(snap.colleges), time.Since(start).Round(time.Millisecond))
	return nil
}

// Start launches a background goroutine that coalesces dirty notifications and runs a periodic safety refresh.
func (e *Engine) Start(periodic time.Duration) {
	if e == nil || e.loader == nil {
		return
	}
	if periodic <= 0 {
		periodic = 5 * time.Minute
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		ticker := time.NewTicker(periodic)
		defer ticker.Stop()
		for {
			select {
			case <-e.stopC:
				return
			case <-e.refreshC:
				// Coalesce bursty writes/syncs briefly so batch syncs trigger one rebuild.
				timer := time.NewTimer(250 * time.Millisecond)
				select {
				case <-e.stopC:
					timer.Stop()
					return
				case <-timer.C:
				}
				// Drain any signal queued during debounce
				select {
				case <-e.refreshC:
				default:
				}
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				if err := e.RefreshNow(ctx); err != nil {
					log.Printf("[search] background refresh failed: %v", err)
				}
				cancel()
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				if err := e.RefreshNow(ctx); err != nil {
					log.Printf("[search] periodic refresh failed: %v", err)
				}
				cancel()
			}
		}
	}()
}

// MarkDirty requests a coalesced background snapshot rebuild after writes or sync updates.
func (e *Engine) MarkDirty() {
	if e == nil || e.loader == nil {
		return
	}
	select {
	case e.refreshC <- struct{}{}:
	default:
	}
}

// Close stops background refresh goroutines cleanly.
func (e *Engine) Close() {
	if e == nil {
		return
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.closed = true
	close(e.stopC)
	e.mu.Unlock()
	e.wg.Wait()
}

// BuildSnapshot constructs an immutable search index from raw DB rows.
func BuildSnapshot(data *store.SearchSnapshotData) *Snapshot {
	if data == nil {
		return &Snapshot{builtAt: time.Now()}
	}

	// 1. Aggregate teacher_courses stats per raw course ID and per teacher TID.
	type rawCourseAgg struct {
		tcCnt        int
		gpaSum       float64
		gpaCnt       int
		totalSamples int
	}
	rawAgg := make(map[int64]*rawCourseAgg, len(data.Courses))

	type teacherCourseStat struct {
		courseID int64
		name     string
		maxN     int
		maxG     float64
		hasG     bool
	}
	teacherLinks := make(map[int64][]store.SearchLinkRow, len(data.Teachers))

	for _, l := range data.Links {
		a := rawAgg[l.CourseID]
		if a == nil {
			a = &rawCourseAgg{}
			rawAgg[l.CourseID] = a
		}
		a.tcCnt++
		a.totalSamples += l.SampleCount
		if l.GPAMean != nil {
			a.gpaSum += *l.GPAMean
			a.gpaCnt++
		}
		if l.TeacherTID != nil && *l.TeacherTID > 0 {
			teacherLinks[*l.TeacherTID] = append(teacherLinks[*l.TeacherTID], l)
		}
	}

	// 2. Group courses by canonical_key (matching store.SearchCourses semantics).
	type courseGroup struct {
		ckey            string
		bestID          int64
		bestName        string
		englishName     string
		bestSource      string
		bestTCCnt       int
		code            string
		oldCode         string
		allCodes        []string
		college         string
		credits         *float64
		weeklyHours     string
		category        string
		generalGroup    string
		generalBadge    string
		certTypes       []string
		programTags     []string
		hasPrerequisite *bool
		status          string
		latestTerm      string
		subTerm         string
		teacherCount    int
		variantCount    int
		gpaSum          float64
		gpaCnt          int
		totalSamples    int
		rawNames        []string
		rawCourseIDs    []int64
	}
	groupsByKey := make(map[string]*courseGroup, len(data.Courses))
	groupOrder := make([]*courseGroup, 0, len(data.Courses))

	for _, c := range data.Courses {
		ckey := c.CanonicalKey
		if ckey == "" {
			ckey = normalize.CourseCanonicalKey(c.Name)
		}
		if ckey == "" {
			ckey = c.Name
		}
		dname := c.DisplayName
		if dname == "" {
			dname = normalize.CourseDisplayName(c.Name)
		}
		if dname == "" {
			dname = c.Name
		}
		agg := rawAgg[c.ID]
		tcCnt, gpaSum, gpaCnt, samples := 0, 0.0, 0, 0
		if agg != nil {
			tcCnt, gpaSum, gpaCnt, samples = agg.tcCnt, agg.gpaSum, agg.gpaCnt, agg.totalSamples
		}

		g := groupsByKey[ckey]
		if g == nil {
			g = &courseGroup{
				ckey:            ckey,
				bestID:          c.ID,
				bestName:        dname,
				englishName:     c.EnglishName,
				bestSource:      c.Source,
				bestTCCnt:       tcCnt,
				code:            c.Code,
				oldCode:         c.OldCode,
				college:         c.College,
				credits:         c.Credits,
				weeklyHours:     c.WeeklyHours,
				category:        c.Category,
				generalGroup:    c.GeneralGroup,
				generalBadge:    c.GeneralBadge,
				hasPrerequisite: c.HasPrerequisite,
				status:          c.Status,
				latestTerm:      c.LatestTerm,
				subTerm:         c.SubTerm,
			}
			groupsByKey[ckey] = g
			groupOrder = append(groupOrder, g)
		} else {
			if tcCnt > g.bestTCCnt || (tcCnt == g.bestTCCnt && c.ID < g.bestID) {
				g.bestID = c.ID
				g.bestName = dname
				g.bestSource = c.Source
				g.bestTCCnt = tcCnt
			}
			if g.englishName == "" && c.EnglishName != "" {
				g.englishName = c.EnglishName
			}
			if g.code == "" && c.Code != "" {
				g.code = c.Code
			}
			if g.oldCode == "" && c.OldCode != "" {
				g.oldCode = c.OldCode
			}
			if g.college == "" && c.College != "" {
				g.college = c.College
			}
			if g.credits == nil && c.Credits != nil {
				g.credits = c.Credits
			}
			if g.weeklyHours == "" && c.WeeklyHours != "" {
				g.weeklyHours = c.WeeklyHours
			}
			if g.category == "" && c.Category != "" {
				g.category = c.Category
			}
			if g.generalGroup == "" && c.GeneralGroup != "" {
				g.generalGroup = c.GeneralGroup
			}
			if g.generalBadge == "" && c.GeneralBadge != "" {
				g.generalBadge = c.GeneralBadge
			}
			if g.hasPrerequisite == nil && c.HasPrerequisite != nil {
				g.hasPrerequisite = c.HasPrerequisite
			}
			if g.status == "" && c.Status != "" {
				g.status = c.Status
			}
			if g.latestTerm == "" && c.LatestTerm != "" {
				g.latestTerm = c.LatestTerm
			}
			if g.subTerm == "" && c.SubTerm != "" {
				g.subTerm = c.SubTerm
			}
		}
		for _, ac := range c.AllCodes {
			g.allCodes = appendUniqueString(g.allCodes, ac)
		}
		if c.Code != "" {
			g.allCodes = appendUniqueString(g.allCodes, c.Code)
		}
		if c.OldCode != "" {
			g.allCodes = appendUniqueString(g.allCodes, c.OldCode)
		}
		for _, ct := range c.CertTypes {
			g.certTypes = appendUniqueString(g.certTypes, ct)
		}
		for _, pt := range c.ProgramTags {
			g.programTags = appendUniqueString(g.programTags, pt)
		}
		g.teacherCount += tcCnt
		g.variantCount++
		g.gpaSum += gpaSum
		g.gpaCnt += gpaCnt
		g.totalSamples += samples
		g.rawNames = appendUniqueString(g.rawNames, strings.ToLower(c.Name))
		g.rawCourseIDs = append(g.rawCourseIDs, c.ID)
	}

	// Build indexedCourses sorted by default GPA popularity (gpaCnt DESC, teacherCount DESC, latestTerm, id ASC).
	sort.Slice(groupOrder, func(i, j int) bool {
		if groupOrder[i].gpaCnt != groupOrder[j].gpaCnt {
			return groupOrder[i].gpaCnt > groupOrder[j].gpaCnt
		}
		if groupOrder[i].teacherCount != groupOrder[j].teacherCount {
			return groupOrder[i].teacherCount > groupOrder[j].teacherCount
		}
		if groupOrder[i].latestTerm != groupOrder[j].latestTerm {
			return groupOrder[i].latestTerm > groupOrder[j].latestTerm
		}
		return groupOrder[i].bestID < groupOrder[j].bestID
	})

	courses := make([]indexedCourse, len(groupOrder))
	rawCourseIDToIdx := make(map[int64]int, len(data.Courses))
	for i, g := range groupOrder {
		var avgGPA *float64
		if g.gpaCnt > 0 {
			v := math.Round((g.gpaSum/float64(g.gpaCnt))*100) / 100
			avgGPA = &v
		}
		vc := g.variantCount
		if vc <= 1 {
			vc = 0
		}
		sKey := SearchKey(g.bestName)
		py := BuildPinyin(g.bestName, false)
		aliases := courseAliasesFor(sKey)
		qBonus := math.Log1p(float64(g.gpaCnt))*14.0 + math.Log1p(float64(g.teacherCount))*4.0 + math.Log1p(float64(g.totalSamples))*3.0
		if strings.HasPrefix(g.latestTerm, "2026-2027") {
			qBonus += 8.0
		} else if g.latestTerm != "" {
			qBonus += 3.0
		}
		codesLower := make([]string, 0, len(g.allCodes))
		for _, ac := range g.allCodes {
			codesLower = appendUniqueString(codesLower, strings.ToLower(ac))
		}
		certLower := make([]string, 0, len(g.certTypes))
		for _, ct := range g.certTypes {
			certLower = append(certLower, strings.ToLower(ct))
		}
		tagsLower := make([]string, 0, len(g.programTags))
		for _, pt := range g.programTags {
			tagsLower = append(tagsLower, strings.ToLower(pt))
		}
		var codesOut []string
		if len(g.allCodes) > 1 {
			codesOut = g.allCodes
		}
		courses[i] = indexedCourse{
			hit: store.CourseHit{
				ID:              g.bestID,
				Name:            g.bestName,
				EnglishName:     g.englishName,
				Code:            g.code,
				OldCode:         g.oldCode,
				Codes:           codesOut,
				College:         g.college,
				Credits:         g.credits,
				WeeklyHours:     g.weeklyHours,
				Category:        g.category,
				GeneralGroup:    g.generalGroup,
				GeneralBadge:    g.generalBadge,
				CertTypes:       g.certTypes,
				ProgramTags:     g.programTags,
				HasPrerequisite: g.hasPrerequisite,
				Status:          g.status,
				LatestTerm:      g.latestTerm,
				SubTerm:         g.subTerm,
				TeacherCount:    g.teacherCount,
				GPATeacherCount: g.gpaCnt,
				VariantCount:    vc,
				AvgGPA:          avgGPA,
				Source:          g.bestSource,
			},
			canonicalKey:      g.ckey,
			nameLower:         strings.ToLower(g.bestName),
			englishLower:      strings.ToLower(g.englishName),
			searchKey:         sKey,
			searchRunes:       []rune(sKey),
			codeLower:         strings.ToLower(g.code),
			codesLower:        codesLower,
			collegeLower:      strings.ToLower(g.college),
			categoryLower:     strings.ToLower(g.category),
			generalGroupLower: strings.ToLower(g.generalGroup),
			generalBadgeLower: strings.ToLower(g.generalBadge),
			certTypesLower:    certLower,
			programTagsLower:  tagsLower,
			pinyin:            py,
			aliases:           aliases,
			rawNamesLower:     g.rawNames,
			totalSamples:      g.totalSamples,
			gpaTeacherCount:   g.gpaCnt,
			excludeFromHot:    isExcludedFromHotCourses(g.bestName),
			qualityBonus:      qBonus,
		}
		for _, rid := range g.rawCourseIDs {
			rawCourseIDToIdx[rid] = i
		}
	}

	// 3. Build college stats & pre-indexed college lookup cache.
	collegeCount := make(map[string]int, 80)
	for _, t := range data.Teachers {
		if t.College != "" {
			collegeCount[t.College]++
		}
	}
	colleges := make([]indexedCollege, 0, len(collegeCount))
	for name, cnt := range collegeCount {
		ic := indexedCollege{
			stat:    store.CollegeStat{Name: name, TeacherCount: cnt},
			lower:   strings.ToLower(name),
			key:     SearchKey(name),
			pinyin:  BuildPinyin(name, false),
			aliases: collegeAliasesFor(name),
		}
		colleges = append(colleges, ic)
	}
	sort.Slice(colleges, func(i, j int) bool {
		if colleges[i].stat.TeacherCount != colleges[j].stat.TeacherCount {
			return colleges[i].stat.TeacherCount > colleges[j].stat.TeacherCount
		}
		return colleges[i].stat.Name < colleges[j].stat.Name
	})
	collegeIdxByName := make(map[string]int, len(colleges))
	for i, c := range colleges {
		collegeIdxByName[c.stat.Name] = i
	}

	// 4. Build indexedTeachers with top 2 courses + full course index slice for cross-entity recall.
	teachers := make([]indexedTeacher, len(data.Teachers))
	for i, t := range data.Teachers {
		dname := t.DisplayName
		if dname == "" {
			dname = t.Name
		}
		py := BuildPinyin(dname, true)

		// Collect unique courses taught by this teacher & top 2 display courses.
		links := teacherLinks[t.TID]
		var courseIdxs []int
		var topCourses []string
		if len(links) > 0 {
			seenIdx := make(map[int]struct{}, len(links))
			byDName := make(map[string]*teacherCourseStat, len(links))
			for _, l := range links {
				cIdx, ok := rawCourseIDToIdx[l.CourseID]
				cDName := l.CourseName
				if ok {
					cDName = courses[cIdx].hit.Name
					if _, dup := seenIdx[cIdx]; !dup {
						seenIdx[cIdx] = struct{}{}
						courseIdxs = append(courseIdxs, cIdx)
					}
				}
				st := byDName[cDName]
				if st == nil {
					st = &teacherCourseStat{courseID: l.CourseID, name: cDName, maxN: l.SampleCount}
					if l.GPAMean != nil {
						st.maxG = *l.GPAMean
						st.hasG = true
					}
					byDName[cDName] = st
				} else {
					if l.SampleCount > st.maxN {
						st.maxN = l.SampleCount
					}
					if l.GPAMean != nil && (!st.hasG || *l.GPAMean > st.maxG) {
						st.maxG = *l.GPAMean
						st.hasG = true
					}
				}
			}
			ranked := make([]*teacherCourseStat, 0, len(byDName))
			for _, st := range byDName {
				ranked = append(ranked, st)
			}
			sort.Slice(ranked, func(a, b int) bool {
				if ranked[a].maxN != ranked[b].maxN {
					return ranked[a].maxN > ranked[b].maxN
				}
				if ranked[a].hasG != ranked[b].hasG {
					return ranked[a].hasG
				}
				if ranked[a].maxG != ranked[b].maxG {
					return ranked[a].maxG > ranked[b].maxG
				}
				return ranked[a].name < ranked[b].name
			})
			lim := 2
			if len(ranked) < lim {
				lim = len(ranked)
			}
			topCourses = make([]string, lim)
			for k := 0; k < lim; k++ {
				topCourses[k] = ranked[k].name
			}
		}

		scoreNum := 0.0
		hasScore := false
		if t.Score != nil && !math.IsNaN(*t.Score) {
			scoreNum = *t.Score
			hasScore = true
		}
		// Bounded popularity & quality bonus in [0, ~88] — always smaller than relevance tier gaps.
		effForBonus := 5.0
		if hasScore {
			effForBonus = scoreNum
		}
		qBonus := math.Log1p(float64(t.RatingCount))*7.5 +
			math.Log1p(float64(t.CommentCount))*5.5 +
			effForBonus*1.2

		colIdx := -1
		if idx, ok := collegeIdxByName[t.College]; ok {
			colIdx = idx
		}
		nKey := SearchKey(dname)
		metaParts := make([]string, 0, 3)
		if t.Title != "" {
			metaParts = append(metaParts, strings.ToLower(t.Title))
		}
		if t.Department != "" {
			metaParts = append(metaParts, strings.ToLower(t.Department))
		}
		if t.ResearchAreas != "" {
			metaParts = append(metaParts, strings.ToLower(t.ResearchAreas))
		}

		tidStr := strconv.FormatInt(t.TID, 10)
		teachers[i] = indexedTeacher{
			hit: store.TeacherHit{
				TID:          tidStr,
				Name:         dname,
				NamePinyin:   py.PrimaryFull,
				College:      t.College,
				Title:        t.Title,
				Score:        formatScore(t.Score),
				RatingCount:  t.RatingCount,
				CommentCount: t.CommentCount,
				RollCallRate: formatRollCall(t.RollCallRate),
				TopCourses:   topCourses,
				Source:       t.Source,
			},
			tid:           t.TID,
			tidStr:        tidStr,
			nameLower:     strings.ToLower(dname),
			nameKey:       nKey,
			nameRunes:     []rune(nKey),
			rawLower:      strings.ToLower(t.Name),
			pinyin:        py,
			college:       t.College,
			collegeIdx:    colIdx,
			metaLower:     strings.Join(metaParts, " "),
			scoreNum:      scoreNum,
			hasScore:      hasScore,
			ratingCount:   t.RatingCount,
			commentCount:  t.CommentCount,
			qualityBonus:  qBonus,
			courseIndices: courseIdxs,
		}
	}

	// Default order for empty-query browse: effective_rating_count DESC, effective_score DESC, tid ASC.
	sort.Slice(teachers, func(i, j int) bool {
		if teachers[i].ratingCount != teachers[j].ratingCount {
			return teachers[i].ratingCount > teachers[j].ratingCount
		}
		if teachers[i].hasScore != teachers[j].hasScore {
			return teachers[i].hasScore
		}
		if teachers[i].scoreNum != teachers[j].scoreNum {
			return teachers[i].scoreNum > teachers[j].scoreNum
		}
		return teachers[i].tid < teachers[j].tid
	})

	return &Snapshot{
		teachers: teachers,
		courses:  courses,
		colleges: colleges,
		builtAt:  time.Now(),
	}
}

func formatScore(v *float64) string {
	if v == nil || math.IsNaN(*v) {
		return "N/A"
	}
	return fmt.Sprintf("%.2f", *v)
}

func formatRollCall(v *float64) string {
	if v == nil || math.IsNaN(*v) {
		return "数据不足"
	}
	return fmt.Sprintf("%.1f%%", *v)
}

// --- Query Parsing ---

type parsedToken struct {
	raw        string
	lower      string
	key        string
	runes      []rune
	expKey     string // expanded course alias key (e.g. "高数2" -> "微积分2")
	expRunes   []rune
	hasHan     bool
	hasLatin   bool
	isLatin    bool
	hanPinyin  []string // pinyin variants of Chinese characters in token (for homophone matching)
	hanFuzzy   []string // fuzzy pinyin variants of Chinese characters in token
	latinFuzzy string   // fuzzy-normalized Latin token
}

func containsASCIIAlpha(s string) bool {
	for _, r := range s {
		if isASCIIAlpha(r) {
			return true
		}
	}
	return false
}

func parseTokens(q string) []parsedToken {
	fields := strings.Fields(strings.TrimSpace(q))
	if len(fields) == 0 {
		return nil
	}
	out := make([]parsedToken, 0, len(fields))
	for _, raw := range fields {
		lower := strings.ToLower(raw)
		key := SearchKey(raw)
		if key == "" {
			key = lower
		}
		expKey := expandCourseQueryKey(key)
		var expRunes []rune
		if expKey != "" {
			expRunes = []rune(expKey)
		}
		pt := parsedToken{
			raw:      raw,
			lower:    lower,
			key:      key,
			runes:    []rune(key),
			expKey:   expKey,
			expRunes: expRunes,
			hasHan:   containsHan(raw),
			hasLatin: containsASCIIAlpha(raw),
			isLatin:  isPureLatinOrDigit(key),
		}
		if pt.hasHan {
			py := BuildQueryPinyin(raw)
			pt.hanPinyin = py.FullVariants
			pt.hanFuzzy = py.FuzzyFullVariants
		}
		if pt.isLatin {
			pt.latinFuzzy = NormalizeFuzzyPinyin(key)
		}
		out = append(out, pt)
	}
	return out
}

// --- Scoring Functions ---

func scoreCollegeMatch(tok *parsedToken, lower, key string, py *PinyinInfo, aliases []string) float64 {
	if lower == "" {
		return 0
	}
	if lower == tok.lower || key == tok.key {
		return 660
	}
	for _, a := range aliases {
		if a == tok.lower || a == tok.key {
			return 640
		}
	}
	if strings.HasPrefix(lower, tok.lower) || strings.HasPrefix(key, tok.key) {
		return 560
	}
	if len(tok.runes) >= 2 && (strings.Contains(lower, tok.lower) || strings.Contains(key, tok.key)) {
		return 520
	}
	for _, a := range aliases {
		if len(tok.runes) >= 2 && strings.HasPrefix(a, tok.key) {
			return 500
		}
	}
	if tok.isLatin && len(tok.key) >= 2 {
		for _, ini := range py.InitialVariants {
			if ini == tok.key {
				return 510
			}
			if strings.HasPrefix(ini, tok.key) {
				return 470
			}
		}
		if chain := MatchSyllableChain(py.Syllables, tok.key); chain >= 2 {
			return 460 + float64(chain)*10
		}
	}
	return 0
}

func scoreCourseToken(c *indexedCourse, tok *parsedToken) float64 {
	if tok.key == "" {
		return 0
	}
	// 1. Exact canonical / code (new, old, or secondary) / searchKey
	if c.nameLower == tok.lower || c.searchKey == tok.key || (c.codeLower != "" && c.codeLower == tok.lower) {
		return 1000
	}
	for _, cd := range c.codesLower {
		if cd == tok.lower {
			return 995
		}
	}
	for _, rn := range c.rawNamesLower {
		if rn == tok.lower {
			return 990
		}
	}
	// 2. Exact ZJU alias (e.g. "毛概", "马原", "线代", "大物", "fds", "ads", "os")
	for _, a := range c.aliases {
		if a == tok.lower || a == tok.key {
			return 920
		}
	}
	// 2b. Compound course alias expansion (e.g. "高数2" -> "微积分2", "线代甲" -> "线性代数甲", "毛概h" -> "毛泽东思想h")
	if tok.expKey != "" {
		if c.searchKey == tok.expKey {
			return 940
		}
		if strings.HasPrefix(c.searchKey, tok.expKey) {
			return 860
		}
		if strings.Contains(c.searchKey, tok.expKey) {
			return 800
		}
		if sub := SubsequenceScore(c.searchRunes, tok.expRunes); sub > 0 {
			return 690 + sub*90
		}
	}
	// 3. Prefix on display name / searchKey / code (new or old)
	if strings.HasPrefix(c.nameLower, tok.lower) || strings.HasPrefix(c.searchKey, tok.key) {
		return 850
	}
	if c.codeLower != "" && strings.HasPrefix(c.codeLower, tok.lower) {
		return 840
	}
	for _, cd := range c.codesLower {
		if strings.HasPrefix(cd, tok.lower) {
			return 830
		}
	}
	// 4. Substring on display name / searchKey / raw names / English title
	if strings.Contains(c.nameLower, tok.lower) || strings.Contains(c.searchKey, tok.key) {
		return 780
	}
	for _, rn := range c.rawNamesLower {
		if strings.Contains(rn, tok.lower) {
			return 770
		}
	}
	if tok.isLatin && len(tok.lower) >= 3 && c.englishLower != "" && strings.Contains(c.englishLower, tok.lower) {
		return 750
	}
	// 5. Alias prefix / contains
	for _, a := range c.aliases {
		if len(tok.key) >= 2 && strings.HasPrefix(a, tok.key) {
			return 740
		}
		if len(tok.runes) >= 2 && strings.Contains(a, tok.key) {
			return 700
		}
	}
	// 6. Pinyin & initials match for Latin queries
	if tok.isLatin && len(tok.key) >= 2 {
		for _, ini := range c.pinyin.InitialVariants {
			if ini == tok.key {
				return 760
			}
			if strings.HasPrefix(ini, tok.key) {
				return 720
			}
		}
		for _, full := range c.pinyin.FullVariants {
			if full == tok.key {
				return 750
			}
			if strings.HasPrefix(full, tok.key) {
				return 710
			}
		}
		if chain := MatchSyllableChain(c.pinyin.Syllables, tok.key); chain > 0 {
			switch chain {
			case 3:
				return 740
			case 2:
				return 690
			default:
				return 610
			}
		}
		if len(tok.key) >= 3 {
			for _, ini := range c.pinyin.InitialVariants {
				if strings.Contains(ini, tok.key) {
					return 600
				}
			}
			for _, fz := range c.pinyin.FuzzyFullVariants {
				if strings.HasPrefix(fz, tok.latinFuzzy) {
					return 580
				}
			}
		}
	}
	// 7. Ordered subsequence (e.g. "微甲" -> "微积分甲1", "大物甲" -> "大学物理甲1", "微积分1" -> "微积分甲1")
	if len(tok.runes) >= 2 {
		if sub := SubsequenceScore(c.searchRunes, tok.runes); sub > 0 {
			return 580 + sub*110
		}
	}
	// 8. Homophone match for Chinese queries (e.g. "微绩分" -> "微积分")
	if tok.hasHan && len(tok.runes) >= 2 {
		for _, qpy := range tok.hanPinyin {
			if len(qpy) < 4 {
				continue
			}
			for _, cpy := range c.pinyin.FullVariants {
				if cpy == qpy {
					return 630
				}
				if strings.HasPrefix(cpy, qpy) {
					return 570
				}
			}
		}
		// 1-char CJK typo on 3+ char course query
		if len(tok.runes) >= 3 && len(c.searchRunes) >= 3 {
			if d := DamerauLevenshtein(c.searchRunes, tok.runes, 1); d <= 1 {
				return 540
			}
		}
	}
	// 9. Latin edit distance typo tolerance (e.g. "pyhton" -> "python" inside "Python程序设计")
	if tok.isLatin && len(tok.key) >= 4 {
		maxD := 1
		if len(tok.key) >= 7 {
			maxD = 2
		}
		if isPureLatinOrDigit(c.searchKey) {
			if d := DamerauLevenshteinASCII(c.searchKey, tok.key, maxD); d <= maxD {
				return 530 - float64(d)*40
			}
		}
		for _, syls := range c.pinyin.Syllables {
			for _, w := range syls {
				if len(w) >= 4 && isPureLatinOrDigit(w) {
					if d := DamerauLevenshteinASCII(w, tok.key, maxD); d <= maxD {
						return 540 - float64(d)*40
					}
				}
			}
		}
		for _, a := range c.aliases {
			if len(a) >= 4 && isPureLatinOrDigit(a) {
				if d := DamerauLevenshteinASCII(a, tok.key, 1); d <= 1 {
					return 520
				}
			}
		}
	}
	// 10. Official catalog taxonomy: cert types, general group/badge, program tags, category, college
	if len(tok.runes) >= 2 {
		// Expand popular ZJU short keywords for certification & taxonomy search
		taxQuery := tok.lower
		switch taxQuery {
		case "双创":
			taxQuery = "创新创业"
		case "心育":
			taxQuery = "心理健康"
		}
		for _, ct := range c.certTypesLower {
			if strings.Contains(ct, taxQuery) {
				return 520
			}
		}
		if c.generalGroupLower != "" && strings.Contains(c.generalGroupLower, taxQuery) {
			return 500
		}
		if c.generalBadgeLower != "" && strings.Contains(c.generalBadgeLower, taxQuery) {
			return 490
		}
		for _, pt := range c.programTagsLower {
			if strings.Contains(pt, taxQuery) {
				return 480
			}
		}
		if c.categoryLower != "" && strings.Contains(c.categoryLower, taxQuery) {
			return 450
		}
		if c.collegeLower != "" && strings.Contains(c.collegeLower, tok.lower) {
			return 420
		}
	}
	return 0
}

func scoreTeacherToken(t *indexedTeacher, tok *parsedToken, collegeScores []float64, courseScores []float64) float64 {
	if tok.key == "" {
		return 0
	}
	// 1. Exact TID or Name match
	if t.tidStr == tok.raw || t.nameLower == tok.lower || t.rawLower == tok.lower || t.nameKey == tok.key {
		return 1000
	}
	// 2. Name prefix
	if strings.HasPrefix(t.nameLower, tok.lower) || strings.HasPrefix(t.nameKey, tok.key) {
		return 880
	}
	// 3. Exact pinyin / initials / English word
	if tok.isLatin {
		for _, full := range t.pinyin.FullVariants {
			if full == tok.key {
				return 840
			}
		}
		for _, ini := range t.pinyin.InitialVariants {
			if ini == tok.key {
				return 820
			}
		}
		for _, syls := range t.pinyin.Syllables {
			for _, s := range syls {
				if len(s) >= 2 && s == tok.key {
					return 800
				}
			}
		}
	}
	// 4. Name substring (e.g. "建海" -> "陈建海", "circelli" -> "Mario Circelli").
	// For short Latin tokens (<= 3 chars like "os" or "ads"), require word-prefix boundary
	// rather than matching mid-word inside unrelated English names (e.g. "Toshio", "Christakos").
	if !tok.isLatin || len(tok.key) >= 4 {
		if strings.Contains(t.nameLower, tok.lower) || strings.Contains(t.nameKey, tok.key) {
			return 770
		}
	} else {
		for _, syls := range t.pinyin.Syllables {
			for _, s := range syls {
				if strings.HasPrefix(s, tok.key) {
					return 760
				}
			}
		}
	}
	// 5. Pinyin prefix & syllable-chain matching ("chenjh", "chjh", "chenj", "cj", "jh")
	if tok.isLatin {
		for _, full := range t.pinyin.FullVariants {
			if strings.HasPrefix(full, tok.key) {
				return 750
			}
		}
		for _, ini := range t.pinyin.InitialVariants {
			if strings.HasPrefix(ini, tok.key) {
				return 730
			}
		}
		if chain := MatchSyllableChain(t.pinyin.Syllables, tok.key); chain > 0 {
			switch chain {
			case 3:
				return 760
			case 2:
				return 710
			default:
				return 620
			}
		}
		// Fuzzy pinyin (zh/z, ch/c, sh/s, ing/in, eng/en, ang/an, l/n)
		if len(tok.latinFuzzy) >= 3 {
			for _, fz := range t.pinyin.FuzzyFullVariants {
				if fz == tok.latinFuzzy {
					return 660
				}
				if strings.HasPrefix(fz, tok.latinFuzzy) {
					return 580
				}
			}
		}
		// Latin typo tolerance (Damerau-Levenshtein) on full pinyin or English name
		if len(tok.key) >= 4 {
			maxD := 1
			if len(tok.key) >= 7 {
				maxD = 2
			}
			for _, full := range t.pinyin.FullVariants {
				if d := DamerauLevenshteinASCII(full, tok.key, maxD); d <= maxD {
					return 570 - float64(d)*45
				}
			}
		}
	}
	// 6. Chinese homophone & mixed Hanzi+pinyin matching (e.g. "翁凯" -> "翁恺", "陈jh" -> "陈建海", "陈jianhai" -> "陈建海")
	if tok.hasHan && len(tok.runes) >= 2 {
		for _, qpy := range tok.hanPinyin {
			if qpy == "" {
				continue
			}
			for _, tpy := range t.pinyin.FullVariants {
				if tpy == qpy {
					if tok.hasLatin {
						return 810
					}
					return 670
				}
			}
			if tok.hasLatin {
				if chain := MatchSyllableChain(t.pinyin.Syllables, qpy); chain >= 2 {
					return 680 + float64(chain)*20
				}
			}
		}
		// Fuzzy homophone (e.g. "沈宏" / "沉红" / "温凯")
		for _, qfz := range tok.hanFuzzy {
			if len(qfz) < 4 {
				continue
			}
			for _, tfz := range t.pinyin.FuzzyFullVariants {
				if tfz == qfz {
					return 610
				}
			}
		}
		// Compact subsequence on name (e.g. "陈海" -> "陈建海")
		if sub := SubsequenceScore(t.nameRunes, tok.runes); sub > 0 {
			return 620 + sub*40
		}
		// 1-char CJK typo on 3+ char name (e.g. "陈建梅" -> "陈建海")
		if len(tok.runes) >= 3 && len(t.nameRunes) >= 3 {
			if d := DamerauLevenshtein(t.nameRunes, tok.runes, 1); d <= 1 {
				return 540
			}
		}
	}
	// 7. College (O(1) lookup from pre-scored colleges slice!)
	if t.collegeIdx >= 0 && len(collegeScores) > t.collegeIdx {
		if colScore := collegeScores[t.collegeIdx]; colScore > 0 {
			return colScore
		}
	}
	// 8. Courses taught by this teacher (using pre-scored courseScores slice!)
	if len(courseScores) > 0 && len(t.courseIndices) > 0 {
		bestC := 0.0
		for _, cIdx := range t.courseIndices {
			if s := courseScores[cIdx]; s > bestC {
				bestC = s
			}
		}
		if bestC >= 580 {
			// Map course score [580..1000] into [430..630] so exact course/alias matches
			// ("c语言", "ads", "微积分", "毛概") rank cleanly above loose fuzzy noise while
			// still staying below direct teacher name matches.
			return 430 + (bestC-580)*(200.0/420.0)
		}
	}
	// 9. Rich profile metadata (title / department / research areas)
	if t.metaLower != "" && len(tok.runes) >= 2 && strings.Contains(t.metaLower, tok.lower) {
		return 360
	}
	return 0
}

// --- Public Search API ---

// TeacherSearchResult holds paginated teacher search results with total hit count.
type TeacherSearchResult struct {
	Teachers []store.TeacherHit
	Total    int
	HasMore  bool
}

// SearchTeachers performs high-recall, sub-millisecond teacher search with full filter & sort support.
func (e *Engine) SearchTeachers(f store.SearchFilter) (TeacherSearchResult, bool) {
	if e == nil {
		return TeacherSearchResult{}, false
	}
	snap := e.snap.Load()
	if snap == nil {
		return TeacherSearchResult{}, false
	}
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 30
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	q := strings.TrimSpace(f.Query)
	if q == "" {
		return searchTeachersBrowse(snap, f), true
	}

	res := searchTeachersWithQuery(snap, f, q)
	// If no matches and query ends with a polite title ("翁恺老师" -> "翁恺"), retry stripped stem.
	if res.Total == 0 {
		if stem := StripHonorific(q); stem != "" {
			res = searchTeachersWithQuery(snap, f, stem)
		}
	}
	// Also support concatenated Latin without spaces if user typed "chen jian hai" -> "chenjianhai"
	if res.Total == 0 && strings.Contains(q, " ") {
		joined := strings.ReplaceAll(q, " ", "")
		if isPureLatinOrDigit(joined) {
			res = searchTeachersWithQuery(snap, f, joined)
		}
	}
	return res, true
}

func searchTeachersBrowse(snap *Snapshot, f store.SearchFilter) TeacherSearchResult {
	// Snapshot.teachers is already pre-sorted by default ratingCount DESC, score DESC, tid ASC.
	matched := make([]*indexedTeacher, 0, min(len(snap.teachers), 256))
	for i := range snap.teachers {
		t := &snap.teachers[i]
		if f.College != "" && t.college != f.College {
			continue
		}
		if f.MinScore > 0 && (!t.hasScore || t.scoreNum < f.MinScore) {
			continue
		}
		matched = append(matched, t)
	}

	switch f.Sort {
	case "score_desc":
		sort.Slice(matched, func(i, j int) bool {
			if matched[i].hasScore != matched[j].hasScore {
				return matched[i].hasScore
			}
			if matched[i].scoreNum != matched[j].scoreNum {
				return matched[i].scoreNum > matched[j].scoreNum
			}
			return matched[i].ratingCount > matched[j].ratingCount
		})
	case "score_asc":
		sort.Slice(matched, func(i, j int) bool {
			if matched[i].hasScore != matched[j].hasScore {
				return matched[i].hasScore
			}
			if matched[i].scoreNum != matched[j].scoreNum {
				return matched[i].scoreNum < matched[j].scoreNum
			}
			return matched[i].ratingCount > matched[j].ratingCount
		})
	case "comments_desc":
		sort.Slice(matched, func(i, j int) bool {
			if matched[i].commentCount != matched[j].commentCount {
				return matched[i].commentCount > matched[j].commentCount
			}
			return matched[i].ratingCount > matched[j].ratingCount
		})
	case "ratings_desc":
		// Already sorted by ratingCount DESC, score DESC, tid ASC
	}

	return paginateTeachers(matched, f.Limit, f.Offset)
}

func searchTeachersWithQuery(snap *Snapshot, f store.SearchFilter, q string) TeacherSearchResult {
	tokens := parseTokens(q)
	if len(tokens) == 0 {
		return searchTeachersBrowse(snap, f)
	}

	// Pre-score colleges (only ~60 items) and courses (~5k items) once per token so each
	// of the ~10k teachers checks college & course cross-recall in O(1)!
	tokenCollegeScores := make([][]float64, len(tokens))
	tokenCourseScores := make([][]float64, len(tokens))
	for ti := range tokens {
		tok := &tokens[ti]
		cScores := make([]float64, len(snap.colleges))
		anyCol := false
		for ci := range snap.colleges {
			col := &snap.colleges[ci]
			if s := scoreCollegeMatch(tok, col.lower, col.key, &col.pinyin, col.aliases); s > 0 {
				cScores[ci] = s
				anyCol = true
			}
		}
		if anyCol {
			tokenCollegeScores[ti] = cScores
		}

		if len(tok.runes) < 2 {
			continue
		}
		scores := make([]float64, len(snap.courses))
		anyHit := false
		for ci := range snap.courses {
			if s := scoreCourseToken(&snap.courses[ci], tok); s >= 580 {
				scores[ci] = s
				anyHit = true
			}
		}
		if anyHit {
			tokenCourseScores[ti] = scores
		}
	}

	// Also prepare joined Latin form when user typed spaced pinyin like "chen jian hai"
	var joinedTok *parsedToken
	if len(tokens) > 1 {
		allLatin := true
		var jb strings.Builder
		for _, tk := range tokens {
			if !tk.isLatin {
				allLatin = false
				break
			}
			jb.WriteString(tk.key)
		}
		if allLatin {
			jt := parseTokens(jb.String())
			if len(jt) == 1 {
				joinedTok = &jt[0]
			}
		}
	}

	type scoredTeacher struct {
		t     *indexedTeacher
		score float64
	}
	hits := make([]scoredTeacher, 0, 64)

	for i := range snap.teachers {
		t := &snap.teachers[i]
		if f.College != "" && t.college != f.College {
			continue
		}
		if f.MinScore > 0 && (!t.hasScore || t.scoreNum < f.MinScore) {
			continue
		}

		// Evaluate multi-token AND match
		totalRel := 0.0
		allMatched := true
		for ti := range tokens {
			s := scoreTeacherToken(t, &tokens[ti], tokenCollegeScores[ti], tokenCourseScores[ti])
			if s <= 0 {
				allMatched = false
				break
			}
			totalRel += s
		}

		var finalRel float64
		if allMatched {
			finalRel = totalRel / float64(len(tokens))
			// Multi-token bonus when every token hits cleanly (e.g. "张丰 计算机")
			if len(tokens) > 1 {
				finalRel += 40
			}
		} else if joinedTok != nil {
			// Spaced pinyin fallback: "chen jian hai" -> "chenjianhai", "chen jh" -> "chenjh"
			if s := scoreTeacherToken(t, joinedTok, nil, nil); s > 0 {
				finalRel = s
			}
		}
		if finalRel <= 0 {
			continue
		}

		hits = append(hits, scoredTeacher{
			t:     t,
			score: finalRel + t.qualityBonus,
		})
	}

	switch f.Sort {
	case "score_desc":
		sort.Slice(hits, func(i, j int) bool {
			if hits[i].t.hasScore != hits[j].t.hasScore {
				return hits[i].t.hasScore
			}
			if hits[i].t.scoreNum != hits[j].t.scoreNum {
				return hits[i].t.scoreNum > hits[j].t.scoreNum
			}
			return hits[i].score > hits[j].score
		})
	case "score_asc":
		sort.Slice(hits, func(i, j int) bool {
			if hits[i].t.hasScore != hits[j].t.hasScore {
				return hits[i].t.hasScore
			}
			if hits[i].t.scoreNum != hits[j].t.scoreNum {
				return hits[i].t.scoreNum < hits[j].t.scoreNum
			}
			return hits[i].score > hits[j].score
		})
	case "comments_desc":
		sort.Slice(hits, func(i, j int) bool {
			if hits[i].t.commentCount != hits[j].t.commentCount {
				return hits[i].t.commentCount > hits[j].t.commentCount
			}
			return hits[i].score > hits[j].score
		})
	case "ratings_desc":
		sort.Slice(hits, func(i, j int) bool {
			if hits[i].t.ratingCount != hits[j].t.ratingCount {
				return hits[i].t.ratingCount > hits[j].t.ratingCount
			}
			return hits[i].score > hits[j].score
		})
	default:
		sort.Slice(hits, func(i, j int) bool {
			if hits[i].score != hits[j].score {
				return hits[i].score > hits[j].score
			}
			if hits[i].t.ratingCount != hits[j].t.ratingCount {
				return hits[i].t.ratingCount > hits[j].t.ratingCount
			}
			return hits[i].t.tid < hits[j].t.tid
		})
	}

	ordered := make([]*indexedTeacher, len(hits))
	for i := range hits {
		ordered[i] = hits[i].t
	}
	return paginateTeachers(ordered, f.Limit, f.Offset)
}

func paginateTeachers(list []*indexedTeacher, limit, offset int) TeacherSearchResult {
	total := len(list)
	if offset >= total {
		return TeacherSearchResult{Teachers: []store.TeacherHit{}, Total: total, HasMore: false}
	}
	end := offset + limit
	if end > total {
		end = total
	}
	out := make([]store.TeacherHit, end-offset)
	for i := offset; i < end; i++ {
		out[i-offset] = list[i].hit
	}
	return TeacherSearchResult{
		Teachers: out,
		Total:    total,
		HasMore:  end < total,
	}
}

// CourseSearchResult holds paginated course search / filter results.
type CourseSearchResult struct {
	Courses []store.CourseHit
	Total   int
	HasMore bool
}

func courseMatchesFilter(c *indexedCourse, f store.CourseSearchFilter) bool {
	if f.HasGPA && c.gpaTeacherCount <= 0 {
		return false
	}
	if f.College != "" && c.hit.College != f.College {
		return false
	}
	if f.Category != "" && c.hit.Category != f.Category {
		return false
	}
	if f.GeneralGroup != "" && !strings.Contains(c.hit.GeneralGroup, f.GeneralGroup) {
		return false
	}
	if f.GeneralBadge != "" && !strings.Contains(c.hit.GeneralBadge, f.GeneralBadge) {
		return false
	}
	if f.Cert != "" {
		want := f.Cert
		switch want {
		case "双创":
			want = "创新创业"
		case "心育":
			want = "心理健康"
		}
		matched := false
		for _, ct := range c.hit.CertTypes {
			if strings.Contains(ct, want) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if f.Tag != "" {
		matched := false
		for _, pt := range c.hit.ProgramTags {
			if pt == f.Tag {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func paginateCourses(list []store.CourseHit, limit, offset int) CourseSearchResult {
	total := len(list)
	if offset >= total {
		return CourseSearchResult{Courses: []store.CourseHit{}, Total: total, HasMore: false}
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return CourseSearchResult{
		Courses: list[offset:end],
		Total:   total,
		HasMore: end < total,
	}
}

// SearchCoursesFiltered performs high-recall, sub-millisecond canonical course search with catalog filters.
func (e *Engine) SearchCoursesFiltered(f store.CourseSearchFilter) (CourseSearchResult, bool) {
	if e == nil {
		return CourseSearchResult{}, false
	}
	snap := e.snap.Load()
	if snap == nil {
		return CourseSearchResult{}, false
	}
	if f.Limit <= 0 || f.Limit > 60 {
		f.Limit = 20
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	q := strings.TrimSpace(f.Query)
	hasFilter := f.College != "" || f.Category != "" || f.GeneralGroup != "" || f.GeneralBadge != "" || f.Cert != "" || f.Tag != "" || f.HasGPA

	if q == "" {
		matched := make([]store.CourseHit, 0, min(len(snap.courses), 128))
		for i := range snap.courses {
			c := &snap.courses[i]
			if !hasFilter {
				if c.gpaTeacherCount <= 0 || c.excludeFromHot {
					continue
				}
			} else if !courseMatchesFilter(c, f) {
				continue
			}
			matched = append(matched, c.hit)
		}
		return paginateCourses(matched, f.Limit, f.Offset), true
	}

	tokens := parseTokens(q)
	if len(tokens) == 0 {
		return CourseSearchResult{Courses: []store.CourseHit{}}, true
	}

	// Also build whole-query token so "微积分 甲 1" matches "微积分甲1" exact/prefix cleanly!
	var wholeTok *parsedToken
	if len(tokens) > 1 {
		wt := parseTokens(strings.ReplaceAll(q, " ", ""))
		if len(wt) == 1 {
			wholeTok = &wt[0]
		}
	}

	type scoredCourse struct {
		c     *indexedCourse
		score float64
	}
	hits := make([]scoredCourse, 0, 64)

	for i := range snap.courses {
		c := &snap.courses[i]
		if hasFilter && !courseMatchesFilter(c, f) {
			continue
		}
		totalRel := 0.0
		allMatched := true
		for ti := range tokens {
			s := scoreCourseToken(c, &tokens[ti])
			if s <= 0 {
				allMatched = false
				break
			}
			totalRel += s
		}
		var rel float64
		if allMatched {
			rel = totalRel / float64(len(tokens))
			if len(tokens) > 1 {
				rel += 30
			}
		}
		if wholeTok != nil {
			if ws := scoreCourseToken(c, wholeTok); ws > rel {
				rel = ws
			}
		}
		if rel <= 0 {
			continue
		}
		hits = append(hits, scoredCourse{
			c:     c,
			score: rel + c.qualityBonus,
		})
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		if hits[i].c.hit.TeacherCount != hits[j].c.hit.TeacherCount {
			return hits[i].c.hit.TeacherCount > hits[j].c.hit.TeacherCount
		}
		return hits[i].c.hit.Name < hits[j].c.hit.Name
	})

	all := make([]store.CourseHit, len(hits))
	for i := range hits {
		all[i] = hits[i].c.hit
	}
	return paginateCourses(all, f.Limit, f.Offset), true
}

// SearchCourses performs high-recall, sub-millisecond canonical course search.
func (e *Engine) SearchCourses(q string, limit int) ([]store.CourseHit, bool) {
	res, ok := e.SearchCoursesFiltered(store.CourseSearchFilter{Query: q, Limit: limit})
	if !ok {
		return nil, false
	}
	return res.Courses, true
}

// SearchColleges matches colleges by full name, ZJU nickname ("计院", "信电", "生仪"), or pinyin/initials.
func (e *Engine) SearchColleges(q string, limit int) ([]string, bool) {
	if e == nil {
		return nil, false
	}
	snap := e.snap.Load()
	if snap == nil {
		return nil, false
	}
	if limit <= 0 || limit > 20 {
		limit = 5
	}
	q = strings.TrimSpace(q)
	if q == "" {
		return []string{}, true
	}
	tokens := parseTokens(q)
	if len(tokens) == 0 {
		return []string{}, true
	}

	type scoredCol struct {
		c     *indexedCollege
		score float64
	}
	hits := make([]scoredCol, 0, 12)
	for i := range snap.colleges {
		col := &snap.colleges[i]
		total := 0.0
		ok := true
		for ti := range tokens {
			s := scoreCollegeMatch(&tokens[ti], col.lower, col.key, &col.pinyin, col.aliases)
			if s <= 0 {
				ok = false
				break
			}
			total += s
		}
		if !ok {
			continue
		}
		hits = append(hits, scoredCol{
			c:     col,
			score: total/float64(len(tokens)) + math.Log1p(float64(col.stat.TeacherCount))*4,
		})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].c.stat.TeacherCount > hits[j].c.stat.TeacherCount
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]string, len(hits))
	for i := range hits {
		out[i] = hits[i].c.stat.Name
	}
	return out, true
}

// Suggest computes teachers, courses, and colleges in a single unified pass over the snapshot,
// sharing college & course scoring work for sub-millisecond interactive autocomplete.
func (e *Engine) Suggest(f store.SearchFilter, courseLimit, collegeLimit int) (store.SuggestResult, bool) {
	if e == nil {
		return store.SuggestResult{}, false
	}
	snap := e.snap.Load()
	if snap == nil {
		return store.SuggestResult{}, false
	}
	if f.Limit <= 0 || f.Limit > 50 {
		f.Limit = 12
	}
	if courseLimit <= 0 || courseLimit > 50 {
		courseLimit = 8
	}
	if collegeLimit <= 0 || collegeLimit > 20 {
		collegeLimit = 5
	}

	teachers, _ := e.SearchTeachers(f)
	courses, _ := e.SearchCourses(f.Query, courseLimit)
	colleges, _ := e.SearchColleges(f.Query, collegeLimit)

	res := store.SuggestResult{
		Teachers: teachers.Teachers,
		Courses:  courses,
		Colleges: colleges,
	}
	res.Normalize()
	return res, true
}

// Colleges returns the full sorted college directory from the snapshot.
func (e *Engine) Colleges() ([]store.CollegeStat, bool) {
	if e == nil {
		return nil, false
	}
	snap := e.snap.Load()
	if snap == nil {
		return nil, false
	}
	out := make([]store.CollegeStat, len(snap.colleges))
	for i := range snap.colleges {
		out[i] = snap.colleges[i].stat
	}
	return out, true
}
