package ontology_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/ontology"
)

const hierarchyDoc = `{
  "id": "org@1",
  "parts": {
    "prose": {
      "entities": [
        {"name": "Agent", "description": "An actor that can own things.", "attributes": ["id", "region"]},
        {"name": "Person", "supers": ["Agent"], "description": "An individual.", "attributes": ["role", "region"]},
        {"name": "Engineer", "supers": ["Person"], "attributes": ["level"]},
        {"name": "Team", "supers": ["Agent"]},
        {"name": "TechLead", "supers": ["Engineer", "Team"], "attributes": ["scope"]},
        {"name": "Asset", "description": "Something that can be owned."},
        {"name": "Service", "supers": ["Asset"]},
        {"name": "Standalone"}
      ],
      "relations": [
        {"name": "OWNS", "from": ["Agent"], "to": ["Asset"]},
        {"name": "COLLABORATES_WITH", "from": ["Person"], "to": ["Team"], "both_ways": true}
      ]
    },
    "code": {
      "entities": [{"name": "module"}],
      "relations": []
    }
  }
}`

func TestLoadValidatesEntitySupers(t *testing.T) {
	cases := map[string]string{
		"blank super": `{"id": "x@1", "parts": {"prose": {
			"entities": [{"name": "A", "supers": ["  "]}]}}}`,
		"undeclared super": `{"id": "x@1", "parts": {"prose": {
			"entities": [{"name": "A", "supers": ["Missing"]}]}}}`,
		"cross-part super": `{"id": "x@1", "parts": {
			"prose": {"entities": [{"name": "A", "supers": ["file"]}]},
			"code":  {"entities": [{"name": "file"}]}}}`,
		"self inheritance": `{"id": "x@1", "parts": {"prose": {
			"entities": [{"name": "A", "supers": ["a"]}]}}}`,
		"two-node cycle": `{"id": "x@1", "parts": {"prose": {
			"entities": [
				{"name": "A", "supers": ["B"]},
				{"name": "B", "supers": ["A"]}
			]}}}`,
		"three-node cycle": `{"id": "x@1", "parts": {"prose": {
			"entities": [
				{"name": "A", "supers": ["B"]},
				{"name": "B", "supers": ["C"]},
				{"name": "C", "supers": ["a"]}
			]}}}`,
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ontology.Load(strings.NewReader(doc)); err == nil {
				t.Fatalf("Load accepted %s; want an error", name)
			}
		})
	}
}

func TestLoadAcceptsSuperDeclaredAfterSubtypeAndCaseVariant(t *testing.T) {
	const doc = `{"id": "x@1", "parts": {"prose": {
		"entities": [
			{"name": "Child", "supers": ["parent"]},
			{"name": "Parent"}
		]}}}`
	o := load(t, doc)
	v, err := o.Vocabulary(ontology.PartProse)
	if err != nil {
		t.Fatalf("Vocabulary: %v", err)
	}
	if !v.IsSubtypeOf("Child", "Parent") {
		t.Fatal("IsSubtypeOf(Child, Parent) = false; want true")
	}
}

func TestInheritanceQueries(t *testing.T) {
	v, err := load(t, hierarchyDoc).Vocabulary(ontology.PartProse)
	if err != nil {
		t.Fatalf("Vocabulary: %v", err)
	}

	// IsSubtypeOf
	for _, tc := range []struct {
		sub, sup string
		want     bool
	}{
		{"Agent", "Agent", true},
		{"agent", "AGENT", true},
		{"Person", "Agent", true},
		{"Engineer", "Agent", true},
		{"TechLead", "Agent", true},
		{"TechLead", "Team", true},
		{"TechLead", "Person", true},
		{"Agent", "Person", false},
		{"Person", "Team", false},
		{"Service", "Asset", true},
		{"Unknown", "Unknown", false},
		{"Unknown", "Agent", false},
		{"Agent", "Unknown", false},
	} {
		if got := v.IsSubtypeOf(tc.sub, tc.sup); got != tc.want {
			t.Errorf("IsSubtypeOf(%q, %q) = %v, want %v", tc.sub, tc.sup, got, tc.want)
		}
	}

	// Ancestors (deterministic, no duplicates in diamond TechLead -> Engineer, Team -> Person, Agent -> Agent)
	if got := v.Ancestors("Agent"); len(got) != 0 {
		t.Errorf("Ancestors(Agent) = %v, want empty", got)
	}
	if got := v.Ancestors("Unknown"); len(got) != 0 {
		t.Errorf("Ancestors(Unknown) = %v, want empty", got)
	}
	wantTechLeadAnc := []string{"Engineer", "Team", "Person", "Agent"}
	if got := v.Ancestors("techlead"); !reflect.DeepEqual(got, wantTechLeadAnc) {
		t.Errorf("Ancestors(techlead) = %v, want %v", got, wantTechLeadAnc)
	}

	// Subtypes (includes self and all transitive subtypes, no duplicates)
	if got := v.Subtypes("Unknown"); len(got) != 0 {
		t.Errorf("Subtypes(Unknown) = %v, want empty", got)
	}
	wantStandaloneSub := []string{"Standalone"}
	if got := v.Subtypes("standalone"); !reflect.DeepEqual(got, wantStandaloneSub) {
		t.Errorf("Subtypes(standalone) = %v, want %v", got, wantStandaloneSub)
	}
	wantAgentSub := []string{"Agent", "Person", "Team", "Engineer", "TechLead"}
	if got := v.Subtypes("Agent"); !reflect.DeepEqual(got, wantAgentSub) {
		t.Errorf("Subtypes(Agent) = %v, want %v", got, wantAgentSub)
	}

	// EffectiveAttributes
	if got := v.EffectiveAttributes("Unknown"); len(got) != 0 {
		t.Errorf("EffectiveAttributes(Unknown) = %v, want empty", got)
	}
	if got := v.EffectiveAttributes("Standalone"); len(got) != 0 {
		t.Errorf("EffectiveAttributes(Standalone) = %v, want empty", got)
	}
	if got := v.EffectiveAttributes("Service"); len(got) != 0 {
		t.Errorf("EffectiveAttributes(Service) = %v, want empty", got)
	}
	wantTeamAttrs := []string{"id", "region"}
	if got := v.EffectiveAttributes("Team"); !reflect.DeepEqual(got, wantTeamAttrs) {
		t.Errorf("EffectiveAttributes(Team) = %v, want %v", got, wantTeamAttrs)
	}
	wantTechLeadAttrs := []string{"scope", "level", "role", "region", "id"}
	if got := v.EffectiveAttributes("TechLead"); !reflect.DeepEqual(got, wantTechLeadAttrs) {
		t.Errorf("EffectiveAttributes(TechLead) = %v, want %v", got, wantTechLeadAttrs)
	}
}

