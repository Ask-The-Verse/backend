package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestLookupUsesCatalogAndTrimsConfigurationName_BitsUT(t *testing.T) {
	tool, ok := Lookup("  get_ship_info  ")
	if !ok || tool.Definition().Name != "get_ship_info" {
		t.Fatalf("Lookup returned (%#v, %v)", tool, ok)
	}
	if _, ok := Lookup("missing"); ok {
		t.Fatal("Lookup found an unknown tool")
	}
}

func TestRegistryRegistersDefinesAndExecutesTools_BitsUT(t *testing.T) {
	first := &registryTestTool{
		definition: validTestDefinition("first"),
		result:     map[string]any{"value": 1},
	}
	second := &registryTestTool{
		definition: validTestDefinition("second"),
		result:     "ok",
	}
	registry, err := NewRegistry(first, second)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	definitions := registry.Definitions()
	if len(definitions) != 2 ||
		definitions[0].Name != "first" ||
		definitions[1].Name != "second" {
		t.Fatalf("definitions = %#v", definitions)
	}

	result, err := registry.Execute(
		context.Background(),
		"first",
		json.RawMessage(`{"id":1}`),
	)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if result != `{"value":1}` {
		t.Fatalf("result = %q", result)
	}
	if string(first.arguments) != `{"id":1}` {
		t.Fatalf("arguments = %s", first.arguments)
	}
}

func TestRegistryRejectsInvalidAndDuplicateTools_BitsUT(t *testing.T) {
	invalid := []struct {
		name      string
		tool      Tool
		wantError string
	}{
		{name: "nil", wantError: "tool is nil"},
		{
			name:      "blank name",
			tool:      &registryTestTool{definition: validTestDefinition(" ")},
			wantError: "name is required",
		},
		{
			name: "blank description",
			tool: &registryTestTool{definition: Definition{
				Name:       "tool",
				Parameters: map[string]any{},
			}},
			wantError: "description is required",
		},
		{
			name: "missing parameters",
			tool: &registryTestTool{definition: Definition{
				Name:        "tool",
				Description: "description",
			}},
			wantError: "parameters are required",
		},
	}

	for _, test := range invalid {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewRegistry(test.tool)
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("NewRegistry error = %v, want %q", err, test.wantError)
			}
		})
	}

	registry, err := NewRegistry(&registryTestTool{
		definition: validTestDefinition("duplicate"),
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	err = registry.Register(&registryTestTool{
		definition: validTestDefinition("duplicate"),
	})
	if err == nil || !strings.Contains(err.Error(), "duplicate name") {
		t.Fatalf("duplicate Register error = %v", err)
	}
}

func TestRegistryRejectsWhitespacePaddedToolName_BitsUT(t *testing.T) {
	_, err := NewRegistry(&registryTestTool{
		definition: validTestDefinition(" lookup "),
	})
	if err == nil || !strings.Contains(err.Error(), "must not contain surrounding whitespace") {
		t.Fatalf("NewRegistry error = %v, want invalid-name error", err)
	}
}

func TestRegistryExecuteErrorPaths_BitsUT(t *testing.T) {
	t.Run("unknown tool", func(t *testing.T) {
		registry, err := NewRegistry()
		if err != nil {
			t.Fatalf("NewRegistry: %v", err)
		}
		_, err = registry.Execute(context.Background(), "missing", nil)
		if err == nil || !strings.Contains(err.Error(), "not registered") {
			t.Fatalf("Execute error = %v", err)
		}
	})

	t.Run("tool error", func(t *testing.T) {
		registry, err := NewRegistry(&registryTestTool{
			definition: validTestDefinition("broken"),
			err:        errors.New("execution failed"),
		})
		if err != nil {
			t.Fatalf("NewRegistry: %v", err)
		}
		_, err = registry.Execute(context.Background(), "broken", nil)
		if err == nil || !strings.Contains(err.Error(), "execution failed") {
			t.Fatalf("Execute error = %v", err)
		}
	})

	t.Run("result encoding error", func(t *testing.T) {
		registry, err := NewRegistry(&registryTestTool{
			definition: validTestDefinition("unencodable"),
			result:     func() {},
		})
		if err != nil {
			t.Fatalf("NewRegistry: %v", err)
		}
		_, err = registry.Execute(context.Background(), "unencodable", nil)
		if err == nil || !strings.Contains(err.Error(), "encode result") {
			t.Fatalf("Execute error = %v", err)
		}
	})
}

func validTestDefinition(name string) Definition {
	return Definition{
		Name:        name,
		Description: "test tool",
		Parameters:  map[string]any{"type": "object"},
	}
}

type registryTestTool struct {
	definition Definition
	result     any
	err        error
	arguments  json.RawMessage
}

func (t *registryTestTool) Definition() Definition {
	return t.definition
}

func (t *registryTestTool) Execute(
	_ context.Context,
	arguments json.RawMessage,
) (any, error) {
	t.arguments = append(json.RawMessage(nil), arguments...)
	return t.result, t.err
}
