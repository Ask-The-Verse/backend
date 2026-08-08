package mock_tools

import (
	"context"
	"encoding/json"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/tools/contracts"
)

type CompareShips struct{}

var compareShipsDefinition = contracts.Define[struct {
	ShipA string `json:"ship_a" description:"First ship name." validate:"required"`
	ShipB string `json:"ship_b" description:"Second ship name." validate:"required"`
}](
	"compare_ships",
	"Compare two Star Citizen ships using mock specifications.",
)

func (CompareShips) Definition() contracts.Definition {
	return compareShipsDefinition.Definition()
}

func (CompareShips) Execute(_ context.Context, arguments json.RawMessage) (any, error) {
	input, err := compareShipsDefinition.Decode(arguments)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"source": "mock data",
		"ship_a": input.ShipA,
		"ship_b": input.ShipB,
		"comparison": map[string]string{
			"cargo": "Ship A: 46 SCU; Ship B: 96 SCU",
			"crew":  "Ship A: 2; Ship B: 3",
		},
		"note": "Replace this mock with a real comparison service.",
	}, nil
}
