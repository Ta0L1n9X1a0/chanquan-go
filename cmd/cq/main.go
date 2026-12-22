// Command cq 是产权请示生产工具（Go 版）的命令行入口。
// Phase 1 逐步实现 generate 等子命令；Phase 2 增加 serve 本地界面。
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/config"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/extract"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/parse"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/pipeline"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/render"
	cqserve "github.com/Ta0L1n9X1a0/chanquan-go/internal/serve"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/web"
)

// Version 语义化版本；Phase 3 由 GoReleaser 注入正式版本号。
const Version = "0.4.0"

const usage = `cq —— 产权请示生产工具（Go 版）

用法：
  cq             无参数启动（双击运行）：打开本地傻瓜式界面，等价 cq serve
  cq version     打印版本
  cq extract     提取中间结构 JSON（-in 文件 [--ocr]）
  cq generate    二级公司请示 → 集团制式请示（-in -profile [-out -date -type]）
  cq serve       本地傻瓜式界面（-profile [-addr]）：核对＋一键采纳＋生成
`

func main() {
	if len(os.Args) < 2 {
		// 双击启动（无参数）：按使用说明直接进入本地界面。
		runServeGUI()
		return
	}
	switch os.Args[1] {
	case "version":
		fmt.Println("cq " + Version)
	case "extract":
		runExtract(os.Args[2:])
	case "generate":
		runGenerate(os.Args[2:])
	case "serve":
		runServe(os.Args[2:])
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "未知命令：%s\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
}

// runExtract 输出提取中间结构 JSON（调试与后续阶段对照用）。
// --ocr 时扫描件走 PaddleOCR-VL（按哈希缓存；与 Python extract_smart 同款）。
func runExtract(args []string) {
	fs := flag.NewFlagSet("extract", flag.ExitOnError)
	in := fs.String("in", "", "输入文件（.pdf/.docx）")
	ocr := fs.Bool("ocr", false, "扫描件走 PaddleOCR-VL 识别（按哈希缓存）")
	_ = fs.Parse(args)
	if *in == "" {
		fmt.Fprintln(os.Stderr, "extract 需要 -in 文件")
		os.Exit(2)
	}
	var data *extract.Extracted
	var err error
	if *ocr {
		data, err = pipeline.SmartExtract(*in, config.LoadSettings())
	} else {
		data, err = extract.Extract(*in)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
		os.Exit(2) // 与 Python 参照实现一致：提取失败退出码 2
	}
	out, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "JSON 编码失败：%s\n", err)
		os.Exit(1)
	}
	fmt.Println(string(out))
}

func runServe(args []string) {
	code, err := serve(args, false)
	if err != nil {
		if code == 0 {
			code = 1
		}
		fmt.Fprintf(os.Stderr, "%v\n", err)
	}
	os.Exit(code)
}

