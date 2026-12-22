// Package llm 是大模型适配层：OpenAI 兼容协议（DeepSeek 官方默认，
// 内网/Ollama 本地模型只需改 base_url），为起草助手与全文校对提供推理能力。
//
// 三条设计原则（与作者确认的决策一致）：
//  1. 可选：未配置 Key 时全部功能优雅降级，核心引擎零影响；
//  2. 建议制：LLM 只产出"建议卡片"，不落盘、不自动修改正文；
//     界面语气是"也许可以更好"，而非纠错审判（错误非错）；
//  3. 隐私分级：L1 占位符脱敏送审（默认）/ L2 全文送审（用户显式触发）/
//     L3 本地模型（base_url 指向内网服务）。
//
// LLM 建议不写入纠错记忆——概率性建议不污染确定性记忆。
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultBaseURL DeepSeek 官方入口（OpenAI 兼容协议）。
const DefaultBaseURL = "https://api.deepseek.com"

// DefaultModel 当前官方推荐的默认模型（deepseek-flash，详见 api-docs.deepseek.com）。
const DefaultModel = "deepseek-flash"

const requestTimeout = 180 * time.Second

// Config 是 LLM 调用配置（来自用户设置；Key 绝不进日志/仓库）。
type Config struct {
	BaseURL string
	Key     string
	Model   string
}

// Client 是 OpenAI 兼容的对话客户端。
type Client struct {
	cfg  Config
	http *http.Client
}

func NewClient(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.Key) == "" {
		return nil, fmt.Errorf("未配置大模型 API Key（可在配置页填写，DeepSeek 注册即可获取）")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: requestTimeout},
	}, nil
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Chat 发起一次对话补全，返回助手回复文本。
func (c *Client) Chat(ctx context.Context, system, user string) (string, error) {
	body, err := json.Marshal(chatRequest{
		Model: c.cfg.Model,
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(c.cfg.BaseURL, "/")+"/chat/completions",
		bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.Key)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("连接大模型服务失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("大模型服务返回 HTTP %d: %s",
			resp.StatusCode, strings.ToValidUTF8(string(raw), "�"))
	}
	var cr chatResponse
	if err := json.Unmarshal(raw, &cr); err != nil {
		return "", fmt.Errorf("响应不是有效 JSON: %w", err)
	}
	if cr.Error != nil {
		return "", fmt.Errorf("大模型服务报错: %s", cr.Error.Message)
	}
	if len(cr.Choices) == 0 {
		return "", fmt.Errorf("大模型未返回任何内容")
	}
	return strings.TrimSpace(cr.Choices[0].Message.Content), nil
}
