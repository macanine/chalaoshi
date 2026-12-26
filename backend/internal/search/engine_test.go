package search

import (
	"fmt"
	"testing"

	"chalaoshi-backend/internal/store"
)

func floatPtr(v float64) *float64 { return &v }
func int64Ptr(v int64) *int64     { return &v }

func sampleEngine() *Engine {
	return NewFromData(&store.SearchSnapshotData{
		Teachers: []store.SearchTeacherRow{
			{TID: 1902, Name: "陈建海", College: "计算机科学与技术学院", Score: floatPtr(9.45), RatingCount: 620, CommentCount: 310, Source: "upstream"},
			{TID: 2014, Name: "陈越", College: "计算机科学与技术学院", Score: floatPtr(9.10), RatingCount: 820, CommentCount: 450, Source: "upstream"},
			{TID: 753, Name: "陈越骅", College: "人文学院", Score: floatPtr(8.70), RatingCount: 140, CommentCount: 60, Source: "upstream"},
			{TID: 100, Name: "翁恺", College: "计算机科学与技术学院", Score: floatPtr(9.60), RatingCount: 1200, CommentCount: 700, Source: "upstream"},
			{TID: 208, Name: "曾超", College: "生物医学工程与仪器科学学院", Score: floatPtr(8.90), RatingCount: 95, CommentCount: 40, Source: "upstream"},
			{TID: 170, Name: "单岩", College: "信息与电子工程学院", Score: floatPtr(8.60), RatingCount: 85, CommentCount: 30, Source: "upstream"},
			{TID: 500, Name: "仇旻", College: "光电科学与工程学院", Score: floatPtr(9.20), RatingCount: 60, CommentCount: 25, Source: "upstream"},
			{TID: 919, Name: "沈红", College: "电气工程学院", Score: floatPtr(8.80), RatingCount: 240, CommentCount: 110, Source: "upstream"},
			{TID: 3253, Name: "张丰", College: "计算机科学与技术学院", Score: floatPtr(9.05), RatingCount: 180, CommentCount: 88, Source: "upstream"},
			{TID: 1882, Name: "张丰", College: "地球科学学院", Score: floatPtr(8.40), RatingCount: 75, CommentCount: 32, Source: "upstream"},
			{TID: 4865, Name: "Mario Circelli", College: "国际联合学院", Score: floatPtr(8.95), RatingCount: 50, CommentCount: 20, Source: "upstream"},
			{TID: 3600, Name: "WU FULAN（武福兰）", College: "外国语言文化与国际交流学院", Score: floatPtr(8.50), RatingCount: 40, CommentCount: 15, Source: "upstream"},
			{TID: 1307, Name: "卢兴江", College: "数学科学学院", Score: floatPtr(9.35), RatingCount: 500, CommentCount: 260, Source: "upstream"},
			{TID: 777, Name: "苏德矿", College: "数学科学学院", Score: floatPtr(9.75), RatingCount: 2100, CommentCount: 1200, Source: "upstream"},
		},
		Courses: []store.SearchCourseRow{
			{ID: 1, Name: "微积分（甲）Ⅰ", CanonicalKey: "微积分(甲)i", DisplayName: "微积分（甲）Ⅰ", Source: "upstream"},
			{ID: 2, Name: "微积分(甲)I", CanonicalKey: "微积分(甲)i", DisplayName: "微积分（甲）Ⅰ", Source: "upstream"},
			{ID: 3, Name: "微积分（甲）Ⅱ", CanonicalKey: "微积分(甲)ii", DisplayName: "微积分（甲）Ⅱ", Source: "upstream"},
			{ID: 4, Name: "线性代数（乙）", CanonicalKey: "线性代数(乙)", DisplayName: "线性代数（乙）", Source: "upstream"},
			{ID: 5, Name: "线性代数Ⅱ（H）", CanonicalKey: "线性代数ii(h)", DisplayName: "线性代数Ⅱ（H）", Source: "upstream"},
			{ID: 6, Name: "毛泽东思想和中国特色社会主义理论体系概论（H）", CanonicalKey: "毛泽东思想和中国特色社会主义理论体系概论(h)", DisplayName: "毛泽东思想和中国特色社会主义理论体系概论（H）", Source: "upstream"},
			{ID: 7, Name: "马克思主义基本原理", CanonicalKey: "马克思主义基本原理", DisplayName: "马克思主义基本原理", Source: "upstream"},
			{ID: 8, Name: "大学物理（甲）Ⅰ", CanonicalKey: "大学物理(甲)i", DisplayName: "大学物理（甲）Ⅰ", Source: "upstream"},
			{ID: 9, Name: "高级数据结构与算法分析", CanonicalKey: "高级数据结构与算法分析", DisplayName: "高级数据结构与算法分析", Source: "upstream"},
			{ID: 10, Name: "C程序设计基础及实验", CanonicalKey: "c程序设计基础及实验", DisplayName: "C程序设计基础及实验", Source: "upstream"},
			{ID: 11, Name: "Python程序设计", CanonicalKey: "python程序设计", DisplayName: "Python程序设计", Code: "CS101", Source: "upstream"},
			{ID: 12, Name: "RISC-V应用开发", CanonicalKey: "risc-v应用开发", DisplayName: "RISC-V应用开发", Source: "upstream"},
		},
		Links: []store.SearchLinkRow{
			{TeacherTID: int64Ptr(777), CourseID: 1, CourseName: "微积分（甲）Ⅰ", GPAMean: floatPtr(4.10), SampleCount: 600},
			{TeacherTID: int64Ptr(1307), CourseID: 1, CourseName: "微积分（甲）Ⅰ", GPAMean: floatPtr(3.95), SampleCount: 420},
			{TeacherTID: int64Ptr(1307), CourseID: 3, CourseName: "微积分（甲）Ⅱ", GPAMean: floatPtr(3.88), SampleCount: 310},
			{TeacherTID: int64Ptr(100), CourseID: 10, CourseName: "C程序设计基础及实验", GPAMean: floatPtr(4.25), SampleCount: 900},
			{TeacherTID: int64Ptr(2014), CourseID: 9, CourseName: "高级数据结构与算法分析", GPAMean: floatPtr(4.05), SampleCount: 520},
			{TeacherTID: int64Ptr(1902), CourseID: 10, CourseName: "C程序设计基础及实验", GPAMean: floatPtr(4.30), SampleCount: 350},
			{TeacherTID: int64Ptr(3253), CourseID: 11, CourseName: "Python程序设计", GPAMean: floatPtr(4.15), SampleCount: 210},
		},
	})
}

