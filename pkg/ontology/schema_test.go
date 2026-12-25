package ontology

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExamplesLoadValidateAndRenderInPrompts(t *testing.T) {
	raw := `{
		"id": "team@1",
		"parts": {
			"prose": {
				"entities": [
					{
						"name": "Person",
						"description": "An engineer or manager",
						"attributes": ["role"],
						"examples": ["Alice", "Bob"]
					},
					{
						"name": "Service",
						"examples": ["Ravel"]
					}
				],
				"relations": [
					{
						"name": "LEADS",
						"description": "Direct technical ownership",
						"examples": ["Alice LEADS Ravel"],
						"from": ["Person"],
						"to": ["Service"]
					}
				]
			}
		}
	}`

	o, err := Load(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	v, err := o.Vocabulary(PartProse)
	if err != nil {
		t.Fatalf("Vocabulary: %v", err)
	}

	prompt := v.Prompt()
	for _, want := range []string{
		"Person - An engineer or manager (attributes: role) (examples: Alice, Bob)",
		"Service (examples: Ravel)",
		"LEADS: Person -> Service - Direct technical ownership (examples: Alice LEADS Ravel)",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("Prompt missing %q:\n%s", want, prompt)
		}
	}

	tablePrompt := v.TablePrompt()
	if !strings.Contains(tablePrompt, "(examples: Alice, Bob)") {
		t.Errorf("TablePrompt missing entity examples:\n%s", tablePrompt)
	}
}

func TestBlankExampleIsRejected(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{
			name: "blank entity example",
			raw:  `{"id":"x@1","parts":{"prose":{"entities":[{"name":"Person","examples":["  "]}]}}}`,
		},
		{
			name: "blank relation example",
			raw:  `{"id":"x@1","parts":{"prose":{"entities":[{"name":"Person"}],"relations":[{"name":"KNOWS","from":["Person"],"to":["Person"],"examples":[""]}]}}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Load(strings.NewReader(tc.raw)); err == nil {
				t.Fatal("Load accepted a blank example")
			}
		})
	}
}

func TestExtractionSchemaAndStrictEnums(t *testing.T) {
	v := Vocabulary{
		Entities:  []EntityType{{Name: "Person"}, {Name: "Service"}},
		Relations: []RelationType{{Name: "OWNS", From: []string{"Person"}, To: []string{"Service"}}},
	}

	standard := v.ExtractionSchema()
	b, err := json.Marshal(standard)
	if err != nil {
		t.Fatalf("marshal standard schema: %v", err)
	}
	s := string(b)
	if !strings.Contains(s, "Person, Service") || !strings.Contains(s, "OWNS") {
		t.Fatalf("standard schema missing declared types: %s", s)
	}
	if strings.Contains(s, `"enum"`) {
		t.Fatalf("standard schema must not lock types into closed enums: %s", s)
	}

	strict := v.ExtractionSchemaStrict()
	sb, err := json.Marshal(strict)
	if err != nil {
		t.Fatalf("marshal strict schema: %v", err)
	}
	if !strings.Contains(string(sb), `"enum":["Person","Service"]`) {
		t.Fatalf("strict schema missing entity enum: %s", sb)
	}
	if !strings.Contains(string(sb), `"enum":["OWNS"]`) {
		t.Fatalf("strict schema missing relation enum: %s", sb)
	}

	// Verify optional quote on entities and optional quote/valid_from/valid_to on relations
	// in both standard and strict schemas.
	for name, schema := range map[string]map[string]any{
		"standard": standard,
		"strict":   strict,
	} {
		props := schema["properties"].(map[string]any)

		entItems := props["entities"].(map[string]any)["items"].(map[string]any)
		entProps := entItems["properties"].(map[string]any)
		if q, ok := entProps["quote"].(map[string]any); !ok || q["type"] != "string" {
			t.Fatalf("%s schema missing string quote property on entities: %+v", name, entProps)
		}
		for _, req := range entItems["required"].([]string) {
			if req == "quote" {
				t.Fatalf("%s schema must keep entity quote optional", name)
			}
		}

		relItems := props["relations"].(map[string]any)["items"].(map[string]any)
		relProps := relItems["properties"].(map[string]any)
		for _, field := range []string{"quote", "valid_from", "valid_to"} {
			if f, ok := relProps[field].(map[string]any); !ok || f["type"] != "string" {
				t.Fatalf("%s schema missing string %q property on relations: %+v", name, field, relProps)
			}
			for _, req := range relItems["required"].([]string) {
				if req == field {
					t.Fatalf("%s schema must keep relation %q optional", name, field)
				}
			}
		}
	}
}
