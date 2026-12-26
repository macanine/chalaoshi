package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"chalaoshi-backend/internal/normalize"
	"chalaoshi-backend/internal/security"
	"chalaoshi-backend/internal/store"
	"chalaoshi-backend/migrations"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type rawSection struct {
	Xn     string `json:"xn"`
	Xq     string `json:"xq"`
	Xxq    string `json:"xxq"`
	Xkkh   string `json:"xkkh"`
	Kcdm   string `json:"kcdm"`
	Kcmc   string `json:"kcmc"`
	Jsxm   string `json:"jsxm"`
	Kkxy   string `json:"kkxy"`
	Xf     string `json:"xf"`
	Zxs    string `json:"zxs"`
	Zxss   string `json:"zxss"`
	Kclb   string `json:"kclb"`
	Kcxz   string `json:"kcxz"`
	Kcgs   string `json:"kcgs"`
	Zymc   string `json:"zymc"`
	Sksj   string `json:"sksj"`
	Skdd   string `json:"skdd"`
	Kssj   string `json:"kssj"`
	Qzkssj string `json:"qzkssj"`
	Xkrs   string `json:"xkrs"`
	Jxjhh  string `json:"jxjhh"`
}

type rawRepoCourse struct {
	Kctx       string `json:"kctx"`
	Kcdm       string `json:"kcdm"`
	Dykcdm     string `json:"dykcdm"`
	Kczwmc     string `json:"kczwmc"`
	Kcywmc     string `json:"kcywmc"`
	Tkbj       string `json:"tkbj"`
	Tkbjmc     string `json:"tkbjmc"`
	Xf         string `json:"xf"`
	Zxs        string `json:"zxs"`
	Zxss       string `json:"zxss"`
	Llxs       string `json:"llxs"`
	Syxs       string `json:"syxs"`
	Tlxs       string `json:"tlxs"`
	Sjxs       string `json:"sjxs"`
	Kclb       string `json:"kclb"`
	Kclx       string `json:"kclx"`
	Kkbmmc     string `json:"kkbmmc"`
	Yxyq       string `json:"yxyq"`
	Kcgs       string `json:"kcgs"`
	Kcbs       string `json:"kcbs"`
	Rdlb       string `json:"rdlb"`
	Bdsqmtbzmc string `json:"bdsqmtbzmc"`
	Sfkbkmc    string `json:"sfkbkmc"`
	Jyxdnj     string `json:"jyxdnj"`
	Sfrykcmc   string `json:"sfrykcmc"`
	Sfzykcmc   string `json:"sfzykcmc"`
	Sftyfxmc   string `json:"sftyfxmc"`
	Nkkxxq     string `json:"nkkxxq"`
	Jcmc1      string `json:"jcmc1"`
	Jcbc1      string `json:"jcbc1"`
	Jcmc2      string `json:"jcmc2"`
	Jcbc2      string `json:"jcbc2"`
	Zbjy       string `json:"zbjy"`
	Wjc        string `json:"wjc"`
	Kcfzr      string `json:"kcfzr"`
	Kcfzrxm    string `json:"kcfzrxm"`
	Kcfzrzc    string `json:"kcfzrzc"`
	Kcfzrbm    string `json:"kcfzrbm"`
	Kcfzremldz string `json:"kcfzremldz"`
}

type dedupSection struct {
	Xkkh         string
	Term         string // e.g. "2026-2027-2"
	TermLabel    string // e.g. "2026-2027 春夏"
	SubTerm      string // e.g. "春夏", "春", "秋"
	CourseCode   string
	CourseName   string
	DisplayName  string
	CanonicalKey string
	CourseID     int64
	TeacherNames []string
	TeacherTIDs  []int64
	College      string
	Credits      *float64
	WeeklyHours  string
	TotalHours   string
	Schedule     string
	Location     string
	Campus       string
	ExamTime     string
	MidtermTime  string
	Enrolled     int
	Category     string
	GeneralGroup string
	Majors       []string
}

type courseMetaAgg struct {
	CanonicalKey     string
	DisplayName      string
	Code             string
	OldCode          string
	AllCodes         []string
	College          string
	Credits          *float64
	WeeklyHours      string
	TotalHours       string
	Category         string
	GeneralGroup     string
	GeneralBadge     string
	CertTypes        []string
	ProgramTags      []string
	EnglishName      string
	CourseType       string
	Prerequisites    string
	AllowExempt      string
	AllowMakeup      string
	RecommendedGrade string
	Textbooks        string
	Status           string
	HasActiveRepo    bool
	HasStoppedRepo   bool
	TermsMap         map[string]string // termCode -> termLabel
	LatestTermCode   string
	LatestTermLabel  string
	FirstTermCode    string
	FirstTermLabel   string
	RepoScore        int // higher = richer/newer repo record already selected
}

type dbTeacher struct {
	TID         int64
	Name        string
	DisplayName string
	MatchKey    string
	College     string
	Title       string
	Email       string
	Source      string
	RatingCount int
}

type teacherCandidate struct {
	Name          string
	DisplayName   string
	MatchKey      string
	RecentCollege map[string]int // 2022-2027
	AllCollege    map[string]int
	Title         string
	Email         string
}

var (
	campusRe  = regexp.MustCompile(`(紫金港|玉泉|西溪|华家池|之江|舟山|海宁)`)
	digitsRe  = regexp.MustCompile(`^[\d\s\-_]+$`)
	emailRe   = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)
	teacherSp = regexp.MustCompile(`[/,，、;；]+`)
)

func cleanDash(s string) string {
	s = normalize.NormalizeSpaces(s)
	if s == "" || s == "-" || s == "—" || s == "无" || s == "无。" || s == "暂无" || s == "无预修要求" {
		return ""
	}
	return s
}

func cleanWeeklyHours(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" {
		return ""
	}
	if strings.HasSuffix(s, ".") {
		s += "0"
	}
	if strings.HasPrefix(s, "+") {
		num := strings.TrimSpace(strings.TrimPrefix(s, "+"))
		if num != "" {
			return "集中" + num + "周"
		}
	}
	return s
}

