// Package parse 把提取出的段落/表格整理成结构化数据模型（登记类型、企业、
// 出资人、叙述、材料），规则全部来自《模版规格.md》。对应 Python 参照实现
// engine/解析.py；Phase 1 冲刺 S2 实现。
//
// 注意：Python 版 dedupe_tokens 用了正则反向引用（DUP_TOKEN），
// Go regexp(RE2) 不支持反向引用，必须手写循环去重（计划 §1 风险项）。
package parse
