// PaddleOCR 官方 API 客户端（同步阻塞）：submit → poll → fetch JSONL。
// 对应 Python 参照实现 _http.py + _poller.py + results.py 的最小线协议。
package ocr

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultBaseURL 官方 API 基址（可用环境变量 PADDLEOCR_BASE_URL 覆盖）。
const DefaultBaseURL = "https://paddleocr.aistudio-app.com"

const apiPath = "/api/v2/ocr/jobs"

const (
	requestTimeout = 300 * time.Second  // 对应 ocr_pdf_markdown 的 request_timeout=300
	pollTimeout    = 1800 * time.Second // 对应 poll_timeout=1800
	pollInitial    = 3 * time.Second    // DEFAULT_INITIAL_INTERVAL
	pollMultiplier = 1.5
	pollMax        = 15 * time.Second // DEFAULT_MAX_INTERVAL
)

// DocPage 是文档解析结果的一页（仅保留工具链用到的字段）。
type DocPage struct {
	MarkdownText   string
	MarkdownImages map[string]string
}

// Client 是同步阻塞客户端。
type Client struct {
	token   string
	baseURL string
	http    *http.Client
}

// NewClient 构造客户端；token 缺失时立即报认证错误（对应 __init__）。
func NewClient(token string) (*Client, error) {
	if token == "" {
		token = os.Getenv("PADDLEOCR_ACCESS_TOKEN")
	}
	if token == "" {
		return nil, &AuthError{"Token is required. Set PADDLEOCR_ACCESS_TOKEN or pass token=."}
	}
	base := os.Getenv("PADDLEOCR_BASE_URL")
	if base == "" {
		base = DefaultBaseURL
	}
	return &Client{
		token:   token,
		baseURL: strings.TrimRight(base, "/"),
		http:    &http.Client{Timeout: requestTimeout},
	}, nil
}

// ParseDocument 提交文档解析任务并阻塞等待结果（对应 parse_document）。
func (c *Client) ParseDocument(model, filePath string) ([]DocPage, error) {
	jobID, err := c.submitFile(model, filePath)
	if err != nil {
		return nil, err
	}
	lines, err := c.pollUntilDone(jobID)
	if err != nil {
		return nil, err
	}
	return parseDocParsingResult(jobID, lines)
}

// submitFile 对应 submit_file：multipart model + optionalPayload + file。
func (c *Client) submitFile(model, filePath string) (string, error) {
	if _, err := os.Stat(filePath); err != nil {
		return "", &InvalidRequestError{fmt.Sprintf("file not found: %s", filePath)}
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("model", model)
	// 默认负载：PaddleOCRVLOptions 全 None → {}（对应 default_payload）
	_ = w.WriteField("optionalPayload", "{}")
	fw, err := w.CreateFormFile("file", filepath.Base(filePath))
	if err != nil {
		return "", &NetworkError{err.Error()}
	}
	f, err := os.Open(filePath)
	if err != nil {
		return "", &NetworkError{err.Error()}
	}
	defer f.Close()
	if _, err := io.Copy(fw, f); err != nil {
		return "", &NetworkError{err.Error()}
	}
	if err := w.Close(); err != nil {
		return "", &NetworkError{err.Error()}
	}
	data, err := c.do("POST", c.baseURL+apiPath, &buf, w.FormDataContentType())
	if err != nil {
		return "", err
	}
	return extractJobID(data)
}

// pollUntilDone 对应 Poller.poll_until_done：退避轮询至 done/failed。
func (c *Client) pollUntilDone(jobID string) ([]map[string]any, error) {
	start := time.Now()
	deadline := start.Add(pollTimeout)
	interval := pollInitial
	for {
		now := time.Now()
		if !now.Before(deadline) {
			return nil, &PollTimeoutError{jobID, now.Sub(start).Seconds()}
		}
		data, err := c.getJobStatus(jobID)
		if err != nil {
			return nil, err
		}
		state, ok := data["state"].(string)
		switch {
		case !ok || (state != "pending" && state != "running" && state != "done" && state != "failed"):
			return nil, &ResponseFormatError{fmt.Sprintf("Unknown or missing job state: %v", data["state"])}
		case state == "done":
			jsonURL, err := resultJSONURL(data)
			if err != nil {
				return nil, err
			}
			return c.fetchJSONL(jsonURL)
		case state == "failed":
			msg := "Unknown error"
			if m, ok := data["errorMsg"].(string); ok && m != "" {
				msg = m
			}
			return nil, &JobFailedError{jobID, msg}
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, &PollTimeoutError{jobID, time.Since(start).Seconds()}
		}
		sleep := interval
		if remaining < sleep {
			sleep = remaining
		}
		time.Sleep(sleep)
		interval = time.Duration(float64(interval) * pollMultiplier)
		if interval > pollMax {
			interval = pollMax
		}
	}
}

// getJobStatus 对应 get_job_status：GET jobs/{id} 并解包 data。
func (c *Client) getJobStatus(jobID string) (map[string]any, error) {
	data, err := c.do("GET", c.baseURL+apiPath+"/"+url.PathEscape(jobID), nil, "")
	if err != nil {
		return nil, err
	}
	return data, nil
}

// do 发请求并解包 {code, data} 信封（对应 _response_data/unwrap_api_response）。
func (c *Client) do(method, rawURL string, body io.Reader, contentType string) (map[string]any, error) {
	req, err := http.NewRequest(method, rawURL, body)
	if err != nil {
		return nil, &NetworkError{err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, &NetworkError{err.Error()}
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, &NetworkError{readErr.Error()}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, classifyHTTPStatus(resp.StatusCode, apiMessage(raw, resp.StatusCode))
	}
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil || payload == nil {
		return nil, &ResponseFormatError{"Response body is not valid JSON: " + strings.ToValidUTF8(string(raw), "\uFFFD")}
	}
	if code := payloadNumber(payload["code"]); code != 0 {
		return nil, &APIError{resp.StatusCode, apiMessage(raw, resp.StatusCode)}
	}
	data, ok := payload["data"].(map[string]any)
	if !ok {
		return nil, &ResponseFormatError{"Response JSON must contain object field 'data'."}
	}
	return data, nil
}

// fetchJSONL 对应 fetch_jsonl：预签名结果链接（不带认证头）拉 JSONL。
func (c *Client) fetchJSONL(jsonURL string) ([]map[string]any, error) {
	resp, err := c.http.Get(jsonURL)
	if err != nil {
		return nil, &NetworkError{err.Error()}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &APIError{resp.StatusCode, fmt.Sprintf("HTTP %d fetching result", resp.StatusCode)}
	}
	var lines []map[string]any
	for _, ln := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(ln), &obj) != nil {
			return nil, &ResultParseError{"Malformed JSONL result payload"}
		}
		lines = append(lines, obj)
	}
	return lines, nil
}