func cleanGeneralGroup(raw string) string {
	s := cleanDash(raw)
	if s == "" {
		return ""
	}
	return strings.ReplaceAll(s, `\`, "/")
}

func cleanTitle(raw string) string {
	s := cleanDash(raw)
	if s == "" {
		return ""
	}
	s = strings.TrimSuffix(s, "（高校）")
	s = strings.TrimSuffix(s, "(高校)")
	return strings.TrimSpace(s)
}

func cleanEmail(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if emailRe.MatchString(s) {
		return s
	}
	return ""
}

func cleanGrade(raw string) string {
	s := strings.TrimSpace(raw)
	switch s {
	case "1":
		return "大一"
	case "2":
		return "大二"
	case "3":
		return "大三"
	case "4":
		return "大四"
	case "5":
		return "大五"
	default:
		return ""
	}
}

func formatTextbooks(m1, b1, m2, b2 string) string {
	fmtOne := func(name, ed string) string {
		name = cleanDash(name)
		if name == "" {
			return ""
		}
		ed = cleanDash(ed)
		if ed != "" && ed != "0" {
			if !strings.Contains(ed, "版") {
				ed = "第" + ed + "版"
			}
			return fmt.Sprintf("《%s》（%s）", name, ed)
		}
		return fmt.Sprintf("《%s》", name)
	}
	var out []string
	if t1 := fmtOne(m1, b1); t1 != "" {
		out = append(out, t1)
	}
	if t2 := fmtOne(m2, b2); t2 != "" && !slices.Contains(out, t2) {
		out = append(out, t2)
	}
	return strings.Join(out, "；")
}

func cleanCertTypes(raw string) []string {
	s := cleanDash(raw)
	if s == "" {
		return nil
	}
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '，' || r == '、' || r == ';' || r == '；'
	})
	var out []string
	for _, p := range parts {
		p = normalize.NormalizeSpaces(p)
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

func formatTerm(xn, xq string) (code, label string) {
	xn = strings.TrimSpace(xn)
	xq = strings.TrimSpace(xq)
	if xn == "" {
		return "", ""
	}
	season := ""
	switch xq {
	case "1":
		season = "秋冬"
	case "2":
		season = "春夏"
	}
	if xq != "" {
		code = xn + "-" + xq
	} else {
		code = xn
	}
	if season != "" {
		label = xn + " " + season
	} else {
		label = xn
	}
	return code, label
}

func isValidTeacherName(name string) bool {
	name = normalize.NormalizeSpaces(name)
	if name == "" {
		return false
	}
	runes := []rune(name)
	if len(runes) < 2 || len(runes) > 48 {
		return false
	}
	if digitsRe.MatchString(name) {
		return false
	}
	for _, bad := range []string{"助教", "待定", "未定", "暂无", "外教", "全体教师", "课题组", "教学团队", "测试"} {
		if strings.Contains(name, bad) {
			return false
		}
	}
	return true
}

func splitTeachers(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := teacherSp.Split(raw, -1)
	var out []string
	for _, p := range parts {
		p = normalize.TeacherDisplayName(p)
		if isValidTeacherName(p) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

func extractCampus(loc string) string {
	if m := campusRe.FindString(loc); m != "" {
		return m
	}
	return ""
}

func appendUnique(dst []string, items ...string) []string {
	for _, it := range items {
		it = strings.TrimSpace(it)
		if it != "" && !slices.Contains(dst, it) {
			dst = append(dst, it)
		}
	}
	return dst
}

// collegeFamily normalizes historical ZJU college renames so homonym matching works accurately.
func collegeFamily(c string) string {
	c = normalize.CollegeDisplayName(c)
	switch {
	case strings.Contains(c, "物理"):
		return "物理"
	case strings.Contains(c, "数学"):
		return "数学"
	case strings.Contains(c, "化学系") || c == "化学":
		return "化学"
	case strings.Contains(c, "外语") || strings.Contains(c, "外国语"):
		return "外语"
	case strings.Contains(c, "文学院") || strings.Contains(c, "历史") || strings.Contains(c, "哲学") || strings.Contains(c, "人文"):
		return "人文"
	case strings.Contains(c, "体育") || strings.Contains(c, "教育学院"):
		return "体教"
	case strings.Contains(c, "计算机") || strings.Contains(c, "软件学院"):
		return "计软"
	case strings.Contains(c, "医学") || strings.Contains(c, "脑科学") || strings.Contains(c, "口腔") || strings.Contains(c, "公共卫生"):
		return "医学"
	case strings.Contains(c, "地科") || strings.Contains(c, "地球科学"):
		return "地科"
	case strings.Contains(c, "心理"):
		return "心理"
	case strings.Contains(c, "生命科学"):
		return "生科"
	default:
		return c
	}
}

func pickBestCollege(recent, all map[string]int) string {
	pick := func(m map[string]int) string {
		best := ""
		bestCnt := 0
		for k, v := range m {
			if k == "" {
				continue
			}
			if v > bestCnt || (v == bestCnt && k < best) {
				best = k
				bestCnt = v
			}
		}
		return best
	}
	if c := pick(recent); c != "" {
		return c
	}
	return pick(all)
}

func main() {
	var (
		sectionsPath string
		repoPath     string
		dsn          string
		dryRun       bool
	)
	flag.StringVar(&sectionsPath, "sections", "", "Path to zju_all_sections.ndjson (required)")
	flag.StringVar(&repoPath, "repo", "", "Path to zju_course_repo.ndjson (optional)")
	flag.StringVar(&dsn, "dsn", "", "PostgreSQL DSN (defaults to DATABASE_URL)")
	flag.BoolVar(&dryRun, "dry-run", false, "Parse & analyze without writing to PostgreSQL")
	flag.Parse()

	if sectionsPath == "" {
		log.Fatal("missing -sections flag")
	}
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	if dsn == "" {
		dsn = "postgres://localhost/chalaoshi?sslmode=disable"
	}

	start := time.Now()

	// 1. Stream & deduplicate all teaching sections from zju_all_sections.ndjson
	secByXKKH := make(map[string]*dedupSection, 160000)
	courseAggs := make(map[string]*courseMetaAgg, 12000)
	teacherCands := make(map[string]*teacherCandidate, 12000)

	getOrCreateCourseAgg := func(rawName string) *courseMetaAgg {
		dName := normalize.CourseDisplayName(rawName)
		cKey := normalize.CourseCanonicalKey(rawName)
		if cKey == "" {
			return nil
		}
		agg := courseAggs[cKey]
		if agg == nil {
			agg = &courseMetaAgg{
				CanonicalKey: cKey,
				DisplayName:  dName,
				TermsMap:     make(map[string]string),
			}
			courseAggs[cKey] = agg
		}
		return agg
	}

	getOrCreateTeacherCand := func(displayName string) *teacherCandidate {
		mk := normalize.TeacherMatchKey(displayName)
		if mk == "" {
			return nil
		}
		tc := teacherCands[mk]
		if tc == nil {
			tc = &teacherCandidate{
				Name:          displayName,
				DisplayName:   displayName,
				MatchKey:      mk,
				RecentCollege: make(map[string]int),
				AllCollege:    make(map[string]int),
			}
			teacherCands[mk] = tc
		}
		return tc
	}

	secFile, err := os.Open(sectionsPath)
	if err != nil {
		log.Fatalf("open sections: %v", err)
	}
	scanner := bufio.NewScanner(secFile)
	scanner.Buffer(make([]byte, 1024*1024), 8*1024*1024)
	rawSecCount := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var r rawSection
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			continue
		}
		rawSecCount++
		xkkh := strings.TrimSpace(r.Xkkh)
		kcmc := normalize.NormalizeSpaces(r.Kcmc)
		if xkkh == "" || kcmc == "" {
			continue
		}
		termCode, termLabel := formatTerm(r.Xn, r.Xq)
		if termCode == "" {
			continue
		}
		dName := normalize.CourseDisplayName(kcmc)
		cKey := normalize.CourseCanonicalKey(kcmc)
		if cKey == "" {
			continue
		}
		code := strings.ToUpper(strings.TrimSpace(r.Kcdm))
		college := normalize.CollegeDisplayName(r.Kkxy)
		teachers := splitTeachers(r.Jsxm)
		enrolled, _ := strconv.Atoi(strings.TrimSpace(r.Xkrs))
		var credits *float64
		if s := strings.TrimSpace(r.Xf); s != "" {
			if v, err := strconv.ParseFloat(s, 64); err == nil {
				credits = &v
			}
		}
		wh := cleanWeeklyHours(r.Zxs)
		th := cleanDash(r.Zxss)
		sksj := normalize.NormalizeSpaces(r.Sksj)
		skdd := normalize.NormalizeSpaces(r.Skdd)
		campus := extractCampus(skdd)
		kssj := normalize.NormalizeSpaces(r.Kssj)
		qzkssj := normalize.NormalizeSpaces(r.Qzkssj)
		cat := cleanDash(r.Kclb)
		gg := cleanGeneralGroup(r.Kcgs)
		major := cleanDash(r.Zymc)

		if existing, ok := secByXKKH[xkkh]; ok {
			if enrolled > existing.Enrolled {
				existing.Enrolled = enrolled
			}
			if major != "" && !slices.Contains(existing.Majors, major) {
				existing.Majors = append(existing.Majors, major)
			}
			for _, tn := range teachers {
				if !slices.Contains(existing.TeacherNames, tn) {
					existing.TeacherNames = append(existing.TeacherNames, tn)
				}
			}
			if existing.Schedule == "" && sksj != "" {
				existing.Schedule = sksj
			}
			if existing.Location == "" && skdd != "" {
				existing.Location = skdd
				existing.Campus = campus
			}
			if existing.ExamTime == "" && kssj != "" {
				existing.ExamTime = kssj
			}
			if existing.MidtermTime == "" && qzkssj != "" {
				existing.MidtermTime = qzkssj
			}
		} else {
			var majors []string
			if major != "" {
				majors = []string{major}
			}
			secByXKKH[xkkh] = &dedupSection{
				Xkkh:         xkkh,
				Term:         termCode,
				TermLabel:    termLabel,
				SubTerm:      strings.TrimSpace(r.Xxq),
				CourseCode:   code,
				CourseName:   kcmc,
				DisplayName:  dName,
				CanonicalKey: cKey,
				TeacherNames: teachers,
				College:      college,
				Credits:      credits,
				WeeklyHours:  wh,
				TotalHours:   th,
				Schedule:     sksj,
				Location:     skdd,
				Campus:       campus,
				ExamTime:     kssj,
				MidtermTime:  qzkssj,
				Enrolled:     enrolled,
				Category:     cat,
				GeneralGroup: gg,
				Majors:       majors,
			}
		}

		// Accumulate course-level term history & metadata
		if agg := getOrCreateCourseAgg(kcmc); agg != nil {
			agg.TermsMap[termCode] = termLabel
			if agg.LatestTermCode == "" || termCode > agg.LatestTermCode {
				agg.LatestTermCode = termCode
				agg.LatestTermLabel = termLabel
				// Prefer metadata from the most recent offering
				if college != "" {
					agg.College = college
				}
				if credits != nil {
					agg.Credits = credits
				}
				if wh != "" {
					agg.WeeklyHours = wh
				}
				if th != "" {
					agg.TotalHours = th
				}
				if code != "" {
					agg.Code = code
				}
				if gg != "" {
					agg.GeneralGroup = gg
				}
				if cat != "" && agg.Category == "" {
					agg.Category = cat
				}
			}
			if agg.FirstTermCode == "" || termCode < agg.FirstTermCode {
				agg.FirstTermCode = termCode
				agg.FirstTermLabel = termLabel
			}
			agg.AllCodes = appendUnique(agg.AllCodes, code)
		}

		// Accumulate teacher candidate colleges
		for _, tn := range teachers {
			tc := getOrCreateTeacherCand(tn)
			if tc != nil && college != "" {
				tc.AllCollege[college]++
				if r.Xn >= "2022-2023" {
					tc.RecentCollege[college]++
				}
			}
		}
	}
	secFile.Close()
	if err := scanner.Err(); err != nil {
		log.Fatalf("scan sections: %v", err)
	}

	// 2. Load ZJU full course repository (N151040) for English names, prerequisites, policies, textbooks, and teacher titles/emails
	repoCount := 0
	repoTeacherEnrich := make(map[string][]struct {
		Name    string
		College string
		Title   string
		Email   string
	})
	if repoPath != "" {
		rf, err := os.Open(repoPath)
		if err != nil {
			log.Fatalf("open repo: %v", err)
		}
		sc := bufio.NewScanner(rf)
		sc.Buffer(make([]byte, 1024*1024), 8*1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var rc rawRepoCourse
			if err := json.Unmarshal([]byte(line), &rc); err != nil {
				continue
			}
			repoCount++

			// Collect official course-lead teacher title & email
			leadName := normalize.TeacherDisplayName(rc.Kcfzrxm)
			leadTitle := cleanTitle(rc.Kcfzrzc)
			leadEmail := cleanEmail(rc.Kcfzremldz)
			leadCollege := normalize.CollegeDisplayName(rc.Kcfzrbm)
			if isValidTeacherName(leadName) && (leadTitle != "" || leadEmail != "") {
				mk := normalize.TeacherMatchKey(leadName)
				repoTeacherEnrich[mk] = append(repoTeacherEnrich[mk], struct {
					Name    string
					College string
					Title   string
					Email   string
				}{Name: leadName, College: leadCollege, Title: leadTitle, Email: leadEmail})
			}

			// Enrich courseAggs (we will also apply this to existing DB courses below!)
			name := normalize.NormalizeSpaces(rc.Kczwmc)
			if name == "" {
				continue
			}
			cKey := normalize.CourseCanonicalKey(name)
			if cKey == "" {
				continue
			}
			agg := courseAggs[cKey]
			if agg == nil {
				// Store in a separate bucket? No, put in courseAggs with empty TermsMap so we can enrich existing DB courses without creating never-offered ghosts!
				agg = &courseMetaAgg{
					CanonicalKey: cKey,
					DisplayName:  normalize.CourseDisplayName(name),
					TermsMap:     make(map[string]string),
				}
				courseAggs[cKey] = agg
			}

			code := strings.ToUpper(strings.TrimSpace(rc.Kcdm))
			otherCode := strings.ToUpper(strings.TrimSpace(rc.Dykcdm))
			agg.AllCodes = appendUnique(agg.AllCodes, code, otherCode)

			isStopped := rc.Tkbj == "1" || rc.Tkbjmc == "停开"
			if isStopped {
				agg.HasStoppedRepo = true
			} else {
				agg.HasActiveRepo = true
			}

			// Compute quality score for selecting best repo metadata record (prefer new-system active courses)
			score := 0
			if rc.Kctx == "1" {
				score += 100
			}
			if !isStopped {
				score += 50
			}
			if strings.TrimSpace(rc.Kcywmc) != "" {
				score += 10
			}
			if cleanDash(rc.Yxyq) != "" {
				score += 5
			}
			if cleanDash(rc.Jcmc1) != "" {
				score += 5
			}

			en := normalize.NormalizeSpaces(rc.Kcywmc)
			ctype := cleanDash(rc.Kclx)
			prereq := cleanDash(rc.Yxyq)
			exempt := cleanDash(rc.Bdsqmtbzmc)
			makeup := ""
			switch strings.TrimSpace(rc.Sfkbkmc) {
			case "是":
				makeup = "允许补考"
			case "否":
				makeup = "不可补考"
			}
			grade := cleanGrade(rc.Jyxdnj)
			tb := formatTextbooks(rc.Jcmc1, rc.Jcbc1, rc.Jcmc2, rc.Jcbc2)
			college := normalize.CollegeDisplayName(rc.Kkbmmc)
			wh := cleanWeeklyHours(rc.Zxs)
			th := cleanDash(rc.Zxss)
			gg := cleanGeneralGroup(rc.Kcgs)
			gb := cleanDash(rc.Kcbs)
			certs := cleanCertTypes(rc.Rdlb)
			var ptags []string
			if strings.TrimSpace(rc.Sfzykcmc) == "是" {
				ptags = append(ptags, "竺院")
			}
			if strings.TrimSpace(rc.Sfrykcmc) == "是" {
				ptags = append(ptags, "荣誉")
			}
			var credits *float64
			if s := strings.TrimSpace(rc.Xf); s != "" {
				if v, err := strconv.ParseFloat(s, 64); err == nil {
					credits = &v
				}
			}

			// Prefer higher-score record for scalar fields, always fill missing fields
			prefer := score >= agg.RepoScore
			if prefer {
				agg.RepoScore = score
			}
			if en != "" && (prefer || agg.EnglishName == "") {
				agg.EnglishName = en
			}
			if ctype != "" && (prefer || agg.CourseType == "") {
				agg.CourseType = ctype
			}
			if prereq != "" && (prefer || agg.Prerequisites == "") {
				agg.Prerequisites = prereq
			}
			if exempt != "" && (prefer || agg.AllowExempt == "") {
				agg.AllowExempt = exempt
			}
			if makeup != "" && (prefer || agg.AllowMakeup == "") {
				agg.AllowMakeup = makeup
			}
			if grade != "" && (prefer || agg.RecommendedGrade == "") {
				agg.RecommendedGrade = grade
			}
			if tb != "" && (prefer || agg.Textbooks == "") {
				agg.Textbooks = tb
			}
			if college != "" && agg.College == "" {
				agg.College = college
			}
			if credits != nil && agg.Credits == nil {
				agg.Credits = credits
			}
			if wh != "" && agg.WeeklyHours == "" {
				agg.WeeklyHours = wh
			}
			if th != "" && agg.TotalHours == "" {
				agg.TotalHours = th
			}
			if gg != "" && agg.GeneralGroup == "" {
				agg.GeneralGroup = gg
			}
			if gb != "" && agg.GeneralBadge == "" {
				agg.GeneralBadge = gb
			}
			if rc.Kctx == "1" && code != "" {
				if agg.Code == "" || (!isStopped && agg.OldCode == "") {
					agg.Code = code
				}
				if otherCode != "" && agg.OldCode == "" {
					agg.OldCode = otherCode
				}
			} else if rc.Kctx == "0" && code != "" {
				if agg.OldCode == "" && agg.Code != code {
					agg.OldCode = code
				}
				if agg.Code == "" {
					agg.Code = code
				}
			}
			for _, ct := range certs {
				agg.CertTypes = appendUnique(agg.CertTypes, ct)
			}
			for _, pt := range ptags {
				agg.ProgramTags = appendUnique(agg.ProgramTags, pt)
			}
		}
		rf.Close()
		if err := sc.Err(); err != nil {
			log.Fatalf("scan repo: %v", err)
		}
	}

	// Finalize status for each courseAgg
	offeredCourseCount := 0
	for _, agg := range courseAggs {
		if len(agg.TermsMap) > 0 {
			offeredCourseCount++
		}
		if agg.LatestTermCode >= "2024-2025-1" || agg.HasActiveRepo {
			agg.Status = "在开"
		} else if agg.HasStoppedRepo {
			agg.Status = "停开"
		}
	}

	fmt.Printf("Parsed ZJU official datasets in %s:\n", time.Since(start).Round(time.Millisecond))
	fmt.Printf("  Raw section rows:       %d\n", rawSecCount)
	fmt.Printf("  Unique sections (xkkh): %d\n", len(secByXKKH))
	fmt.Printf("  Course repo rows:       %d\n", repoCount)
	fmt.Printf("  Offered canonical keys: %d (total indexed keys: %d)\n", offeredCourseCount, len(courseAggs))
	fmt.Printf("  Unique section teachers:%d\n", len(teacherCands))
	fmt.Printf("  Repo lead enrich keys:  %d\n", len(repoTeacherEnrich))

	if dryRun {
		fmt.Println("Dry run complete; no DB changes made.")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	db := store.New(pool)
	if err := db.Ping(ctx); err != nil {
		log.Fatalf("ping postgres: %v", err)
	}
	for i, sqlText := range migrations.All() {
		if err := db.Migrate(ctx, sqlText); err != nil {
			log.Fatalf("migrate step %d: %v", i+1, err)
		}
	}
	if _, err := db.BackfillNormalization(ctx); err != nil {
		log.Fatalf("backfill normalization: %v", err)
	}

	// 3. Load existing teachers into memory for accurate college-aware matching
	teachersByMK := make(map[string][]*dbTeacher, 12000)
	teacherByTID := make(map[int64]*dbTeacher, 12000)
	tRows, err := pool.Query(ctx, `
		SELECT tid, name, COALESCE(NULLIF(display_name, ''), name),
		       COALESCE(NULLIF(match_key, ''), ''), college, title, email, source, effective_rating_count
		FROM teachers
	`)
	if err != nil {
		log.Fatalf("load teachers: %v", err)
	}
	for tRows.Next() {
		var t dbTeacher
		if err := tRows.Scan(&t.TID, &t.Name, &t.DisplayName, &t.MatchKey, &t.College, &t.Title, &t.Email, &t.Source, &t.RatingCount); err != nil {
			tRows.Close()
			log.Fatalf("scan teacher: %v", err)
		}
		if t.MatchKey == "" {
			t.MatchKey = normalize.TeacherMatchKey(t.Name)
		}
		teachersByMK[t.MatchKey] = append(teachersByMK[t.MatchKey], &t)
		teacherByTID[t.TID] = &t
	}
	tRows.Close()

	// Helper: resolve a teacher (name, college) against teachersByMK
	resolveTeacher := func(name, college string) *dbTeacher {
		mk := normalize.TeacherMatchKey(name)
		list := teachersByMK[mk]
		if len(list) == 0 {
			return nil
		}
		if len(list) == 1 {
			return list[0]
		}
		// Homonym disambiguation: exact college match first
		if college != "" {
			var exact []*dbTeacher
			for _, t := range list {
				if normalize.CollegeDisplayName(t.College) == college {
					exact = append(exact, t)
				}
			}
			if len(exact) == 1 {
				return exact[0]
			}
			// College family match (e.g. 物理学院 <-> 物理学系)
			fam := collegeFamily(college)
			var famMatches []*dbTeacher
			for _, t := range list {
				if collegeFamily(t.College) == fam {
					famMatches = append(famMatches, t)
				}
			}
			if len(famMatches) == 1 {
				return famMatches[0]
			}
		}
		return nil // genuinely ambiguous homonym; never mislink!
	}

	// 4. Insert brand-new teachers from ZJU sections (not yet in teachers table)
	var newTeacherList []*teacherCandidate
	for mk, cand := range teacherCands {
		if len(teachersByMK[mk]) == 0 {
			newTeacherList = append(newTeacherList, cand)
		}
	}
	sort.Slice(newTeacherList, func(i, j int) bool { return newTeacherList[i].MatchKey < newTeacherList[j].MatchKey })

	insertedTeachers := 0
	if len(newTeacherList) > 0 {
		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Fatalf("begin new teachers tx: %v", err)
		}
		const chunk = 500
		for i := 0; i < len(newTeacherList); i += chunk {
			end := min(i+chunk, len(newTeacherList))
			batch := &pgx.Batch{}
			for _, tc := range newTeacherList[i:end] {
				col := pickBestCollege(tc.RecentCollege, tc.AllCollege)
				py, ini := security.NamePinyin(tc.DisplayName)
				batch.Queue(`
					INSERT INTO teachers (tid, name, display_name, match_key, name_pinyin, name_initials, college, source)
					VALUES (nextval('local_teacher_tid_seq'), $1, $1, $2, $3, $4, $5, 'catalog')
					RETURNING tid
				`, tc.DisplayName, tc.MatchKey, py, ini, col)
			}
			br := tx.SendBatch(ctx, batch)
			for _, tc := range newTeacherList[i:end] {
				var tid int64
				if err := br.QueryRow().Scan(&tid); err != nil {
					_ = br.Close()
					_ = tx.Rollback(ctx)
					log.Fatalf("insert teacher %q: %v", tc.DisplayName, err)
				}
				col := pickBestCollege(tc.RecentCollege, tc.AllCollege)
				nt := &dbTeacher{
					TID: tid, Name: tc.DisplayName, DisplayName: tc.DisplayName,
					MatchKey: tc.MatchKey, College: col, Source: "catalog",
				}
				teachersByMK[tc.MatchKey] = append(teachersByMK[tc.MatchKey], nt)
				teacherByTID[tid] = nt
				insertedTeachers++
			}
			if err := br.Close(); err != nil {
				_ = tx.Rollback(ctx)
				log.Fatalf("close teacher batch: %v", err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			log.Fatalf("commit new teachers: %v", err)
		}
	}

	// 5. Enrich teacher profiles (title, email, empty college) from N151040 course leads
	type teacherProfilePatch struct {
		TID     int64
		Title   string
		Email   string
		College string
	}
	patches := make(map[int64]*teacherProfilePatch)
	for _, entries := range repoTeacherEnrich {
		for _, e := range entries {
			t := resolveTeacher(e.Name, e.College)
			if t == nil {
				continue
			}
			p := patches[t.TID]
			if p == nil {
				p = &teacherProfilePatch{TID: t.TID, Title: t.Title, Email: t.Email, College: t.College}
			}
			changed := false
			if p.Title == "" && e.Title != "" {
				p.Title = e.Title
				changed = true
			}
			if p.Email == "" && e.Email != "" {
				p.Email = e.Email
				changed = true
			}
			if p.College == "" && e.College != "" {
				p.College = e.College
				changed = true
			}
			if changed {
				patches[t.TID] = p
			}
		}
	}
	enrichedTeachers := 0
	if len(patches) > 0 {
		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Fatalf("begin teacher enrich tx: %v", err)
		}
		patchList := make([]*teacherProfilePatch, 0, len(patches))
		for _, p := range patches {
			patchList = append(patchList, p)
		}
		const chunk = 500
		for i := 0; i < len(patchList); i += chunk {
			end := min(i+chunk, len(patchList))
			batch := &pgx.Batch{}
			for _, p := range patchList[i:end] {
				batch.Queue(`
					UPDATE teachers
					SET title = CASE WHEN title = '' THEN $2 ELSE title END,
					    email = CASE WHEN email = '' THEN $3 ELSE email END,
					    college = CASE WHEN college = '' THEN $4 ELSE college END,
					    updated_at = now()
					WHERE tid = $1
				`, p.TID, p.Title, p.Email, p.College)
			}
			br := tx.SendBatch(ctx, batch)
			for range patchList[i:end] {
				if _, err := br.Exec(); err != nil {
					_ = br.Close()
					_ = tx.Rollback(ctx)
					log.Fatalf("enrich teacher profile: %v", err)
				}
				enrichedTeachers++
			}
			if err := br.Close(); err != nil {
				_ = tx.Rollback(ctx)
				log.Fatalf("close teacher enrich batch: %v", err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			log.Fatalf("commit teacher enrich: %v", err)
		}
	}

	// 6. Load existing courses and enrich / insert all offered courses
	type dbCourseRow struct {
		ID           int64
		Name         string
		CanonicalKey string
		Code         string
		College      string
		TCCount      int64
	}
	coursesByCK := make(map[string][]*dbCourseRow, 12000)
	cRows, err := pool.Query(ctx, `
		SELECT c.id, c.name, COALESCE(NULLIF(c.canonical_key, ''), c.name), c.code, c.college,
		       (SELECT COUNT(*) FROM teacher_courses tc WHERE tc.course_id = c.id) AS tc_cnt
		FROM courses c
		ORDER BY tc_cnt DESC, c.id ASC
	`)
	if err != nil {
		log.Fatalf("load courses: %v", err)
	}
	for cRows.Next() {
		var r dbCourseRow
		if err := cRows.Scan(&r.ID, &r.Name, &r.CanonicalKey, &r.Code, &r.College, &r.TCCount); err != nil {
			cRows.Close()
			log.Fatalf("scan course: %v", err)
		}
		coursesByCK[r.CanonicalKey] = append(coursesByCK[r.CanonicalKey], &r)
	}
	cRows.Close()

	// Sort terms newest-first for each courseAgg
	sortedTerms := func(m map[string]string) []string {
		if len(m) == 0 {
			return []string{}
		}
		codes := make([]string, 0, len(m))
		for k := range m {
			codes = append(codes, k)
		}
		sort.Slice(codes, func(i, j int) bool { return codes[i] > codes[j] })
		out := make([]string, 0, len(codes))
		for _, k := range codes {
			out = append(out, m[k])
		}
		return out
	}

	enrichedCourses := 0
	insertedCourses := 0
	primaryCourseIDByCK := make(map[string]int64, len(courseAggs))

	{
		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Fatalf("begin courses tx: %v", err)
		}
		aggKeys := make([]string, 0, len(courseAggs))
		for k := range courseAggs {
			aggKeys = append(aggKeys, k)
		}
		sort.Strings(aggKeys)

		const chunk = 400
		type pendingOp struct {
			isInsert bool
			ck       string
			agg      *courseMetaAgg
			ids      []int64
		}
		var ops []pendingOp
		for _, ck := range aggKeys {
			agg := courseAggs[ck]
			existing := coursesByCK[ck]
			if len(existing) > 0 {
				ids := make([]int64, len(existing))
				for i, e := range existing {
					ids[i] = e.ID
				}
				primaryCourseIDByCK[ck] = existing[0].ID
				ops = append(ops, pendingOp{isInsert: false, ck: ck, agg: agg, ids: ids})
			} else if len(agg.TermsMap) > 0 {
				// Only create new course rows for courses actually offered in ZJU terms
				ops = append(ops, pendingOp{isInsert: true, ck: ck, agg: agg})
			}
		}

		for i := 0; i < len(ops); i += chunk {
			end := min(i+chunk, len(ops))
			batch := &pgx.Batch{}
			for _, op := range ops[i:end] {
				agg := op.agg
				terms := sortedTerms(agg.TermsMap)
				allCodes := agg.AllCodes
				if allCodes == nil {
					allCodes = []string{}
				}
				certs := agg.CertTypes
				if certs == nil {
					certs = []string{}
				}
				tags := agg.ProgramTags
				if tags == nil {
					tags = []string{}
				}
				if op.isInsert {
					batch.Queue(`
						INSERT INTO courses (
							name, display_name, canonical_key,
							code, old_code, all_codes, college,
							credits, weekly_hours, total_hours, category,
							general_group, general_badge, cert_types, program_tags,
							english_name, course_type, prerequisites, allow_exempt,
							allow_makeup, recommended_grade, textbooks, status,
							terms_offered, first_term, latest_term, source
						)
						VALUES (
							$1, $1, $2,
							$3, $4, $5, $6,
							$7, $8, $9, $10,
							$11, $12, $13, $14,
							$15, $16, $17, $18,
							$19, $20, $21, $22,
							$23, $24, $25, 'catalog'
						)
						ON CONFLICT (name) DO UPDATE SET
							english_name = COALESCE(NULLIF(EXCLUDED.english_name, ''), courses.english_name),
							course_type = COALESCE(NULLIF(EXCLUDED.course_type, ''), courses.course_type),
							total_hours = COALESCE(NULLIF(EXCLUDED.total_hours, ''), courses.total_hours),
							prerequisites = COALESCE(NULLIF(EXCLUDED.prerequisites, ''), courses.prerequisites),
							allow_exempt = COALESCE(NULLIF(EXCLUDED.allow_exempt, ''), courses.allow_exempt),
							allow_makeup = COALESCE(NULLIF(EXCLUDED.allow_makeup, ''), courses.allow_makeup),
							recommended_grade = COALESCE(NULLIF(EXCLUDED.recommended_grade, ''), courses.recommended_grade),
							textbooks = COALESCE(NULLIF(EXCLUDED.textbooks, ''), courses.textbooks),
							status = COALESCE(NULLIF(EXCLUDED.status, ''), courses.status),
							terms_offered = CASE WHEN cardinality(EXCLUDED.terms_offered) > 0 THEN EXCLUDED.terms_offered ELSE courses.terms_offered END,
							first_term = COALESCE(NULLIF(EXCLUDED.first_term, ''), courses.first_term),
							latest_term = COALESCE(NULLIF(EXCLUDED.latest_term, ''), courses.latest_term),
							updated_at = now()
						RETURNING id
					`,
						agg.DisplayName, agg.CanonicalKey,
						agg.Code, agg.OldCode, allCodes, agg.College,
						agg.Credits, agg.WeeklyHours, agg.TotalHours, agg.Category,
						agg.GeneralGroup, agg.GeneralBadge, certs, tags,
						agg.EnglishName, agg.CourseType, agg.Prerequisites, agg.AllowExempt,
						agg.AllowMakeup, agg.RecommendedGrade, agg.Textbooks, agg.Status,
						terms, agg.FirstTermLabel, agg.LatestTermLabel,
					)
				} else {
					// Preserve already-curated 2026-2027 catalog fields (category/cert_types/program_tags/code) while enriching all new fields & merging all_codes/terms!
					batch.Queue(`
						UPDATE courses SET
							code = CASE WHEN code = '' THEN $2 ELSE code END,
							old_code = CASE WHEN old_code = '' THEN $3 ELSE old_code END,
							all_codes = ARRAY(SELECT DISTINCT x FROM unnest(COALESCE(all_codes, '{}') || $4::text[]) AS x WHERE x <> ''),
							college = CASE WHEN college = '' THEN $5 ELSE college END,
							credits = COALESCE(credits, $6),
							weekly_hours = CASE WHEN weekly_hours = '' THEN $7 ELSE weekly_hours END,
							total_hours = CASE WHEN $8 <> '' THEN $8 ELSE total_hours END,
							category = CASE WHEN category = '' THEN $9 ELSE category END,
							general_group = CASE WHEN general_group = '' THEN $10 ELSE general_group END,
							general_badge = CASE WHEN general_badge = '' THEN $11 ELSE general_badge END,
							cert_types = ARRAY(SELECT DISTINCT x FROM unnest(COALESCE(cert_types, '{}') || $12::text[]) AS x WHERE x <> ''),
							program_tags = ARRAY(SELECT DISTINCT x FROM unnest(COALESCE(program_tags, '{}') || $13::text[]) AS x WHERE x <> ''),
							english_name = CASE WHEN $14 <> '' THEN $14 ELSE english_name END,
							course_type = CASE WHEN $15 <> '' THEN $15 ELSE course_type END,
							prerequisites = CASE WHEN $16 <> '' THEN $16 ELSE prerequisites END,
							allow_exempt = CASE WHEN $17 <> '' THEN $17 ELSE allow_exempt END,
							allow_makeup = CASE WHEN $18 <> '' THEN $18 ELSE allow_makeup END,
							recommended_grade = CASE WHEN $19 <> '' THEN $19 ELSE recommended_grade END,
							textbooks = CASE WHEN $20 <> '' THEN $20 ELSE textbooks END,
							status = CASE WHEN $21 <> '' THEN $21 ELSE status END,
							terms_offered = CASE WHEN cardinality($22::text[]) > 0 THEN $22::text[] ELSE terms_offered END,
							first_term = CASE WHEN $23 <> '' THEN $23 ELSE first_term END,
							latest_term = CASE WHEN latest_term = '' AND $24 <> '' THEN $24 ELSE latest_term END,
							updated_at = now()
						WHERE id = ANY($1)
					`,
						op.ids,
						agg.Code, agg.OldCode, allCodes, agg.College,
						agg.Credits, agg.WeeklyHours, agg.TotalHours, agg.Category,
						agg.GeneralGroup, agg.GeneralBadge, certs, tags,
						agg.EnglishName, agg.CourseType, agg.Prerequisites, agg.AllowExempt,
						agg.AllowMakeup, agg.RecommendedGrade, agg.Textbooks, agg.Status,
						terms, agg.FirstTermLabel, agg.LatestTermLabel,
					)
				}
			}
			br := tx.SendBatch(ctx, batch)
			for _, op := range ops[i:end] {
				if op.isInsert {
					var id int64
					if err := br.QueryRow().Scan(&id); err != nil {
						_ = br.Close()
						_ = tx.Rollback(ctx)
						log.Fatalf("insert course %q: %v", op.agg.DisplayName, err)
					}
					primaryCourseIDByCK[op.ck] = id
					insertedCourses++
				} else {
					if _, err := br.Exec(); err != nil {
						_ = br.Close()
						_ = tx.Rollback(ctx)
						log.Fatalf("update course %q: %v", op.ck, err)
					}
					enrichedCourses++
				}
			}
			if err := br.Close(); err != nil {
				_ = tx.Rollback(ctx)
				log.Fatalf("close course batch: %v", err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			log.Fatalf("commit courses: %v", err)
		}
	}

	// 7. Resolve teacher TIDs and course IDs on all deduplicated sections, and bulk upsert course_sections
	allSecs := make([]*dedupSection, 0, len(secByXKKH))
	type tcPairKey struct {
		ck  string
		tid int64
	}
	tcPairs := make(map[tcPairKey]struct {
		CourseID    int64
		CourseName  string
		TeacherTID  int64
		TeacherName string
	}, 90000)

	for _, sec := range secByXKKH {
		sec.CourseID = primaryCourseIDByCK[sec.CanonicalKey]
		tids := make([]int64, 0, len(sec.TeacherNames))
		for _, tn := range sec.TeacherNames {
			if t := resolveTeacher(tn, sec.College); t != nil {
				if !slices.Contains(tids, t.TID) {
					tids = append(tids, t.TID)
				}
				if sec.CourseID > 0 {
					k := tcPairKey{ck: sec.CanonicalKey, tid: t.TID}
					if _, exists := tcPairs[k]; !exists {
						tcPairs[k] = struct {
							CourseID    int64
							CourseName  string
							TeacherTID  int64
							TeacherName string
						}{
							CourseID:    sec.CourseID,
							CourseName:  sec.DisplayName,
							TeacherTID:  t.TID,
							TeacherName: t.DisplayName,
						}
					}
				}
			}
		}
		sec.TeacherTIDs = tids
		allSecs = append(allSecs, sec)
	}
	sort.Slice(allSecs, func(i, j int) bool {
		if allSecs[i].Term != allSecs[j].Term {
			return allSecs[i].Term > allSecs[j].Term
		}
		return allSecs[i].Xkkh < allSecs[j].Xkkh
	})

	upsertedSections := 0
	const secChunk = 1500
	for i := 0; i < len(allSecs); i += secChunk {
		end := min(i+secChunk, len(allSecs))
		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Fatalf("begin sections tx: %v", err)
		}
		batch := &pgx.Batch{}
		for _, s := range allSecs[i:end] {
			var cid *int64
			if s.CourseID > 0 {
				v := s.CourseID
				cid = &v
			}
			tnames := s.TeacherNames
			if tnames == nil {
				tnames = []string{}
			}
			ttids := s.TeacherTIDs
			if ttids == nil {
				ttids = []int64{}
			}
			majorTarget := strings.Join(s.Majors, " / ")
			if len([]rune(majorTarget)) > 200 {
				majorTarget = string([]rune(majorTarget)[:200]) + "…"
			}
			batch.Queue(`
				INSERT INTO course_sections (
					xkkh, term, term_label, sub_term,
					course_code, course_name, canonical_key, course_id,
					teacher_names, teacher_tids, college,
					credits, weekly_hours, total_hours,
					schedule, location, campus,
					exam_time, midterm_time, enrolled_count,
					category, general_group, major_target
				)
				VALUES (
					$1, $2, $3, $4,
					$5, $6, $7, $8,
					$9, $10, $11,
					$12, $13, $14,
					$15, $16, $17,
					$18, $19, $20,
					$21, $22, $23
				)
				ON CONFLICT (xkkh) DO UPDATE SET
					term_label = EXCLUDED.term_label,
					sub_term = EXCLUDED.sub_term,
					course_code = EXCLUDED.course_code,
					course_name = EXCLUDED.course_name,
					canonical_key = EXCLUDED.canonical_key,
					course_id = EXCLUDED.course_id,
					teacher_names = EXCLUDED.teacher_names,
					teacher_tids = EXCLUDED.teacher_tids,
					college = EXCLUDED.college,
					credits = EXCLUDED.credits,
					weekly_hours = EXCLUDED.weekly_hours,
					total_hours = EXCLUDED.total_hours,
					schedule = EXCLUDED.schedule,
					location = EXCLUDED.location,
					campus = EXCLUDED.campus,
					exam_time = EXCLUDED.exam_time,
					midterm_time = EXCLUDED.midterm_time,
					enrolled_count = EXCLUDED.enrolled_count,
					category = EXCLUDED.category,
					general_group = EXCLUDED.general_group,
					major_target = EXCLUDED.major_target,
					updated_at = now()
			`,
				s.Xkkh, s.Term, s.TermLabel, s.SubTerm,
				s.CourseCode, s.DisplayName, s.CanonicalKey, cid,
				tnames, ttids, s.College,
				s.Credits, s.WeeklyHours, s.TotalHours,
				s.Schedule, s.Location, s.Campus,
				s.ExamTime, s.MidtermTime, s.Enrolled,
				s.Category, s.GeneralGroup, majorTarget,
			)
		}
		br := tx.SendBatch(ctx, batch)
		for range allSecs[i:end] {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				_ = tx.Rollback(ctx)
				log.Fatalf("upsert section batch at %d: %v", i, err)
			}
			upsertedSections++
		}
		if err := br.Close(); err != nil {
			_ = tx.Rollback(ctx)
			log.Fatalf("close section batch: %v", err)
		}
		if err := tx.Commit(ctx); err != nil {
			log.Fatalf("commit section batch: %v", err)
		}
	}

	// 8. Link missing (course, teacher) pairs into teacher_courses (NEVER modifying existing GPA rows!)
	existingTCPairs := make(map[tcPairKey]bool, 30000)
	tcRows, err := pool.Query(ctx, `
		SELECT COALESCE(NULLIF(c.canonical_key, ''), tc.course_name), tc.teacher_tid
		FROM teacher_courses tc
		JOIN courses c ON c.id = tc.course_id
		WHERE tc.teacher_tid IS NOT NULL
	`)
	if err != nil {
		log.Fatalf("load existing teacher_courses: %v", err)
	}
	for tcRows.Next() {
		var ck string
		var tid int64
		if err := tcRows.Scan(&ck, &tid); err == nil {
			existingTCPairs[tcPairKey{ck: ck, tid: tid}] = true
		}
	}
	tcRows.Close()

	type newTCLink struct {
		CourseID    int64
		CourseName  string
		TeacherTID  int64
		TeacherName string
	}
	var toInsertTC []newTCLink
	for k, v := range tcPairs {
		if existingTCPairs[k] {
			continue
		}
		toInsertTC = append(toInsertTC, newTCLink{
			CourseID:    v.CourseID,
			CourseName:  v.CourseName,
			TeacherTID:  v.TeacherTID,
			TeacherName: v.TeacherName,
		})
	}

	insertedTC := 0
	const tcChunk = 1500
	for i := 0; i < len(toInsertTC); i += tcChunk {
		end := min(i+tcChunk, len(toInsertTC))
		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Fatalf("begin tc tx: %v", err)
		}
		batch := &pgx.Batch{}
		for _, item := range toInsertTC[i:end] {
			batch.Queue(`
				INSERT INTO teacher_courses (teacher_tid, teacher_name, course_id, course_name, gpa_text, source)
				VALUES ($1, $2, $3, $4, 'N/A', 'catalog')
				ON CONFLICT (course_name, teacher_name) DO UPDATE SET
					teacher_tid = COALESCE(teacher_courses.teacher_tid, EXCLUDED.teacher_tid)
			`, item.TeacherTID, item.TeacherName, item.CourseID, item.CourseName)
		}
		br := tx.SendBatch(ctx, batch)
		for range toInsertTC[i:end] {
			tag, err := br.Exec()
			if err != nil {
				_ = br.Close()
				_ = tx.Rollback(ctx)
				log.Fatalf("insert teacher_courses at %d: %v", i, err)
			}
			insertedTC += int(tag.RowsAffected())
		}
		if err := br.Close(); err != nil {
			_ = tx.Rollback(ctx)
			log.Fatalf("close tc batch: %v", err)
		}
		if err := tx.Commit(ctx); err != nil {
			log.Fatalf("commit tc batch: %v", err)
		}
	}

	fmt.Printf("\nFull ZJU sync completed in %s:\n", time.Since(start).Round(time.Millisecond))
	fmt.Printf("  New teachers added:          %d\n", insertedTeachers)
	fmt.Printf("  Teacher profiles enriched:   %d (title/email/college)\n", enrichedTeachers)
	fmt.Printf("  Existing courses enriched:   %d\n", enrichedCourses)
	fmt.Printf("  New offered courses added:   %d\n", insertedCourses)
	fmt.Printf("  course_sections upserted:    %d\n", upsertedSections)
	fmt.Printf("  teacher_courses linked/added:%d\n", insertedTC)
}
