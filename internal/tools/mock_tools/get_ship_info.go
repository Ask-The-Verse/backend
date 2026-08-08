package mock_tools

import (
	"context"
	"encoding/json"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/tools/contracts"
)

type GetShipInfo struct{}

var getShipInfoDefinition = contracts.Define[struct {
	ShipName string `json:"ship_name" description:"The ship name." validate:"required"`
}](
	"get_ship_info",
	"Get mock current specifications for a Star Citizen ship.",
)

func (GetShipInfo) Definition() contracts.Definition {
	return getShipInfoDefinition.Definition()
}

func (GetShipInfo) Execute(_ context.Context, arguments json.RawMessage) (any, error) {
	input, err := getShipInfoDefinition.Decode(arguments)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"source":       "mock data",
		"ship_name":    input.ShipName,
		"manufacturer": "Example Aerospace",
		"crew":         2,
		"cargo_scu":    46,
		"note":         "Replace this mock with your ship-data repository.",
	}, nil
}
