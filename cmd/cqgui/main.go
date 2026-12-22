// Command cqgui 是 Windows 分发版的图形入口：双击直接打开应用窗口
// （内嵌 WebView2 加载本机界面），无控制台、不依赖外部浏览器。
// 服务仍只监听 127.0.0.1；WebView2 运行时缺失时回退系统浏览器。
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/config"
	cqserve "github.com/Ta0L1n9X1a0/chanquan-go/internal/serve"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/web"
)

const listenAddr = "127.0.0.1:8787"

const windowTitle = "产权请示生产工具"

func main() {
	eng, err := cqserve.LoadEngine("")
	if err != nil {
		fatal("启动失败", err.Error())
		return
	}
	ln, lerr := cqserve.ListenLocal(listenAddr)
	url := ""
	owns := false
	switch {
	case errors.Is(lerr, cqserve.ErrInstanceRunning):
		// 已有实例在运行：窗口只做查看器，关闭不停掉对方的服务
		url = cqserve.ReuseURL(listenAddr)
	case lerr != nil:
		fatal("启动失败", fmt.Sprintf("监听 %s 失败：%v", listenAddr, lerr))
		return
	default:
		url = cqserve.BrowserURL(ln)
		srv := web.NewServer(eng.Cfg, eng.Settings, eng.Mem, eng.ProfilePath)
		go func() { _ = http.Serve(ln, srv.Handler()) }()
		owns = true
	}
	ensureWebViewDownloadPrompt(webViewDataPath()) // 建窗口前打开"下载前询问保存位置"
	if !runWindow(url) {
		// WebView2 运行时缺失：回退系统浏览器并提示
		cqserve.OpenBrowser(url)
		info(windowTitle,
			"未检测到 WebView2 运行时，已在浏览器中打开界面。\r\n\r\n"+
				"Windows 10/11 一般自带该组件；如需窗口模式，请安装微软\r\n"+
				"Evergreen WebView2 Runtime 后重新运行。")
	}
	if owns && ln != nil {
		_ = ln.Close() // 关窗即退出，释放端口
	}
}

// ensureWebViewDownloadPrompt 打开 WebView2 的"下载前询问保存位置"
// （Chromium 用户偏好 download.prompt_for_download）。必须在建窗口前写入：
// 运行中浏览器进程会持有并覆盖该文件。写失败不致命（仅少询问）。
func ensureWebViewDownloadPrompt(dataPath string) {
	prefs := filepath.Join(dataPath, "EBWebView", "Default", "Preferences")
	if err := os.MkdirAll(filepath.Dir(prefs), 0o755); err != nil {
		return
	}
	var raw map[string]any
	if data, err := os.ReadFile(prefs); err == nil {
		if json.Unmarshal(data, &raw) != nil {
			raw = map[string]any{}
		}
	} else {
		raw = map[string]any{}
	}
	dl, _ := raw["download"].(map[string]any)
	if dl == nil {
		dl = map[string]any{}
	}
	if v, _ := dl["prompt_for_download"].(bool); v {
		return // 已开启
	}
	dl["prompt_for_download"] = true
	raw["download"] = dl
	if data, err := json.Marshal(raw); err == nil {
		_ = os.WriteFile(prefs, data, 0o644)
	}
}

// runWindow 创建内嵌 WebView2 的应用窗口并阻塞到窗口关闭。
// 返回 false 表示 WebView2 运行时不可用（库内部以 panic 报告初始化失败）。
func runWindow(url string) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ok = false
		}
	}()
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  webViewDataPath(),
		WindowOptions: webview2.WindowOptions{
			Title:  windowTitle,
			Width:  1100,
			Height: 760,
			Center: true,
		},
	})
	w.Navigate(url)
	w.Run()
	w.Destroy()
	return true
}

// webViewDataPath 指定 WebView2 用户数据目录（默认落在 exe 同目录，
// 桌面/只读介质下会初始化失败）。
func webViewDataPath() string {
	return filepath.Join(config.Dir(), "webview2")
}

// fatal 在无控制台的 GUI 模式下以消息框呈现致命错误。
func fatal(title, text string) {
	msgBox(title, text, 0x10) // MB_ICONERROR
}

// info 以消息框呈现一般提示。
func info(title, text string) {
	msgBox(title, text, 0x40) // MB_ICONINFORMATION
}

// msgBox 调用 user32.MessageBoxW（GUI 子系统没有控制台可打印）。
func msgBox(title, text string, flags uintptr) {
	proc := windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW")
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	proc.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags)
}