func TestTeacherSearchRecallAndRanking(t *testing.T) {
	eng := sampleEngine()

	cases := []struct {
		name      string
		query     string
		wantFirst string
		wantAny   string
	}{
		{"exact Chinese", "陈越", "陈越", "陈越"},
		{"exact TID", "1902", "陈建海", "陈建海"},
		{"full pinyin", "chenjianhai", "陈建海", "陈建海"},
		{"spaced pinyin", "chen jian hai", "陈建海", "陈建海"},
		{"initials", "cjh", "陈建海", "陈建海"},
		{"mixed syllable+initials", "chenjh", "陈建海", "陈建海"},
		{"mixed Hanzi+initials", "陈jh", "陈建海", "陈建海"},
		{"mixed Hanzi+pinyin", "陈jianhai", "陈建海", "陈建海"},
		{"subsequence Chinese", "陈海", "陈建海", "陈建海"},
		{"strip honorific", "翁恺老师", "翁恺", "翁恺"},
		{"homophone typo", "翁凯", "翁恺", "翁恺"},
		{"homophone 3-char", "陈健海", "陈建海", "陈建海"},
		{"fuzzy pinyin eng->en", "wenkai", "翁恺", "翁恺"},
		{"fuzzy pinyin ch->c", "cenjianhai", "陈建海", "陈建海"},
		{"fuzzy pinyin sh->s", "senhong", "沈红", "沈红"},
		{"latin transposition typo", "wengaki", "翁恺", "翁恺"},
		{"polyphone surname 曾 zeng", "zengchao", "曾超", "曾超"},
		{"polyphone surname 曾 zc", "zc", "曾超", "曾超"},
		{"polyphone surname 曾 ceng fallback", "cengchao", "曾超", "曾超"},
		{"polyphone surname 单 shan", "shanyan", "单岩", "单岩"},
		{"polyphone surname 单 sy", "sy", "单岩", "单岩"},
		{"polyphone surname 仇 qiu", "qiumin", "仇旻", "仇旻"},
		{"polyphone surname 仇 qm", "qm", "仇旻", "仇旻"},
		{"English initials", "mc", "Mario Circelli", "Mario Circelli"},
		{"English last name", "circelli", "Mario Circelli", "Mario Circelli"},
		{"bilingual CJK initials", "wfl", "WU FULAN（武福兰）", "WU FULAN（武福兰）"},
		{"multi-token disambiguate college", "张丰 地球", "张丰", "张丰"},
		{"multi-token college alias 计院", "张丰 计院", "张丰", "张丰"},
		{"multi-token name + course", "陈建海 C语言", "陈建海", "陈建海"},
		{"cross-recall teacher by course", "微积分", "苏德矿", "卢兴江"},
		{"cross-recall teacher by course alias", "ads", "陈越", "陈越"},
		{"college alias recall", "生仪", "曾超", "曾超"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, ok := eng.SearchTeachers(store.SearchFilter{Query: tc.query, Limit: 10})
			if !ok {
				t.Fatal("engine not ready")
			}
			if len(res.Teachers) == 0 {
				t.Fatalf("query %q returned 0 teachers, want %q", tc.query, tc.wantFirst)
			}
			if tc.wantFirst != "" && res.Teachers[0].Name != tc.wantFirst {
				t.Errorf("query %q top hit = %q (%s), want %q (all=%v)",
					tc.query, res.Teachers[0].Name, res.Teachers[0].College, tc.wantFirst, names(res.Teachers))
			}
			if tc.wantAny != "" {
				found := false
				for _, hit := range res.Teachers {
					if hit.Name == tc.wantAny {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("query %q missing %q in %v", tc.query, tc.wantAny, names(res.Teachers))
				}
			}
		})
	}

	// Verify multi-token college disambiguation actually picks the right 张丰!
	resCS, _ := eng.SearchTeachers(store.SearchFilter{Query: "张丰 计院", Limit: 5})
	if len(resCS.Teachers) != 1 || resCS.Teachers[0].TID != "3253" {
		t.Fatalf("张丰 计院 = %+v, want only TID 3253", resCS.Teachers)
	}
	resGeo, _ := eng.SearchTeachers(store.SearchFilter{Query: "张丰 地科", Limit: 5})
	if len(resGeo.Teachers) != 1 || resGeo.Teachers[0].TID != "1882" {
		t.Fatalf("张丰 地科 = %+v, want only TID 1882", resGeo.Teachers)
	}
}

