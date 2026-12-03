package live

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf16"

	openai "github.com/sashabaranov/go-openai"

	"app/internal/backend"
)

const customSummaryTimeout = 2 * time.Minute

var errSummaryStreamEnded = errors.New("服务在总结完成前断开了连接")

func (b *coolapkBackend) customFeedSummary(ctx context.Context, req backend.SummaryRequest, delta func(string)) (backend.FeedSummary, error) {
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
	request := openai.ChatCompletionRequest{
		Model: provider.Model,
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: prompt},
			{Role: openai.ChatMessageRoleUser, Content: input},
		},
		ReasoningEffort: "none",
	}
	if provider.Thinking {
		request.ReasoningEffort = "low"
	}
	maxTokens := provider.TokenLimit()
	// OpenAI rejects max_tokens for its reasoning models; compatible services
	// generally accept only max_tokens.
	if strings.EqualFold(endpoint.Hostname(), "api.openai.com") {
		request.MaxCompletionTokens = maxTokens
	} else {
		request.MaxTokens = maxTokens
	}
	var cacheResult func(backend.FeedSummary)
	if req.FeedID != "" {
		encoded, err := json.Marshal(struct {
			BaseURL    string
			APIKeyHash string
			Request    openai.ChatCompletionRequest
		}{baseURL, summaryDigest([]byte(provider.APIKey)), request})
		if err != nil {
			return backend.FeedSummary{}, err
		}
		cached, store := b.summaryCache.lookup(req.FeedID, summaryDigest(encoded))
		if cached.Text != "" {
			if delta != nil {
				delta(cached.Text)
			}
			return cached, nil
		}
		cacheResult = store
	}
	config := openai.DefaultConfig(provider.APIKey)
	config.BaseURL = baseURL
	config.HTTPClient = summaryStreamClient{config.HTTPClient}
	client := openai.NewClientWithConfig(config)
	ctx, cancel := context.WithTimeout(ctx, customSummaryTimeout)
	defer cancel()
	summary, err := streamCustomSummary(ctx, client, request, maxTokens, delta)
	// The SDK refuses max_tokens for models named like OpenAI's reasoning
	// models before sending anything; a gateway serving them takes the newer field.
	if errors.Is(err, openai.ErrReasoningModelMaxTokensDeprecated) {
		request.MaxTokens, request.MaxCompletionTokens = 0, maxTokens
		summary, err = streamCustomSummary(ctx, client, request, maxTokens, delta)
	}
	// OpenAI's non-reasoning models reject reasoning_effort as an unsupported
	// parameter before generating anything, so the request can go again without it.
	if request.ReasoningEffort == "none" && rejectsParam(err, "reasoning_effort") {
		request.ReasoningEffort = ""
		summary, err = streamCustomSummary(ctx, client, request, maxTokens, delta)
	}
	if err != nil {
		return backend.FeedSummary{}, customSummaryError(err, provider.APIKey)
	}
	result := backend.FeedSummary{Text: summary, Model: provider.Model}
	if cacheResult != nil {
		cacheResult(result)
	}
	return result, nil
}

func rejectsParam(err error, param string) bool {
	var apiErr *openai.APIError
	return errors.As(err, &apiErr) && apiErr.HTTPStatusCode == http.StatusBadRequest && apiErr.Param != nil && *apiErr.Param == param
}

// summaryStreamClient frames SSE for the SDK, which expects one JSON value
// per data line. It leaves HTTP errors to the SDK's normal decoder.
type summaryStreamClient struct{ openai.HTTPDoer }

func (c summaryStreamClient) Do(req *http.Request) (*http.Response, error) {
	resp, err := c.HTTPDoer.Do(req)
	if err == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		resp.Body = &summaryEventBody{ReadCloser: resp.Body, reader: bufio.NewReader(resp.Body)}
	}
	return resp, err
}

type summaryEventBody struct {
	io.ReadCloser
	reader *bufio.Reader
	output bytes.Buffer
}

func (b *summaryEventBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if b.output.Len() == 0 {
		var data []string
		for {
			line, err := b.reader.ReadString('\n')
			if err != nil && !errors.Is(err, io.EOF) {
				return 0, err
			}
			line = strings.TrimRight(line, "\r\n")
			if value, ok := strings.CutPrefix(line, "data:"); ok {
				data = append(data, strings.TrimPrefix(value, " "))
			}
			if (line == "" || err != nil) && len(data) > 0 {
				break
			}
			if err != nil {
				// The SDK uses EOF for its [DONE] marker as well.
				return 0, errSummaryStreamEnded
			}
		}
		b.output.WriteString("data: ")
		if len(data) == 1 {
			b.output.WriteString(data[0])
		} else if err := json.Compact(&b.output, []byte(strings.Join(data, "\n"))); err != nil {
			return 0, err
		}
		b.output.WriteString("\n\n")
	}
	return b.output.Read(p)
}

func streamCustomSummary(ctx context.Context, client *openai.Client, request openai.ChatCompletionRequest,
	maxTokens int, delta func(string)) (string, error) {
	stream, err := client.CreateChatCompletionStream(ctx, request)
	if err != nil {
		return "", err
	}
	defer stream.Close()
	var text strings.Builder
	var finishReason openai.FinishReason
	for {
		chunk, err := stream.Recv()
		if errors.Is(err, io.EOF) || (errors.Is(err, errSummaryStreamEnded) && finishReason != "") {
			break
		}
		if err != nil {
			return "", err
		}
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
	switch finishReason {
	case "", openai.FinishReasonStop:
	case openai.FinishReasonLength:
		return "", fmt.Errorf("模型用完了 %d token 的生成预算，未完成总结", maxTokens)
	case openai.FinishReasonContentFilter:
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
	var apiErr *openai.APIError
	var reqErr *openai.RequestError
	var urlErr *url.Error
	var message string
	switch {
	// An error the service sends inside the stream comes without a status.
	case errors.As(err, &apiErr) && apiErr.HTTPStatusCode == 0:
		message = apiErr.Message
	case errors.As(err, &apiErr):
		message = fmt.Sprintf("HTTP %d %s", apiErr.HTTPStatusCode, http.StatusText(apiErr.HTTPStatusCode))
		if apiErr.Message != "" {
			message += "：" + apiErr.Message
		} else if apiErr.Code != nil {
			message += fmt.Sprintf("：%v", apiErr.Code)
		}
	case errors.As(err, &reqErr):
		message = fmt.Sprintf("HTTP %d %s", reqErr.HTTPStatusCode, http.StatusText(reqErr.HTTPStatusCode))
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
