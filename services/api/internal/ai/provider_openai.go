package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const openAICompatibleSystemPrompt = `你是一个餐饮夜间经营辅助助手。只输出一个 JSON 对象，不要输出 Markdown 代码块或额外解释。
硬性要求：
1. 输出必须包含 evidence 对象：{"window_start":"...","window_end":"...","sample_size":数字} 与 uncertainty_note 字符串；
2. 不得编造产地、保健或治疗功效、价格承诺、顾客评价；
3. 只能基于提供的 constraints 与 data 中的事实作答，数据不足时明确说明；
4. 按 task_type 输出对应结构（copywriting: text+variants；poster_copy: headline+subhead+bullets+cta；short_video_script: title+scenes[{seq,duration_s,visual,narration}]；live_outline: title+sections[{heading,points,duration_min}]；prep_forecast: items[{dish_id,name,suggested_qty,range_low,range_high,confidence,rationale}]+assumptions；publish_timing: suggested_times[{time,rationale,confidence}]；trial_suggestion: ideas[{title,rationale,evidence_refs}]；recommendation: drafts[{title,body,reason,source_refs}]；content_plan: days[{date,theme,channel,draft_hint}]；training_task: tasks[{title,description}]；summarize: title+content_md+applicable_scope+evidence_summary）。`

// OpenAICompatibleProvider 通过 HTTP 调用 OpenAI 兼容的 /chat/completions 接口。
type OpenAICompatibleProvider struct {
	baseURL string
	apiKey  string
	model   string
	client  *http.Client
}

// NewOpenAICompatibleProvider 构造 OpenAI 兼容 Provider。
func NewOpenAICompatibleProvider(baseURL, apiKey, model string, client *http.Client) *OpenAICompatibleProvider {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	if strings.TrimSpace(model) == "" {
		model = "gpt-4o-mini"
	}
	return &OpenAICompatibleProvider{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:  strings.TrimSpace(apiKey),
		model:   strings.TrimSpace(model),
		client:  client,
	}
}

// Name 返回提供方名称。
func (p *OpenAICompatibleProvider) Name() string { return "openai_compatible" }

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatCompletionRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
}

type chatCompletionResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// Generate 调用外部兼容接口并解析 JSON 输出；解析/网络错误原样返回由服务层重试或降级。
func (p *OpenAICompatibleProvider) Generate(ctx context.Context, req GenerateRequest) (GenerateResponse, error) {
	userPayload := map[string]any{
		"task_type":      req.TaskType,
		"assistant_type": req.AssistantType,
		"scope":          map[string]any{"type": req.Scope.Type, "id": req.Scope.ID},
		"input_refs":     req.InputRefs,
		"evidence":       req.Evidence.ToMap(),
		"constraints":    sanitizeConstraints(req.Constraints),
		"data":           req.Data,
	}
	payloadJSON, err := json.Marshal(userPayload)
	if err != nil {
		return GenerateResponse{}, err
	}
	body, err := json.Marshal(chatCompletionRequest{
		Model: p.model,
		Messages: []chatMessage{
			{Role: "system", Content: openAICompatibleSystemPrompt},
			{Role: "user", Content: string(payloadJSON)},
		},
		Temperature: 0.2,
	})
	if err != nil {
		return GenerateResponse{}, err
	}
	endpoint := p.baseURL
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return GenerateResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return GenerateResponse{}, fmt.Errorf("ai provider request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return GenerateResponse{}, fmt.Errorf("ai provider read failed: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return GenerateResponse{}, fmt.Errorf("ai provider status %d", resp.StatusCode)
	}
	var parsed chatCompletionResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return GenerateResponse{}, fmt.Errorf("ai provider invalid response json: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return GenerateResponse{}, errors.New("ai provider empty choices")
	}
	content := extractJSONObject(parsed.Choices[0].Message.Content)
	if content == "" {
		return GenerateResponse{}, errors.New("ai provider empty content")
	}
	var output map[string]any
	if err := json.Unmarshal([]byte(content), &output); err != nil {
		return GenerateResponse{}, fmt.Errorf("ai provider output not json object: %w", err)
	}
	if output == nil {
		return GenerateResponse{}, errors.New("ai provider output not json object")
	}
	modelRef := strings.TrimSpace(parsed.Model)
	if modelRef == "" {
		modelRef = p.model
	}
	return GenerateResponse{
		Output:    output,
		ModelRef:  modelRef,
		TokensIn:  parsed.Usage.PromptTokens,
		TokensOut: parsed.Usage.CompletionTokens,
		CostFen:   0,
	}, nil
}

func sanitizeConstraints(c map[string]any) map[string]any {
	if c == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(c))
	for k, v := range c {
		if k == "data" || k == "system" {
			continue
		}
		out[k] = v
	}
	return out
}

// extractJSONObject 从模型返回文本中提取 JSON 对象（去除 Markdown 代码围栏或前后说明文字）。
func extractJSONObject(content string) string {
	s := strings.TrimSpace(content)
	if strings.HasPrefix(s, "```") {
		if idx := strings.Index(s, "\n"); idx >= 0 {
			s = s[idx+1:]
		} else {
			s = strings.TrimPrefix(s, "```")
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
		s = strings.TrimSpace(s)
	}
	if strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") {
		return s
	}
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start >= 0 && end > start {
		return strings.TrimSpace(s[start : end+1])
	}
	return ""
}
