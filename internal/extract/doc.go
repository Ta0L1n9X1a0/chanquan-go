// Package extract 把 .pdf/.docx 读成统一的中间结构（段落＋表格＋块序），
// 不做任何业务判断。对应 Python 参照实现 engine/提取.py；
// Phase 1 冲刺 S1 实现（PDF 走 pdftotext，docx 解 zip+XML）。
package extract
