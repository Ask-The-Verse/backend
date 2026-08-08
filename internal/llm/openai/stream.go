package openai

import (
	"context"
	"fmt"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
	sdk "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/packages/ssestream"
)

var _ llm.StreamingClient = (*Client)(nil)

func (c *Client) Stream(
	ctx context.Context,
	request llm.ChatRequest,
) (llm.ChatStream, error) {
	params, err := toSDKRequest(c.model, request)
	if err != nil {
		return nil, err
	}

	return &chatStream{
		source: c.sdk.Chat.Completions.NewStreaming(ctx, params),
	}, nil
}

type chatStream struct {
	source      *ssestream.Stream[sdk.ChatCompletionChunk]
	accumulator sdk.ChatCompletionAccumulator
	current     llm.ChatStreamChunk
	err         error
	done        bool
}

func (s *chatStream) Next() bool {
	if s.done || s.err != nil {
		return false
	}

	for s.source.Next() {
		chunk := s.source.Current()
		if !s.accumulator.AddChunk(chunk) {
			s.err = fmt.Errorf("OpenAI-compatible chat completion stream returned inconsistent chunks")
			s.done = true
			return false
		}
		if len(chunk.Choices) == 0 || chunk.Choices[0].Delta.Content == "" {
			continue
		}

		s.current = llm.ChatStreamChunk{
			ContentDelta: chunk.Choices[0].Delta.Content,
		}
		return true
	}

	s.done = true
	if err := s.source.Err(); err != nil {
		s.err = fmt.Errorf("OpenAI-compatible chat completion stream: %w", err)
	}
	return false
}

func (s *chatStream) Current() llm.ChatStreamChunk {
	return s.current
}

func (s *chatStream) Response() (llm.ChatResponse, error) {
	if !s.done {
		return llm.ChatResponse{}, fmt.Errorf("OpenAI-compatible chat completion stream is not finished")
	}
	if s.err != nil {
		return llm.ChatResponse{}, s.err
	}
	if len(s.accumulator.Choices) == 0 {
		return llm.ChatResponse{}, fmt.Errorf("OpenAI-compatible chat completion stream returned no choices")
	}

	message, err := fromSDKMessage(s.accumulator.Choices[0].Message)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	return llm.ChatResponse{Message: message}, nil
}

func (s *chatStream) Err() error {
	return s.err
}

func (s *chatStream) Close() error {
	return s.source.Close()
}