// ---- 信封与结果解析辅助（对应 _core.py / _poller.py）----

func apiMessage(raw []byte, status int) string {
	var payload map[string]any
	if json.Unmarshal(raw, &payload) == nil && payload != nil {
		for _, key := range []string{"msg", "errorMsg", "message"} {
			if v, ok := payload[key].(string); ok && v != "" {
				return v
			}
		}
		if data, ok := payload["data"].(map[string]any); ok {
			if v, ok := data["errorMsg"].(string); ok && v != "" {
				return v
			}
		}
	}
	return strings.ToValidUTF8(string(raw), "\uFFFD")
}

// payloadNumber 把 JSON 数字（float64/json.Number）读成 0/非 0 语义，
// 缺失视为 0（对应 payload.get("code", 0)）。
func payloadNumber(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	default:
		return 0
	}
}

func extractJobID(data map[string]any) (string, error) {
	jobID, ok := data["jobId"].(string)
	if !ok || jobID == "" {
		return "", &ResponseFormatError{"Response data must contain non-empty string 'jobId'."}
	}
	return jobID, nil
}

func resultJSONURL(data map[string]any) (string, error) {
	resultURL, ok := data["resultUrl"].(map[string]any)
	if !ok {
		return "", &ResponseFormatError{"Done job response must contain object 'resultUrl'."}
	}
	jsonURL, ok := resultURL["jsonUrl"].(string)
	if !ok || jsonURL == "" {
		return "", &ResponseFormatError{"Done job response resultUrl must contain non-empty string 'jsonUrl'."}
	}
	return jsonURL, nil
}

// parseDocParsingResult 对应 parse_doc_parsing_result：JSONL → 页列表。
func parseDocParsingResult(jobID string, lines []map[string]any) ([]DocPage, error) {
	var pages []DocPage
	for _, lineObj := range lines {
		result, ok := lineObj["result"].(map[string]any)
		if !ok {
			return nil, &ResultParseError{"Malformed document parsing result payload: missing 'result'"}
		}
		items, ok := result["layoutParsingResults"].([]any)
		if !ok {
			return nil, &ResultParseError{"Malformed document parsing result payload: missing 'layoutParsingResults'"}
		}
		for _, it := range items {
			item, ok := it.(map[string]any)
			if !ok {
				return nil, &ResultParseError{"Malformed document parsing result payload: bad layoutParsingResult"}
			}
			md, ok := item["markdown"].(map[string]any)
			if !ok {
				return nil, &ResultParseError{"Malformed document parsing result payload: missing 'markdown'"}
			}
			text, _ := md["text"].(string)
			page := DocPage{MarkdownText: text}
			if images, ok := md["images"].(map[string]any); ok {
				page.MarkdownImages = map[string]string{}
				for k, v := range images {
					if s, ok := v.(string); ok {
						page.MarkdownImages[k] = s
					}
				}
			}
			pages = append(pages, page)
		}
	}
	return pages, nil
}
