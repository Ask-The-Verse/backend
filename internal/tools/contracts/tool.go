// Package contracts defines the provider-neutral tool contract.
package contracts

import (
	"context"
	"encoding/json"
)

type Definition struct {
	Name        string
	Description string
	Parameters  map[string]any
}

type Tool interface {
	Definition() Definition
	Execute(ctx context.Context, arguments json.RawMessage) (any, error)
}
