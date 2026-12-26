package main

import (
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
	"chalaoshi-backend/internal/store"
	"chalaoshi-backend/migrations"

	"github.com/jackc/pgx/v5/pgxpool"
)

type rawCatalogFile struct {
	FetchedAt          string         `json:"fetched_at"`
	Term               string         `json:"term"`
	CategoryCounts     map[string]int `json:"category_counts"`
	TotalUniqueCourses int            `json:"total_unique_courses"`
	Courses            []rawCourse    `json:"courses"`
}

type rawCourse struct {
	Kcdm       string   `json:"kcdm"`
	Xskcdm     string   `json:"xskcdm"`
	Kcmc       string   `json:"kcmc"`
	Xf         string   `json:"xf"`
	Zxs        string   `json:"zxs"`
	Yyxyq      bool     `json:"yyxyq"`
	Kclb       string   `json:"kclb"`
	Kcxz       string   `json:"kcxz"`
	Kcgs       string   `json:"kcgs"`
	Kcbs       string   `json:"kcbs"`
	Rdlb       string   `json:"rdlb"`
	Kkxy       string   `json:"kkxy"`
	Xxq        string   `json:"xxq"`
	Kcxzzt     string   `json:"kcxzzt"`
	Xkkh       string   `json:"xkkh"`
	SourceTabs []string `json:"source_tabs"`
}

type cleanedOffering struct {
	Term            string
	TermLabel       string
	Code            string
	OldCode         string
	DisplayCode     string
	Name            string
	DisplayName     string
	CanonicalKey    string
	Credits         *float64
	WeeklyHours     string
	College         string
	Category        string
	GeneralGroup    string
	GeneralBadge    string
	CertTypes       []string
	ProgramTags     []string
	HasPrerequisite bool
	SubTerm         string
	SourceTabs      []string
	FetchedAt       *time.Time
}

var displayCodeRe = regexp.MustCompile(`^([A-Za-z0-9_-]+)(?:[（(]([A-Za-z0-9_-]+)[）)])?$`)

func parseDisplayCode(kcdm, xskcdm string) (code, oldCode, displayCode string) {
	code = strings.ToUpper(strings.TrimSpace(kcdm))
	raw := strings.TrimSpace(xskcdm)
	if m := displayCodeRe.FindStringSubmatch(raw); len(m) == 3 {
		if code == "" {
			code = strings.ToUpper(strings.TrimSpace(m[1]))
		}
		oldCode = strings.ToUpper(strings.TrimSpace(m[2]))
		if oldCode == code {
			oldCode = ""
		}
	}
	if oldCode != "" {
		displayCode = code + "（" + oldCode + "）"
	} else {
		displayCode = code
	}
	return code, oldCode, displayCode
}

