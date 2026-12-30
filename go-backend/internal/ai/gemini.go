package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type Config struct {
	Provider           string `json:"provider"`           // "gemini" | "openai-responses"
	BaseURL            string `json:"baseUrl"`            // e.g. "http://127.0.0.1:11434/v1"
	Protocol           string `json:"protocol"`           // "responses" | "chat-completions"
	Model              string `json:"model"`              // e.g. "qwen2.5:14b" or "gpt-4.1-mini"
	DefaultStyle       string `json:"defaultStyle"`       // "tutorial" | "vlog" | "story" | "review"
	CustomInstructions string `json:"customInstructions"` // Optional creator tone override
	TimeoutSec         int    `json:"timeoutSec"`
	RuntimeToken       string `json:"-"`                  // Never serialized back to JSON responses
}

type CopyResult struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	HookTip     string   `json:"hookTip"`
}

type BatchInputItem struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	Style    string `json:"style"`
}

type BatchCopyResult struct {
	ID string `json:"id"`
	CopyResult
}

func MaskToken(token string) string {
	t := strings.TrimSpace(token)
	if t == "" {
		return ""
	}
	if len(t) <= 6 {
		return "****"
	}
	return t[:3] + "****" + t[len(t)-4:]
}

func DefaultConfig() Config {
	provider := os.Getenv("DOUPULSE_AI_PROVIDER")
	if provider == "" {
		provider = "openai-responses"
	}
	baseURL := os.Getenv("DOUPULSE_AI_BASE_URL")
	if baseURL == "" {
		baseURL = "http://127.0.0.1:11434/v1"
	}
	model := os.Getenv("DOUPULSE_AI_MODEL")
	if model == "" {
		model = "qwen2.5:14b"
	}
	protocol := os.Getenv("DOUPULSE_AI_PROTOCOL")
	if protocol == "" {
		protocol = "responses"
	}
	return Config{
		Provider:     provider,
		BaseURL:      strings.TrimRight(baseURL, "/"),
		Protocol:     protocol,
		Model:        model,
		DefaultStyle: "tutorial",
		TimeoutSec:   45,
	}
}

func ValidateBaseURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", errors.New("AI gateway baseUrl is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid baseUrl: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("baseUrl must use http or https")
	}
	if u.User != nil {
		return "", errors.New("baseUrl must not embed credentials")
	}
	host := strings.ToLower(u.Hostname())
	if host == "169.254.169.254" ||
		host == "metadata.google.internal" ||
		host == "0.0.0.0" ||
		strings.HasPrefix(host, "169.254.") ||
		strings.HasPrefix(host, "fe80:") {
		return "", errors.New("blocked metadata/link-local gateway host")
	}
	return trimmed, nil
}

func truncateErrorBody(body []byte) string {
	s := strings.TrimSpace(string(body))
	runes := []rune(s)
	if len(runes) > 280 {
		return string(runes[:280]) + "..."
	}
	return s
}

func stripCodeFence(s string) string {
	t := strings.TrimSpace(s)
	t = strings.TrimPrefix(t, "```json")
	t = strings.TrimPrefix(t, "```")
	t = strings.TrimSuffix(t, "```")
	t = strings.TrimSpace(t)
	start := strings.Index(t, "{")
	end := strings.LastIndex(t, "}")
	if start >= 0 && end > start {
		return t[start : end+1]
	}
	return t
}

