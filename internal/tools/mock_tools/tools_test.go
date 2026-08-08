package mock_tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/tools/contracts"
)

func TestMockToolsExposeDefinitionsAndExecute_BitsUT(t *testing.T) {
	tests := []struct {
		name       string
		tool       contracts.Tool
		arguments  string
		resultKey  string
		resultWant string
	}{
		{
			name:       "get ship info",
			tool:       GetShipInfo{},
			arguments:  `{"ship_name":"Aurora"}`,
			resultKey:  "ship_name",
			resultWant: "Aurora",
		},
		{
			name:       "compare ships",
			tool:       CompareShips{},
			arguments:  `{"ship_a":"Aurora","ship_b":"Carrack"}`,
			resultKey:  "ship_a",
			resultWant: "Aurora",
		},
		{
			name:       "find components",
			tool:       FindComponents{},
			arguments:  `{"category":"shield"}`,
			resultKey:  "category",
			resultWant: "shield",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			definition := test.tool.Definition()
			if definition.Name == "" ||
				definition.Description == "" ||
				definition.Parameters == nil {
				t.Fatalf("definition = %#v", definition)
			}

			result, err := test.tool.Execute(
				context.Background(),
				json.RawMessage(test.arguments),
			)
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			values, ok := result.(map[string]any)
			if !ok || values[test.resultKey] != test.resultWant {
				t.Fatalf("result = %#v", result)
			}
			if values["source"] != "mock data" {
				t.Fatalf("source = %#v", values["source"])
			}
		})
	}
}

func TestMockToolsRejectInvalidArguments_BitsUT(t *testing.T) {
	tools := []contracts.Tool{
		GetShipInfo{},
		CompareShips{},
		FindComponents{},
	}
	for _, tool := range tools {
		t.Run(tool.Definition().Name, func(t *testing.T) {
			result, err := tool.Execute(context.Background(), json.RawMessage(`{}`))
			if err == nil || !strings.Contains(err.Error(), "is required") {
				t.Fatalf("Execute = (%#v, %v), want validation error", result, err)
			}
		})
	}
}