func cleanWeeklyHours(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// ZJU jwbinfosys occasionally truncates 6-char strings like "0.0-10." or "0.0-16."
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

func cleanDashField(raw string) string {
	s := normalize.NormalizeSpaces(raw)
	if s == "" || s == "-" || s == "—" || s == "无" {
		return ""
	}
	return s
}

func cleanGeneralGroup(raw string) string {
	s := cleanDashField(raw)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, `\`, "/")
	return s
}

func cleanCertTypes(raw string) []string {
	s := cleanDashField(raw)
	if s == "" {
		return []string{}
	}
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '，' || r == '、' || r == ';' || r == '；'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = normalize.NormalizeSpaces(p)
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

func deriveCategory(kclb, kcxz string, tabs []string) string {
	hasTab := func(name string) bool {
		return slices.Contains(tabs, name)
	}
	switch {
	case hasTab("体育课程"):
		return "体育课程"
	case hasTab("通识必修课程-全部课程"):
		return "通识必修"
	case hasTab("通识选修课程-全部课程"):
		return "通识选修"
	case kclb == "专业基础课程" || kcxz == "专业基础课程" || hasTab("专业基础课程"):
		return "专业基础"
	case kclb == "专业课" || kcxz == "专业课":
		return "专业课"
	case kclb == "通识" || kcxz == "通识":
		return "通识课程"
	default:
		return cleanDashField(kclb)
	}
}

func deriveProgramTags(tabs []string) []string {
	tags := make([]string, 0, 3)
	if slices.Contains(tabs, "国际化课程") {
		tags = append(tags, "国际化")
	}
	if slices.Contains(tabs, "竺院课程") {
		tags = append(tags, "竺院")
	}
	if slices.Contains(tabs, "荣誉课程") {
		tags = append(tags, "荣誉")
	}
	return tags
}

var termRe = regexp.MustCompile(`^(\d{4}-\d{4}-\d)\s*(?:[（(]([^）)]+)[）)])?$`)

func parseTerm(raw string) (termCode, termLabel string) {
	s := strings.TrimSpace(raw)
	if m := termRe.FindStringSubmatch(s); len(m) == 3 {
		termCode = m[1]
		season := strings.TrimSpace(m[2])
		parts := strings.Split(termCode, "-")
		if season == "" && len(parts) == 3 {
			switch parts[2] {
			case "1":
				season = "秋冬"
			case "2":
				season = "春夏"
			}
		}
		if len(parts) >= 2 && season != "" {
			termLabel = parts[0] + "-" + parts[1] + " " + season
		} else {
			termLabel = termCode
		}
		return termCode, termLabel
	}
	return s, s
}

func categoryPriority(cat string) int {
	switch cat {
	case "通识必修":
		return 5
	case "通识选修":
		return 4
	case "体育课程":
		return 4
	case "专业基础":
		return 3
	case "专业课":
		return 2
	case "通识课程":
		return 1
	default:
		return 0
	}
}

// pickPrimaryOffering deterministically selects the best canonical offering when a single
// canonical course name maps to multiple ZJU course codes (e.g. PHY1009G vs PHY1009GZ).
func pickPrimaryOffering(list []cleanedOffering) cleanedOffering {
	sorted := make([]cleanedOffering, len(list))
	copy(sorted, list)
	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		// Prefer non-Chu Kochen (regular school-wide) offering as primary display code
		aZhu := slices.Contains(a.ProgramTags, "竺院") || strings.HasSuffix(a.Code, "Z")
		bZhu := slices.Contains(b.ProgramTags, "竺院") || strings.HasSuffix(b.Code, "Z")
		if aZhu != bZhu {
			return !aZhu
		}
		// Prefer richer general-ed / cert metadata
		aMeta := 0
		if a.GeneralGroup != "" {
			aMeta += 2
		}
		if a.GeneralBadge != "" {
			aMeta++
		}
		if len(a.CertTypes) > 0 {
			aMeta += 2
		}
		bMeta := 0
		if b.GeneralGroup != "" {
			bMeta += 2
		}
		if b.GeneralBadge != "" {
			bMeta++
		}
		if len(b.CertTypes) > 0 {
			bMeta += 2
		}
		if aMeta != bMeta {
			return aMeta > bMeta
		}
		// Prefer higher category rank
		if categoryPriority(a.Category) != categoryPriority(b.Category) {
			return categoryPriority(a.Category) > categoryPriority(b.Category)
		}
		// Prefer shorter standard code, then alphabetical
		if len(a.Code) != len(b.Code) {
			return len(a.Code) < len(b.Code)
		}
		return a.Code < b.Code
	})
	return sorted[0]
}

func appendUnique(dst []string, items ...string) []string {
	for _, it := range items {
		if it != "" && !slices.Contains(dst, it) {
			dst = append(dst, it)
		}
	}
	return dst
}

func main() {
	var (
		filePath string
		dsn      string
		dryRun   bool
	)
	flag.StringVar(&filePath, "file", "", "Path to ZJU courses JSON file (required)")
	flag.StringVar(&dsn, "dsn", "", "PostgreSQL DSN (defaults to DATABASE_URL env var)")
	flag.BoolVar(&dryRun, "dry-run", false, "Parse, clean, and print summary without writing to PostgreSQL")
	flag.Parse()

	if filePath == "" {
		log.Fatal("missing -file flag")
	}
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	if dsn == "" {
		dsn = "postgres://localhost/chalaoshi?sslmode=disable"
	}

	rawBytes, err := os.ReadFile(filePath)
	if err != nil {
		log.Fatalf("read file %s: %v", filePath, err)
	}
	var payload rawCatalogFile
	if err := json.Unmarshal(rawBytes, &payload); err != nil {
		log.Fatalf("decode JSON: %v", err)
	}

	termCode, termLabel := parseTerm(payload.Term)
	var fetchedAt *time.Time
	if payload.FetchedAt != "" {
		if t, err := time.Parse(time.RFC3339, payload.FetchedAt); err == nil {
			fetchedAt = &t
		}
	}

	// 1. Clean & filter raw offerings
	var offerings []cleanedOffering
	droppedCount := 0
	seenCodes := make(map[string]bool, len(payload.Courses))
	for _, rc := range payload.Courses {
		code, oldCode, displayCode := parseDisplayCode(rc.Kcdm, rc.Xskcdm)
		college := normalize.CollegeDisplayName(rc.Kkxy)
		name := normalize.NormalizeSpaces(rc.Kcmc)
		// Drop synthetic major-plan placeholders (e.g. 00000000 大学英语 or 551E0050 with empty kkxy)
		if code == "" || code == "00000000" || college == "" || name == "" {
			droppedCount++
			continue
		}
		if seenCodes[code] {
			continue
		}
		seenCodes[code] = true

		dName := normalize.CourseDisplayName(name)
		cKey := normalize.CourseCanonicalKey(name)
		if cKey == "" {
			droppedCount++
			continue
		}

		var credits *float64
		if s := strings.TrimSpace(rc.Xf); s != "" {
			if v, err := strconv.ParseFloat(s, 64); err == nil {
				credits = &v
			}
		}

		tabs := make([]string, 0, len(rc.SourceTabs))
		for _, t := range rc.SourceTabs {
			if t = strings.TrimSpace(t); t != "" && !slices.Contains(tabs, t) {
				tabs = append(tabs, t)
			}
		}

		offerings = append(offerings, cleanedOffering{
			Term:            termCode,
			TermLabel:       termLabel,
			Code:            code,
			OldCode:         oldCode,
			DisplayCode:     displayCode,
			Name:            name,
			DisplayName:     dName,
			CanonicalKey:    cKey,
			Credits:         credits,
			WeeklyHours:     cleanWeeklyHours(rc.Zxs),
			College:         college,
			Category:        deriveCategory(rc.Kclb, rc.Kcxz, tabs),
			GeneralGroup:    cleanGeneralGroup(rc.Kcgs),
			GeneralBadge:    cleanDashField(rc.Kcbs),
			CertTypes:       cleanCertTypes(rc.Rdlb),
			ProgramTags:     deriveProgramTags(tabs),
			HasPrerequisite: rc.Yyxyq,
			SubTerm:         strings.TrimSpace(rc.Xxq),
			SourceTabs:      tabs,
			FetchedAt:       fetchedAt,
		})
	}

	// 2. Group cleaned offerings by canonical_key
	groups := make(map[string][]cleanedOffering, len(offerings))
	groupKeys := make([]string, 0, len(offerings))
	for _, off := range offerings {
		if _, exists := groups[off.CanonicalKey]; !exists {
			groupKeys = append(groupKeys, off.CanonicalKey)
		}
		groups[off.CanonicalKey] = append(groups[off.CanonicalKey], off)
	}
	sort.Strings(groupKeys)

	catCounts := make(map[string]int)
	certCounts := make(map[string]int)
	tagCounts := make(map[string]int)
	multiCodeGroups := 0
	for _, k := range groupKeys {
		list := groups[k]
		if len(list) > 1 {
			multiCodeGroups++
		}
		primary := pickPrimaryOffering(list)
		catCounts[primary.Category]++
		for _, off := range list {
			for _, c := range off.CertTypes {
				certCounts[c]++
			}
			for _, t := range off.ProgramTags {
				tagCounts[t]++
			}
		}
	}

	fmt.Printf("Parsed catalog %q (%s):\n", termLabel, termCode)
	fmt.Printf("  Raw rows:         %d\n", len(payload.Courses))
	fmt.Printf("  Dropped invalid:  %d\n", droppedCount)
	fmt.Printf("  Clean offerings:  %d\n", len(offerings))
	fmt.Printf("  Canonical groups: %d (multi-code: %d)\n", len(groupKeys), multiCodeGroups)
	fmt.Printf("  Categories:       %v\n", catCounts)
	fmt.Printf("  Cert offerings:   %v\n", certCounts)
	fmt.Printf("  Program tags:     %v\n", tagCounts)

	if dryRun {
		fmt.Println("Dry run complete; no database changes made.")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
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

	// Ensure canonical_key is populated on all existing courses before matching
	if rep, err := db.BackfillNormalization(ctx); err != nil {
		log.Fatalf("backfill normalization: %v", err)
	} else if rep.CoursesUpdated > 0 {
		log.Printf("backfilled %d existing courses canonical_key/display_name", rep.CoursesUpdated)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		log.Fatalf("begin tx: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		matchedCanonical  int
		enrichedCourseRow int
		insertedCourses   int
		upsertedCatalog   int
	)

	for _, cKey := range groupKeys {
		list := groups[cKey]
		primary := pickPrimaryOffering(list)

		// Aggregate codes, certs, program tags, and optional general metadata across all offerings in this canonical group.
		allCodes := appendUnique(nil, primary.Code, primary.OldCode)
		certUnion := appendUnique(nil, primary.CertTypes...)
		tagUnion := appendUnique(nil, primary.ProgramTags...)
		genGroup := primary.GeneralGroup
		genBadge := primary.GeneralBadge
		subTerm := primary.SubTerm
		hasPrereq := primary.HasPrerequisite

		for _, off := range list {
			allCodes = appendUnique(allCodes, off.Code, off.OldCode)
			certUnion = appendUnique(certUnion, off.CertTypes...)
			tagUnion = appendUnique(tagUnion, off.ProgramTags...)
			if genGroup == "" && off.GeneralGroup != "" {
				genGroup = off.GeneralGroup
			}
			if genBadge == "" && off.GeneralBadge != "" {
				genBadge = off.GeneralBadge
			}
			if subTerm == "" && off.SubTerm != "" {
				subTerm = off.SubTerm
			}
			if off.HasPrerequisite {
				hasPrereq = true
			}
		}
		if allCodes == nil {
			allCodes = []string{}
		}
		if certUnion == nil {
			certUnion = []string{}
		}
		if tagUnion == nil {
			tagUnion = []string{}
		}

		// Find all existing `courses` rows belonging to this canonical course.
		rows, err := tx.Query(ctx, `
			SELECT c.id,
				(SELECT COUNT(*) FROM teacher_courses tc WHERE tc.course_id = c.id) AS tc_cnt
			FROM courses c
			WHERE c.canonical_key = $1 OR c.name = $2 OR c.name = $3
			ORDER BY tc_cnt DESC, c.id ASC
		`, cKey, primary.DisplayName, primary.Name)
		if err != nil {
			log.Fatalf("query courses for %q: %v", cKey, err)
		}
		var courseIDs []int64
		for rows.Next() {
			var id, tcCnt int64
			if err := rows.Scan(&id, &tcCnt); err != nil {
				rows.Close()
				log.Fatalf("scan course id: %v", err)
			}
			courseIDs = append(courseIDs, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			log.Fatalf("iterate courses for %q: %v", cKey, err)
		}

		var primaryCourseID int64
		if len(courseIDs) > 0 {
			matchedCanonical++
			primaryCourseID = courseIDs[0]
			tag, err := tx.Exec(ctx, `
				UPDATE courses SET
					code = $2,
					old_code = $3,
					all_codes = $4,
					college = $5,
					credits = $6,
					weekly_hours = $7,
					category = $8,
					general_group = $9,
					general_badge = $10,
					cert_types = $11,
					program_tags = $12,
					has_prerequisite = $13,
					latest_term = $14,
					sub_term = $15,
					updated_at = now()
				WHERE id = ANY($1)
			`,
				courseIDs,
				primary.Code, primary.OldCode, allCodes, primary.College,
				primary.Credits, primary.WeeklyHours, primary.Category,
				genGroup, genBadge, certUnion, tagUnion,
				hasPrereq, primary.TermLabel, subTerm,
			)
			if err != nil {
				log.Fatalf("update courses for %q: %v", cKey, err)
			}
			enrichedCourseRow += int(tag.RowsAffected())
		} else {
			err := tx.QueryRow(ctx, `
				INSERT INTO courses (
					name, display_name, canonical_key,
					code, old_code, all_codes, college,
					credits, weekly_hours, category,
					general_group, general_badge, cert_types, program_tags,
					has_prerequisite, latest_term, sub_term, source
				)
				VALUES (
					$1, $1, $2,
					$3, $4, $5, $6,
					$7, $8, $9,
					$10, $11, $12, $13,
					$14, $15, $16, 'catalog'
				)
				ON CONFLICT (name) DO UPDATE SET
					display_name = EXCLUDED.display_name,
					canonical_key = EXCLUDED.canonical_key,
					code = EXCLUDED.code,
					old_code = EXCLUDED.old_code,
					all_codes = EXCLUDED.all_codes,
					college = EXCLUDED.college,
					credits = EXCLUDED.credits,
					weekly_hours = EXCLUDED.weekly_hours,
					category = EXCLUDED.category,
					general_group = EXCLUDED.general_group,
					general_badge = EXCLUDED.general_badge,
					cert_types = EXCLUDED.cert_types,
					program_tags = EXCLUDED.program_tags,
					has_prerequisite = EXCLUDED.has_prerequisite,
					latest_term = EXCLUDED.latest_term,
					sub_term = EXCLUDED.sub_term,
					updated_at = now()
				RETURNING id
			`,
				primary.DisplayName, cKey,
				primary.Code, primary.OldCode, allCodes, primary.College,
				primary.Credits, primary.WeeklyHours, primary.Category,
				genGroup, genBadge, certUnion, tagUnion,
				hasPrereq, primary.TermLabel, subTerm,
			).Scan(&primaryCourseID)
			if err != nil {
				log.Fatalf("insert course %q: %v", primary.DisplayName, err)
			}
			insertedCourses++
		}

		// Upsert every individual official offering into course_catalog
		for _, off := range list {
			_, err := tx.Exec(ctx, `
				INSERT INTO course_catalog (
					term, term_label, code, old_code, display_code,
					name, display_name, canonical_key, course_id,
					credits, weekly_hours, college, category,
					general_group, general_badge, cert_types, program_tags,
					has_prerequisite, sub_term, source_tabs, fetched_at
				)
				VALUES (
					$1, $2, $3, $4, $5,
					$6, $7, $8, $9,
					$10, $11, $12, $13,
					$14, $15, $16, $17,
					$18, $19, $20, $21
				)
				ON CONFLICT (term, code) DO UPDATE SET
					term_label = EXCLUDED.term_label,
					old_code = EXCLUDED.old_code,
					display_code = EXCLUDED.display_code,
					name = EXCLUDED.name,
					display_name = EXCLUDED.display_name,
					canonical_key = EXCLUDED.canonical_key,
					course_id = EXCLUDED.course_id,
					credits = EXCLUDED.credits,
					weekly_hours = EXCLUDED.weekly_hours,
					college = EXCLUDED.college,
					category = EXCLUDED.category,
					general_group = EXCLUDED.general_group,
					general_badge = EXCLUDED.general_badge,
					cert_types = EXCLUDED.cert_types,
					program_tags = EXCLUDED.program_tags,
					has_prerequisite = EXCLUDED.has_prerequisite,
					sub_term = EXCLUDED.sub_term,
					source_tabs = EXCLUDED.source_tabs,
					fetched_at = EXCLUDED.fetched_at,
					updated_at = now()
			`,
				off.Term, off.TermLabel, off.Code, off.OldCode, off.DisplayCode,
				off.Name, off.DisplayName, off.CanonicalKey, primaryCourseID,
				off.Credits, off.WeeklyHours, off.College, off.Category,
				off.GeneralGroup, off.GeneralBadge, off.CertTypes, off.ProgramTags,
				off.HasPrerequisite, off.SubTerm, off.SourceTabs, off.FetchedAt,
			)
			if err != nil {
				log.Fatalf("upsert course_catalog %s: %v", off.Code, err)
			}
			upsertedCatalog++
		}
	}

	if err := tx.Commit(ctx); err != nil {
		log.Fatalf("commit tx: %v", err)
	}

	fmt.Printf("\nImport committed successfully:\n")
	fmt.Printf("  Matched canonical courses: %d (updated %d rows in courses)\n", matchedCanonical, enrichedCourseRow)
	fmt.Printf("  New catalog courses added: %d\n", insertedCourses)
	fmt.Printf("  course_catalog upserted:   %d\n", upsertedCatalog)
}
