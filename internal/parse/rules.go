package parse

import "regexp"

// CN_NUM 与参照实现一致：汉字数字表（str.find 语义依赖此串）。
const CNNum = "一二三四五六七八九十"

// 登记类型关键词（顺序即优先级：注销 > 变动 > 占有）。
var typeKeywords = []struct {
	Kind  string
	Words []string
}{
	{"注销", []string{"注销产权登记", "产权注销登记", "注销登记", "解散注销", "破产清算注销"}},
	{"变动", []string{"变动产权登记", "产权变动登记", "产权变更登记", "增资", "减资", "改制",
		"名称变更", "出资人变动", "无偿划转", "进场转让"}},
	{"占有", []string{"占有产权登记", "产权占有登记", "占有登记", "新设", "新纳入"}},
}

// TypePhrase 各类型在标题/正文里的标准短语（渲染层亦用）。
var TypePhrase = map[string]string{
	"注销": "注销产权登记",
	"变动": "变动产权登记",
	"占有": "占有产权登记",
}

// 企业名称的合法结尾（组织后缀）。名称清洗后必须落在这些后缀上。
var nameTails = []string{
	"公司", "分公司", "中心", "集团", "厂", "矿", "研究院", "研究所", "科研所",
	"学校", "医院", "商行", "合作社", "银行", "支行", "事务所", "基地", "码头",
	"营业部", "商场", "商店", "客运站", "工作站", "设计院", "供销社", "总店",
}

// 名称前后的量词/结构词，必须剥掉。
var nameLeadWords = []string{"所属", "其所属", "我司所属", "本公司所属", "下属", "下辖"}

