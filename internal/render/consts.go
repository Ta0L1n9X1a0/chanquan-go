// Package render 从结构化数据按《模版规格.md》逐字排版输出集团版请示 docx，
// 含承诺书整页自适应。对应 Python 参照实现 engine/渲染.py 与 转换.py 的
// 生成路径；OOXML 直接构建（python-docx 语义复刻，版式参数取自金样实测定值）。
//
// 本层不读输入文件的版式，只吃解析层给的结构化数据，因此不会出现
// "串页、留白、页眉页脚错乱"——原件只被当作信息来源，不被手术。
package render

import "math"

const (
	FontTitle = "方正小标宋简体"
	FontH1    = "黑体"
	FontH2    = "楷体_GB2312"
	FontBody  = "仿宋_GB2312"
	FontTable = "宋体"

	SizeTitle  = 22.0 // 二号
	SizeBody   = 16.0 // 三号
	SizeTable  = 10.5 // 五号
	SizeFooter = 14.0 // 四号

	LineTitle = 33.0 // 标题行距固定 33 磅
	LineBody  = 29.0 // 正文行距固定 29 磅

	BasisLaw = "《湖北省国家出资企业产权登记管理实施办法》（鄂国资规〔2012〕8号）"
)

// 模版规格 §9：A4 与页边距（厘米）。
const (
	pageWCm  = 21.0
	pageHCm  = 29.7
	marginT  = 3.7
	marginB  = 3.5
	marginL  = 2.8
	marginR  = 2.6
	footerMC = 720 // 页脚边距（twips，python-docx 模板默认 720）
)

// 表头用 "\n" 显式断行：窄列里不让 Word/LibreOffice 自动折成"单字成行"，
// 同时保证 "（%）" 始终整体占一行。
var tableHeader = []string{"序号", "出资人名称", "统一社会信用代码", "出资人\n类别",
	"实缴\n注册资本\n（万元）", "认缴\n注册资本\n（万元）", "股权\n比例\n（%）"}

// 列宽（厘米）→ twips；python-docx Length.twips 为四舍五入（金样实测定值核对）。
var tableWidths = []int{
	cmTwips(1.2), cmTwips(3.2), cmTwips(4.3), cmTwips(1.8),
	cmTwips(1.7), cmTwips(1.7), cmTwips(1.5),
}

// 合并"合计"行的网格跨度宽度 = 前 4 列之和。
var totalCellWidth = tableWidths[0] + tableWidths[1] + tableWidths[2] + tableWidths[3]

func cmTwips(cm float64) int {
	return int(math.Round(cm * 360000 / 635.0)) // 1 twip = 635 EMU
}

func ptTwips(pt float64) int {
	return int(math.Round(pt * 12700 / 635.0)) // 1 pt = 12700 EMU
}

var defaultMaterials = map[string]string{
	"占有": "申请文件、经济行为决策或批复、公司章程、名称自主申报告知书",
	"变动": "申请文件、经济行为决策或批复、公司章程、银行回单、审计报告、评估报告、评估备案表、名称自主申报告知书",
	"注销": "申请文件、经济行为决策或批复、营业执照、公司章程、清算审计报告、注销公告、清算小组名单、剩余财产分配银行账单、注销通知书",
}

// promiseSpacings 承诺书页行距逐档收紧（磅）：先松后紧，直到整页放得下。
var promiseSpacings = []float64{29, 28, 27, 26, 25, 24}
