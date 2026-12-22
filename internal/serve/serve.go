// Package serve 抽出 CLI serve 与 GUI 启动共用的装配逻辑：
// 引擎配置/记忆库加载、本地端口绑定（既有实例复用＋端口回退）、
// 访问地址计算。GUI 与 CLI 的行为口径必须一致。
package serve

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/config"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/memory"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/pipeline"
)

// ErrInstanceRunning 表示端口已被本程序实例占用（应复用而非双开）。
var ErrInstanceRunning = errors.New("cq 已在本端口运行")

// Engine 是启动装配结果：引擎配置＋设置＋记忆库一次性就绪。
type Engine struct {
	Cfg         *pipeline.EngineCfg
	Settings    config.Settings
	Mem         *memory.Store
	Profile     string // 实际生效的组织配置包路径（空 = 尚未完成配置向导）
	ProfilePath string // 组织配置包落盘路径（向导保存用）
}

// LoadEngine 加载设置/组织配置包/记忆库（serve 与 GUI 共用）。
// profile 为空时自动采用向导保存的组织配置包；文件缺失不报错（首次使用）。
func LoadEngine(profile string) (*Engine, error) {
	settings := config.LoadSettings()
	if profile == "" {
		def := pipeline.ProfilePath()
		if st, err := os.Stat(def); err == nil && !st.IsDir() {
			profile = def
		}
	}
	cfg := &pipeline.EngineCfg{}
	cfg.ApplySettings(settings)
	if profile != "" {
		var err error
		cfg, err = pipeline.LoadEngineCfg(profile)
		if err != nil {
			return nil, fmt.Errorf("读取引擎配置失败：%w", err)
		}
		cfg.ApplySettings(settings) // settings 覆盖链同样生效
	}
	mem, err := memory.LoadDefault()
	if err != nil {
		return nil, fmt.Errorf("读取记忆库失败：%w", err)
	}
	return &Engine{Cfg: cfg, Settings: settings, Mem: mem, Profile: profile, ProfilePath: pipeline.ProfilePath()}, nil
}

// ListenLocal 绑定 addr；端口被占用时先探测是否已有本程序实例
// （双击多次/旧实例未退出），是则返回 ErrInstanceRunning，
// 否则依次尝试递增端口（默认 8787 起共 10 个），避免"端口被占=启动失败"。
// 不按 errno 细分失败原因：Go 在 Windows 上的 EADDRINUSE 与实际
// WSAEADDRINUSE 不一致，探测法跨平台可靠。
func ListenLocal(addr string) (net.Listener, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return net.Listen("tcp", addr)
	}
	base, err := strconv.Atoi(port)
	if err != nil {
		return net.Listen("tcp", addr)
	}
	var lastErr error
	for i := 0; i < 10; i++ {
		la := net.JoinHostPort(host, strconv.Itoa(base+i))
		ln, err := net.Listen("tcp", la)
		if err == nil {
			return ln, nil
		}
		if i == 0 && instanceRunning(host, base) {
			return nil, ErrInstanceRunning
		}
		lastErr = err
	}
	return nil, lastErr
}

// instanceRunning 探测 host:port 是否已有 cq 界面实例（按首页标题识别）。
func instanceRunning(host string, port int) bool {
	if host == "" {
		host = "127.0.0.1"
	}
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8192))
	return err == nil && bytes.Contains(body, []byte("产权请示生产工具"))
}

// ReuseURL 还原已运行实例的界面地址（空 host 按 127.0.0.1 显示）。
func ReuseURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	if host == "" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// BrowserURL 取监听地址对应的访问地址（通配监听按 127.0.0.1 显示）。
func BrowserURL(ln net.Listener) string {
	host, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		return "http://" + ln.Addr().String()
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// OpenBrowser 尽力打开系统浏览器（失败不致命；GUI 缺 WebView2 时的回退路径）。
func OpenBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
