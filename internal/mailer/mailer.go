// Package mailer 用标准库实现 SMTP 发信（QQ 邮箱等需要 LOGIN 鉴权的
// 服务商亦支持）。465 端口走隐式 TLS，其他端口先明文连接再按需升级。
package mailer

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"strings"
)

// 构建期注入的作者凭据（scripts/build_windows.sh 从 build_credentials.env
// 经 -ldflags -X 写入；凭据文件已 gitignore，绝不进仓库）。
var (
	smtpFrom = "" // 发件邮箱（作者）
	smtpPass = "" // SMTP 授权码（作者）
	smtpTo   = "" // 收件邮箱（作者）
)

// BuildCreds 返回构建期注入的凭据（feedback 邮件路径的零配置兜底）。
func BuildCreds() (from, pass, to string) {
	return smtpFrom, smtpPass, smtpTo
}

// Client 是 OpenAI 兼容的对话客户端。
// Config 是发信配置。
type Config struct {
	Host string // 如 smtp.qq.com:465
	User string // 发信邮箱（QQ 邮箱地址）
	Pass string // 授权码（不是 QQ 密码）
	To   string // 收件邮箱
}

// loginAuth 实现 SMTP LOGIN 鉴权（QQ/163 等国内服务商普遍要求）。
type loginAuth struct {
	user, pass string
}

func (a *loginAuth) Start(_ *smtp.ServerInfo) (string, []byte, error) {
	return "LOGIN", []byte(a.user), nil
}

func (a *loginAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	prompt := strings.ToLower(strings.TrimSpace(string(fromServer)))
	if strings.Contains(prompt, "username") || strings.Contains(prompt, "用户名") {
		return []byte(a.user), nil
	}
	if strings.Contains(prompt, "password") || strings.Contains(prompt, "密码") ||
		strings.Contains(prompt, "授权码") {
		return []byte(a.pass), nil
	}
	return []byte(a.pass), nil
}

// Send 发送一封 UTF-8 邮件。
func Send(cfg Config, subject, body string) error {
	_, port := splitHostPort(cfg.Host, "465")
	from := cfg.User
	if from == "" {
		return fmt.Errorf("发信邮箱未配置")
	}
	if cfg.To == "" {
		cfg.To = from
	}

	var conn net.Conn
	var err error
	if port == "465" {
		conn, err = tls.Dial("tcp", cfg.Host, &tls.Config{ServerName: hostOnlyName(cfg.Host)})
		if err != nil {
			return fmt.Errorf("TLS 连接失败: %w", err)
		}
	} else {
		conn, err = net.Dial("tcp", cfg.Host)
		if err != nil {
			return fmt.Errorf("连接失败: %w", err)
		}
	}
	hostname := "localhost"
	c, err := smtp.NewClient(conn, hostname)
	if err != nil {
		conn.Close()
		return fmt.Errorf("SMTP 握手失败: %w", err)
	}
	defer c.Close()

	if port != "465" {
		// 明文端口尝试 STARTTLS（服务器支持才升级）
		if ok, _ := c.Extension("STARTTLS"); ok {
			serverName := hostOnlyName(cfg.Host)
			if err = c.StartTLS(&tls.Config{ServerName: serverName}); err != nil {
				conn.Close()
				return fmt.Errorf("STARTTLS 失败: %w", err)
			}
			c, err = smtp.NewClient(conn, hostname)
			if err != nil {
				return fmt.Errorf("TLS 会话建立失败: %w", err)
			}
		}
	}

	auth := &loginAuth{user: from, pass: cfg.Pass}
	if ok, _ := c.Extension("AUTH"); ok {
		if err = c.Auth(auth); err != nil {
			return fmt.Errorf("SMTP 鉴权失败（请检查授权码）: %w", err)
		}
	}
	if err = c.Mail(from); err != nil {
		return fmt.Errorf("MAIL 失败: %w", err)
	}
	if err = c.Rcpt(cfg.To); err != nil {
		return fmt.Errorf("RCPT 失败: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("DATA 失败: %w", err)
	}
	msg := buildMessage(from, cfg.To, subject, body)
	if _, err = w.Write([]byte(msg)); err != nil {
		return fmt.Errorf("写入正文失败: %w", err)
	}
	if err = w.Close(); err != nil {
		return fmt.Errorf("结束会话失败: %w", err)
	}
	return c.Quit()
}

func buildMessage(from, to, subject, body string) string {
	var b strings.Builder
	b.WriteString("From: " + mimeQ(from) + " <" + from + ">\r\n")
	b.WriteString("To: <" + to + ">\r\n")
	b.WriteString("Subject: " + mimeQ(subject) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))
	b.WriteString("\r\n")
	return b.String()
}

// mimeQ 对非 ASCII 主题做 RFC 2047 编码。
func mimeQ(s string) string {
	if isASCII(s) {
		return s
	}
	var b strings.Builder
	b.WriteString("=?utf-8?B?")
	const line = 52
	r := []rune(s)
	for i := 0; i < len(r); i += line {
		end := i + line
		if end > len(r) {
			end = len(r)
		}
		chunk := string(r[i:end])
		enc := base64Encode([]byte(chunk))
		b.WriteString(enc)
		if end < len(r) {
			b.WriteString("?=\r\n =?utf-8?B?")
		}
	}
	b.WriteString("?=")
	return b.String()
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

func splitHostPort(hp, defPort string) (string, string) {
	idx := strings.LastIndex(hp, ":")
	if idx < 0 {
		return hp, defPort
	}
	return hp[:idx], hp[idx+1:]
}

func hostOnlyName(hp string) string {
	h, _ := splitHostPort(hp, "")
	return h
}
