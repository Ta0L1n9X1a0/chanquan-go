// 主渲染：请示正文 + 承诺书另面整页。对应 渲染.py 的 render / add_promise。
package render

import (
	"fmt"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/parse"
)

func addPromise(d *docxBuilder, signer, target, kind string, c *parse.Company,
	dateCN, noticeNo string, linePt float64, respSubject string, seal bool) {
	// 承诺书另面整页：行距按 linePt 收紧（由入口逐档试算，直到整页放得下）
	d.para("附件", paraOpts{font: FontH1, indentChars: 0, pageBreakBefore: true, linePt: linePt})
	// "附件"与标题之间保留一行空行（标题须在版心第三行）；标题下的空行删掉
	d.blank(SizeBody, linePt)
	d.para("承诺书", paraOpts{font: FontTitle, size: SizeTitle, align: "center",
		indentChars: 0, linePt: LineTitle})
	d.para(fmt.Sprintf("现向%s申请办理所属%s%s，并郑重承诺：", target, c.Name, parse.TypePhrase[kind]),
		paraOpts{indentChars: 2, linePt: linePt})
	clauses := PromiseClauses(signer, kind, c, noticeNo)
	for _, clause := range clauses {
		d.para(clause, paraOpts{indentChars: 2, linePt: linePt, keepNext: true})
	}
	d.para(fmt.Sprintf("%s对上述企业产权登记的真实性、准确性、完整性，以及产权登记涉及相关经济行为的合规性负责。",
		respSubject), paraOpts{indentChars: 2, linePt: linePt, keepNext: true})
	signerLine := signer
	if seal {
		signerLine += "（盖章）"
	}
	d.para(signerLine, paraOpts{align: "right", rightChars: 2, indentChars: 2, linePt: linePt, keepNext: true})
	d.para(dateCN, paraOpts{align: "right", rightChars: 3, indentChars: 2, linePt: linePt})
}

// hopSpec 描述行文链条上的一跳：按跳参数化的文书口径（§2 逐级上报模型）。
type hopSpec struct {
	sender        string // 发文机关
	recipient     string // 主送机关
	parentRef     string // 基本情况句里的上级表述主体
	contact       string // 联系人行
	respSubject   string // 承诺书责任句主体（本集团/本公司）
	seal          bool   // 承诺书落款是否带（盖章）
	zuofou        bool   // 是否有"妥否，请批示。"
	listMaterials bool   // 请示事项是否列明材料清单
}

// cnIndex 公文括号序号：1→一、10→十、11→十一、20→二十、21→二十一。
func cnIndex(i int) string {
	if i < 1 {
		i = 1
	}
	d := []string{"", "一", "二", "三", "四", "五", "六", "七", "八", "九"}
	switch {
	case i < 10:
		return d[i]
	case i == 10:
		return "十"
	case i < 20:
		return "十" + d[i%10]
	case i%10 == 0:
		return d[i/10] + "十"
	default:
		return d[i/10] + "十" + d[i%10]
	}
}

