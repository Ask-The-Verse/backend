package contracts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
)

// TypedDefinition is the single source of truth for a tool's metadata and
// argument type.
type TypedDefinition[T any] struct {
	definition Definition
}

// Define builds a tool definition and derives its JSON Schema from T.
//
// Supported field tags:
//
//	json:"field_name"
//	description:"Description shown to the model."
//	validate:"required"
func Define[T any](name, description string) TypedDefinition[T] {
	parameters, err := schemaFor(reflect.TypeFor[T]())
	if err != nil {
		panic(fmt.Sprintf("define tool %q: %v", name, err))
	}

	return TypedDefinition[T]{
		definition: Definition{
			Name:        name,
			Description: description,
			Parameters:  parameters,
		},
	}
}

func (d TypedDefinition[T]) Definition() Definition {
	return d.definition
}

func (d TypedDefinition[T]) Decode(arguments json.RawMessage) (T, error) {
	return DecodeAndValidate[T](arguments)
}

// DecodeAndValidate strictly unmarshals JSON into T and applies validation
// rules declared by validate struct tags.
func DecodeAndValidate[T any](arguments json.RawMessage) (T, error) {
	var input T
	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&input); err != nil {
		return input, fmt.Errorf("decode arguments: %w", err)
	}

	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return input, fmt.Errorf("decode arguments: multiple JSON values")
		}
		return input, fmt.Errorf("decode arguments: invalid trailing data: %w", err)
	}

	if err := validateValue(reflect.ValueOf(input), ""); err != nil {
		return input, fmt.Errorf("validate arguments: %w", err)
	}
	return input, nil
}

func schemaFor(valueType reflect.Type) (map[string]any, error) {
	for valueType.Kind() == reflect.Pointer {
		valueType = valueType.Elem()
	}
	if valueType.Kind() != reflect.Struct {
		return nil, fmt.Errorf("input type must be a struct, got %s", valueType.Kind())
	}

	properties := make(map[string]any)
	required := make([]string, 0)
	for field := range valueType.Fields() {
		if !field.IsExported() {
			continue
		}

		name := jsonFieldName(field)
		if name == "-" {
			continue
		}

		fieldSchema, err := schemaForType(field.Type)
		if err != nil {
			return nil, fmt.Errorf("field %s: %w", field.Name, err)
		}
		if description := strings.TrimSpace(field.Tag.Get("description")); description != "" {
			fieldSchema["description"] = description
		}

		properties[name] = fieldSchema
		if hasValidationRule(field.Tag.Get("validate"), "required") {
			required = append(required, name)
		}
	}

	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             required,
		"additionalProperties": false,
	}, nil
}

func schemaForType(valueType reflect.Type) (map[string]any, error) {
	for valueType.Kind() == reflect.Pointer {
		valueType = valueType.Elem()
	}

	switch valueType.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}, nil
	case reflect.Bool:
		return map[string]any{"type": "boolean"}, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}, nil
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}, nil
	case reflect.Slice, reflect.Array:
		items, err := schemaForType(valueType.Elem())
		if err != nil {
			return nil, err
		}
		return map[string]any{"type": "array", "items": items}, nil
	case reflect.Struct:
		return schemaFor(valueType)
	default:
		return nil, fmt.Errorf("unsupported type %s", valueType)
	}
}

func validateValue(value reflect.Value, path string) error {
	for value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}

	switch value.Kind() {
	case reflect.Struct:
		for fieldType, fieldValue := range value.Fields() {
			if !fieldType.IsExported() {
				continue
			}

			name := jsonFieldName(fieldType)
			if name == "-" {
				continue
			}
			fieldPath := name
			if path != "" {
				fieldPath = path + "." + name
			}

			if hasValidationRule(fieldType.Tag.Get("validate"), "required") && isEmpty(fieldValue) {
				return fmt.Errorf("%s is required", fieldPath)
			}
			if err := validateValue(fieldValue, fieldPath); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		for index := range value.Len() {
			if err := validateValue(value.Index(index), fmt.Sprintf("%s[%d]", path, index)); err != nil {
				return err
			}
		}
	}
	return nil
}

func jsonFieldName(field reflect.StructField) string {
	tag := field.Tag.Get("json")
	if tag == "-" {
		return "-"
	}
	name, _, _ := strings.Cut(tag, ",")
	if name != "" {
		return name
	}
	return field.Name
}

func hasValidationRule(tag, expected string) bool {
	for rule := range strings.SplitSeq(tag, ",") {
		if strings.TrimSpace(rule) == expected {
			return true
		}
	}
	return false
}

func isEmpty(value reflect.Value) bool {
	for value.Kind() == reflect.Interface {
		if value.IsNil() {
			return true
		}
		value = value.Elem()
	}

	switch value.Kind() {
	case reflect.String:
		return strings.TrimSpace(value.String()) == ""
	case reflect.Pointer:
		return value.IsNil()
	case reflect.Map, reflect.Slice:
		return value.IsNil() || value.Len() == 0
	default:
		return value.IsZero()
	}
}
