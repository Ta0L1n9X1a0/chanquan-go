<div align="center">

<img src="docs/assets/banner.svg" alt="产权请示生产工具" width="100%"/>

[![CI](https://github.com/Ta0L1n9X1a0/chanquan-go/actions/workflows/ci.yml/badge.svg)](https://github.com/Ta0L1n9X1a0/chanquan-go/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Ta0L1n9X1a0/chanquan-go?label=%E7%89%88%E6%9C%AC)](https://github.com/Ta0L1n9X1a0/chanquan-go/releases/latest)
[![License: MIT](https://img.shields.io/badge/%E8%AE%B8%E5%8F%AF-MIT-blue.svg)](LICENSE)
[![Platform](https://img.shields.io/badge/%E5%B9%B3%E5%8F%B0-Windows%20x64-2ea44f)](https://github.com/Ta0L1n9X1a0/chanquan-go/releases/latest)

**面向国企产权登记场景的请示文书工具**：上传下级来文自动转换为上级制式请示，
或从零起草；内置信用代码校验纠错、官方台账核对、扫描件 OCR、"越用越准"的记忆
系统，以及全级次台账体检。Windows 单文件、本机运行、数据不出本机。

[⬇ 下载最新版](https://github.com/Ta0L1n9X1a0/chanquan-go/releases/latest)
· [📖 使用教程](docs/使用教程.md)
· [🧭 组织配置指南](docs/组织配置指南.md)
· [📊 台账体检规格](docs/台账体检规格-草案.md)

</div>

## 界面速览

| 转换 · 问题卡片一键采纳 | 起草 · 要素与出资人一键带出 |
|---|---|
| ![转换](docs/screenshots/01-转换.png) | ![起草](docs/screenshots/02-起草带出.png) |
| **体检 · 七类质检与官方版式报告** | **配置 · 发起单位角色化** |
| ![体检](docs/screenshots/03-台账体检.png) | ![配置](docs/screenshots/04-配置.png) |

> 截图数据均为虚构企业（示例控股集团）。

## 功能一览

| 模式 | 流程 |
|---|---|
| **转换** | 上传下级请示（PDF/docx，扫描件自动 OCR）→ 解析＋校验 → 问题卡片**一键采纳**（信用代码校验位/位数异常/台账比对，给出修复建议）→ 核对表单（修正自动写入记忆）→ 生成上级制式请示 |
| **起草** | 表单从零起草：企业信息**一键带出**（记忆＋台账双层合并、名称联想）、出资人表增删、任选链条跳渲染 |
| **台账导入** | 上传本单位现行台账 xlsx 入库（表头自动识别，兼容常见列名别名，含「股东信息明细」时出资人一并带入），带出与校验立即生效；另提供标准模板下载。数据仅存本机 |
| **批量** | 多文件队列：逐份解析生成，单份失败隔离，全部产物 zip 打包下载 |
| **体检** | 台账一键体检：清洗归一→七类质检（重复/校验位/产权链/勾稽/状态矛盾…）→多维统计→官方版式 xlsx 报告；字段填写率一览 |
| **配置** | 组织配置向导：行文链条、各级联系人、一户一文策略、OCR Token（引导获取） |

- **双模板族**：集团→国资委（依据省产权登记工作指引模版）／二级→集团（规格确认稿）；三级跳扩展点就绪
- **记忆系统**：纠错记忆（采纳即学习）、企业事实档案（台账滞后的兜底）、组织惯例——越用越准
- **校验**：GB 32100-2015 统一社会信用代码校验位、删除/插入/替换修复建议（易混字符加权）、台账交叉核对、金额勾稽

## 快速开始

```bash
go build -o cq ./cmd/cq

# 本地界面（首次使用请先在"配置"页签完成组织配置向导）
./cq serve

# 命令行
./cq generate -in 请示.pdf -profile profile.json -out out/
./cq extract -in 请示.pdf --ocr
```

- 界面仅监听 `127.0.0.1`，浏览器自动打开
- 扫描件识别使用 PaddleOCR 开放平台 API（注册免费）；Token 在「配置」页签填入，配置页附官方获取入口
- 一户一文拆分是否启用、各级联系人等均在「配置」页签

## 架构

```
cmd/cq          CLI 与本地界面入口
cmd/cqgui       Windows GUI 入口（内嵌 WebView2 应用窗口）
internal/
  serve         serve/GUI 共用装配（配置加载、端口绑定/复用/回退）
  extract/ocr   PDF 文字层＋docx 直读；PaddleOCR-VL 云 API（按文件哈希缓存）
  parse         结构化解析（登记类型、四路企业名兜底、章节、字段、出资人表）
  split         一户一文拆分（组织策略开关）
  autofill      台账字段补全（仅补缺不覆盖）
  validate      GB 32100 校验位、修复建议、台账交叉核对、金额勾稽
  render        docx 渲染（按链条跳参数化的模板族；承诺书整页自适应）
  ledger        台账 xlsx 索引
  memory        记忆系统
  profile       组织配置包
  pipeline      管线编排
  web           内嵌本地界面
```

`Request` 是中枢数据模型：转换（文档解析）与起草（表单）殊途同归，渲染按跳消费。

## 测试方法：金样回归

用真实语料冻结"输入→期望输出"三件套（提取/解析/渲染），Go 实现逐字段对照，
全绿才算迁移完成。金样仅存本机（含真实业务数据，绝不入库），公开 CI 上
相关测试自动跳过。当前三条金样线各 46/46 全绿。

## 红线

1. 真实企业数据、回归语料、记忆库**永不入库**，示例一律虚构单位
2. OCR Token 等凭据只存本机设置文件（0600）
3. 记忆数据仅本机，无上传/同步/遥测

## 分发（Windows QQ 群场景）

```bash
./scripts/build_windows.sh   # 产出 dist/chanquan-tool-win64.zip（单文件 cq.exe + 使用说明）
```

- 使用者双击 `cq.exe` 即用：直接打开应用窗口（内置 WebView2，无控制台、
  不依赖浏览器；缺 WebView2 的老系统自动回退浏览器打开同一界面），数据不出本机
- poppler（pdftotext.exe）已内嵌进 exe，首次转换 PDF 时自动释放，无需随附文件夹
  （poppler 为 GPL-2.0 软件及社区构建，随包分发时请保留其来源说明）
- 配置页「发起单位」二选一（集团本部 / 二级单位），界面按角色只显示相关字段
- 扫描件 OCR 需 PaddleOCR Token（注册免费，配置页有引导）
- 反馈：使用者零配置，提交后经构建期注入的作者邮箱直达（SMTP 凭据
  经 build_credentials.env 注入，绝不入库）

## 使用文档

- [完整使用教程（docs/使用教程.md）](docs/使用教程.md)：安装、配置、转换/起草两模式、OCR、AI 助手、FAQ
- [组织配置指南（docs/组织配置指南.md）](docs/组织配置指南.md)：字段逐条说明、行文链条与一户一文策略、虚构示例包

## License

MIT