func renderHop(req *parse.Request, h hopSpec, dateCN string,
	promiseLinePt float64) *docxBuilder {
	d := newDocx()
	kind := req.Kind
	companies := req.Companies

	for _, line := range SplitTitle(TitleTokens(h.sender, kind, companies), 18) {
		d.para(line, paraOpts{font: FontTitle, size: SizeTitle, align: "center",
			indentChars: 0, linePt: LineTitle})
	}
	d.blank(SizeBody, LineBody)
	d.para(h.recipient+"：", paraOpts{indentChars: 0})
	d.para(BuildLead(kind, companies), defaultOpts())

	// 一企一户：单户只保留章节标题，不设「（一）公司名称」二级标题；多户才分层
	subHeads := len(companies) > 1

	for i := range companies {
		c := &companies[i]
		d.para("一、企业基本情况", paraOpts{font: FontH1, indentChars: 2, keepNext: true})
		if subHeads {
			d.para("（"+cnIndex(i+1)+"）"+c.Name, paraOpts{font: FontH2, keepNext: true})
		}
		d.para(BuildBasic(h.parentRef, kind, c), defaultOpts())
	}

	for i := range companies {
		c := &companies[i]
		if kind == "变动" {
			d.para("二、产权变动登记事项", paraOpts{font: FontH1, indentChars: 2, keepNext: true})
			if subHeads {
				d.para("（"+cnIndex(i+1)+"）"+c.Name, paraOpts{font: FontH2, keepNext: true})
			}
			for _, sub := range c.Subsections {
				if sub.Title != "" {
					d.para(sub.Title, paraOpts{keepNext: true})
				}
				if sub.Body != "" {
					d.para(sub.Body, defaultOpts())
				}
			}
			if len(c.InvestorsBefore) > 0 {
				d.para("变更前，出资人情况如下表：", paraOpts{keepNext: true})
				d.investorTable(c.InvestorsBefore)
			}
			if len(c.InvestorsAfter) > 0 {
				d.para("变更后，新的出资人情况如下表：", paraOpts{keepNext: true})
				d.investorTable(c.InvestorsAfter)
			}
		} else {
			d.para("二、企业出资人情况", paraOpts{font: FontH1, indentChars: 2, keepNext: true})
			if subHeads {
				d.para("（"+cnIndex(i+1)+"）"+c.Name, paraOpts{font: FontH2, keepNext: true})
			}
			d.investorTable(c.Investors)
		}
	}

	for i := range companies {
		c := &companies[i]
		d.para("三、相关经济行为说明", paraOpts{font: FontH1, indentChars: 2, keepNext: true})
		if subHeads {
			d.para("（"+cnIndex(i+1)+"）"+c.Name, paraOpts{font: FontH2, keepNext: true})
		}
		if c.Narration != "" {
			d.para(c.Narration, defaultOpts())
		}
	}

	// 末页整块（四、请示事项 → 结尾用语 → 附件说明 → 署名 → 日期）不可拆：
	// 任一环节放不下就整块下沉到次页，避免出现"只剩附件说明+落款"的孤页。
	d.para("四、请示事项", paraOpts{font: FontH1, indentChars: 2})
	var fourText string
	if h.listMaterials {
		fourText = BuildRequestText(h.sender, req.Materials, kind, companies)
	} else {
		fourText = BuildRequestTextSub(h.sender, kind, companies)
	}
	d.para(fourText, paraOpts{indentChars: 2})
	if h.zuofou {
		d.para("妥否，请批示。", defaultOpts())
	}
	d.para("附件：承诺书", paraOpts{firstLinePt: 36})
	d.para(h.sender, paraOpts{align: "right", rightChars: 2, indentChars: 2,
		spaceBefore: LineBody, keepNext: true})
	d.para(dateCN, paraOpts{align: "right", rightChars: 3, indentChars: 2,
		keepNext: h.contact != ""}) // 日期与联系人同页，避免联系人独占一页
	if h.contact != "" { // 固定用发文方自己的联系人，不继承源件经办人
		d.para(h.contact, defaultOpts())
	}

	for i := range companies {
		addPromise(d, h.sender, h.recipient, kind, &companies[i], dateCN,
			req.NoticeNo, promiseLinePt, h.respSubject, h.seal)
	}
	return d
}

// Render 渲染集团→国资委跳（模版规格.md 的忠实实现；金样 46/46 已锁）。
func Render(req *parse.Request, group, target, dateCN, contact string,
	promiseLinePt float64) *docxBuilder {
	return renderHop(req, hopSpec{
		sender:        group,
		recipient:     target,
		parentRef:     group,
		contact:       contact,
		respSubject:   "本集团",
		seal:          false,
		zuofou:        false,
		listMaterials: true,
	}, dateCN, promiseLinePt)
}

// RenderSubRequest 渲染二级→集团跳（《二级单位请示模版规格-草案.md》确认稿）：
// 妥否请批示、无材料清单句、承诺书主体=二级单位、落款（盖章）。
func RenderSubRequest(req *parse.Request, sender, recipient, dateCN, contact string,
	promiseLinePt float64) *docxBuilder {
	return renderHop(req, hopSpec{
		sender:        sender,
		recipient:     recipient,
		parentRef:     recipient, // 基本情况句的上级表述 = 主送方（集团）
		contact:       contact,
		respSubject:   "本公司",
		seal:          true,
		zuofou:        true,
		listMaterials: false,
	}, dateCN, promiseLinePt)
}
