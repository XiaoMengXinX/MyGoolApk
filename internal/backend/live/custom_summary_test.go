package live

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"app/internal/backend"
)

func TestCustomSummaryUsesSDKForReasoningStream(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "unrelated-environment-key")
	t.Setenv("OPENAI_CUSTOM_HEADERS", "X-Unrelated: environment")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/gateway/v1/chat/completions" ||
			r.Header.Get("Authorization") != "" || r.Header.Get("X-Unrelated") != "" {
			t.Errorf("unexpected request to %s %s or inherited credentials/headers", r.Method, r.URL.Path)
		}
		var request struct {
			Model           string
			Stream          bool
			MaxTokens       int    `json:"max_tokens"`
			ReasoningEffort string `json:"reasoning_effort"`
			Messages        []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if request.Model != "deepseek-reasoner" || !request.Stream || request.MaxTokens != 8192 || request.ReasoningEffort != "low" ||
			len(request.Messages) != 2 || request.Messages[0].Role != "system" || request.Messages[0].Content != backend.DefaultSummaryPrompt {
			t.Errorf("unexpected model, token budget, stream setting or messages: %+v", request)
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		fmt.Fprint(w, ": keep-alive\r\n\r\n",
			"data: {\"choices\":[\r\ndata: {\"delta\":{\"reasoning_content\":\"推理内容\",\"content\":null}}]}\r\n\r\n",
			"data: {\"choices\":[\r\ndata: {\"delta\":{\"content\":\"最终\"}}]}\r\n\r\n",
			"data: {\"choices\":[{\"delta\":{\"content\":\"摘要\"},\"finish_reason\":\"stop\"}]}\r\n\r\n",
			"data: [DONE]\r\n\r\n")
	}))
	defer server.Close()

	var streamed strings.Builder
	summary, err := (&coolapkBackend{}).customFeedSummary(t.Context(), backend.SummaryRequest{
		Content: "原文", Provider: backend.SummaryProvider{
			BaseURL: server.URL + "/gateway/v1/chat/completions", Model: "deepseek-reasoner", Thinking: true,
		},
	}, func(piece string) { streamed.WriteString(piece) })
	if err != nil || summary.Text != "最终摘要" || streamed.String() != summary.Text {
		t.Fatalf("summary = %+v, streamed = %q, error = %v", summary, streamed.String(), err)
	}
}

func sseSummary(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", text)
}

func TestCustomSummaryCachesCompletedResponses(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		switch n := calls.Add(1); n {
		case 1:
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"未完成\"}}]}\n\n")
		case 2:
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"摘要2\"},\"finish_reason\":\"stop\"}]}\n\n")
		default:
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"摘要%d\"}}]}\n\ndata: [DONE]\n\n", n)
		}
	}))
	defer server.Close()
	dataDir, cacheDir := t.TempDir(), t.TempDir()
	openBackend := func() backend.Backend {
		t.Helper()
		b, err := New(dataDir, cacheDir, backend.DeviceProfile{})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := openBackend()
	req := backend.SummaryRequest{
		Mode: backend.SummaryCustom, FeedID: "123", Title: "标题", Content: "原文",
		Provider: backend.SummaryProvider{BaseURL: server.URL, Model: "test-model", APIKey: "sample-key"},
	}
	if _, err := b.FeedSummary(t.Context(), req, nil); !strings.Contains(fmt.Sprint(err), errSummaryStreamEnded.Error()) {
		t.Fatalf("interrupted stream error = %v", err)
	}
	check := func(want string, wantCalls int32) {
		t.Helper()
		var streamed strings.Builder
		got, err := b.FeedSummary(t.Context(), req, func(piece string) { streamed.WriteString(piece) })
		if err != nil || got.Text != want || got.Model != req.Provider.Model || streamed.String() != want || calls.Load() != wantCalls {
			t.Fatalf("summary = %+v, streamed = %q, error = %v, calls = %d; want %q after %d calls",
				got, streamed.String(), err, calls.Load(), want, wantCalls)
		}
	}
	check("摘要2", 2)
	b = openBackend()
	check("摘要2", 2)
	req.Content = "编辑后的正文"
	check("摘要3", 3)
	check("摘要3", 3)
	req.Provider.Prompt = "总结编辑后的重点"
	check("摘要4", 4)
	req.Provider.APIKey = "new-key"
	check("摘要5", 5)
	req.FeedID = ""
	check("摘要6", 6)
	check("摘要7", 7)
}

