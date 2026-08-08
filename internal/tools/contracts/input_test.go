package contracts

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTypedDefinition(t *testing.T) {
	definition := Define[struct {
		Name string `json:"name" description:"Object name." validate:"required"`
	}]("lookup", "Look up an object.")

	parameters := definition.Definition().Parameters
	required, ok := parameters["required"].([]string)
	if !ok || len(required) != 1 || required[0] != "name" {
		t.Fatalf("unexpected required fields: %#v", parameters["required"])
	}

	properties := parameters["properties"].(map[string]any)
	name := properties["name"].(map[string]any)
	if name["type"] != "string" || name["description"] != "Object name." {
		t.Fatalf("unexpected name schema: %#v", name)
	}
}

func TestDecodeAndValidate(t *testing.T) {
	definition := Define[struct {
		Name string `json:"name" validate:"required"`
	}]("lookup", "Look up an object.")

	input, err := definition.Decode(json.RawMessage(`{"name":"Carrack"}`))
	if err != nil {
		t.Fatalf("decode valid input: %v", err)
	}
	if input.Name != "Carrack" {
		t.Fatalf("unexpected decoded name: %q", input.Name)
	}

	tests := []struct {
		name      string
		arguments string
		wantError string
	}{
		{name: "missing required", arguments: `{}`, wantError: "name is required"},
		{name: "blank required", arguments: `{"name":"  "}`, wantError: "name is required"},
		{name: "unknown field", arguments: `{"name":"Carrack","extra":true}`, wantError: "unknown field"},
		{name: "multiple values", arguments: `{"name":"Carrack"} {}`, wantError: "multiple JSON values"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := definition.Decode(json.RawMessage(test.arguments))
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("got error %v, want error containing %q", err, test.wantError)
			}
		})
	}
}
