package model

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

// chatPath is the OpenAI chat endpoint. Both the LLM and the OCR use it: a
// vision model is a chat model that was handed an image.
const chatPath = "/chat/completions"

// llm is alchemy.LLM over an OpenAI-compatible chat endpoint.
type llm struct {
	*client
	params         chatParams
	responseFormat string
	// noJSONSchema remembers when an endpoint in "auto" mode rejected
	// response_format type "json_schema" so subsequent calls go straight to
	// "json_object" without paying a second round trip.
	noJSONSchema atomic.Bool
}

// NewLLM builds an alchemy.LLM for e.
func NewLLM(e Endpoint) (alchemy.LLM, error) {
	c, s, err := newClient(e, chatPath, llmOptions)
	if err != nil {
		return nil, err
	}
	rf := s.responseFormat
	if rf == "" {
		rf = rfAuto
	}
	return &llm{
		client:         c,
		params:         chatParams{temperature: s.temperature, maxTokens: s.maxTokens},
		responseFormat: rf,
	}, nil
}

// chatRequest is the wire shape of one chat completion. Pointers and omitempty
// throughout: an endpoint that was given no temperature must receive no
// temperature field, because a gateway's own default is a better answer than
// a zero this package invented.
type chatRequest struct {
	Model          string        `json:"model"`
	Messages       []chatMessage `json:"messages"`
	Temperature    *float64      `json:"temperature,omitempty"`
	MaxTokens      *int          `json:"max_tokens,omitempty"`
	ResponseFormat *respFormat   `json:"response_format,omitempty"`
}

type respFormat struct {
	Type       string          `json:"type"`
	JSONSchema *jsonSchemaSpec `json:"json_schema,omitempty"`
}

type jsonSchemaSpec struct {
	Name   string         `json:"name"`
	Schema map[string]any `json:"schema"`
	Strict bool           `json:"strict,omitempty"`
}

// chatMessage carries either a plain string content (chat) or the content-part
// array a vision model needs (OCR), so Content is any rather than string.
type chatMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		TotalTokens int `json:"total_tokens"`
	} `json:"usage"`
}

// Incomplete text is unusable even when the provider returned valid JSON.
func (r chatResponse) completionError() error {
	if len(r.Choices) == 0 {
		return fmt.Errorf("the reply carried no choices")
	}
	switch r.Choices[0].FinishReason {
	case "length":
		return fmt.Errorf("the reply was truncated (finish_reason=length); increase max_tokens or reduce the input chunk")
	case "content_filter", "tool_calls", "function_call":
		return fmt.Errorf("the reply did not complete a text answer (finish_reason=%s)", r.Choices[0].FinishReason)
	}
	return nil
}

// chatParams are the knobs Options may set on a chat call.
type chatParams struct {
	temperature *float64
	maxTokens   *int
}

func (l *llm) Complete(ctx context.Context, req alchemy.LLMRequest) (alchemy.LLMResponse, error) {
	body := chatRequest{
		Model:       l.name,
		Temperature: l.params.temperature,
		MaxTokens:   l.params.maxTokens,
	}
	// An empty System sends no system turn at all: some endpoints reject a
	// message with no content, and a job that supplied no instruction did not
	// ask for one to be invented.
	if req.System != "" {
		body.Messages = append(body.Messages, chatMessage{Role: "system", Content: req.System})
	}
	body.Messages = append(body.Messages, chatMessage{Role: "user", Content: req.Prompt})
	usedSchema := false
	if req.JSON || req.JSONSchema != nil {
		body.ResponseFormat, usedSchema = l.formatFor(req)
	}

	var out chatResponse
	if err := l.postJSON(ctx, body, &out); err != nil {
		// In "auto" mode, if an older gateway rejects json_schema with HTTP 400,
		// remember that it lacks json_schema support and retry once with
		// json_object so callers do not have to discover the quirk by hand.
		if usedSchema && l.responseFormat == rfAuto && isJSONSchemaRejection(err) {
			l.noJSONSchema.Store(true)
			body.ResponseFormat = &respFormat{Type: rfJSONObject}
			out = chatResponse{}
			if err = l.postJSON(ctx, body, &out); err != nil {
				return alchemy.LLMResponse{}, err
			}
		} else {
			return alchemy.LLMResponse{}, err
		}
	}
	resp := alchemy.LLMResponse{Tokens: out.Usage.TotalTokens}
	if err := out.completionError(); err != nil {
		// Retain usage: the call was paid for even though its content is unusable.
		return resp, fmt.Errorf("model %q at %s: %w", l.name, l.baseURL+l.path, err)
	}
	// Tokens stays 0 when usage is absent — alchemy.ModelCall documents 0 as
	// "the provider did not report", and an invented count is a wrong number
	// about money (§7.2).
	resp.Text = out.Choices[0].Message.Content
	return resp, nil
}

func (l *llm) formatFor(req alchemy.LLMRequest) (*respFormat, bool) {
	wantSchema := req.JSONSchema != nil && req.JSONSchema.Schema != nil
	if wantSchema && l.responseFormat != rfJSONObject && !(l.responseFormat == rfAuto && l.noJSONSchema.Load()) {
		name := req.JSONSchema.Name
		if name == "" {
			name = "alchemy_response"
		}
		return &respFormat{
			Type: rfJSONSchema,
			JSONSchema: &jsonSchemaSpec{
				Name:   name,
				Schema: req.JSONSchema.Schema,
				Strict: req.JSONSchema.Strict,
			},
		}, true
	}
	return &respFormat{Type: rfJSONObject}, false
}

// isJSONSchemaRejection reports whether an endpoint answered HTTP 400 because
// it does not understand response_format type "json_schema".
func isJSONSchemaRejection(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest {
		return false
	}
	body := strings.ToLower(apiErr.Body)
	return strings.Contains(body, "json_schema") || strings.Contains(body, "response_format")
}