func TestCustomSummaryDisablesThinkingUnlessTheServiceRejectsIt(t *testing.T) {
	attempts := make(chan string, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ReasoningEffort string `json:"reasoning_effort"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		attempts <- request.ReasoningEffort
		if request.ReasoningEffort != "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"Unsupported parameter: 'reasoning_effort'","code":"unsupported_parameter","param":"reasoning_effort"}}`)
			return
		}
		sseSummary(w, "摘要")
	}))
	defer server.Close()
	req := backend.SummaryRequest{Content: "原文", Provider: backend.SummaryProvider{BaseURL: server.URL, Model: "legacy"}}
	if summary, err := (&coolapkBackend{}).customFeedSummary(t.Context(), req, nil); err != nil || summary.Text != "摘要" {
		t.Fatalf("summary = %+v, error = %v", summary, err)
	}
	if len(attempts) != 2 || <-attempts != "none" || <-attempts != "" {
		t.Fatal("should disable thinking, then omit the field if the service rejects it")
	}
	req.Provider.Thinking = true
	if _, err := (&coolapkBackend{}).customFeedSummary(t.Context(), req, nil); err == nil || !strings.Contains(err.Error(), "reasoning_effort") {
		t.Fatalf("enabling unsupported thinking should report the service error, got %v", err)
	}
	if len(attempts) != 1 || <-attempts != "low" {
		t.Fatal("an explicit request to enable thinking should not be retried without it")
	}
}

func TestCustomSummarySendsPromptTitleAndTokenLimit(t *testing.T) {
	const prompt = "列出三条要点。"
	const maxTokens = 3072
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sample-key" {
			t.Error("missing configured API key")
		}
		var request struct {
			MaxTokens           int `json:"max_tokens"`
			MaxCompletionTokens int `json:"max_completion_tokens"`
			Messages            []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if len(request.Messages) != 2 || request.Messages[0].Content != prompt || request.Messages[1].Content != "标题：标题\n\n正文：\n原文" {
			t.Errorf("unexpected messages for custom prompt: %+v", request.Messages)
		}
		if request.MaxTokens != maxTokens || request.MaxCompletionTokens != 0 {
			t.Errorf("token fields = %d, %d", request.MaxTokens, request.MaxCompletionTokens)
		}
		sseSummary(w, "摘要")
	}))
	defer server.Close()
	summary, err := (&coolapkBackend{}).customFeedSummary(t.Context(), backend.SummaryRequest{Title: "标题", Content: "原文",
		Provider: backend.SummaryProvider{BaseURL: server.URL, APIKey: "sample-key", Model: "compat", Prompt: prompt, MaxTokens: maxTokens}}, nil)
	if err != nil || summary.Text != "摘要" {
		t.Fatalf("summary = %+v, error = %v", summary, err)
	}
}

func TestCustomSummaryExplainsFailures(t *testing.T) {
	for _, tc := range []struct {
		name, contentType, body, message string
		status                           int
	}{
		{"invalid key", "application/json", `{"error":{"message":"Invalid API key sample-key","code":"invalid_api_key"}}`,
			"HTTP 401 Unauthorized：Invalid API key ••••", http.StatusUnauthorized},
		{"stream error", "text/event-stream", "data: {\ndata: \"error\":{\"message\":\"Model is temporarily overloaded\"}}\n\n",
			"Model is temporarily overloaded", http.StatusOK},
		{"reasoning reaches limit", "text/event-stream", "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"thinking\"},\"finish_reason\":\"length\"}]}\n\ndata: [DONE]\n\n",
			"用完了 8192 token", http.StatusOK},
		{"gateway error page", "text/html", "<html>Bad gateway</html>", "HTTP 502 Bad Gateway", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			_, err := (&coolapkBackend{}).customFeedSummary(t.Context(), backend.SummaryRequest{Content: "原文",
				Provider: backend.SummaryProvider{BaseURL: server.URL, APIKey: "sample-key", Model: "test-model"}}, nil)
			if err == nil || !strings.Contains(err.Error(), tc.message) || strings.Contains(err.Error(), "sample-key") {
				t.Fatalf("error = %v, want %q and no API key", err, tc.message)
			}
		})
	}
}

func TestCustomSummarySendsCompletionTokensForReasoningModelNames(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			MaxTokens           int `json:"max_tokens"`
			MaxCompletionTokens int `json:"max_completion_tokens"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if request.MaxTokens != 0 || request.MaxCompletionTokens != 8192 {
			t.Errorf("token fields = %d, %d", request.MaxTokens, request.MaxCompletionTokens)
		}
		sseSummary(w, "摘要")
	}))
	defer server.Close()
	summary, err := (&coolapkBackend{}).customFeedSummary(t.Context(), backend.SummaryRequest{Content: "原文",
		Provider: backend.SummaryProvider{BaseURL: server.URL, Model: "gpt-5-mini"}}, nil)
	if err != nil || summary.Text != "摘要" {
		t.Fatalf("summary = %+v, error = %v", summary, err)
	}
}
