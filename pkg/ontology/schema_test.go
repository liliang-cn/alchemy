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
}
