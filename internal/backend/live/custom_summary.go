package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/packages/ssestream"

	"app/internal/backend"
)

const customSummaryTimeout = 2 * time.Minute

func customFeedSummary(ctx context.Context, req backend.SummaryRequest, delta func(string)) (backend.FeedSummary, error) {
	content := strings.TrimSpace(req.Content)
	if content == "" {
		return backend.FeedSummary{}, errors.New("帖子没有可总结的正文")
	}
	// The upstream prompt budgets 8,000 UTF-16 code units for the post.
	if units := utf16.Encode([]rune(content)); len(units) > 8000 {
		n := 8000
		if units[n-1] >= 0xd800 && units[n-1] <= 0xdbff {
			n--
		}
		content = string(utf16.Decode(units[:n]))
	}
	provider := req.Provider
	prompt := strings.TrimSpace(provider.Prompt)
	input := content
	if req.Title != "" {
		input = "标题：" + req.Title + "\n\n正文：\n" + content
	}
	if prompt == "" {
		prompt = backend.DefaultSummaryPrompt
		if req.Title == "" {
			input += "\n\n---\n这篇帖子没有标题，摘要要写明主体是什么。用一两句话概括以上帖子，50到70字，不超过100字。"
		} else {
			input += "\n\n---\n标题已经显示在摘要上方，不要复述标题。用一两句话概括以上帖子，50到70字，不超过100字。"
		}
	}
	baseURL := strings.TrimSuffix(strings.TrimRight(provider.BaseURL, "/"), "/chat/completions")
	endpoint, err := url.Parse(baseURL)
	if err != nil {
		return backend.FeedSummary{}, errors.New("Base URL 无效")
	}
	// The service is built from explicit options so OPENAI_* environment
	// variables on a desktop never reach the user's endpoint.
	chat := openai.NewChatCompletionService(option.WithBaseURL(baseURL), option.WithAPIKey(provider.APIKey))
	params := openai.ChatCompletionNewParams{
		Model:           provider.Model,
		Messages:        []openai.ChatCompletionMessageParamUnion{openai.SystemMessage(prompt), openai.UserMessage(input)},
		ReasoningEffort: openai.ReasoningEffortNone,
	}
	if provider.Thinking {
		params.ReasoningEffort = openai.ReasoningEffortLow
	}
	maxTokens := int64(provider.TokenLimit())
	// OpenAI rejects max_tokens for its reasoning models; compatible services
	// generally accept only max_tokens.
	if strings.EqualFold(endpoint.Hostname(), "api.openai.com") {
		params.MaxCompletionTokens = openai.Int(maxTokens)
	} else {
		params.MaxTokens = openai.Int(maxTokens)
	}
	ctx, cancel := context.WithTimeout(ctx, customSummaryTimeout)
	defer cancel()
	summary, err := streamCustomSummary(ctx, chat, params, maxTokens, delta)
	// OpenAI's non-reasoning models reject reasoning_effort as an unsupported
	// parameter before generating anything, so the request can go again without it.
	if params.ReasoningEffort == openai.ReasoningEffortNone && rejectsParam(err, "reasoning_effort") {
		params.ReasoningEffort = ""
		summary, err = streamCustomSummary(ctx, chat, params, maxTokens, delta)
	}
	if err != nil {
		return backend.FeedSummary{}, customSummaryError(err, provider.APIKey)
	}
	return backend.FeedSummary{Text: summary, Model: provider.Model}, nil
}

func rejectsParam(err error, param string) bool {
	var apiErr *openai.Error
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusBadRequest && apiErr.Param == param
}

func streamCustomSummary(ctx context.Context, chat openai.ChatCompletionService, params openai.ChatCompletionNewParams,
	maxTokens int64, delta func(string)) (string, error) {
	stream := chat.NewStreaming(ctx, params)
	defer stream.Close()
	var text strings.Builder
	var finishReason string
	for stream.Next() {
		chunk := stream.Current()
		if len(chunk.Choices) == 0 {
			continue
		}
		choice := chunk.Choices[0]
		// Reasoning services send their thoughts in separate fields; only the
		// answer's content belongs to the summary.
		if piece := choice.Delta.Content; piece != "" {
			text.WriteString(piece)
			if delta != nil {
				delta(piece)
			}
		}
		if choice.FinishReason != "" {
			finishReason = choice.FinishReason
		}
	}
	if err := stream.Err(); err != nil {
		return "", err
	}
	switch finishReason {
	case "", "stop":
	case "length":
		return "", fmt.Errorf("模型用完了 %d token 的生成预算，未完成总结", maxTokens)
	case "content_filter":
		return "", errors.New("服务的内容过滤阻止了总结")
	default:
		return "", fmt.Errorf("服务中断了生成（%s）", finishReason)
	}
	summary := strings.TrimSpace(text.String())
	if summary == "" {
		return "", errors.New("模型没有返回最终摘要，请检查 Base URL 和模型的推理设置")
	}
	return summary, nil
}

func customSummaryError(err error, apiKey string) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("生成总结超时（2分钟），请重试或选择响应更快的模型")
	}
	var apiErr *openai.Error
	var streamErr *ssestream.StreamError
	var urlErr *url.Error
	var message string
	switch {
	case errors.As(err, &apiErr):
		message = fmt.Sprintf("HTTP %d %s", apiErr.StatusCode, http.StatusText(apiErr.StatusCode))
		if apiErr.Message != "" {
			message += "：" + apiErr.Message
		} else if apiErr.Code != "" {
			message += "：" + apiErr.Code
		}
	case errors.As(err, &streamErr):
		var event struct {
			Error struct{ Message string } `json:"error"`
		}
		message = streamErr.Error()
		if json.Unmarshal(streamErr.Event.Data, &event) == nil && event.Error.Message != "" {
			message = event.Error.Message
		}
	case errors.As(err, &urlErr):
		message = "无法连接自定义服务：" + urlErr.Err.Error()
	default:
		message = "读取总结流失败：" + err.Error()
	}
	if apiKey != "" {
		message = strings.ReplaceAll(message, apiKey, "••••")
	}
	message = strings.Join(strings.Fields(message), " ")
	if runes := []rune(message); len(runes) > 280 {
		message = string(runes[:280]) + "…"
	}
	return errors.New(message)
}
