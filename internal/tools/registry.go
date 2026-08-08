package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	mock "github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/tools/mock_tools"
)

// catalog contains every tool implementation known to the application. Add an
// entry here whenever a new tool should be available for configuration.
var catalog = map[string]Tool{
	"get_ship_info":   mock.GetShipInfo{},
	"compare_ships":   mock.CompareShips{},
	"find_components": mock.FindComponents{},
}

func Lookup(name string) (Tool, bool) {
	tool, exists := catalog[strings.TrimSpace(name)]
	return tool, exists
}

type Registry struct {
	tools map[string]Tool
	order []string
}

func NewRegistry(available ...Tool) (*Registry, error) {
	registry := &Registry{tools: make(map[string]Tool, len(available))}
	for _, tool := range available {
		if err := registry.Register(tool); err != nil {
			return nil, err
		}
	}
	return registry, nil
}

func (r *Registry) Register(tool Tool) error {
	name, err := validateTool(tool)
	if err != nil {
		return err
	}
	if _, exists := r.tools[name]; exists {
		return fmt.Errorf("register tool %q: duplicate name", name)
	}

	r.tools[name] = tool
	r.order = append(r.order, name)
	return nil
}

func (r *Registry) Definitions() []Definition {
	definitions := make([]Definition, 0, len(r.order))
	for _, name := range r.order {
		definitions = append(definitions, r.tools[name].Definition())
	}
	return definitions
}

func (r *Registry) Execute(ctx context.Context, name string, arguments json.RawMessage) (string, error) {
	tool, exists := r.tools[name]
	if !exists {
		return "", fmt.Errorf("execute tool %q: not registered", name)
	}

	result, err := tool.Execute(ctx, arguments)
	if err != nil {
		return "", fmt.Errorf("execute tool %q: %w", name, err)
	}

	encoded, err := json.Marshal(result)
	if err != nil {
		return "", fmt.Errorf("encode result from tool %q: %w", name, err)
	}
	return string(encoded), nil
}

func validateTool(tool Tool) (string, error) {
	if tool == nil {
		return "", fmt.Errorf("register tool: tool is nil")
	}

	definition := tool.Definition()
	name := strings.TrimSpace(definition.Name)
	if name == "" {
		return "", fmt.Errorf("register tool: name is required")
	}
	if definition.Name != name {
		return "", fmt.Errorf(
			"register tool %q: name must not contain surrounding whitespace",
			definition.Name,
		)
	}
	if strings.TrimSpace(definition.Description) == "" {
		return "", fmt.Errorf("register tool %q: description is required", name)
	}
	if definition.Parameters == nil {
		return "", fmt.Errorf("register tool %q: parameters are required", name)
	}
	return name, nil
}