func extractOpenAIResponsesText(raw []byte) string {
	var envelope struct {
		OutputText string `json:"output_text"`
		Output     []struct {
			Text    string `json:"text"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return ""
	}
	if strings.TrimSpace(envelope.OutputText) != "" {
		return strings.TrimSpace(envelope.OutputText)
	}
	var sb strings.Builder
	for _, item := range envelope.Output {
		if item.Text != "" {
			sb.WriteString(item.Text)
		}
		for _, part := range item.Content {
			if part.Text != "" {
				sb.WriteString(part.Text)
			}
		}
	}
	if sb.Len() > 0 {
		return strings.TrimSpace(sb.String())
	}
	if len(envelope.Choices) > 0 {
		return strings.TrimSpace(envelope.Choices[0].Message.Content)
	}
	return ""
}

func runStructuredJSON(ctx context.Context, cfg Config, systemPrompt, userPrompt, schemaName string, schema map[string]any) (string, error) {
	if strings.TrimSpace(cfg.CustomInstructions) != "" {
		systemPrompt += "\n创作者自定义要求：" + strings.TrimSpace(cfg.CustomInstructions)
	}
	if cfg.Provider == "gemini" {
		return callGeminiRaw(ctx, systemPrompt, userPrompt, schema)
	}
	return callOpenAIRaw(ctx, cfg, systemPrompt, userPrompt, schemaName, schema)
}

func callOpenAIRaw(ctx context.Context, cfg Config, systemPrompt, userPrompt, schemaName string, schema map[string]any) (string, error) {
	baseURL, err := ValidateBaseURL(cfg.BaseURL)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return "", errors.New("model name is required for OpenAI Responses gateway")
	}

	endpoint := baseURL + "/responses"
	var payload map[string]any
	if cfg.Protocol == "chat-completions" {
		endpoint = baseURL + "/chat/completions"
		payload = map[string]any{
			"model": cfg.Model,
			"messages": []map[string]string{
				{"role": "system", "content": systemPrompt + "\n请严格输出纯 JSON。"},
				{"role": "user", "content": userPrompt},
			},
			"response_format": map[string]string{"type": "json_object"},
		}
	} else {
		payload = map[string]any{
			"model":        cfg.Model,
			"instructions": systemPrompt + "\n请严格按 JSON Schema 输出纯 JSON。",
			"input":        userPrompt,
			"text": map[string]any{
				"format": map[string]any{
					"type":   "json_schema",
					"name":   schemaName,
					"strict": true,
					"schema": schema,
				},
			},
		}
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	token := strings.TrimSpace(cfg.RuntimeToken)
	if token == "" {
		token = strings.TrimSpace(os.Getenv("OPENAI_GATEWAY_API_KEY"))
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	timeout := time.Duration(cfg.TimeoutSec) * time.Second
	if timeout < 5*time.Second || timeout > 120*time.Second {
		timeout = 45 * time.Second
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("openai gateway error (%d): %s", resp.StatusCode, truncateErrorBody(body))
	}
	text := stripCodeFence(extractOpenAIResponsesText(body))
	if text == "" {
		return "", errors.New("empty response from AI gateway")
	}
	return text, nil
}

func callGeminiRaw(ctx context.Context, systemPrompt, userPrompt string, schema map[string]any) (string, error) {
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		return "", errors.New("GEMINI_API_KEY environment variable is not set")
	}
	reqBody := map[string]any{
		"model":              "gemini-helium",
		"system_instruction": systemPrompt,
		"input":              userPrompt,
		"store":              false,
		"response_format": map[string]any{
			"type":      "text",
			"mime_type": "application/json",
			"schema":    schema,
		},
	}
	encoded, err := json.Marshal(reqBody)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"https://generativelanguage.googleapis.com/v1beta/interactions",
		bytes.NewReader(encoded),
	)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", apiKey)

	client := &http.Client{Timeout: 35 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("gemini api error (%d): %s", resp.StatusCode, truncateErrorBody(body))
	}
	var envelope struct {
		OutputText string `json:"output_text"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return "", err
	}
	return stripCodeFence(envelope.OutputText), nil
}

func TestConnection(ctx context.Context, cfg Config) (map[string]any, error) {
	started := time.Now()
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"status":   map[string]any{"type": "string"},
			"greeting": map[string]any{"type": "string"},
		},
		"required":             []string{"status", "greeting"},
		"additionalProperties": false,
	}
	raw, err := runStructuredJSON(ctx, cfg, "你是连接测试助手，请返回极简 JSON。", `返回 status 为 "ok" 以及一句 12 字以内中文问候 greeting。`, "gateway_health_check", schema)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Greeting string `json:"greeting"`
	}
	_ = json.Unmarshal([]byte(raw), &parsed)
	endpoint := "Gemini Interactions API (内置)"
	model := "gemini-helium"
	if cfg.Provider == "openai-responses" {
		suffix := "/responses"
		if cfg.Protocol == "chat-completions" {
			suffix = "/chat/completions"
		}
		endpoint = strings.TrimRight(cfg.BaseURL, "/") + suffix
		model = cfg.Model
	}
	return map[string]any{
		"ok":           true,
		"provider":     cfg.Provider,
		"endpoint":     endpoint,
		"model":        model,
		"latencyMs":    time.Since(started).Milliseconds(),
		"sampleOutput": parsed.Greeting,
	}, nil
}

