package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDesensitizeRoundtrip(t *testing.T) {
	text := "根据示例商贸新零售有限公司2026年2月14日决议，注册资本1000万元，" +
		"统一社会信用代码91420103MAK7UU7T7E，持股51%。"
	orgs := []string{"示例商贸新零售有限公司"}
	masked, mapping := Desensitize(text, orgs)
	if strings.Contains(masked, "示例商贸新零售有限公司") {
		t.Error("机构名未脱敏")
	}
	if strings.Contains(masked, "1000万元") || strings.Contains(masked, "2026年2月14日") {
		t.Error("金额/日期未脱敏: " + masked)
	}
	if !strings.Contains(masked, "{ORG1}") || !strings.Contains(masked, "{AMT1}") ||
		!strings.Contains(masked, "{DATE1}") || !strings.Contains(masked, "{CODE1}") {
		t.Errorf("占位符缺失: %s", masked)
	}
	back := Unmask(masked, mapping)
	if back != text {
		t.Errorf("还原不一致:\n got : %q\n want: %q", back, text)
	}
}

func TestDesensitizeLongNameFirst(t *testing.T) {
	// "示例商贸新零售有限公司" 与 "示例商贸新" 同现时，长名优先替换
	text := "示例商贸新零售有限公司应收账款"
	masked, mapping := Desensitize(text, []string{"示例商贸新", "示例商贸新零售有限公司"})
	if strings.Contains(masked, "示例商贸新零售") {
		t.Errorf("长名应先整体替换: %s", masked)
	}
	if Unmask(masked, mapping) != text {
		t.Errorf("还原失败: %s", Unmask(masked, mapping))
	}
}

func mockDeepSeek(t *testing.T, reply string) (*Client, func()) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			w.WriteHeader(401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": reply}},
			},
		})
	}))
	cfg := Config{BaseURL: ts.URL, Key: "test-key", Model: "deepseek-flash"}
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c, ts.Close
}

func TestReviewMock(t *testing.T) {
	reply := `[{"type":"语言","original":"咱们公司","suggestion":"我公司","reason":"公文语体"}]`
	c, closeFn := mockDeepSeek(t, reply)
	defer closeFn()
	text := "咱们公司2026年2月14日设立示例商贸新公司，注册资本1000万元。"
	issues, err := Review(context.Background(), c, text,
		[]string{"示例商贸新公司"}, "L1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 1 || issues[0].Suggestion != "我公司" {
		t.Fatalf("建议解析异常: %+v", issues)
	}
	// L1 建议 经脱敏映射回原文——占位符不应泄漏
	for _, iss := range issues {
		if strings.Contains(iss.Suggestion, "{") {
			t.Errorf("占位符泄漏: %q", iss.Suggestion)
		}
	}
}

func TestReviewEmptyText(t *testing.T) {
	c, closeFn := mockDeepSeek(t, "[]")
	defer closeFn()
	if _, err := Review(context.Background(), c, "  ", nil, "L1", nil); err == nil {
		t.Fatal("空文本应报错")
	}
}

func TestDraftMock(t *testing.T) {
	reply := "根据某公司2026年2月14日董事会决议，我公司投资设立该公司。"
	c, closeFn := mockDeepSeek(t, reply)
	defer closeFn()
	got, err := DraftNarration(context.Background(), c,
		"某公司董事会于2026年2月14日决议投资设立新公司。", "占有",
		"新公司", map[string]string{"est": "2026年2月14日"}, nil,
		[]string{"发文口径：以本集团名义行文"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "董事会决议") {
		t.Errorf("草稿异常: %q", got)
	}
}

func TestChatAuthError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(401)
	}))
	defer ts.Close()
	c, _ := NewClient(Config{BaseURL: ts.URL, Key: "bad", Model: "m"})
	if _, err := c.Chat(context.Background(), "s", "u"); err == nil {
		t.Fatal("错误 Key 应报错")
	}
}

func TestNoKeyFails(t *testing.T) {
	if _, err := NewClient(Config{}); err == nil {
		t.Fatal("无 Key 应拒绝构建客户端")
	}
}
