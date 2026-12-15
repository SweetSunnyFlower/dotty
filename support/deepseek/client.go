package deepseek

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"go.laravel.com/httpclient"
)

type Message struct {
	Role       string     `json:"role"`
	Content    any        `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
}

type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type Tool struct {
	Type     string           `json:"type"`
	Function ToolFunctionSpec `json:"function"`
}

type ToolFunctionSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type StepResult struct {
	Content      string
	Reasoning    string
	ToolCalls    []ToolCall
	Usage        Usage
	FinishReason string
}

type Client struct {
	apiKey  string
	baseURL string
	timeout time.Duration
}

type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("DeepSeek API %d: %s", e.Status, e.Message)
}

type request struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Tools    []Tool    `json:"tools,omitempty"`
	Stream   bool      `json:"stream"`
}

type chunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *Usage `json:"usage"`
}

func New(apiKey, baseURL string) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.deepseek.com"
	}
	return &Client{
		apiKey:  strings.TrimSpace(apiKey),
		baseURL: baseURL,
		timeout: 5 * time.Minute,
	}
}

func (c *Client) Configured() bool {
	return c.apiKey != ""
}

func (c *Client) StreamStep(
	ctx context.Context,
	model string,
	messages []Message,
	tools []Tool,
	onText func(string) error,
	onReasoning func(string) error,
) (StepResult, error) {
	if c.apiKey == "" {
		return StepResult{}, errors.New("DEEPSEEK_API_KEY 未配置")
	}
	if model != "deepseek-reasoner" {
		model = "deepseek-chat"
	}
	response, err := c.open(ctx, request{Model: model, Messages: messages, Tools: tools, Stream: true})
	if err != nil {
		return StepResult{}, err
	}
	defer response.Body.Close()

	result := StepResult{}
	toolCalls := map[int]*ToolCall{}
	for event, err := range httpclient.Events(response.Body) {
		if err != nil {
			return result, err
		}
		if event.Data == "" || event.Data == "[DONE]" {
			continue
		}
		part, err := event.JSON[chunk]()
		if err != nil {
			return result, fmt.Errorf("解析 DeepSeek 流失败: %w", err)
		}
		if part.Usage != nil {
			result.Usage = *part.Usage
		}
		for _, choice := range part.Choices {
			if choice.FinishReason != nil {
				result.FinishReason = *choice.FinishReason
			}
			if choice.Delta.ReasoningContent != "" {
				result.Reasoning += choice.Delta.ReasoningContent
				if onReasoning != nil {
					if err := onReasoning(choice.Delta.ReasoningContent); err != nil {
						return result, err
					}
				}
			}
			if choice.Delta.Content != "" {
				result.Content += choice.Delta.Content
				if onText != nil {
					if err := onText(choice.Delta.Content); err != nil {
						return result, err
					}
				}
			}
			for _, delta := range choice.Delta.ToolCalls {
				call := toolCalls[delta.Index]
				if call == nil {
					call = &ToolCall{Type: "function"}
					toolCalls[delta.Index] = call
				}
				if delta.ID != "" {
					call.ID = delta.ID
				}
				if delta.Type != "" {
					call.Type = delta.Type
				}
				if delta.Function.Name != "" {
					call.Function.Name = delta.Function.Name
				}
				call.Function.Arguments += delta.Function.Arguments
			}
		}
	}
	indexes := make([]int, 0, len(toolCalls))
	for index := range toolCalls {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	for _, index := range indexes {
		call := toolCalls[index]
		if call.ID == "" {
			call.ID = fmt.Sprintf("call_%d", index)
		}
		result.ToolCalls = append(result.ToolCalls, *call)
	}
	return result, nil
}

func (c *Client) open(ctx context.Context, payload request) (*http.Response, error) {
	endpoint := c.baseURL + "/chat/completions"
	response, err := httpclient.Token(c.apiKey).
		Accept("text/event-stream").
		Timeout(c.timeout).
		Retry(3, 500*time.Millisecond, time.Second).
		RetryWhen(func(err error, _ int) bool {
			if failed, ok := errors.AsType[*httpclient.StatusError](err); ok {
				return failed.Response.Status == http.StatusTooManyRequests || failed.Response.Status >= 500
			}
			_, retry := errors.AsType[*httpclient.ConnectionError](err)
			return retry
		}).
		JSON(payload).
		Stream(ctx, http.MethodPost, endpoint)
	if err != nil {
		if failed, ok := errors.AsType[*httpclient.StatusError](err); ok {
			return nil, &APIError{Status: failed.Response.Status, Message: strings.TrimSpace(failed.Response.Text())}
		}
		return nil, err
	}
	return response, nil
}