func TestAllowsRelationMatchesSubtypes(t *testing.T) {
	v, err := load(t, hierarchyDoc).Vocabulary(ontology.PartProse)
	if err != nil {
		t.Fatalf("Vocabulary: %v", err)
	}

	// Direct and transitive subtypes satisfy declared supertype endpoints.
	for _, ends := range [][2]string{
		{"Agent", "Asset"},
		{"Person", "Asset"},
		{"Engineer", "Service"},
		{"TechLead", "Service"},
		{"Team", "Service"},
	} {
		if ok, reason := v.AllowsRelation("OWNS", ends[0], ends[1]); !ok {
			t.Errorf("AllowsRelation(OWNS, %s, %s) = false (%s); want true", ends[0], ends[1], reason)
		}
	}

	// Supertype cannot satisfy a relation restricted to a subtype.
	if ok, _ := v.AllowsRelation("COLLABORATES_WITH", "Agent", "Team"); ok {
		t.Error("AllowsRelation(COLLABORATES_WITH, Agent, Team) = true; Agent is a supertype of Person, not a subtype")
	}

	// BothWays relation allows subtype endpoints in either direction.
	if ok, reason := v.AllowsRelation("COLLABORATES_WITH", "Engineer", "Team"); !ok {
		t.Errorf("AllowsRelation(COLLABORATES_WITH, Engineer, Team) = false (%s)", reason)
	}
	if ok, reason := v.AllowsRelation("COLLABORATES_WITH", "Team", "Engineer"); !ok {
		t.Errorf("AllowsRelation(COLLABORATES_WITH, Team, Engineer) = false (%s)", reason)
	}

	// Wrong endpoints still fail with clear error.
	if ok, reason := v.AllowsRelation("OWNS", "Service", "Engineer"); ok {
		t.Error("AllowsRelation(OWNS, Service, Engineer) = true; want false")
	} else if !strings.Contains(reason, "Agent") || !strings.Contains(reason, "Asset") {
		t.Errorf("unexpected rejection reason: %q", reason)
	}
}

func TestPromptRendersSupersConcisely(t *testing.T) {
	v, err := load(t, hierarchyDoc).Vocabulary(ontology.PartProse)
	if err != nil {
		t.Fatalf("Vocabulary: %v", err)
	}
	got := v.Prompt()
	for _, want := range []string{
		"  Agent - An actor that can own things. (attributes: id, region)\n",
		"  Person (extends Agent) - An individual. (attributes: role, region)\n",
		"  TechLead (extends Engineer, Team) (attributes: scope)\n",
		"  Standalone\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Prompt missing %q:\n%s", want, got)
		}
	}
}

func TestVocabularyCloneIsolatesSupers(t *testing.T) {
	o := load(t, hierarchyDoc)
	v, err := o.Vocabulary(ontology.PartProse)
	if err != nil {
		t.Fatalf("Vocabulary: %v", err)
	}
	for i := range v.Entities {
		if v.Entities[i].Name == "Person" {
			v.Entities[i].Supers[0] = "Mutated"
		}
	}
	again, err := o.Vocabulary(ontology.PartProse)
	if err != nil {
		t.Fatalf("Vocabulary again: %v", err)
	}
	if !again.IsSubtypeOf("Person", "Agent") {
		t.Fatal("mutating Supers on cloned Vocabulary mutated the Ontology")
	}
}
