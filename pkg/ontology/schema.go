package ontology

import "strings"

// ExtractionSchema returns a JSON Schema describing the extraction reply
// expected from a language model for this vocabulary.
//
// Entity and relation type fields stay plain strings rather than closed enums
// by default because pkg/extract asks the model to report facts outside the
// declared vocabulary so the verifier can surface missing types as proposals
// instead of silently dropping facts. Call ExtractionSchemaStrict when hard
// enum enforcement is preferred.
func (v Vocabulary) ExtractionSchema() map[string]any {
	return v.extractionSchema(false)
}

// ExtractionSchemaStrict returns the same extraction JSON Schema as
// ExtractionSchema, with enum constraints added to entity and relation type
// fields so providers supporting constrained decoding can only emit declared
// types.
func (v Vocabulary) ExtractionSchemaStrict() map[string]any {
	return v.extractionSchema(true)
}

func (v Vocabulary) extractionSchema(strictEnums bool) map[string]any {
	entityTypes := make([]string, 0, len(v.Entities))
	for _, e := range v.Entities {
		entityTypes = append(entityTypes, e.Name)
	}
	relationTypes := make([]string, 0, len(v.Relations))
	for _, r := range v.Relations {
		relationTypes = append(relationTypes, r.Name)
	}

	entityTypeField := map[string]any{
		"type": "string",
	}
	if len(entityTypes) > 0 {
		entityTypeField["description"] = "Declared entity types: " + strings.Join(entityTypes, ", ")
		if strictEnums {
			entityTypeField["enum"] = entityTypes
		}
	}

	relationTypeField := map[string]any{
		"type": "string",
	}
	if len(relationTypes) > 0 {
		relationTypeField["description"] = "Declared relation types: " + strings.Join(relationTypes, ", ")
		if strictEnums {
			relationTypeField["enum"] = relationTypes
		}
	}

	endTypeField := map[string]any{
		"type": "string",
	}
	if len(entityTypes) > 0 {
		endTypeField["description"] = "Entity type of the relation endpoint: " + strings.Join(entityTypes, ", ")
		if strictEnums {
			endTypeField["enum"] = entityTypes
		}
	}

	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"entities", "relations", "guesses"},
		"properties": map[string]any{
			"entities": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"type", "name"},
					"properties": map[string]any{
						"type": entityTypeField,
						"name": map[string]any{"type": "string"},
						"aliases": map[string]any{
							"type":  "array",
							"items": map[string]any{"type": "string"},
						},
						"attributes": map[string]any{
							"type":                 "object",
							"additionalProperties": true,
						},
						"confidence": map[string]any{
							"type":    "number",
							"minimum": 0,
							"maximum": 1,
						},
						"quote": map[string]any{
							"type":        "string",
							"description": "Verbatim excerpt from the source text supporting this entity.",
						},
					},
				},
			},
			"relations": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"type", "from", "from_type", "to", "to_type"},
					"properties": map[string]any{
						"type":      relationTypeField,
						"from":      map[string]any{"type": "string"},
						"from_type": endTypeField,
						"to":        map[string]any{"type": "string"},
						"to_type":   endTypeField,
						"attributes": map[string]any{
							"type":                 "object",
							"additionalProperties": true,
						},
						"confidence": map[string]any{
							"type":    "number",
							"minimum": 0,
							"maximum": 1,
						},
						"quote": map[string]any{
							"type":        "string",
							"description": "Verbatim excerpt from the source text supporting this relation.",
						},
						"valid_from": map[string]any{
							"type":        "string",
							"description": "Start of the time interval during which this relation holds, if stated in the source.",
						},
						"valid_to": map[string]any{
							"type":        "string",
							"description": "End of the time interval during which this relation holds, if stated in the source.",
						},
					},
				},
			},
			"guesses": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"about", "read_as", "alternatives"},
					"properties": map[string]any{
						"about":   map[string]any{"type": "string"},
						"read_as": map[string]any{"type": "string"},
						"alternatives": map[string]any{
							"type":  "array",
							"items": map[string]any{"type": "string"},
						},
						"why": map[string]any{"type": "string"},
					},
				},
			},
		},
	}
}
