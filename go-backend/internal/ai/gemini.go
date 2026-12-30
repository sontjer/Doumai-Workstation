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
	CustomInstructions string `json:"customInstructions"` // Optional creator tone override
	TimeoutSec         int    `json:"timeoutSec"`
	RuntimeToken       string `json:"-"`                  // Never serialized back to JSON responses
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

type CopyResult struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	HookTip     string   `json:"hookTip"`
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
		Provider:   provider,
		BaseURL:    strings.TrimRight(baseURL, "/"),
		Protocol:   protocol,
		Model:      model,
		TimeoutSec: 45,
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
	if host == "169.254.169.254" || host == "metadata.google.internal" || host == "0.0.0.0" || strings.HasPrefix(host, "169.254.") {
		return "", errors.New("blocked metadata/link-local gateway host")
	}
	return trimmed, nil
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

func GenerateCopyFromFilename(ctx context.Context, cfg Config, filename, style string) (*CopyResult, error) {
	systemPrompt := "你是资深抖音短视频运营专家。根据视频文件名与风格，返回严格 JSON 对象，字段包括 title（12-28字中文标题）、description（45-120字简介）、tags（4-5个不含#的话题字符串数组）、hookTip（25字内封面建议）。"
	if strings.TrimSpace(cfg.CustomInstructions) != "" {
		systemPrompt += "\n创作者自定义要求：" + strings.TrimSpace(cfg.CustomInstructions)
	}
	userPrompt := fmt.Sprintf("视频文件名：「%s」\n目标风格：「%s」\n请严格输出纯 JSON。", strings.TrimSpace(filename), style)

	if cfg.Provider == "gemini" {
		return callGeminiInteractions(ctx, systemPrompt, userPrompt)
	}
	return callOpenAIResponsesGateway(ctx, cfg, systemPrompt, userPrompt)
}

func callOpenAIResponsesGateway(ctx context.Context, cfg Config, systemPrompt, userPrompt string) (*CopyResult, error) {
	baseURL, err := ValidateBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, errors.New("model name is required for OpenAI Responses gateway")
	}

	endpoint := baseURL + "/responses"
	var payload map[string]any
	if cfg.Protocol == "chat-completions" {
		endpoint = baseURL + "/chat/completions"
		payload = map[string]any{
			"model": cfg.Model,
			"messages": []map[string]string{
				{"role": "system", "content": systemPrompt},
				{"role": "user", "content": userPrompt},
			},
			"response_format": map[string]string{"type": "json_object"},
		}
	} else {
		payload = map[string]any{
			"model":        cfg.Model,
			"instructions": systemPrompt,
			"input":        userPrompt,
			"text": map[string]any{
				"format": map[string]any{
					"type":   "json_schema",
					"name":   "douyin_copy",
					"strict": true,
					"schema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"title":       map[string]any{"type": "string"},
							"description": map[string]any{"type": "string"},
							"tags":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							"hookTip":     map[string]any{"type": "string"},
						},
						"required":             []string{"title", "description", "tags", "hookTip"},
						"additionalProperties": false,
					},
				},
			},
		}
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, err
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
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("openai gateway error (%d): %s", resp.StatusCode, string(body))
	}

	text := stripCodeFence(extractOpenAIResponsesText(body))
	var result CopyResult
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		return nil, fmt.Errorf("parse gateway json: %w", err)
	}
	return &result, nil
}

func callGeminiInteractions(ctx context.Context, systemPrompt, userPrompt string) (*CopyResult, error) {
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		return nil, errors.New("GEMINI_API_KEY environment variable is not set")
	}

	reqBody := map[string]any{
		"model":              "gemini-helium",
		"system_instruction": systemPrompt,
		"input":              userPrompt,
		"store":              false,
		"response_format": map[string]any{
			"type":      "text",
			"mime_type": "application/json",
		},
	}
	encoded, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"https://generativelanguage.googleapis.com/v1beta/interactions",
		bytes.NewReader(encoded),
	)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", apiKey)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("gemini api error (%d): %s", resp.StatusCode, string(body))
	}

	var envelope struct {
		OutputText string `json:"output_text"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, err
	}

	var result CopyResult
	if err := json.Unmarshal([]byte(stripCodeFence(envelope.OutputText)), &result); err != nil {
		return nil, fmt.Errorf("parse model json: %w", err)
	}
	return &result, nil
}
