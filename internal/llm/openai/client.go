// Package openai adapts the OpenAI Go SDK to the provider-neutral llm.Client.
package openai

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
	sdk "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/shared"
)

type Config struct {
	APIKey  string
	BaseURL string
	Model   string
	AppName string
	SiteURL string
}

type Client struct {
	sdk   sdk.Client
	model string
}

func NewClient(cfg Config) *Client {
	return &Client{
		sdk: sdk.NewClient(
			option.WithAPIKey(cfg.APIKey),
			option.WithBaseURL(cfg.BaseURL),
			option.WithHeader("HTTP-Referer", cfg.SiteURL),
			option.WithHeader("X-Title", cfg.AppName),
		),
		model: cfg.Model,
	}
}

func (c *Client) Complete(ctx context.Context, request llm.ChatRequest) (llm.ChatResponse, error) {
	params, err := toSDKRequest(c.model, request)
	if err != nil {
		return llm.ChatResponse{}, err
	}

	completion, err := c.sdk.Chat.Completions.New(ctx, params)
	if err != nil {
		return llm.ChatResponse{}, fmt.Errorf("OpenAI-compatible chat completion: %w", err)
	}
	if len(completion.Choices) == 0 {
		return llm.ChatResponse{}, fmt.Errorf("OpenAI-compatible chat completion returned no choices")
	}

	response, err := fromSDKMessage(completion.Choices[0].Message)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	return llm.ChatResponse{Message: response}, nil
}

func toSDKRequest(model string, request llm.ChatRequest) (sdk.ChatCompletionNewParams, error) {
	messages := make([]sdk.ChatCompletionMessageParamUnion, 0, len(request.Messages))
	for _, message := range request.Messages {
		converted, err := toSDKMessage(message)
		if err != nil {
			return sdk.ChatCompletionNewParams{}, err
		}
		messages = append(messages, converted)
	}

	tools := make([]sdk.ChatCompletionToolUnionParam, 0, len(request.Tools))
	for _, definition := range request.Tools {
		tools = append(tools, sdk.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
			Name:        definition.Name,
			Description: sdk.String(definition.Description),
			Parameters:  shared.FunctionParameters(definition.Parameters),
		}))
	}

	return sdk.ChatCompletionNewParams{
		Model:    sdk.ChatModel(model),
		Messages: messages,
		Tools:    tools,
	}, nil
}

func toSDKMessage(message llm.Message) (sdk.ChatCompletionMessageParamUnion, error) {
	switch message.Role {
	case llm.RoleSystem:
		return sdk.SystemMessage(message.Content), nil
	case llm.RoleUser:
		return sdk.UserMessage(message.Content), nil
	case llm.RoleTool:
		if message.ToolCallID == "" {
			return sdk.ChatCompletionMessageParamUnion{}, fmt.Errorf("convert tool message: tool call ID is required")
		}
		return sdk.ToolMessage(message.Content, message.ToolCallID), nil
	case llm.RoleAssistant:
		assistant := sdk.ChatCompletionAssistantMessageParam{}
		if message.Content != "" {
			assistant.Content.OfString = sdk.String(message.Content)
		}
		for _, call := range message.ToolCalls {
			assistant.ToolCalls = append(assistant.ToolCalls, sdk.ChatCompletionMessageToolCallUnionParam{
				OfFunction: &sdk.ChatCompletionMessageFunctionToolCallParam{
					ID: call.ID,
					Function: sdk.ChatCompletionMessageFunctionToolCallFunctionParam{
						Name:      call.Name,
						Arguments: string(call.Arguments),
					},
				},
			})
		}
		return sdk.ChatCompletionMessageParamUnion{OfAssistant: &assistant}, nil
	default:
		return sdk.ChatCompletionMessageParamUnion{}, fmt.Errorf("convert message: unsupported role %q", message.Role)
	}
}

func fromSDKMessage(message sdk.ChatCompletionMessage) (llm.Message, error) {
	result := llm.Message{
		Role:    llm.RoleAssistant,
		Content: message.Content,
	}

	for _, sdkCall := range message.ToolCalls {
		if sdkCall.Type != "function" {
			return llm.Message{}, fmt.Errorf("convert response: unsupported tool-call type %q", sdkCall.Type)
		}
		result.ToolCalls = append(result.ToolCalls, llm.ToolCall{
			ID:        sdkCall.ID,
			Name:      sdkCall.Function.Name,
			Arguments: json.RawMessage(sdkCall.Function.Arguments),
		})
	}
	return result, nil
}
