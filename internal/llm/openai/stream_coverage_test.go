package openai

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
)

func TestStreamValidatesRequest_BitsUT(t *testing.T) {
	client := NewClient(Config{BaseURL: "https://example.test/", Model: "test"})
	stream, err := client.Stream(context.Background(), llm.ChatRequest{
		Messages: []llm.Message{{Role: llm.Role("invalid")}},
	})
	if stream != nil || err == nil || !strings.Contains(err.Error(), "unsupported role") {
		t.Fatalf("Stream = (%v, %v), want conversion error", stream, err)
	}
}

func TestChatStreamResponseStateErrors_BitsUT(t *testing.T) {
	t.Run("not finished", func(t *testing.T) {
		stream := &chatStream{}
		_, err := stream.Response()
		if err == nil || !strings.Contains(err.Error(), "not finished") {
			t.Fatalf("Response error = %v", err)
		}
	})

	t.Run("stream failure", func(t *testing.T) {
		stream := &chatStream{done: true, err: fmt.Errorf("stream failed")}
		_, err := stream.Response()
		if err == nil || err.Error() != "stream failed" {
			t.Fatalf("Response error = %v", err)
		}
		if got := stream.Err(); got == nil || got.Error() != "stream failed" {
			t.Fatalf("Err = %v", got)
		}
	})

	t.Run("no choices", func(t *testing.T) {
		stream := &chatStream{done: true}
		_, err := stream.Response()
		if err == nil || !strings.Contains(err.Error(), "returned no choices") {
			t.Fatalf("Response error = %v", err)
		}
	})
}

func TestChatStreamReportsProviderFailure_BitsUT(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		_ *http.Request,
	) {
		http.Error(writer, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	client := NewClient(Config{BaseURL: server.URL + "/", Model: "test"})
	stream, err := client.Stream(context.Background(), llm.ChatRequest{})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer stream.Close()

	if stream.Next() {
		t.Fatal("Next returned true for provider failure")
	}
	if err := stream.Err(); err == nil ||
		!strings.Contains(err.Error(), "chat completion stream") {
		t.Fatalf("stream error = %v", err)
	}
}
