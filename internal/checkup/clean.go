// Package checkup 实现产品二：全级次台账体检与统计（清洗→质检→统计→报告）。
// 蓝本 src/chanquan/analysis/{loader,quality,stats}.py，口径见
// docs/台账体检规格-草案.md；集团名从组织配置读取，不写死。
package checkup

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/ledger"
)

// Company 清洗后的规范字段（对应 Python loader 的 DataFrame 行）。
type Company struct {
	Name, Code, Status, ShortName string
	LevelCN, MgmtLevelCN          string
	Level, MgmtLevel              float64 // 中文级次解析，缺失=NaN
	Category                      string  // 已补"企业"后缀
	Relation                      string  // 全资/控股/参股/实际控制/空
	OrgForm                       string
	ParentProperty                string // 上级产权单位
	EstDate                       string // 归一 YYYY-MM-DD（显示用）
	EstYear                       int
	RegAddress                    string
	RegCapital, PaidCapital       float64 // 万元，缺失=NaN
	Ratio                         float64 // 百分数（0.8349→83.49），缺失=NaN
	IndustryNames                 []string
	IndustryCodes                 []string
	Overseas, Entrusted           float64 // 1/0/NaN
	Listed, Consolidated, Loss    float64
	BusinessScope, MainBusiness   string
	LegalRep                      string
	City, Province, AddrClass     string
}

// 缺失哨兵：与 Python NaN 语义一致（NaN 参与比较恒为 false）。
var nan = math.NaN()

func isNaN(f float64) bool { return math.IsNaN(f) }