func TestCourseAndCollegeSearchRecall(t *testing.T) {
	eng := sampleEngine()

	courseCases := []struct {
		query string
		want  string
	}{
		{"微积分1", "微积分（甲）Ⅰ"},
		{"微积分甲1", "微积分（甲）Ⅰ"},
		{"微积分(甲)I", "微积分（甲）Ⅰ"},
		{"微甲", "微积分（甲）Ⅰ"},
		{"微甲2", "微积分（甲）Ⅱ"},
		{"高数2", "微积分（甲）Ⅱ"},
		{"wjf", "微积分（甲）Ⅰ"},
		{"线代乙", "线性代数（乙）"},
		{"线代2", "线性代数Ⅱ（H）"},
		{"毛概", "毛泽东思想和中国特色社会主义理论体系概论（H）"},
		{"毛概h", "毛泽东思想和中国特色社会主义理论体系概论（H）"},
		{"mg", "毛泽东思想和中国特色社会主义理论体系概论（H）"},
		{"马原", "马克思主义基本原理"},
		{"大物", "大学物理（甲）Ⅰ"},
		{"大物1", "大学物理（甲）Ⅰ"},
		{"ads", "高级数据结构与算法分析"},
		{"c语言", "C程序设计基础及实验"},
		{"CS101", "Python程序设计"},
		{"pyhton", "Python程序设计"},
		{"RISC-V", "RISC-V应用开发"},
	}

	for _, tc := range courseCases {
		hits, ok := eng.SearchCourses(tc.query, 10)
		if !ok || len(hits) == 0 {
			t.Errorf("SearchCourses(%q) returned 0 hits, want %q", tc.query, tc.want)
			continue
		}
		found := false
		for _, h := range hits {
			if h.Name == tc.want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("SearchCourses(%q) = %v, missing %q", tc.query, courseNames(hits), tc.want)
		}
	}

	// College alias recall
	for q, want := range map[string]string{
		"计院": "计算机科学与技术学院",
		"信电": "信息与电子工程学院",
		"生仪": "生物医学工程与仪器科学学院",
		"海宁": "国际联合学院",
		"数院": "数学科学学院",
	} {
		cols, _ := eng.SearchColleges(q, 5)
		if len(cols) == 0 || cols[0] != want {
			t.Errorf("SearchColleges(%q) = %v, want first %q", q, cols, want)
		}
	}
}