// 名称尾部的量词/结构词模式（参照实现逐条对应，使用时追加 $）。
var nameTailPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?:等)?[0-9一二三四五六七八九十]+户(?:子公司|子企业|企业)?$`),
	regexp.MustCompile(`等$`),
	regexp.MustCompile(`子企业$`),
	regexp.MustCompile(`子公司$`),
	regexp.MustCompile(`的$`),
}

// 本身就是通用词、不该被当成公司名残片的片段。
var genericFrags = map[string]bool{
	"公司": true, "有限": true, "有限公司": true, "分公司": true,
	"子公司": true, "集团": true, "企业": true, "总公司": true,
}

// 被截断的企业名常出现在这些业务名词前。
var businessNouns = []string{
	"应收账款", "应付账款", "其他应收款", "预付账款", "存货",
	"股权", "资产", "房产", "土地", "车辆", "商标", "银行账户", "往来款",
}

var (
	reSectionHeadShort = regexp.MustCompile(`^[一二三四五六七八九十]{1,3}\s*、`)
	reSectionHeadFull  = regexp.MustCompile(`^[一二三四五六七八九十]{1,3}\s*、\s*(.+)$`)
	reParenPrefix      = regexp.MustCompile(`^[（(][一二三四五六七八九十]+[）)]\s*`)
	reParenHeadName    = regexp.MustCompile(`^[（(][一二三四五六七八九十]+[）)]\s*(.+)$`)
	reNamePunct        = regexp.MustCompile(`[，。；：、,;]`)
	reCountHomes       = regexp.MustCompile(`共计[0-9一二三四五六七八九十]+户(?:公司|企业|子公司|子企业)?`)
	reNameSplit        = regexp.MustCompile(`[、]|及所属|及`)
	reStated           = regexp.MustCompile(`([0-9一二三四五六七八九十]+)户子公司`)
	reTitleOrg         = regexp.MustCompile(`[\x{4e00}-\x{9fff}]{4,30}?(?:有限责任公司|集团有限公司|有限公司|集团|公司)`)
	reDateLine         = regexp.MustCompile(`^[0-9]{4}年[0-9]{1,2}月[0-9]{1,2}日$`)
	reDateAny          = regexp.MustCompile(`([0-9]{4})\s*年\s*([0-9]{1,2})\s*月(?:\s*([0-9]{1,2})\s*日)?`)
	reNumTitle         = regexp.MustCompile(`^([0-9]{1,2})[.、]\s*(.{2,30})$`)
	reTrailingAsFoll   = regexp.MustCompile(`如下([。.]?)$`)
	reSentence         = regexp.MustCompile(`[^。]*。`)
	reShortLabel       = regexp.MustCompile(`破产清算|解散|注销|撤销|变动`)
	reRelSuffix        = regexp.MustCompile(`(的)?(子公司|子企业|公司)$`)
	reDashIndustry     = regexp.MustCompile(`\s*[-－—–]+\s*`)
	reCatTail          = regexp.MustCompile(`(控股|全资|参股)$`)
	reNumCell          = regexp.MustCompile(`^[0-9]+(?:[.,][0-9]+)?%?$`)
	reUSCC18           = regexp.MustCompile(`[0-9A-Z]{18}`)
)

var (
	reContact = regexp.MustCompile(
		`[（(]?\s*联系人[：:]\s*([^；;）)]{1,20})[；;]\s*联系电话[：:]\s*([0-9\- ]{5,20})\s*[）)]?`)
	reNoticeNo = regexp.MustCompile(
		`名称自主申报告知书[^。；]{0,40}?(?:文件)?编号[：:]?\s*([^\s，。；）)]{2,30})`)
)

var firstParaPatterns = []*regexp.Regexp{
	regexp.MustCompile(`现申请办理(?:所属)?([^，。；：]{4,80}?)(?:[0-9一二三四五六七八九十]+)户子公司`),
	regexp.MustCompile(`现申请办理(?:所属)?([^，。；：]{4,80}?)(?:的)?(?:注销|变动|占有)?产权(?:注销|变动|占有)?登记`),
	regexp.MustCompile(`现申请办理(?:所属)?([^，。；：]{4,80}?)(?:的)?(?:注销|变动|占有)(?:产权)?登记`),
}

var rePromise = regexp.MustCompile(
	`现向[^，。：；]{2,30}申请办理(?:所属)?([^，。；：]{4,60}?)(?:注销|变动|占有)(?:产权)?登记`)

var titleCutPhrases = []string{
	"注销产权登记", "产权注销登记", "注销登记", "解散注销",
	"变动产权登记", "产权变动登记", "产权变更登记",
	"占有产权登记", "产权占有登记", "占有登记", "产权登记",
}

// 基本情况字段抽取模式（顺序即参照实现顺序）。
var (
	reBasis      = regexp.MustCompile(`^((?:根据|依据|按照|经)[^，。]{0,120}?)[，,]`)
	reEst        = regexp.MustCompile(`成立于\s*([0-9]{4})\s*年\s*([0-9]{1,2})\s*月(?:\s*([0-9]{1,2})\s*日)?`)
	reRegPlace   = regexp.MustCompile(`注册地[为在]?\s*([^，。；]{2,60})`)
	reLevel      = regexp.MustCompile(`([一二三四五六七八九十0-9]{1,3})\s*级(?:子公司|子企业|公司)`)
	reRelation   = regexp.MustCompile(`关系为\s*([^，。；]{2,20})`)
	reRegCapital = regexp.MustCompile(`注册资本\s*(?:为)?\s*([0-9][0-9.,]*)\s*万元`)
	rePaid       = regexp.MustCompile(`实收资本\s*(?:为)?\s*([0-9][0-9.,]*)\s*万元`)
	reUSCC       = regexp.MustCompile(`统一社会信用代码\s*(?:为)?\s*[：:]?\s*([0-9A-Za-z][0-9A-Za-z\s]{15,25})`)
	reOrgForm    = regexp.MustCompile(`组织形式\s*(?:为)?\s*([^，。；]{2,30})`)
	reCategory   = regexp.MustCompile(`企业类别\s*(?:为)?\s*([^，。；]{2,30})`)
	reIndustries = regexp.MustCompile(`公司主要行业\s*(?:为)?\s*([^。]{4,120})`)
)

var reMaterial1 = regexp.MustCompile(`内容包括[：:]\s*(.+?)(?:等)?[，,]符合`)
var reMaterial2 = regexp.MustCompile(`内容包括[：:]\s*(.+?)(?:等)[，,。]`)