// runServeGUI 处理双击启动（无参数）：直接进入本地界面。
// 致命错误时打印原因并等待回车，避免控制台一闪而过被误认为"无法运行"。
func runServeGUI() {
	code, err := serve(nil, true)
	if err != nil {
		if code == 0 {
			code = 1
		}
		fmt.Fprintf(os.Stderr, "\n启动失败：%v\n", err)
		fmt.Fprint(os.Stderr, "\n按回车键退出…")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
	os.Exit(code)
}

// serve 加载配置并启动本地界面；返回退出码（0 正常）。
// gui=true 时为双击启动：提示面向普通使用者（先绑定端口再开浏览器，
// 端口被占时复用已有实例；错误由调用方停留显示）。
func serve(args []string, gui bool) (int, error) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8787", "本地监听地址（仅本机可达）")
	profile := fs.String("profile", "", "引擎配置 JSON（组织配置包）")
	noBrowser := fs.Bool("no-browser", false, "不自动打开浏览器")
	_ = fs.Parse(args)
	if gui {
		fmt.Printf("产权请示生产工具 %s —— 正在启动本地界面…\n", Version)
	}
	eng, err := cqserve.LoadEngine(*profile)
	if err != nil {
		return 3, err
	}
	if eng.Profile == "" {
		fmt.Fprintln(os.Stderr, "提示：尚无组织配置包，请打开页面底部的「组织配置向导」完成首次配置。")
	}
	ln, err := cqserve.ListenLocal(*addr)
	if errors.Is(err, cqserve.ErrInstanceRunning) {
		// 已有本程序实例在运行：直接打开既有界面并退出（防双开互踩记忆库）
		url := cqserve.ReuseURL(*addr)
		fmt.Printf("检测到程序已在运行：%s（正在打开界面）\n", url)
		if !*noBrowser {
			cqserve.OpenBrowser(url)
		}
		return 0, nil
	}
	if err != nil {
		return 1, fmt.Errorf("监听 %s 失败：%w", *addr, err)
	}
	url := cqserve.BrowserURL(ln)
	srv := web.NewServer(eng.Cfg, eng.Settings, eng.Mem, eng.ProfilePath)
	if !*noBrowser {
		go cqserve.OpenBrowser(url)
	}
	hint := "仅本机可达，Ctrl+C 停止"
	if gui {
		hint = "仅本机可达；关闭本窗口即退出程序"
	}
	fmt.Printf("服务已启动：%s（%s）\n", url, hint)
	if err := http.Serve(ln, srv.Handler()); err != nil {
		return 1, fmt.Errorf("服务退出：%w", err)
	}
	return 0, nil
}

func runGenerate(args []string) {
	fs := flag.NewFlagSet("generate", flag.ExitOnError)
	in := fs.String("in", "", "输入文件（.pdf/.docx）")
	out := fs.String("out", "", "输出目录（默认与输入同目录）")
	profile := fs.String("profile", "", "引擎配置 JSON（组织配置包，Phase 3 起为标准入口）")
	date := fs.String("date", "", "成文日期，如 2026年11月3日（默认今天）")
	kind := fs.String("type", "", "强制指定登记类型（注销|变动|占有）")
	ocr := fs.Bool("ocr", false, "扫描件走 PaddleOCR-VL 识别（按哈希缓存）")
	_ = fs.Parse(args)
	if *in == "" || *profile == "" {
		fmt.Fprintln(os.Stderr, "generate 需要 -in 与 -profile")
		os.Exit(3)
	}
	settings := config.LoadSettings()
	cfg, err := pipeline.LoadEngineCfg(*profile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "读取引擎配置失败：%s\n", err)
		os.Exit(3)
	}
	cfg.ApplySettings(settings)
	forceKind := ""
	if *kind != "" {
		forceKind = *kind
	}
	var ex *extract.Extracted
	if *ocr {
		ex, err = pipeline.SmartExtract(*in, settings)
	} else {
		ex, err = extract.Extract(*in)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
		os.Exit(2)
	}
	reqs, err := pipeline.PrepareRequests(ex, cfg, settings, forceKind, "")
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
		os.Exit(1) // 与 Python 参照实现一致：解析失败退出码 1
	}
	dateCN := *date
	if dateCN == "" {
		y, mo, d := time.Now().Date()
		dateCN = fmt.Sprintf("%d年%d月%d日", y, int(mo), d)
	}
	outDir := *out
	if outDir == "" {
		outDir = filepath.Dir(*in)
	}
	contact := cfg.GroupContact()
	for _, req := range reqs {
		outPath, err := render.Generate(req, outDir, cfg.GroupName, cfg.SubmitTo, contact, dateCN)
		if err != nil {
			fmt.Fprintf(os.Stderr, "生成失败：%s\n", err)
			os.Exit(1)
		}
		fmt.Printf("类型：%s    户数：%d\n", parse.TypePhrase[req.Kind], len(req.Companies))
		fmt.Println("已生成：" + outPath)
		for _, w := range req.Warnings {
			fmt.Println("  [提示] " + w)
		}
	}
}
