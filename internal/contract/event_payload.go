package contract

// Event contracts are self-contained. No local schema reference, default or
// mapping can change their meaning after publication.
func CheckEventSchema(schema Schema) error {
	budget := maxSchemaNodes
	if err := checkSchema(schema, 0, &budget); err != nil {
		return err
	}
	return checkBodyDefaults(schema, false, true)
}

func ValidateEventPayload(schema Schema, raw []byte) error {
	value, err := DecodeJSON(raw)
	if err != nil {
		return err
	}
	return validateValue(schema, value)
}
