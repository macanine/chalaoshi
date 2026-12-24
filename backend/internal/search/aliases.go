package search

import "strings"

type aliasRule struct {
	match   string
	aliases []string
}

// courseAliasRules maps ZJU canonical course name substrings to widely used student nicknames,
// English abbreviations, and pinyin shortcuts.
var courseAliasRules = []aliasRule{
	{match: "毛泽东思想", aliases: []string{"毛概", "maogai", "mg"}},
	{match: "马克思主义基本原理", aliases: []string{"马原", "mayuan", "my"}},
	{match: "中国近现代史", aliases: []string{"近代史", "史纲", "jds", "sg", "jindaishi", "shigang"}},
	{match: "思想道德", aliases: []string{"思修", "sixiu", "sx"}},
	{match: "习近平新时代", aliases: []string{"习概", "习思想", "xigai", "xg"}},
	{match: "形势与政策", aliases: []string{"形策", "xingce", "xc"}},
	{match: "军事理论", aliases: []string{"军理", "junli", "jl"}},
	{match: "微积分", aliases: []string{"高数", "gaoshu", "gs", "calculus", "wjf"}},
	{match: "微积分甲", aliases: []string{"微甲", "weijia", "wj"}},
	{match: "微积分乙", aliases: []string{"微乙", "weiyi", "wy"}},
	{match: "微积分丙", aliases: []string{"微丙", "weibing"}},
	{match: "数学分析", aliases: []string{"数分", "shufen", "sf"}},
	{match: "线性代数", aliases: []string{"线代", "xiandai", "xd", "linearalgebra"}},
	{match: "高等代数", aliases: []string{"高代", "gaodai", "gd"}},
	{match: "概率论", aliases: []string{"概统", "gaitong", "gt", "probability"}},
	{match: "常微分方程", aliases: []string{"常微", "changwei", "ode"}},
	{match: "偏微分方程", aliases: []string{"偏微", "pianwei", "pde"}},
	{match: "复变函数", aliases: []string{"复变", "fubian"}},
	{match: "离散数学", aliases: []string{"离散", "lisan", "dm"}},
	{match: "大学物理", aliases: []string{"大物", "dawu", "dw", "physics"}},
	{match: "大学英语", aliases: []string{"大英", "daying", "dy"}},
	{match: "c程序设计", aliases: []string{"c语言", "cyuyan", "程算", "chengsuan"}},
	{match: "程序设计基础", aliases: []string{"c语言", "cyuyan", "程算", "chengsuan", "程基"}},
	{match: "数据结构基础", aliases: []string{"fds", "数构", "sjjg"}},
	{match: "高级数据结构", aliases: []string{"ads", "高数构", "gjsjjg"}},
	{match: "数据结构", aliases: []string{"sjjg", "ds", "数构"}},
	{match: "计算机组成", aliases: []string{"计组", "jizu", "co"}},
	{match: "计算机体系结构", aliases: []string{"体结", "ca", "体系结构"}},
	{match: "计算机网络", aliases: []string{"计网", "jiwang", "cn"}},
	{match: "操作系统", aliases: []string{"os", "czxt"}},
	{match: "数据库", aliases: []string{"db", "dbs", "sjk"}},
	{match: "编译原理", aliases: []string{"编译", "compiler", "byyl"}},
	{match: "面向对象", aliases: []string{"oop", "mxdx"}},
	{match: "软件工程", aliases: []string{"软工", "se", "rg"}},
	{match: "计算机图形学", aliases: []string{"计图", "cg", "图形学"}},
	{match: "信息安全", aliases: []string{"信安", "infosec"}},
	{match: "数字逻辑", aliases: []string{"数逻", "dd", "shuluo"}},
	{match: "数字电路", aliases: []string{"数电", "shudian"}},
	{match: "模拟电子", aliases: []string{"模电", "modian"}},
	{match: "电路与电子", aliases: []string{"电电", "电路", "dldz"}},
	{match: "信号与系统", aliases: []string{"信号", "xinhaoyuxitong"}},
	{match: "自动控制", aliases: []string{"自控", "zikong"}},
	{match: "理论力学", aliases: []string{"理力", "lili"}},
	{match: "材料力学", aliases: []string{"材力", "caili"}},
	{match: "流体力学", aliases: []string{"流力", "liuli"}},
	{match: "工程热力学", aliases: []string{"工热", "gongre"}},
	{match: "有机化学", aliases: []string{"有机", "youji"}},
	{match: "无机化学", aliases: []string{"无机", "wuji"}},
	{match: "物理化学", aliases: []string{"物化", "wuhua"}},
	{match: "分析化学", aliases: []string{"分化", "fenhua"}},
	{match: "生物化学", aliases: []string{"生化", "shenghua"}},
	{match: "人工智能", aliases: []string{"ai", "rgzn"}},
	{match: "机器学习", aliases: []string{"ml", "jqxx"}},
	{match: "深度学习", aliases: []string{"dl", "sdxx"}},
	{match: "微观经济学", aliases: []string{"微经", "weijing"}},
	{match: "宏观经济学", aliases: []string{"宏经", "hongjing"}},
	{match: "财务管理", aliases: []string{"财管", "caiguan"}},
	{match: "python", aliases: []string{"py", "蟒蛇"}},
}