func GenerateCopyFromFilename(ctx context.Context, cfg Config, filename, style string) (*CopyResult, error) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"title":       map[string]any{"type": "string"},
			"description": map[string]any{"type": "string"},
			"tags":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"hookTip":     map[string]any{"type": "string"},
		},
		"required":             []string{"title", "description", "tags", "hookTip"},
		"additionalProperties": false,
	}
	sys := "你是资深抖音短视频运营专家。根据视频文件名与风格，返回严格 JSON：title（12-28字中文标题）、description（45-120字简介）、tags（4-5个不含#的话题数组）、hookTip（25字内封面建议）。"
	usr := fmt.Sprintf("视频文件名：「%s」\n目标风格：「%s」", strings.TrimSpace(filename), style)
	raw, err := runStructuredJSON(ctx, cfg, sys, usr, "douyin_single_copy", schema)
	if err != nil {
		return nil, err
	}
	var result CopyResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, fmt.Errorf("parse model json: %w", err)
	}
	return &result, nil
}

func BatchGenerateCopy(ctx context.Context, cfg Config, items []BatchInputItem) ([]BatchCopyResult, error) {
	var lines []string
	for i, it := range items {
		lines = append(lines, fmt.Sprintf(`%d. id="%s" | 文件名="%s" | 风格="%s"`, i+1, it.ID, strings.TrimSpace(it.Filename), it.Style))
	}
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"results": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id":          map[string]any{"type": "string"},
						"title":       map[string]any{"type": "string"},
						"description": map[string]any{"type": "string"},
						"tags":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"hookTip":     map[string]any{"type": "string"},
					},
					"required":             []string{"id", "title", "description", "tags", "hookTip"},
					"additionalProperties": false,
				},
			},
		},
		"required":             []string{"results"},
		"additionalProperties": false,
	}
	sys := "你是资深抖音批量内容运营专家。请为每条视频文件名分别生成差异化的抖音标题、简介、4-5个不含#号的话题标签和一句简短封面建议，并保持 id 一一对应。"
	usr := "待生成列表：\n" + strings.Join(lines, "\n")
	raw, err := runStructuredJSON(ctx, cfg, sys, usr, "douyin_batch_copy", schema)
	if err != nil {
		return nil, err
	}
	var out struct {
		Results []BatchCopyResult `json:"results"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("parse batch json: %w", err)
	}
	return out.Results, nil
}

func GenerateReplyDrafts(ctx context.Context, cfg Config, videoTitle, commentContent, sentiment, tone string) ([]string, error) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"drafts": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		},
		"required":             []string{"drafts"},
		"additionalProperties": false,
	}
	sys := "你是抖音 UP 主的评论区互动助手。请针对粉丝评论起草 3 条简短、自然、像真人 UP 主的中文候选回复（每条 12-55 字）。"
	usr := fmt.Sprintf("所属视频：%s\n粉丝评论：%s\n情绪：%s\n语气：%s", videoTitle, commentContent, sentiment, tone)
	raw, err := runStructuredJSON(ctx, cfg, sys, usr, "douyin_reply_drafts", schema)
	if err != nil {
		return nil, err
	}
	var out struct {
		Drafts []string `json:"drafts"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("parse reply json: %w", err)
	}
	return out.Drafts, nil
}
