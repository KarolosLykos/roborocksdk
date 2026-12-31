package server

import "github.com/google/jsonschema-go/jsonschema"

// schemaWithEnum returns the schema of T, with the values a property can have.
func schemaWithEnum[T any](property string, values []string) *jsonschema.Schema {
	schema, err := jsonschema.For[T](nil)
	if err != nil {
		panic(err) // T is one of this package's types
	}
	for _, v := range values {
		schema.Properties[property].Enum = append(schema.Properties[property].Enum, v)
	}
	return schema
}