// collegeAliasRules maps ZJU college names to common campus abbreviations.
var collegeAliasRules = []aliasRule{
	{match: "计算机科学与技术", aliases: []string{"计院", "计算机", "cs", "jiyuan", "jy"}},
	{match: "信息与电子工程", aliases: []string{"信电", "isee", "xindian", "xd"}},
	{match: "控制科学与工程", aliases: []string{"控院", "控制", "cse", "kongyuan", "kz"}},
	{match: "光电科学与工程", aliases: []string{"光电", "guangdian", "gd"}},
	{match: "电气工程", aliases: []string{"电气", "ee", "dianqi", "dq"}},
	{match: "建筑工程", aliases: []string{"建工", "jiangong", "jg"}},
	{match: "生物医学工程与仪器", aliases: []string{"生仪", "bme", "shengyi", "sy"}},
	{match: "生物系统工程与食品", aliases: []string{"生工食品", "食品", "sgsp"}},
	{match: "化学工程与生物工程", aliases: []string{"化工", "huagong", "hg"}},
	{match: "机械工程", aliases: []string{"机械", "机院", "me", "jixie", "jx"}},
	{match: "能源工程", aliases: []string{"能源", "能院", "nengyuan", "ny"}},
	{match: "材料科学与工程", aliases: []string{"材料", "mse", "cailiao", "cl"}},
	{match: "环境与资源", aliases: []string{"环资", "huanzi", "hz"}},
	{match: "农业与生物技术", aliases: []string{"农学院", "农院", "nongxueyuan"}},
	{match: "外国语言文化", aliases: []string{"外院", "外语", "waiyuan", "wy"}},
	{match: "传媒与国际文化", aliases: []string{"传媒", "chuanmei", "cm"}},
	{match: "公共管理", aliases: []string{"公管", "gongguan", "gg"}},
	{match: "公共体育与艺术", aliases: []string{"体艺部", "公体", "体育", "tiyibu", "tyb"}},
	{match: "马克思主义", aliases: []string{"马院", "mayuan", "my"}},
	{match: "思想政治理论", aliases: []string{"马院", "思政部", "sizheng"}},
	{match: "光华法学院", aliases: []string{"法学院", "光华", "faxueyuan", "fxy"}},
	{match: "法学院", aliases: []string{"光华", "法学", "fxy"}},
	{match: "航空航天", aliases: []string{"航院", "航天", "航空", "hangyuan", "hy"}},
	{match: "心理与行为科学", aliases: []string{"心理", "xinli", "xl"}},
	{match: "高分子科学", aliases: []string{"高分子", "gaofenzi", "gfz"}},
	{match: "国际联合学院", aliases: []string{"海宁", "zjui", "zje", "ibs", "haining"}},
	{match: "软件学院", aliases: []string{"软院", "软件", "ruanyuan", "ry"}},
	{match: "管理学院", aliases: []string{"管院", "管理", "guanyuan", "gy"}},
	{match: "经济学院", aliases: []string{"经院", "经济", "jingyuan", "jy"}},
	{match: "数学科学", aliases: []string{"数院", "数科院", "数学", "shuyuan", "sy"}},
	{match: "物理学", aliases: []string{"物院", "物理", "wuyuan", "wl"}},
	{match: "化学系", aliases: []string{"化学", "化院", "huaxue", "hx"}},
	{match: "医学院", aliases: []string{"浙医", "医学", "yixueyuan", "yxy"}},
	{match: "药学院", aliases: []string{"药院", "药学", "yaoxueyuan"}},
	{match: "动物科学", aliases: []string{"动科", "dongke", "dk"}},
	{match: "海洋学院", aliases: []string{"海洋", "舟山", "haiyang"}},
	{match: "地球科学", aliases: []string{"地科", "dike", "dk"}},
	{match: "教育学院", aliases: []string{"教院", "教育", "jiaoyuan"}},
	{match: "生命科学", aliases: []string{"生科", "生科院", "shengke", "sk"}},
	{match: "人文学院", aliases: []string{"人文", "renwen", "rw"}},
	{match: "竺可桢学院", aliases: []string{"竺院", "ckc", "zhuyuan", "zy"}},
	{match: "艺术与考古", aliases: []string{"艺考", "艺术", "考古", "yikao"}},
}

