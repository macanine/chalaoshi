package normalize

import "testing"

func TestCourseCanonicalKey(t *testing.T) {
	groups := [][]string{
		{"计算机科学基础（A）", "计算机科学基础（A)", "计算机科学基础(A)", "计算机科学基础 ( A )"},
		{"毕业设计（论文）", "毕业设计 (论文)", "毕业设计(论文)"},
		{"数学分析（甲）II（H）", "数学分析（甲）Ⅱ（H）"},
		{"代数学 I", "代数学Ⅰ", "代数学I"},
		{"运动专项理论与实践 IV", "运动专项理论与实践Ⅳ", "运动专项理论与实践IV"},
		{"武术(初级：以拳术为主）", "武术（初级：以拳术为主）", "武术(初级:以拳术为主)"},
		{"PRINCIPLE OF CHEMICAL ENGINEERING B", "Principle of Chemical Engineering B"},
		{"中国画创作Ⅱ", "中国画创作 Ⅱ"},
		{"西方哲学史I：西方古代哲学", "西方哲学史Ⅰ：西方古代哲学"},
		{"游泳\u3000(初级班）", "游泳（初级班）"},
	}
	for _, g := range groups {
		want := CourseCanonicalKey(g[0])
		if want == "" {
			t.Fatalf("empty key for %q", g[0])
		}
		for _, item := range g[1:] {
			got := CourseCanonicalKey(item)
			if got != want {
				t.Errorf("CourseCanonicalKey(%q) = %q, want %q (same as %q)", item, got, want, g[0])
			}
		}
	}

	// Distinct courses must stay distinct.
	if CourseCanonicalKey("微积分（甲）Ⅰ") == CourseCanonicalKey("微积分（甲）Ⅱ") {
		t.Error("expected Ⅰ and Ⅱ to produce distinct keys")
	}
	if CourseCanonicalKey("材料力学（甲）") == CourseCanonicalKey("材料力学（乙）") {
		t.Error("expected 甲 and 乙 to produce distinct keys")
	}
}

func TestCourseDisplayName(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"计算机科学基础（A)", "计算机科学基础（A）"},
		{"计算机科学基础(A)", "计算机科学基础（A）"},
		{"毕业设计 (论文)", "毕业设计（论文）"},
		{"毕业设计(论文)", "毕业设计（论文）"},
		{"游泳(初级班）", "游泳（初级班）"},
		{"武术(初级：以拳术为主）", "武术（初级：以拳术为主）"},
		{"数学分析（甲）II（H）", "数学分析（甲）Ⅱ（H）"},
		{"数学分析（甲）Ⅰ（H）", "数学分析（甲）Ⅰ（H）"},
		{"代数学 I", "代数学Ⅰ"},
		{"中国画创作 Ⅱ", "中国画创作Ⅱ"},
		{"中级汉语精读 Ⅲ", "中级汉语精读Ⅲ"},
		{"中级汉语精读 IV", "中级汉语精读Ⅳ"},
		{"运动专项理论与实践 IV", "运动专项理论与实践Ⅳ"},
		{"运动专项理论与实践 V", "运动专项理论与实践Ⅴ"},
		{"材料性能（I）", "材料性能（Ⅰ）"},
		{"大学英语(预备级)Ⅰ", "大学英语（预备级）Ⅰ"},
		{"日语视听说Ⅰ(甲)", "日语视听说Ⅰ（甲）"},
		{"西方哲学史I：西方古代哲学", "西方哲学史Ⅰ：西方古代哲学"},
		{"古建筑史:从起源到新古典主义", "古建筑史：从起源到新古典主义"},
		{"企业资源规划(ERP)", "企业资源规划（ERP）"},
		{"智能物联网(AIoT)系统设计", "智能物联网（AIoT）系统设计"},
		{"RISC-V应用开发", "RISC-V应用开发"},
		{"人工智能基础（A）", "人工智能基础（A）"},
		{"体育训练与比赛（B类队-乒乓球）", "体育训练与比赛（B类队-乒乓球）"},
		{"Medical Chinese Ⅰ", "Medical Chinese Ⅰ"},
		{"Integrated Traditional Chinese and Western Medicine", "Integrated Traditional Chinese and Western Medicine"},
		{"创业实践：从0到1", "创业实践：从0到1"},
		{"\u200b  大学物理\u3000(甲)Ⅰ  ", "大学物理（甲）Ⅰ"},
	}
	for _, tc := range cases {
		if got := CourseDisplayName(tc.in); got != tc.want {
			t.Errorf("CourseDisplayName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTeacherNormalize(t *testing.T) {
	if got := TeacherDisplayName("Thomas\u3000Pahtz"); got != "Thomas Pahtz" {
		t.Errorf("got %q", got)
	}
	if got := TeacherDisplayName("Vigouroux Mathias (魏玛蒂）"); got != "Vigouroux Mathias（魏玛蒂）" {
		t.Errorf("got %q", got)
	}
	if got := TeacherDisplayName("李康（Kang Lee)"); got != "李康（Kang Lee）" {
		t.Errorf("got %q", got)
	}
	if got := TeacherDisplayName("SHAOCAI YU (俞绍才）"); got != "SHAOCAI YU（俞绍才）" {
		t.Errorf("got %q", got)
	}

	matchPairs := [][2]string{
		{"NAOKOKUMADA", "NAOKO KUMADA"},
		{"AlvaroLopezDelRio", "Alvaro Lopez Del Rio"},
		{"WUFULAN（武福兰）", "WU FULAN（武福兰）"},
		{"李康（KangLee)", "李康（Kang Lee)"},
		{"Thomas\u3000Pahtz", "Thomas Pahtz"},
	}
	for _, p := range matchPairs {
		if a, b := TeacherMatchKey(p[0]), TeacherMatchKey(p[1]); a != b {
			t.Errorf("TeacherMatchKey(%q)=%q != TeacherMatchKey(%q)=%q", p[0], a, p[1], b)
		}
	}
}