func names(list []store.TeacherHit) []string {
	out := make([]string, len(list))
	for i, t := range list {
		out[i] = t.Name
	}
	return out
}

func courseNames(list []store.CourseHit) []string {
	out := make([]string, len(list))
	for i, c := range list {
		out[i] = c.Name
	}
	return out
}

func TestCourseCatalogSearchAndFilter(t *testing.T) {
	eng := NewFromData(&store.SearchSnapshotData{
		Courses: []store.SearchCourseRow{
			{
				ID: 1, Name: "创业启程", CanonicalKey: "创业启程", DisplayName: "创业启程",
				Code: "MGMT0306G", OldCode: "031P0020", AllCodes: []string{"MGMT0306G", "031P0020"},
				College: "管理学院", Credits: floatPtr(2.0), WeeklyHours: "2.0-0.0",
				Category: "通识选修", GeneralGroup: "当代社会", GeneralBadge: "普通通识课程",
				CertTypes: []string{"创新创业类"}, LatestTerm: "2026-2027 春夏", Source: "upstream",
			},
			{
				ID: 2, Name: "丝绸之路艺术", CanonicalKey: "丝绸之路艺术", DisplayName: "丝绸之路艺术",
				Code: "SAA0901G", OldCode: "0412S011", AllCodes: []string{"SAA0901G", "0412S011"},
				College: "艺术与考古学院", Credits: floatPtr(3.0), WeeklyHours: "2.0-2.0",
				Category: "通识选修", GeneralGroup: "文艺审美", GeneralBadge: "通识核心课程",
				CertTypes: []string{"美育类"}, LatestTerm: "2026-2027 春夏", Source: "upstream",
			},
			{
				ID: 3, Name: "热学", CanonicalKey: "热学", DisplayName: "热学",
				Code: "PHY1009G", OldCode: "061B0200", AllCodes: []string{"PHY1009G", "061B0200", "PHY1009GZ"},
				College: "物理学院", Credits: floatPtr(3.0), WeeklyHours: "3.0-0.0",
				Category: "通识必修", ProgramTags: []string{"竺院"}, LatestTerm: "2026-2027 春夏", Source: "upstream",
			},
		},
	})

	// Search by new code, old code, secondary code, cert shorthand
	for _, tc := range []struct {
		q, want string
	}{
		{"MGMT0306G", "创业启程"},
		{"031P0020", "创业启程"},
		{"PHY1009GZ", "热学"},
		{"双创", "创业启程"},
		{"美育", "丝绸之路艺术"},
		{"通识核心", "丝绸之路艺术"},
	} {
		hits, ok := eng.SearchCourses(tc.q, 5)
		if !ok || len(hits) == 0 || hits[0].Name != tc.want {
			t.Errorf("SearchCourses(%q) = %v, want top %q", tc.q, courseNames(hits), tc.want)
		}
	}

	// Structured filters
	res, ok := eng.SearchCoursesFiltered(store.CourseSearchFilter{Cert: "双创", Limit: 10})
	if !ok || res.Total != 1 || res.Courses[0].Name != "创业启程" {
		t.Errorf("filter Cert=双创 got %+v", res)
	}
	res, ok = eng.SearchCoursesFiltered(store.CourseSearchFilter{GeneralBadge: "通识核心", Limit: 10})
	if !ok || res.Total != 1 || res.Courses[0].Name != "丝绸之路艺术" {
		t.Errorf("filter GeneralBadge=通识核心 got %+v", res)
	}
	res, ok = eng.SearchCoursesFiltered(store.CourseSearchFilter{Tag: "竺院", Limit: 10})
	if !ok || res.Total != 1 || res.Courses[0].Name != "热学" {
		t.Errorf("filter Tag=竺院 got %+v", res)
	}
}

