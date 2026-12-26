package store

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// TeacherMergePair specifies an approved duplicate teacher merge (alias -> canonical).
type TeacherMergePair struct {
	CanonicalTID     int64
	AliasTID         int64
	Reason           string
	PreferredCollege string // optional: update canonical teacher's college to current active department
}

// ApprovedTeacherMerges lists the explicitly approved duplicate teacher consolidations.
// (孙洁 5705/6375 is intentionally excluded per user instruction.)
var ApprovedTeacherMerges = []TeacherMergePair{
	{CanonicalTID: 1498, AliasTID: 4963, Reason: "苏振华（传媒与国际文化学院）拆号合并"},
	{CanonicalTID: 2282, AliasTID: 5790, Reason: "王枫（数学科学学院）拆号合并"},
	{CanonicalTID: 160, AliasTID: 6094, Reason: "刘悦（外国语言文化与国际交流学院）空壳归并"},
	{CanonicalTID: 7683, AliasTID: 6356, Reason: "方伟杰（药学院）空壳归并"},
	{CanonicalTID: 7767, AliasTID: 5776, Reason: "汪海峰（新农村发展研究院）空壳归并"},
	{CanonicalTID: 6950, AliasTID: 6535, Reason: "王楠（海洋学院）空壳归并"},
	{CanonicalTID: 6824, AliasTID: 6468, Reason: "陈峰（医学院）空壳归并"},
	{CanonicalTID: 7393, AliasTID: 5965, Reason: "黄昕（医学院）空壳归并"},
	{CanonicalTID: 7278, AliasTID: 7420, Reason: "王燕（环境与资源学院）双空壳归并"},
	// Foreign/English-name teachers split by college rename or casing/whitespace differences
	{CanonicalTID: 3686, AliasTID: 9221, Reason: "Timothy John Osborne（学院更名/全大写）拆号合并"},
	{CanonicalTID: 4865, AliasTID: 9218, Reason: "Mario Circelli（学院更名/全大写）拆号合并"},
	{CanonicalTID: 4319, AliasTID: 9223, Reason: "Zaki Beydoun（学院更名/全大写）拆号合并"},
	{CanonicalTID: 1492, AliasTID: 9288, Reason: "Imran Haider Shamsi（全大写）拆号合并"},
	{CanonicalTID: 5179, AliasTID: 9230, Reason: "Therese Hesketh（全大写）拆号合并"},
	{CanonicalTID: 7105, AliasTID: 9418, Reason: "Horiuchi Toshio（学院更名/全大写）拆号合并"},
	{CanonicalTID: 6126, AliasTID: 8537, Reason: "Thomas Pahtz（全角空格/大小写）拆号合并"},
	{CanonicalTID: 7795, AliasTID: 9365, Reason: "Xin Gu（全大写）拆号合并"},
	{CanonicalTID: 8902, AliasTID: 9364, Reason: "SongHa Joo（空格差异）拆号合并"},

	// 2026-12 verified same-email / bilingual / empty-college duplicates
	{CanonicalTID: 6412, AliasTID: 6020, Reason: "徐浩（空学院/体艺部）拆号合并"},
	{CanonicalTID: 846, AliasTID: 7824, Reason: "贾晓静/XIAOJING JIA（同邮箱 jiaxiaojing@zju.edu.cn）拆号合并"},
	{CanonicalTID: 2916, AliasTID: 9279, Reason: "张朋/PENG ZHANG（同邮箱 pengz@zju.edu.cn）拆号合并"},
	{CanonicalTID: 7907, AliasTID: 9276, Reason: "周如鸿/RUHONG ZHOU（同邮箱 rhzhou@zju.edu.cn）拆号合并"},
	{CanonicalTID: 6164, AliasTID: 3344, Reason: "傅柏平/付柏平（同邮箱 fbp@zju.edu.cn）拆号合并"},
	{CanonicalTID: 6994, AliasTID: 9293, Reason: "吉晨/Chen Ji（中英双语）拆号合并"},
	{CanonicalTID: 8875, AliasTID: 9294, Reason: "李忠贤/LEE CHOONGHYUN（中英双语）拆号合并"},

	// VLSI 研究所（电气工程学院 -> 信息与电子工程学院）
	{CanonicalTID: 5171, AliasTID: 4873, Reason: "陈宏（VLSI 电气/信电沿革）拆号合并"},
	{CanonicalTID: 4828, AliasTID: 1268, Reason: "沈海斌（VLSI 电气/信电沿革）拆号合并"},
	{CanonicalTID: 3826, AliasTID: 1632, Reason: "史峥（同邮箱 shiz@vlsi.zju.edu.cn）拆号合并"},
	{CanonicalTID: 2594, AliasTID: 4716, Reason: "赵梦恋（同邮箱 zhaoml@vlsi.zju.edu.cn）拆号合并", PreferredCollege: "信息与电子工程学院"},
	{CanonicalTID: 4743, AliasTID: 205, Reason: "朱晓雷（VLSI 电气/信电沿革）拆号合并"},
	{CanonicalTID: 4065, AliasTID: 3044, Reason: "虞小鹏（同邮箱 yuxiaopeng@zju.edu.cn）拆号合并"},
	{CanonicalTID: 4838, AliasTID: 2679, Reason: "丁勇（VLSI 电气/信电沿革）拆号合并"},
	{CanonicalTID: 2513, AliasTID: 4886, Reason: "何乐年（VLSI 电气/信电沿革）拆号合并", PreferredCollege: "信息与电子工程学院"},
	{CanonicalTID: 3372, AliasTID: 4427, Reason: "吴晓波（VLSI 电气/信电沿革）拆号合并", PreferredCollege: "信息与电子工程学院"},
	{CanonicalTID: 4184, AliasTID: 1727, Reason: "罗小华（VLSI 电气/信电沿革）拆号合并"},
	{CanonicalTID: 1298, AliasTID: 4575, Reason: "王维维（VLSI 电气/信电沿革）拆号合并", PreferredCollege: "信息与电子工程学院"},
	{CanonicalTID: 4369, AliasTID: 2199, Reason: "竺红卫（VLSI 电气/信电沿革）拆号合并"},
	{CanonicalTID: 3858, AliasTID: 2233, Reason: "谭年熊（VLSI 电气/信电沿革）拆号合并"},

	// 农业经济与管理系（管理学院 -> 公共管理学院）
	{CanonicalTID: 1099, AliasTID: 5047, Reason: "鲁柏祥（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 1046, AliasTID: 4447, Reason: "阮俊华（管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 518, AliasTID: 4759, Reason: "陈随军（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 2113, AliasTID: 4024, Reason: "姚卫红（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 1407, AliasTID: 4393, Reason: "周洁红（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 761, AliasTID: 4722, Reason: "阮建青（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 2745, AliasTID: 4527, Reason: "茅锐（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 3136, AliasTID: 5110, Reason: "张忠根（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 371, AliasTID: 4652, Reason: "金少胜（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 1333, AliasTID: 4698, Reason: "叶春辉（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 4089, AliasTID: 607, Reason: "郭红东（农经系 管院/公管沿革）拆号合并"},
	{CanonicalTID: 3007, AliasTID: 4521, Reason: "卫龙宝（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 2228, AliasTID: 4677, Reason: "梁巧（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 1856, AliasTID: 4676, Reason: "朱允卫（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 3276, AliasTID: 5007, Reason: "陆文聪（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 1440, AliasTID: 4920, Reason: "丁关良（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 2520, AliasTID: 4971, Reason: "杨万江（农经系 管院/公管沿革）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 4079, AliasTID: 541, Reason: "韩洪云（农经系 管院/公管沿革）拆号合并"},

	// 化工机械研究所（化工学院 -> 能源工程学院）
	{CanonicalTID: 4627, AliasTID: 1725, Reason: "刘鹏飞（化机所 化工/能源沿革）拆号合并"},
	{CanonicalTID: 3171, AliasTID: 4551, Reason: "郑传祥（化机所 化工/能源沿革）拆号合并", PreferredCollege: "能源工程学院"},
	{CanonicalTID: 5140, AliasTID: 1555, Reason: "单岩（化机所 化工/能源沿革）拆号合并"},
	{CanonicalTID: 5040, AliasTID: 2816, Reason: "曾胜（化机所 化工/能源沿革）拆号合并"},
	{CanonicalTID: 4815, AliasTID: 1520, Reason: "张志新（化机所 化工/能源沿革）拆号合并"},
	{CanonicalTID: 4507, AliasTID: 256, Reason: "郑津洋（化机所 化工/能源沿革）拆号合并"},
	{CanonicalTID: 5190, AliasTID: 1404, Reason: "刘宝庆（化机所 化工/能源沿革）拆号合并"},
	{CanonicalTID: 768, AliasTID: 4587, Reason: "郑水英（化机所 化工/能源沿革）拆号合并", PreferredCollege: "能源工程学院"},
	{CanonicalTID: 5041, AliasTID: 1106, Reason: "许忠斌（化机所 化工/能源沿革）拆号合并"},
	{CanonicalTID: 4937, AliasTID: 1905, Reason: "吴大转（化机所 化工/能源沿革）拆号合并"},

	// 公共体育与艺术部 <-> 教育学院
	{CanonicalTID: 2109, AliasTID: 4071, Reason: "楼恒阳（体艺部/教育学院沿革）拆号合并"},
	{CanonicalTID: 1455, AliasTID: 3016, Reason: "郑其适（体艺部/教育学院沿革）拆号合并"},
	{CanonicalTID: 1954, AliasTID: 3954, Reason: "徐曼（体艺部/教育学院沿革）拆号合并", PreferredCollege: "公共体育与艺术部"},
	{CanonicalTID: 1248, AliasTID: 4943, Reason: "吴剑（体艺部/教育学院沿革）拆号合并", PreferredCollege: "公共体育与艺术部"},

	// 理学院 -> 数学/化学/地科
	{CanonicalTID: 3295, AliasTID: 4842, Reason: "王秀云（理学院/数学科学学院沿革）拆号合并", PreferredCollege: "数学科学学院"},
	{CanonicalTID: 1199, AliasTID: 3936, Reason: "邬建敏（理学院/化学系沿革）拆号合并", PreferredCollege: "化学系"},
	{CanonicalTID: 566, AliasTID: 4087, Reason: "沈宏（理学院/化学系沿革）拆号合并", PreferredCollege: "化学系"},
	{CanonicalTID: 3217, AliasTID: 4654, Reason: "范杰（理学院/化学系沿革）拆号合并", PreferredCollege: "化学系"},
	{CanonicalTID: 1916, AliasTID: 4975, Reason: "方群（理学院/化学系沿革）拆号合并", PreferredCollege: "化学系"},
	{CanonicalTID: 3872, AliasTID: 1273, Reason: "徐光明（理学院/化学系沿革）拆号合并"},
	{CanonicalTID: 537, AliasTID: 4314, Reason: "汤燕冰（理学院/地球科学学院沿革）拆号合并"},

	// 信息科学与工程学院 -> 计算机/控制
	{CanonicalTID: 2471, AliasTID: 4772, Reason: "杨莹春（信息科学与工程学院/计算机学院沿革）拆号合并"},
	{CanonicalTID: 3462, AliasTID: 4094, Reason: "汤斯亮（信息科学与工程学院/计算机学院沿革）拆号合并"},
	{CanonicalTID: 336, AliasTID: 4425, Reason: "邵健（信息科学与工程学院/计算机学院沿革）拆号合并"},
	{CanonicalTID: 3066, AliasTID: 4946, Reason: "曹峥（信息科学与工程学院/控制学院沿革）拆号合并"},

	// 行政兼职 / 校内研究院 / 农业技术推广中心双号
	{CanonicalTID: 4980, AliasTID: 857, Reason: "徐象国（党办校办/能源工程学院兼职）拆号合并"},
	{CanonicalTID: 1410, AliasTID: 4912, Reason: "何钦铭（继续教育学院/计算机学院兼职）拆号合并", PreferredCollege: "计算机科学与技术学院"},
	{CanonicalTID: 3290, AliasTID: 4172, Reason: "何文炯（社科院/公共管理学院兼职）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 30, AliasTID: 4152, Reason: "王庆文（离退休工作处/传媒学院兼职）拆号合并"},
	{CanonicalTID: 842, AliasTID: 4183, Reason: "郭文刚（监察处/建工学院兼职）拆号合并"},
	{CanonicalTID: 554, AliasTID: 4558, Reason: "姜海（教育学院/信息技术中心兼职）拆号合并"},
	{CanonicalTID: 1547, AliasTID: 4383, Reason: "满丰（党办校办/发展联络办兼职）拆号合并"},
	{CanonicalTID: 1368, AliasTID: 4602, Reason: "陈文智（计算机学院/信息技术中心兼职）拆号合并"},
	{CanonicalTID: 84, AliasTID: 3894, Reason: "汤海旸（生科院/党办校办兼职）拆号合并"},
	{CanonicalTID: 1213, AliasTID: 4285, Reason: "潘炳龙（动科院/农业试验站兼职）拆号合并"},
	{CanonicalTID: 1584, AliasTID: 4138, Reason: "陆飞华（光华法学院/人才工作办兼职）拆号合并"},
	{CanonicalTID: 1548, AliasTID: 3774, Reason: "施青松（计算机学院/信息技术中心兼职）拆号合并"},
	{CanonicalTID: 1468, AliasTID: 3797, Reason: "史晋川（经济学院/党办校办兼职）拆号合并"},
	{CanonicalTID: 2805, AliasTID: 4197, Reason: "王昊（航院/先进技术研究院兼职）拆号合并"},
	{CanonicalTID: 3466, AliasTID: 5088, Reason: "张跃华（社科院/公共管理学院兼职）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 6365, AliasTID: 7328, Reason: "田雨（生仪学院/党办校办兼职）拆号合并"},
	{CanonicalTID: 302, AliasTID: 4192, Reason: "廖敏（农推中心/动物科学学院兼职）拆号合并", PreferredCollege: "动物科学学院"},
	{CanonicalTID: 1718, AliasTID: 4261, Reason: "朱良均（农推中心/动物科学学院兼职）拆号合并", PreferredCollege: "动物科学学院"},
	{CanonicalTID: 3675, AliasTID: 4137, Reason: "赵传贤（党办校办/能源工程学院兼职）拆号合并"},
	{CanonicalTID: 1414, AliasTID: 4559, Reason: "张明方（农学院/农推中心兼职）拆号合并"},
	{CanonicalTID: 2948, AliasTID: 3808, Reason: "余逊达（社科院/公共管理学院兼职）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 2948, AliasTID: 4609, Reason: "余逊达（社科院/光华法学院兼职）拆号合并", PreferredCollege: "公共管理学院"},
	{CanonicalTID: 4041, AliasTID: 3839, Reason: "张建良（电气学院/先进技术研究院兼职）拆号合并"},
	{CanonicalTID: 2554, AliasTID: 4867, Reason: "严建华（能源学院/党办校办兼职）拆号合并"},
	{CanonicalTID: 2828, AliasTID: 4284, Reason: "方强（机械学院/先进技术研究院兼职）拆号合并"},
	{CanonicalTID: 1527, AliasTID: 5094, Reason: "蒙涛（航院/先进技术研究院兼职）拆号合并"},
	{CanonicalTID: 3476, AliasTID: 4356, Reason: "郑肖娟（动科院/农推中心兼职）拆号合并"},
	{CanonicalTID: 3333, AliasTID: 2023, Reason: "宋凤鸣（农学院/农推中心兼职）拆号合并"},
	{CanonicalTID: 4283, AliasTID: 2049, Reason: "韩新燕（动科院/农推中心兼职）拆号合并"},
	{CanonicalTID: 837, AliasTID: 4728, Reason: "汪志平（农学院/农推中心兼职）拆号合并"},
	{CanonicalTID: 601, AliasTID: 4607, Reason: "马忠华（农学院/农推中心兼职）拆号合并"},
	{CanonicalTID: 4641, AliasTID: 408, Reason: "彭红云（环资学院/农推中心兼职）拆号合并"},
	{CanonicalTID: 2502, AliasTID: 4437, Reason: "汪自强（农学院/农推中心兼职）拆号合并"},
	{CanonicalTID: 3386, AliasTID: 4373, Reason: "裴增杨（农推中心/动科院兼职）拆号合并", PreferredCollege: "动物科学学院"},
	{CanonicalTID: 4252, AliasTID: 3167, Reason: "张宏建（控制学院/党办校办兼职）拆号合并"},
	{CanonicalTID: 5081, AliasTID: 1723, Reason: "卢玲丽（环资学院/农业试验站兼职）拆号合并"},
	{CanonicalTID: 3055, AliasTID: 4277, Reason: "厉小润（电气学院/先进技术研究院兼职）拆号合并"},
	{CanonicalTID: 4682, AliasTID: 4700, Reason: "黄添添（生仪学院/先进技术研究院兼职）拆号合并"},
	{CanonicalTID: 2322, AliasTID: 4047, Reason: "李江雄（机械学院/先进技术研究院兼职）拆号合并"},
	{CanonicalTID: 2523, AliasTID: 4681, Reason: "胡晋（农学院/农推中心兼职）拆号合并"},
	{CanonicalTID: 211, AliasTID: 4422, Reason: "金仲和（航院/先进技术研究院兼职）拆号合并"},
	{CanonicalTID: 1020, AliasTID: 4747, Reason: "林伟岸（建工学院/科学技术研究院兼职）拆号合并"},
	{CanonicalTID: 2883, AliasTID: 5010, Reason: "裘利坚（生仪学院/先进技术研究院兼职）拆号合并"},
	{CanonicalTID: 1519, AliasTID: 3788, Reason: "宣海军（化工学院/先进技术研究院兼职）拆号合并"},
	{CanonicalTID: 1786, AliasTID: 4506, Reason: "李大勇（农推中心/农学院兼职）拆号合并", PreferredCollege: "农业与生物技术学院"},
	{CanonicalTID: 4555, AliasTID: 1096, Reason: "舒庆尧（农学院/农推中心兼职）拆号合并"},
	{CanonicalTID: 1114, AliasTID: 5156, Reason: "刘承斌（建工学院/科学技术研究院兼职）拆号合并"},
	{CanonicalTID: 739, AliasTID: 5197, Reason: "毛欣炜（建工学院/科学技术研究院兼职）拆号合并"},
	{CanonicalTID: 7683, AliasTID: 5722, Reason: "方伟杰（药学院/党办校办兼职）拆号合并"},
	{CanonicalTID: 4708, AliasTID: 1131, Reason: "徐海圣（同邮箱 hsxu@zju.edu.cn）拆号合并"},
	{CanonicalTID: 5014, AliasTID: 315, Reason: "金崇伟（环资学院/农业试验站兼职）拆号合并"},
	{CanonicalTID: 4561, AliasTID: 126, Reason: "金滔（能源学院/党办校办兼职）拆号合并"},
	{CanonicalTID: 5134, AliasTID: 2475, Reason: "汪炳良（农学院/农推中心兼职）拆号合并"},
	{CanonicalTID: 2173, AliasTID: 4578, Reason: "陈卫良（农学院/农推中心兼职）拆号合并"},
	{CanonicalTID: 4435, AliasTID: 1039, Reason: "崔海瑞（农学院/农推中心兼职）拆号合并"},
	{CanonicalTID: 3887, AliasTID: 658, Reason: "屠振力（动科院/农推中心兼职）拆号合并"},
	{CanonicalTID: 2568, AliasTID: 652, Reason: "罗琛（生科院/农推中心兼职）拆号合并"},
	{CanonicalTID: 2675, AliasTID: 4840, Reason: "张彩妮（光电学院/先进技术研究院兼职）拆号合并"},
	{CanonicalTID: 3226, AliasTID: 4031, Reason: "黄腾超（光电学院/先进技术研究院兼职）拆号合并"},
	{CanonicalTID: 6129, AliasTID: 6107, Reason: "杨建华（光电学院/先进技术研究院兼职）拆号合并"},
	{CanonicalTID: 6422, AliasTID: 6368, Reason: "徐强（海洋学院/先进技术研究院兼职）拆号合并"},
}

// ResolveTeacherTID maps a merged alias tid to its canonical tid.
// Returns the input tid unchanged when no alias exists.
//
// It sits on every teacher page and API request, so it is served from an in-memory copy of the
// (tiny) teacher_aliases table refreshed every aliasTTL; a DB round trip is only the fallback
// when the table cannot be loaded at all.
func (s *Store) ResolveTeacherTID(ctx context.Context, tid int64) int64 {
	if tid <= 0 {
		return tid
	}
	if m, ok := s.aliasMap(ctx); ok {
		if canonical, hit := m[tid]; hit {
			return canonical
		}
		return tid
	}
	var canonical int64
	if err := s.pool.QueryRow(ctx, `SELECT canonical_tid FROM teacher_aliases WHERE alias_tid = $1`, tid).Scan(&canonical); err == nil && canonical > 0 {
		return canonical
	}
	return tid
}

func (s *Store) aliasMap(ctx context.Context) (map[int64]int64, bool) {
	c := &s.aliases
	c.mu.RLock()
	m, fresh := c.m, c.m != nil && time.Since(c.loaded) < aliasTTL
	c.mu.RUnlock()
	if fresh {
		return m, true
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m != nil && time.Since(c.loaded) < aliasTTL { // refreshed while we waited
		return c.m, true
	}
	if time.Now().Before(c.retryAt) { // a refresh just failed: serve stale/fallback, don't pile up
		return c.m, c.m != nil
	}
	next, err := s.loadAliases(ctx)
	if err != nil {
		c.retryAt = time.Now().Add(5 * time.Second)
		return c.m, c.m != nil
	}
	c.m, c.loaded = next, time.Now()
	return next, true
}

func (s *Store) loadAliases(ctx context.Context) (map[int64]int64, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT alias_tid, canonical_tid FROM teacher_aliases`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]int64)
	for rows.Next() {
		var alias, canonical int64
		if err := rows.Scan(&alias, &canonical); err != nil {
			return nil, err
		}
		if canonical > 0 {
			out[alias] = canonical
		}
	}
	return out, rows.Err()
}

// isTeacherAlias reports whether tid has been merged into another canonical teacher.
func isTeacherAlias(ctx context.Context, q querier, tid int64) bool {
	var canonical int64
	return q.QueryRow(ctx, `SELECT canonical_tid FROM teacher_aliases WHERE alias_tid = $1`, tid).Scan(&canonical) == nil && canonical > 0
}

// MergeDuplicateTeachers idempotently merges each approved (alias -> canonical) pair inside its
// own transaction, recording a permanent redirect row in teacher_aliases before removing the
// duplicate teachers row. All courses, comments, ratings, GPA reports, and views are preserved.
func (s *Store) MergeDuplicateTeachers(ctx context.Context, pairs []TeacherMergePair) (int, error) {
	merged := 0
	for _, p := range pairs {
		if p.CanonicalTID <= 0 || p.AliasTID <= 0 || p.CanonicalTID == p.AliasTID {
			continue
		}
		did, err := s.mergeOneTeacherPair(ctx, p)
		if err != nil {
			return merged, err
		}
		if did {
			merged++
		}
	}
	return merged, nil
}

func (s *Store) mergeOneTeacherPair(ctx context.Context, p TeacherMergePair) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	// Already recorded as an alias -> skip (idempotent).
	var existing int64
	if err := tx.QueryRow(ctx, `SELECT canonical_tid FROM teacher_aliases WHERE alias_tid = $1`, p.AliasTID).Scan(&existing); err == nil {
		return false, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}

	type tSnap struct {
		college     string
		title       string
		email       string
		upScore     *float64
		upCount     int
		upRoll      *float64
		upComm      int
		locScoreSum float64
		locCount    int
		locRollYes  int
		locRollNo   int
		locComm     int
		views       int64
		detSynced   bool
		commSynced  bool
	}
	loadSnap := func(tid int64) (tSnap, bool, error) {
		var sn tSnap
		err := tx.QueryRow(ctx, `
			SELECT
				college, title, email,
				upstream_score, upstream_rating_count, upstream_roll_call_rate, upstream_comment_count,
				local_score_sum, local_rating_count, local_roll_call_yes, local_roll_call_no, local_comment_count,
				view_count, detail_synced, comments_synced
			FROM teachers WHERE tid = $1 FOR UPDATE
		`, tid).Scan(
			&sn.college, &sn.title, &sn.email,
			&sn.upScore, &sn.upCount, &sn.upRoll, &sn.upComm,
			&sn.locScoreSum, &sn.locCount, &sn.locRollYes, &sn.locRollNo, &sn.locComm,
			&sn.views, &sn.detSynced, &sn.commSynced,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return sn, false, nil
		}
		return sn, err == nil, err
	}

	// Lock in deterministic tid order to avoid deadlocks.
	firstTID, secondTID := p.CanonicalTID, p.AliasTID
	if secondTID < firstTID {
		firstTID, secondTID = secondTID, firstTID
	}
	sn1, ok1, err := loadSnap(firstTID)
	if err != nil {
		return false, err
	}
	sn2, ok2, err := loadSnap(secondTID)
	if err != nil {
		return false, err
	}
	if !ok1 || !ok2 {
		return false, nil
	}
	keep, drop := sn1, sn2
	if firstTID != p.CanonicalTID {
		keep, drop = sn2, sn1
	}

	// Weighted merge of upstream baseline metrics.
	mergedUpCount := keep.upCount + drop.upCount
	var mergedUpScore *float64
	if keep.upScore != nil && keep.upCount > 0 && drop.upScore != nil && drop.upCount > 0 {
		v := math.Round(((*keep.upScore*float64(keep.upCount)+*drop.upScore*float64(drop.upCount))/float64(mergedUpCount))*100) / 100
		mergedUpScore = &v
	} else if keep.upScore != nil && keep.upCount > 0 {
		v := *keep.upScore
		mergedUpScore = &v
	} else if drop.upScore != nil && drop.upCount > 0 {
		v := *drop.upScore
		mergedUpScore = &v
	} else if keep.upScore != nil {
		v := *keep.upScore
		mergedUpScore = &v
	} else if drop.upScore != nil {
		v := *drop.upScore
		mergedUpScore = &v
	}

	var mergedUpRoll *float64
	if keep.upRoll != nil && keep.upCount > 0 && drop.upRoll != nil && drop.upCount > 0 {
		v := math.Round(((*keep.upRoll*float64(keep.upCount)+*drop.upRoll*float64(drop.upCount))/float64(mergedUpCount))*10) / 10
		mergedUpRoll = &v
	} else if keep.upRoll != nil {
		v := *keep.upRoll
		mergedUpRoll = &v
	} else if drop.upRoll != nil {
		v := *drop.upRoll
		mergedUpRoll = &v
	}

	// Migrate child records from alias_tid -> canonical_tid.
	if _, err := tx.Exec(ctx, `UPDATE comments SET tid = $1 WHERE tid = $2`, p.CanonicalTID, p.AliasTID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE teacher_courses SET teacher_tid = $1 WHERE teacher_tid = $2`, p.CanonicalTID, p.AliasTID); err != nil {
		return false, err
	}
	// Remove redundant zero-GPA catalog teacher_courses rows when canonical_tid already has a GPA row for the same canonical_key.
	if _, err := tx.Exec(ctx, `
		DELETE FROM teacher_courses tc
		USING courses c
		WHERE tc.course_id = c.id
		  AND tc.teacher_tid = $1
		  AND tc.source = 'catalog'
		  AND tc.sample_count = 0
		  AND EXISTS (
			SELECT 1 FROM teacher_courses tc2
			JOIN courses c2 ON c2.id = tc2.course_id
			WHERE tc2.teacher_tid = $1
			  AND tc2.id <> tc.id
			  AND COALESCE(NULLIF(c2.canonical_key, ''), c2.name) = COALESCE(NULLIF(c.canonical_key, ''), c.name)
			  AND (tc2.sample_count > 0 OR tc2.id < tc.id)
		  )
	`, p.CanonicalTID); err != nil {
		return false, err
	}
	// Migrate course_sections.teacher_tids array entries (deduplicated).
	if _, err := tx.Exec(ctx, `
		UPDATE course_sections
		SET teacher_tids = ARRAY(
			SELECT DISTINCT CASE WHEN x = $2 THEN $1 ELSE x END
			FROM unnest(teacher_tids) AS x
		),
		updated_at = now()
		WHERE $2 = ANY(teacher_tids)
	`, p.CanonicalTID, p.AliasTID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE gpa_reports SET teacher_tid = $1 WHERE teacher_tid = $2`, p.CanonicalTID, p.AliasTID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE submissions SET target_tid = $1 WHERE target_tid = $2`, p.CanonicalTID, p.AliasTID); err != nil {
		return false, err
	}
	// Preserve unique (tid, voter_hash) ratings without error on overlap.
	if _, err := tx.Exec(ctx, `
		INSERT INTO teacher_ratings (tid, voter_hash, score, roll_call, created_at, updated_at)
		SELECT $1, voter_hash, score, roll_call, created_at, updated_at
		FROM teacher_ratings WHERE tid = $2
		ON CONFLICT (tid, voter_hash) DO NOTHING
	`, p.CanonicalTID, p.AliasTID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM teacher_ratings WHERE tid = $1`, p.AliasTID); err != nil {
		return false, err
	}

	// Merge recent_queries teacher entry if present.
	aliasKey := strconv.FormatInt(p.AliasTID, 10)
	canonKey := strconv.FormatInt(p.CanonicalTID, 10)
	var rqName, rqCollege string
	var rqHits int64
	var rqLast time.Time
	if qErr := tx.QueryRow(ctx, `
		SELECT name, college, hit_count, last_hit_at
		FROM recent_queries WHERE kind = 'teacher' AND item_key = $1
	`, aliasKey).Scan(&rqName, &rqCollege, &rqHits, &rqLast); qErr == nil {
		if _, err := tx.Exec(ctx, `
			INSERT INTO recent_queries (kind, item_key, tid, name, college, hit_count, last_hit_at)
			VALUES ('teacher', $1, $2, $3, $4, $5, $6)
			ON CONFLICT (kind, item_key) DO UPDATE SET
				hit_count = recent_queries.hit_count + EXCLUDED.hit_count,
				last_hit_at = GREATEST(recent_queries.last_hit_at, EXCLUDED.last_hit_at)
		`, canonKey, p.CanonicalTID, rqName, rqCollege, rqHits, rqLast); err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM recent_queries WHERE kind = 'teacher' AND item_key = $1`, aliasKey); err != nil {
			return false, err
		}
	}

	// Flatten any existing alias chains that pointed at alias_tid.
	if _, err := tx.Exec(ctx, `UPDATE teacher_aliases SET canonical_tid = $1 WHERE canonical_tid = $2`, p.CanonicalTID, p.AliasTID); err != nil {
		return false, err
	}

	// Compute merged comment count & effective display metrics.
	var dbUpComm, dbLocComm int
	_ = tx.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE source = 'upstream' AND status = 'visible'),
			COUNT(*) FILTER (WHERE source = 'local' AND status = 'visible')
		FROM comments WHERE tid = $1
	`, p.CanonicalTID).Scan(&dbUpComm, &dbLocComm)

	mergedUpComm := keep.upComm + drop.upComm
	if dbUpComm > mergedUpComm {
		mergedUpComm = dbUpComm
	}
	mergedLocSum := keep.locScoreSum + drop.locScoreSum
	mergedLocCount := keep.locCount + drop.locCount
	mergedLocYes := keep.locRollYes + drop.locRollYes
	mergedLocNo := keep.locRollNo + drop.locRollNo
	mergedLocComm := keep.locComm + drop.locComm
	if dbLocComm > mergedLocComm {
		mergedLocComm = dbLocComm
	}

	effScore, effCount, effRoll, effComm := computeEffective(
		mergedUpScore, mergedUpCount, mergedUpRoll, mergedUpComm,
		mergedLocSum, mergedLocCount, mergedLocYes, mergedLocNo, mergedLocComm,
	)

	// Record permanent alias redirect and remove the duplicate teachers row.
	if _, err := tx.Exec(ctx, `
		INSERT INTO teacher_aliases (alias_tid, canonical_tid, reason)
		VALUES ($1, $2, $3)
	`, p.AliasTID, p.CanonicalTID, p.Reason); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM teachers WHERE tid = $1`, p.AliasTID); err != nil {
		return false, err
	}

	mergedCollege := keep.college
	if p.PreferredCollege != "" {
		mergedCollege = p.PreferredCollege
	} else if mergedCollege == "" && drop.college != "" {
		mergedCollege = drop.college
	}
	mergedTitle := keep.title
	if mergedTitle == "" && drop.title != "" {
		mergedTitle = drop.title
	}
	mergedEmail := keep.email
	if mergedEmail == "" && drop.email != "" {
		mergedEmail = drop.email
	}

	_, err = tx.Exec(ctx, `
		UPDATE teachers SET
			college = $2,
			title = $3,
			email = $4,
			upstream_score = $5,
			upstream_rating_count = $6,
			upstream_roll_call_rate = $7,
			upstream_comment_count = $8,
			local_score_sum = $9,
			local_rating_count = $10,
			local_roll_call_yes = $11,
			local_roll_call_no = $12,
			local_comment_count = $13,
			effective_score = $14,
			effective_rating_count = $15,
			effective_roll_call_rate = $16,
			effective_comment_count = $17,
			view_count = $18,
			detail_synced = $19,
			comments_synced = $20,
			updated_at = now()
		WHERE tid = $1
	`, p.CanonicalTID,
		mergedCollege, mergedTitle, mergedEmail,
		mergedUpScore, mergedUpCount, mergedUpRoll, mergedUpComm,
		mergedLocSum, mergedLocCount, mergedLocYes, mergedLocNo, mergedLocComm,
		effScore, effCount, effRoll, effComm,
		keep.views+drop.views,
		keep.detSynced || drop.detSynced,
		keep.commSynced && drop.commSynced && (dbUpComm >= mergedUpComm),
	)
	if err != nil {
		return false, err
	}

	return true, tx.Commit(ctx)
}
