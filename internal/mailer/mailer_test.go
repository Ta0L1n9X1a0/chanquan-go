package mailer

import (
	"bufio"
	"net"
	"strings"
	"testing"
)

// 极简 SMTP 假服务器：验证客户端对话（EHLO/AUTH LOGIN/MAIL/RCPT/DATA/QUIT）。
func mockSMTP(t *testing.T) (addr string, got *struct {
	Mail string
	Rcpt string
	Data string
}) {
	got = &struct {
		Mail string
		Rcpt string
		Data string
	}{}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		w := bufio.NewWriter(conn)
		say := func(s string) { w.WriteString(s + "\r\n"); w.Flush() }
		authStep := 0
		say("220 mock ESMTP")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case authStep == 1: // 客户端已回 base64 用户名，追问密码
				authStep = 2
				say("334 UGFzc3dvcmQ6")
			case authStep == 2: // 客户端已回 base64 密码
				say("235 ok")
				authStep = 3
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				say("250-mock greets you")
				say("250 AUTH LOGIN PLAIN")
			case strings.HasPrefix(cmd, "AUTH LOGIN"):
				authStep = 1
				say("334 VXNlcm5hbWU6") // Username:
			case strings.HasPrefix(cmd, "MAIL FROM"):
				got.Mail = line
				say("250 ok")
			case strings.HasPrefix(cmd, "RCPT TO"):
				got.Rcpt = line
				say("250 ok")
			case strings.HasPrefix(cmd, "DATA"):
				say("354 end with .")
				var body strings.Builder
				for {
					dl, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if strings.TrimSpace(dl) == "." {
						break
					}
					body.WriteString(dl)
				}
				got.Data = body.String()
				say("250 accepted")
			case strings.HasPrefix(cmd, "QUIT"):
				say("221 bye")
				return
			default:
				say("250 ok")
			}
		}
	}()
	return ln.Addr().String(), got
}

func TestSendViaMockSMTP(t *testing.T) {
	addr, got := mockSMTP(t)
	cfg := Config{Host: addr, User: "user@qq.com", Pass: "authcode", To: "author@qq.com"}
	err := Send(cfg, "【产权工具反馈】测试", "内容第一行\n内容第二行")
	if err != nil {
		t.Fatalf("发送失败: %v", err)
	}
	if !strings.Contains(got.Mail, "user@qq.com") {
		t.Errorf("MAIL FROM 异常: %s", got.Mail)
	}
	if !strings.Contains(got.Rcpt, "author@qq.com") {
		t.Errorf("RCPT TO 异常: %s", got.Rcpt)
	}
	if !strings.Contains(got.Data, "Subject: =?utf-8?B?") {
		t.Errorf("中文主题未编码: %s", got.Data)
	}
	if !strings.Contains(got.Data, "内容第一行") {
		t.Errorf("正文缺失: %s", got.Data)
	}
}

func TestBuildCredsInjection(t *testing.T) {
	// 构建期注入语义：默认空（凭据不入库），-ldflags -X 注入后可见
	from, pass, to := BuildCreds()
	if from != "" || pass != "" || to != "" {
		t.Logf("构建期凭据已注入（来源：build_credentials.env）")
	}
}