// pick 同义列名取值：先精确后包含（record 含原始表头键）。
func pick(rec map[string]string, keys ...string) string {
	for _, k := range keys {
		if v, ok := rec[k]; ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	for _, k := range keys {
		for hk, hv := range rec {
			if hk != "" && strings.Contains(hk, k) && strings.TrimSpace(hv) != "" {
				return strings.TrimSpace(hv)
			}
		}
	}
	return ""
}

var (
	reCNLevel    = regexp.MustCompile(`^([一二三四五六七八九十]+)级`)
	reDate       = regexp.MustCompile(`(\d{4})[-/年.](\d{1,2})[-/月.](\d{1,2})`)
	reYear       = regexp.MustCompile(`(\d{4})`)
	reCode4      = regexp.MustCompile(`[A-Z]\d{4}`)
	reIndName    = regexp.MustCompile(`[A-Z]\d{3,4}`)
	reCity       = regexp.MustCompile(`[\x{4e00}-\x{9fff}]{2,8}?(?:市|自治州|地区|盟)`)
	reCityProv   = regexp.MustCompile(`^[\x{4e00}-\x{9fff}]{2,8}?(?:省|自治区)`)
	reProvince   = regexp.MustCompile(`^[\x{4e00}-\x{9fff}]{2,8}?(?:省|自治区)`)
	reDirectCity = regexp.MustCompile(`^(北京|上海|天津|重庆)`)
	reDomestic   = regexp.MustCompile(`省|市|区|县|旗|盟|自治州|地区|路|街|道|号|镇|乡|村|开发区|保税|新区|园区|大道|巷|弄`)
	reLatinCo    = regexp.MustCompile(`(?i)(Limited|Ltd|Inc|Corp|GmbH|Pte|B\.V\.|S\.A\.|LLC|PLC|NV|SpA|Srl|SARL|SAS|EURL|Company|Corporation|Incorporated|Holdings|Group Limited)`)
	reUpper      = regexp.MustCompile(`[A-Z]`)
)

var cnNum = map[rune]float64{
	'一': 1, '二': 2, '三': 3, '四': 4, '五': 5,
	'六': 6, '七': 7, '八': 8, '九': 9, '十': 10,
}

// levelOf 中文/数字级次 → 数值（缺失=NaN）。
func levelOf(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return nan
	}
	if m := reCNLevel.FindStringSubmatch(s); m != nil {
		var v float64
		for _, r := range m[1] {
			v += cnNum[r]
		}
		if v > 0 {
			return v
		}
		return nan
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	return nan
}

// boolOf 是/否 → 1/0（其余=NaN）。
func boolOf(s string) float64 {
	switch strings.TrimSpace(s) {
	case "是":
		return 1
	case "否":
		return 0
	}
	return nan
}

// numOf 千分位剥除后取数（缺失=NaN）。
func numOf(s string) float64 {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	if s == "" {
		return nan
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nan
	}
	return f
}

// ratioOf 比例 → 百分数：≤1 视为小数×100；带 % 剥壳；>100=缺失。
func ratioOf(s string) float64 {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	if strings.HasSuffix(s, "%") {
		s = strings.TrimSuffix(s, "%")
	}
	f := numOf(s)
	if isNaN(f) || f <= 0 {
		return nan
	}
	if f <= 1 {
		return f * 100
	}
	if f <= 100 {
		return f
	}
	return nan
}

// relationOf 企业类型 → 与集团关系（顺序：实际控制>全资>控股>参股）。
func relationOf(category string) string {
	for _, key := range []string{"实际控制", "全资", "控股", "参股"} {
		if strings.Contains(category, key) {
			return key
		}
	}
	return ""
}

// dateOf 日期串归一 YYYY-MM-DD（失败返回空）；同时取年份。
func dateOf(s string) (string, int) {
	if m := reDate.FindStringSubmatch(s); m != nil {
		return m[1] + "-" + pad2(m[2]) + "-" + pad2(m[3]), atoi(m[1])
	}
	if m := reYear.FindStringSubmatch(s); m != nil {
		return "", atoi(m[1])
	}
	return "", 0
}

func pad2(s string) string {
	if len(s) == 1 {
		return "0" + s
	}
	return s
}

func atoi(s string) int {
	v, _ := strconv.Atoi(s)
	return v
}

// foreignWords 境外判定词表（蓝本 loader.py：避税地/国名/常见外资地）。
var foreignWords = []string{
	"英属维尔京", "BVI", "开曼", "萨摩亚", "塞舌尔", "马绍尔", "百慕大", "新加坡", "美国",
	"加拿大", "德国", "荷兰", "希腊", "日本", "韩国", "澳大利亚", "新西兰", "巴西", "英国",
	"法国", "意大利", "西班牙", "葡萄牙", "俄罗斯", "乌克兰", "越南", "泰国", "马来西亚",
	"印度尼西亚", "印度", "土耳其", "阿联酋", "迪拜", "瑞士", "瑞典", "挪威", "丹麦",
	"芬兰", "波兰", "捷克", "匈牙利", "奥地利", "比利时", "爱尔兰", "卢森堡", "墨西哥",
	"阿根廷", "智利", "秘鲁", "埃及", "南非", "尼日利亚", "肯尼亚", "巴基斯坦", "孟加拉",
	"斯里兰卡", "缅甸", "老挝", "柬埔寨", "菲律宾", "哈萨克斯坦", "蒙古", "以色列",
	"沙特", "卡塔尔", "科威特", "伊朗", "伊拉克", "古巴", "委内瑞拉", "哥伦比亚",
	"厄瓜多尔", "玻利维亚", "乌拉圭", "巴拉圭", "哥斯达黎加", "巴拿马", "危地马拉",
	"洪都拉斯", "萨尔瓦多", "尼加拉瓜", "伯利兹", "斐济", "巴布亚新几内亚", "所罗门",
	"瓦努阿图", "汤加", "基里巴斯", "图瓦卢", "瑙鲁", "帕劳", "密克罗尼西亚", "库克群岛",
	"纽埃", "托克劳", "皮特凯恩", "圣诞岛", "科科斯", "诺福克", "赫德岛", "麦克唐纳",
	"南极", "布韦", "南乔治亚", "南桑威奇",
}

var hkMoTw = []string{
	"中环", "德辅道", "皇后大道", "弥敦道", "轩尼诗道", "告士打道", "干诺道", "夏悫道",
	"金钟", "湾仔", "铜锣湾", "尖沙咀", "旺角", "观塘", "九龙", "新界", "港岛", "澳门",
	"台北", "高雄", "台中", "台南", "新竹", "基隆", "嘉义", "彰化", "南投", "云林",
	"屏东", "宜兰", "花莲", "台东", "澎湖", "金门", "马祖",
}

// addrClass 地址置信三分类：境外/境内/未知（不信任 OA 境外标识列）。
func addrClass(address string) string {
	s := strings.TrimSpace(address)
	if s == "" {
		return "未知"
	}
	for _, w := range foreignWords {
		if strings.Contains(s, w) {
			return "境外"
		}
	}
	if reLatinCo.MatchString(s) {
		return "境外"
	}
	for _, w := range hkMoTw {
		if strings.Contains(s, w) {
			return "境外"
		}
	}
	if reDomestic.MatchString(s) {
		return "境内"
	}
	return "未知"
}

func provinceOf(address, klass string) string {
	s := strings.TrimSpace(address)
	if m := reProvince.FindString(s); m != "" {
		return m
	}
	if m := reDirectCity.FindString(s); m != "" {
		return m + "市"
	}
	if klass == "境外" {
		return "境外"
	}
	return ""
}

// cityOf 地址 → 城市（剥省级前缀）。
func cityOf(address string) string {
	m := reCity.FindString(address)
	if m == "" {
		return ""
	}
	return reCityProv.ReplaceAllString(m, "")
}

// industryParse 行业名解析：代码 [A-Z]\d{3,4} 定位切分，取段内非空文本
// 作名称（兼容空格/破折号分隔；段内不得再含大写字母）。对应 Python 带前瞻
// 的正则，RE2 无前瞻故用位置切分（与 autofill.fmtIndustries 同法）。
func industryParse(raw string) (codes, names []string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	codes = reCode4.FindAllString(s, -1)
	locs := reIndName.FindAllStringIndex(s, -1)
	for i, loc := range locs {
		end := len(s)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		val := strings.Trim(s[loc[1]:end], " -－—、")
		if val == "" || reUpper.MatchString(val) {
			continue
		}
		names = append(names, val)
	}
	return codes, names
}

// Clean 清洗索引的全部原始行（含重名行——重名本身就是待检问题）。
func Clean(idx *ledger.Index) []Company {
	if idx == nil {
		return nil
	}
	out := make([]Company, 0, len(idx.RawRows))
	for _, rec := range idx.RawRows {
		if rec == nil {
			continue
		}
		c := Company{
			Name:           strings.TrimSpace(pick(rec, "企业名称", "企业全称", "公司名称", "单位名称")),
			Code:           pick(rec, "统一社会信用代码"),
			Status:         pick(rec, "企业状态"),
			ShortName:      pick(rec, "企业简称"),
			LevelCN:        pick(rec, "企业产权级次", "产权级次"),
			MgmtLevelCN:    pick(rec, "企业管理层级", "管理层级"),
			Category:       pick(rec, "企业类型", "企业类别"),
			OrgForm:        pick(rec, "企业组织形式", "组织形式"),
			ParentProperty: pick(rec, "上级产权单位", "直接上级管理单位名称", "上级管理单位"),
			RegAddress:     pick(rec, "注册地址", "企业住所", "注册地"),
			BusinessScope:  pick(rec, "工商营业执照经营范围", "经营范围"),
			MainBusiness:   pick(rec, "主营业务"),
			LegalRep:       pick(rec, "法定代表人"),
		}
		c.Level = levelOf(c.LevelCN)
		c.MgmtLevel = levelOf(c.MgmtLevelCN)
		if c.Category != "" && !strings.HasSuffix(c.Category, "企业") {
			c.Category += "企业"
		}
		c.Relation = relationOf(pick(rec, "企业类型", "企业类别"))
		c.EstDate, c.EstYear = dateOf(pick(rec, "成立日期", "注册日期", "设立日期"))
		c.RegCapital = numOf(pick(rec, "注册资本万元", "注册资本（万元）", "注册资本"))
		c.PaidCapital = numOf(pick(rec, "实收资本万元", "实收资本（万元）", "实收资本"))
		c.Ratio = ratioOf(pick(rec, "出资人及持股比例", "出资人及持股比例（%）", "持股比例"))
		c.Overseas = boolOf(pick(rec, "是否境外企业", "是否境外"))
		c.Entrusted = boolOf(pick(rec, "是否为代管托管企业", "代管托管"))
		c.Listed = boolOf(pick(rec, "是否为上市公司", "是否上市"))
		c.Consolidated = boolOf(pick(rec, "是否纳入财务合并报表", "是否并表"))
		c.Loss = boolOf(pick(rec, "是否亏损企业", "是否亏损"))
		c.IndustryCodes, c.IndustryNames = industryParse(pick(rec, "主要行业", "主营行业", "行业"))
		c.AddrClass = addrClass(c.RegAddress)
		c.City = cityOf(c.RegAddress)
		c.Province = provinceOf(c.RegAddress, c.AddrClass)
		out = append(out, c)
	}
	return out
}
