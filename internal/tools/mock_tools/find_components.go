package mock_tools

import (
	"context"
	"encoding/json"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/tools/contracts"
)

type FindComponents struct{}

var findComponentsDefinition = contracts.Define[struct {
	Category string `json:"category" description:"Component category, such as quantum drive or shield." validate:"required"`
}](
	"find_components",
	"Find mock ship components matching a component category.",
)

func (FindComponents) Definition() contracts.Definition {
	return findComponentsDefinition.Definition()
}

func (FindComponents) Execute(_ context.Context, arguments json.RawMessage) (any, error) {
	input, err := findComponentsDefinition.Decode(arguments)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"source":   "mock data",
		"category": input.Category,
		"components": []map[string]string{
			{"name": "Atlas", "grade": "civilian"},
			{"name": "VK-00", "grade": "competition"},
		},
		"note": "Replace this mock with component inventory data.",
	}, nil
}