// queryCoursePrefixExpansions expands popular ZJU course abbreviations when combined with
// suffixes (e.g. "高数2" -> "微积分2", "线代甲" -> "线性代数甲", "毛概h" -> "毛泽东思想h").
var queryCoursePrefixExpansions = []struct {
	prefix string
	target string
}{
	{"高数", "微积分"},
	{"微甲", "微积分甲"},
	{"微乙", "微积分乙"},
	{"微丙", "微积分丙"},
	{"线代", "线性代数"},
	{"大物", "大学物理"},
	{"大英", "大学英语"},
	{"数分", "数学分析"},
	{"高代", "高等代数"},
	{"概统", "概率论"},
	{"常微", "常微分方程"},
	{"偏微", "偏微分方程"},
	{"复变", "复变函数"},
	{"毛概", "毛泽东思想"},
	{"马原", "马克思主义基本原理"},
	{"思修", "思想道德"},
	{"近代史", "中国近现代史"},
	{"史纲", "中国近现代史"},
	{"习概", "习近平新时代"},
	{"形策", "形势与政策"},
	{"军理", "军事理论"},
	{"计组", "计算机组成"},
	{"计网", "计算机网络"},
	{"数电", "数字电路"},
	{"数逻", "数字逻辑"},
	{"模电", "模拟电子"},
	{"c语言", "c程序设计"},
	{"程算", "程序设计"},
	{"数构", "数据结构"},
}

func expandCourseQueryKey(key string) string {
	for _, rule := range queryCoursePrefixExpansions {
		if strings.HasPrefix(key, rule.prefix) && len(key) > len(rule.prefix) {
			return rule.target + key[len(rule.prefix):]
		}
	}
	return ""
}

func courseAliasesFor(searchKey string) []string {
	var out []string
	for _, r := range courseAliasRules {
		if strings.Contains(searchKey, r.match) {
			out = appendUniqueStrings(out, r.aliases, 24)
		}
	}
	return out
}

func collegeAliasesFor(college string) []string {
	lower := strings.ToLower(college)
	var out []string
	for _, r := range collegeAliasRules {
		if strings.Contains(lower, r.match) {
			out = appendUniqueStrings(out, r.aliases, 16)
		}
	}
	return out
}

// isExcludedFromHotCourses matches internship/thesis courses excluded from default empty-query course browse.
var excludedHotCourseTerms = []string{
	"毕业论文", "毕业设计", "毕业实习", "专业实习", "生产实习",
	"认知实习", "社会实践", "社会调查", "读书报告", "科研训练",
	"暑期实践", "军训",
}

func isExcludedFromHotCourses(name string) bool {
	for _, term := range excludedHotCourseTerms {
		if strings.Contains(name, term) {
			return true
		}
	}
	return false
}