func BenchmarkSearchEngine10K(b *testing.B) {
	// Realistic ZJU production scale: 10,300 teachers, 5,400 courses, 20,000 links
	surnames := []string{"陈", "张", "王", "李", "刘", "杨", "黄", "赵", "吴", "周", "曾", "单", "仇", "沈", "林", "徐", "孙", "胡", "朱", "高"}
	given := []string{"建海", "越", "丰", "红", "恺", "超", "岩", "旻", "华", "明", "伟", "芳", "娜", "静", "敏", "磊", "强", "军", "洋", "杰"}
	colleges := []string{"计算机科学与技术学院", "数学科学学院", "信息与电子工程学院", "医学院", "电气工程学院", "光电科学与工程学院", "物理学系", "机械工程学院"}

	data := &store.SearchSnapshotData{
		Teachers: make([]store.SearchTeacherRow, 10300),
		Courses:  make([]store.SearchCourseRow, 5400),
		Links:    make([]store.SearchLinkRow, 20000),
	}
	for i := range data.Teachers {
		n := surnames[i%len(surnames)] + given[(i/len(surnames))%len(given)]
		sc := 6.0 + float64(i%40)/10.0
		data.Teachers[i] = store.SearchTeacherRow{
			TID:          int64(i + 1),
			Name:         n,
			DisplayName:  n,
			College:      colleges[i%len(colleges)],
			Score:        &sc,
			RatingCount:  i % 500,
			CommentCount: i % 200,
		}
	}
	for i := range data.Courses {
		cn := fmt.Sprintf("高等课程示例%d（甲）Ⅰ", i)
		data.Courses[i] = store.SearchCourseRow{
			ID:           int64(i + 1),
			Name:         cn,
			CanonicalKey: cn,
			DisplayName:  cn,
		}
	}
	for i := range data.Links {
		tid := int64((i % 10300) + 1)
		g := 3.5 + float64(i%15)/10.0
		data.Links[i] = store.SearchLinkRow{
			TeacherTID:  &tid,
			CourseID:    int64((i % 5400) + 1),
			CourseName:  data.Courses[i%5400].Name,
			GPAMean:     &g,
			SampleCount: (i % 300) + 10,
		}
	}

	eng := NewFromData(data)
	queries := []string{"陈建海", "cjh", "chenjh", "翁凯", "微积分", "张丰 计院", "wengaki"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		q := queries[i%len(queries)]
		eng.SearchTeachers(store.SearchFilter{Query: q, Limit: 24})
		eng.SearchCourses(q, 8)
		eng.SearchColleges(q, 5)
	}
}
