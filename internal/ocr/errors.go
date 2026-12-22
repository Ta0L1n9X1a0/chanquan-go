// Package ocr 是 PaddleOCR-VL 扫描件识别适配：PDF → markdown → 引擎中间
// 结构 Extracted，并按文件哈希缓存识别结果。对应 Python 参照实现
// ocr/paddle_vl.py 与 ocr/paddle_api/*（官方 SDK 的最小线协议移植）。
//
// 线协议（对应 _http.py/_core.py/_poller.py）：
//
//	POST {base}/api/v2/ocr/jobs  multipart: model, optionalPayload, file
//	GET  {base}/api/v2/ocr/jobs/{jobId}          轮询 state: pending/running/done/failed
//	GET  {resultUrl}.jsonUrl                     JSONL → layoutParsingResults[].markdown.text
//
// 默认负载为空对象（PaddleOCRVLOptions 全 None），轮询退避 3s×1.5 封顶 15s。
package ocr

import "fmt"

// OcrError 面向用户的 OCR 失败。
type OcrError struct{ Msg string }

func (e *OcrError) Error() string { return e.Msg }

// APIError 非 2xx 响应（对应 errors.APIError，含 429 限额）。
type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Message)
}

// AuthError Token 缺失/无效/过期（HTTP 401/403）。
type AuthError struct{ Msg string }

func (e *AuthError) Error() string { return e.Msg }

// 其余错误类型与参照实现一一对应，供上层甄别与用户提示。
type (
	// InvalidRequestError 参数无效（HTTP 400）。
	InvalidRequestError struct{ Msg string }
	// NetworkError 网络连接失败。
	NetworkError struct{ Msg string }
	// RequestTimeoutError 单次 HTTP 请求超时。
	RequestTimeoutError struct{ Msg string }
	// ResponseFormatError 响应不符合文档化结构。
	ResponseFormatError struct{ Msg string }
	// ResultParseError 结果 JSONL 无法按预期结构解析。
	ResultParseError struct{ Msg string }
	// JobFailedError 服务端任务失败（state=failed）。
	JobFailedError struct {
		JobID string
		Msg   string
	}
	// PollTimeoutError 轮询超时。
	PollTimeoutError struct {
		JobID   string
		Seconds float64
	}
)

func (e *InvalidRequestError) Error() string { return e.Msg }
func (e *NetworkError) Error() string        { return e.Msg }
func (e *RequestTimeoutError) Error() string { return e.Msg }
func (e *ResponseFormatError) Error() string { return e.Msg }
func (e *ResultParseError) Error() string    { return e.Msg }
func (e *JobFailedError) Error() string {
	return fmt.Sprintf("Job %s failed: %s", e.JobID, e.Msg)
}
func (e *PollTimeoutError) Error() string {
	return fmt.Sprintf("Timed out after %.1fs waiting for job %s", e.Seconds, e.JobID)
}

// classifyHTTPStatus 对应 _core.raise_for_status：按状态码归类错误。
func classifyHTTPStatus(status int, msg string) error {
	switch {
	case status == 401 || status == 403:
		return &AuthError{fmt.Sprintf("Authentication failed: %s", msg)}
	case status == 400:
		return &InvalidRequestError{fmt.Sprintf("Bad request: %s", msg)}
	case status == 429:
		return &APIError{429, fmt.Sprintf("Rate limit exceeded: %s", msg)}
	case status == 503 || status == 504:
		return &APIError{status, fmt.Sprintf("Service unavailable: %s", msg)}
	default:
		return &APIError{status, msg}
	}
}
