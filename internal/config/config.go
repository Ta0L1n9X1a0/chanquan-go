// Package config 对应 Python 参照实现 config.py：用户级设置存
// ~/.config/chanquan-workbench/settings.json（0600），未知键原样保留。
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// SettingsPath 是用户级设置文件路径。
func SettingsPath() string {
	return filepath.Join(Dir(), "settings.json")
}

// Dir 是用户级工作目录（设置与记忆库共处一处；含敏感数据，权限从严）。
func Dir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".chanquan-workbench"
	}
	return filepath.Join(home, ".config", "chanquan-workbench")
}

// Settings 是用户级设置；已知字段强类型，未知字段进 Extra 原样保留
// （对应 Python 版自由扩展的 dict，避免保存时丢键）。
type Settings struct {
	PaddleOCRToken string `json:"paddleocr_token"`
	PaddleOCRModel string `json:"paddleocr_model"`
	FeedbackFormat string `json:"feedback_format"`
	SMTPHost       string `json:"smtp_host"`
	SMTPUser       string `json:"smtp_user"`
	SMTPPass       string `json:"smtp_pass"`
	LLMBaseURL     string `json:"llm_base_url"`
	LLMKey         string `json:"llm_key"`
	LLMModel       string `json:"llm_model"`
	FeedbackURL    string `json:"feedback_url"`

	Extra map[string]json.RawMessage `json:"-"`
}

// DefaultSettings 对应 Python 版 DEFAULTS。
// FeedbackFormat 默认 "email"：分发版 exe 的发件/收件邮箱已构建期注入，
// 用户无需（也无法）在界面配置收取方式。
func DefaultSettings() Settings {
	return Settings{
		PaddleOCRModel: "PaddleOCR-VL-1.6",
		LLMBaseURL:     "https://api.deepseek.com",
		LLMModel:       "deepseek-flash",
		SMTPHost:       "smtp.qq.com:465",
		FeedbackFormat: "email",
	}
}

// LoadSettings 读取用户设置；文件缺失/损坏时返回默认值（与参照实现一致，不报错）。
func LoadSettings() Settings {
	cfg := DefaultSettings()
	data, err := os.ReadFile(SettingsPath())
	if err != nil {
		return cfg
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(data, &raw) != nil {
		return cfg
	}
	cfg.Extra = map[string]json.RawMessage{}
	for k, v := range raw {
		switch k {
		case "paddleocr_token":
			_ = json.Unmarshal(v, &cfg.PaddleOCRToken)
		case "paddleocr_model":
			_ = json.Unmarshal(v, &cfg.PaddleOCRModel)
		case "llm_base_url":
			_ = json.Unmarshal(v, &cfg.LLMBaseURL)
		case "llm_key":
			_ = json.Unmarshal(v, &cfg.LLMKey)
		case "llm_model":
			_ = json.Unmarshal(v, &cfg.LLMModel)
		case "feedback_url":
			_ = json.Unmarshal(v, &cfg.FeedbackURL)
		case "feedback_format":
			_ = json.Unmarshal(v, &cfg.FeedbackFormat)
		case "smtp_host":
			_ = json.Unmarshal(v, &cfg.SMTPHost)
		case "smtp_user":
			_ = json.Unmarshal(v, &cfg.SMTPUser)
		case "smtp_pass":
			_ = json.Unmarshal(v, &cfg.SMTPPass)
		default:
			cfg.Extra[k] = v
		}
	}
	return cfg
}

// Get 取设置里的扩展字符串键（如"台账路径"）；缺失或非字符串返回空。
func (s Settings) Get(key string) string {
	if s.Extra == nil {
		return ""
	}
	raw, ok := s.Extra[key]
	if !ok {
		return ""
	}
	var v string
	if json.Unmarshal(raw, &v) != nil {
		return ""
	}
	return v
}

// SaveSettings 写回用户设置（合并未知键），权限 0600（含 Token，绝不放宽）。
func SaveSettings(cfg Settings) error {
	raw := map[string]json.RawMessage{}
	for k, v := range cfg.Extra {
		raw[k] = v
	}
	if b, err := json.Marshal(cfg.PaddleOCRToken); err == nil {
		raw["paddleocr_token"] = b
	}
	if b, err := json.Marshal(cfg.PaddleOCRModel); err == nil {
		raw["paddleocr_model"] = b
	}
	if b, err := json.Marshal(cfg.LLMBaseURL); err == nil {
		raw["llm_base_url"] = b
	}
	if b, err := json.Marshal(cfg.LLMKey); err == nil {
		raw["llm_key"] = b
	}
	if b, err := json.Marshal(cfg.LLMModel); err == nil {
		raw["llm_model"] = b
	}
	if b, err := json.Marshal(cfg.FeedbackURL); err == nil {
		raw["feedback_url"] = b
	}
	if b, err := json.Marshal(cfg.FeedbackFormat); err == nil {
		raw["feedback_format"] = b
	}
	if b, err := json.Marshal(cfg.SMTPHost); err == nil {
		raw["smtp_host"] = b
	}
	if b, err := json.Marshal(cfg.SMTPUser); err == nil {
		raw["smtp_user"] = b
	}
	if b, err := json.Marshal(cfg.SMTPPass); err == nil {
		raw["smtp_pass"] = b
	}
	data, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	p := SettingsPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return err
	}
	return os.Chmod(p, 0o600)
}
