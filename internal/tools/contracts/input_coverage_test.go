package contracts

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestDecodeValidatesNestedRequiredFields_BitsUT(t *testing.T) {
	type nested struct {
		Name string `json:"name" validate:"required"`
	}
	type input struct {
		Nested nested `json:"nested"`
	}

	_, err := DecodeAndValidate[input](json.RawMessage(`{"nested":{}}`))
	if err == nil || !strings.Contains(err.Error(), "nested.name is required") {
		t.Fatalf("DecodeAndValidate error = %v, want nested required-field error", err)
	}
}

func TestSchemaForSupportsDocumentedFieldShapes_BitsUT(t *testing.T) {
	type nested struct {
		Value string `json:"value"`
	}
	type input struct {
		Text       string   `json:"text"`
		Enabled    bool     `json:"enabled"`
		Count      int      `json:"count"`
		Unsigned   uint     `json:"unsigned"`
		Ratio      float64  `json:"ratio"`
		Names      []string `json:"names"`
		Numbers    [2]int   `json:"numbers"`
		Nested     nested   `json:"nested"`
		Optional   *string  `json:"optional,omitempty"`
		Ignored    string   `json:"-"`
		unexported string
	}

	schema, err := schemaFor(reflect.TypeFor[*input]())
	if err != nil {
		t.Fatalf("schemaFor: %v", err)
	}
	properties := schema["properties"].(map[string]any)
	wantTypes := map[string]string{
		"text":     "string",
		"enabled":  "boolean",
		"count":    "integer",
		"unsigned": "integer",
		"ratio":    "number",
		"names":    "array",
		"numbers":  "array",
		"nested":   "object",
		"optional": "string",
	}
	for name, wantType := range wantTypes {
		field, ok := properties[name].(map[string]any)
		if !ok || field["type"] != wantType {
			t.Fatalf("property %q = %#v, want type %q", name, properties[name], wantType)
		}
	}
	if _, exists := properties["Ignored"]; exists {
		t.Fatal("ignored field was included in schema")
	}
	if _, exists := properties["unexported"]; exists {
		t.Fatal("unexported field was included in schema")
	}

	if _, err := schemaFor(reflect.TypeFor[string]()); err == nil ||
		!strings.Contains(err.Error(), "input type must be a struct") {
		t.Fatalf("schemaFor non-struct error = %v", err)
	}
	if _, err := schemaForType(reflect.TypeFor[map[string]string]()); err == nil ||
		!strings.Contains(err.Error(), "unsupported type") {
		t.Fatalf("schemaForType map error = %v", err)
	}
}

func TestDefinePanicsForUnsupportedInputType_BitsUT(t *testing.T) {
	defer func() {
		recovered := recover()
		if recovered == nil || !strings.Contains(
			recovered.(string),
			"input type must be a struct",
		) {
			t.Fatalf("panic = %#v", recovered)
		}
	}()
	_ = Define[map[string]string]("invalid", "invalid input")
}

func TestValidationAndTagHelpers_BitsUT(t *testing.T) {
	type item struct {
		Name string `json:"name" validate:"required"`
	}
	type input struct {
		Items []*item `json:"items"`
	}

	_, err := DecodeAndValidate[input](
		json.RawMessage(`{"items":[{"name":"valid"},{"name":" "}]}`),
	)
	if err == nil || !strings.Contains(err.Error(), "items[1].name is required") {
		t.Fatalf("slice validation error = %v", err)
	}

	fields := reflect.TypeFor[struct {
		Default string
		Named   string `json:"named,omitempty"`
		Ignored string `json:"-"`
	}]()
	if got := jsonFieldName(fields.Field(0)); got != "Default" {
		t.Fatalf("default JSON field name = %q", got)
	}
	if got := jsonFieldName(fields.Field(1)); got != "named" {
		t.Fatalf("named JSON field name = %q", got)
	}
	if got := jsonFieldName(fields.Field(2)); got != "-" {
		t.Fatalf("ignored JSON field name = %q", got)
	}

	if !hasValidationRule("omitempty, required ,min=1", "required") {
		t.Fatal("required validation rule was not found")
	}
	if hasValidationRule("omitempty", "required") {
		t.Fatal("unexpected required validation rule")
	}

	var nilSlice []string
	emptyTests := []struct {
		name  string
		value any
		want  bool
	}{
		{name: "blank string", value: "  ", want: true},
		{name: "non-blank string", value: "value", want: false},
		{name: "nil pointer", value: (*string)(nil), want: true},
		{name: "nil slice", value: nilSlice, want: true},
		{name: "empty map", value: map[string]string{}, want: true},
		{name: "zero integer", value: 0, want: true},
		{name: "non-zero integer", value: 1, want: false},
	}
	for _, test := range emptyTests {
		if got := isEmpty(reflect.ValueOf(test.value)); got != test.want {
			t.Fatalf("isEmpty(%s) = %v, want %v", test.name, got, test.want)
		}
	}
}
