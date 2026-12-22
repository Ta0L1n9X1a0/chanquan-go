// Package render 从结构化数据按《模版规格.md》逐字排版输出集团版请示 docx，
// 含承诺书整页自适应。对应 Python 参照实现 engine/渲染.py；
// Phase 1 冲刺 S3 实现。
//
// 推荐路线：Word 排好版的模板 .docx + XML 级占位符替换（计划 §3），
// 而非 Python 版的从零直写；金样回归以输出 docx 文本层一致为验收线。
package render
