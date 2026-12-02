package review_test

import (
	"testing"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/review"
	"github.com/liliang-cn/alchemy/pkg/verify"
)

// A model that reports no confidence is never queued as unsure, so without All
// a clean run reaches nobody. All is the switch for the corpus where that is
// the wrong answer: every inferred record gets a person, every stated one
// still does not.
func TestAllQueuesEveryInferredRecordAndNoStatedOne(t *testing.T) {
	silent := alchemy.Provenance{Source: "plan.md", Chunk: 0, Producer: alchemy.ProducerLLMExtract, Model: "qwen"}
	res := alchemy.Result{
		Entities: []alchemy.Entity{
			{ID: "a", Type: "Person", Name: "Ada", Provenance: silent},
			{ID: "p", Type: "Project", Name: "Storage", Provenance: silent},
			{ID: "t", Type: "Table", Name: "orders", Provenance: fromSchema},
		},
		Relations: []alchemy.Relation{
			{From: "a", To: "p", Type: "LEADS", Provenance: silent},
		},
	}
	rep := verify.Report{Entities: res.Entities, Relations: res.Relations}

	if got := review.Queue(rep, res, review.Options{Reviewing: true}); len(got) != 0 {
		t.Fatalf("without All: queue = %+v, want nothing", got)
	}
	got := review.Queue(rep, res, review.Options{Reviewing: true, All: true})
	if len(got) != 3 {
		t.Fatalf("queue = %+v, want the two inferred entities and the inferred edge", got)
	}
	for _, it := range got {
		if it.Kind != review.KindUnchecked {
			t.Errorf("item %s is %q, want %q", it.ID, it.Kind, review.KindUnchecked)
		}
		if it.Subject == "t" {
			t.Errorf("the schema's table was queued: %+v", it)
		}
	}
}

// All does not rename a question something else already asked. A violation
// stays a violation and a record its model called unsure stays low-confidence;
// telling a reviewer "the model was unsure" about a record whose model never
// said so, or the reverse, is telling them something false.
func TestAllLeavesFlaggedRecordsUnderTheirOwnKind(t *testing.T) {
	silent := alchemy.Provenance{Source: "plan.md", Chunk: 0, Producer: alchemy.ProducerLLMExtract, Model: "m"}
	res := alchemy.Result{Entities: []alchemy.Entity{
		{ID: "w", Type: "Widget", Provenance: silent},
		{ID: "u", Type: "Node", Provenance: fromPDF},
		{ID: "s", Type: "Node", Provenance: silent},
	}}
	rep := verify.Report{
		Entities: res.Entities,
		Violations: []alchemy.Violation{{
			Kind: alchemy.ViolationUnknownEntityType, Subject: "w", Detail: "Widget is not declared", Provenance: silent,
		}},
	}

	got := review.Queue(rep, res, review.Options{Reviewing: true, MinConfidence: 0.9, All: true})

	kinds := map[string]review.Kind{}
	for _, it := range got {
		if _, dup := kinds[it.Subject]; dup {
			t.Fatalf("%s queued twice: %+v", it.Subject, got)
		}
		kinds[it.Subject] = it.Kind
	}
	want := map[string]review.Kind{"w": review.KindViolation, "u": review.KindLowConfidence, "s": review.KindUnchecked}
	for subject, kind := range want {
		if kinds[subject] != kind {
			t.Errorf("%s queued as %q, want %q (queue %+v)", subject, kinds[subject], kind, got)
		}
	}
}

// An `always` written from an unchecked item answers the next one like it,
// and the shape the queue builds is one a person can also write by hand.
func TestAnUncheckedRuleAnswersItsOwnClassAndNoWider(t *testing.T) {
	silent := alchemy.Provenance{Source: "plan.md", Chunk: 0, Producer: alchemy.ProducerLLMExtract, Model: "qwen"}
	res := alchemy.Result{Entities: []alchemy.Entity{
		{ID: "a", Type: "Person", Name: "Ada", Provenance: silent},
		{ID: "p", Type: "Project", Name: "Storage", Provenance: silent},
	}}
	rep := verify.Report{Entities: res.Entities}
	first := review.Queue(rep, res, review.Options{Reviewing: true, All: true})

	var person string
	for _, it := range first {
		if it.Subject == "a" {
			person = it.Shape
		}
	}
	if person != "unchecked/entity/type=Person/producer=llm-extract/model=qwen" {
		t.Fatalf("shape = %q", person)
	}
	rule, err := review.Authorship{
		Shape: person, Verb: review.VerbAlways, By: "ana@example.com",
		Because: "people this model names have always been right", At: stated,
	}.Rule()
	if err != nil {
		t.Fatalf("the queue's own shape was refused as an authored rule: %v", err)
	}

	again := review.Queue(rep, res, review.Options{Reviewing: true, All: true, Rules: []review.Rule{rule}})
	for _, it := range again {
		answered := it.SuppressedBy != nil
		if answered != (it.Subject == "a") {
			t.Errorf("item %s answered = %v; the rule covers Person only", it.Subject, answered)
		}
	}

	wide := review.Authorship{
		Shape: "unchecked/entity/type=/producer=llm-extract/model=qwen", Verb: review.VerbAlways,
		By: "ana@example.com", Because: "everything this model says", At: stated,
	}
	if _, err := wide.Rule(); err == nil {
		t.Fatal("an unchecked rule with no type was accepted; that is review-all switched off while it says it is on")
	}
}

// Every item carries the text its record was read from, so the reviewer
// compares the record with the source rather than with nothing.
func TestAnItemCarriesThePassageItsRecordWasReadFrom(t *testing.T) {
	read := alchemy.Provenance{Source: "plan.md", Chunk: 1, Producer: alchemy.ProducerLLMExtract, Model: "qwen"}
	res := alchemy.Result{
		Entities: []alchemy.Entity{
			{ID: "a", Type: "Person", Name: "Ada", Provenance: read},
			{ID: "t", Type: "Table", Name: "orders", Provenance: fromSchema},
		},
		Chunks: []alchemy.Chunk{
			{Index: 0, Source: "plan.md", Text: "Intro."},
			{Index: 1, Source: "plan.md", Text: "Ada Chen leads the Storage project."},
		},
	}
	rep := verify.Report{Entities: res.Entities}

	got := review.Queue(rep, res, review.Options{Reviewing: true, All: true})
	if len(got) != 1 || got[0].Passage != "Ada Chen leads the Storage project." {
		t.Fatalf("queue = %+v, want Ada's item with chunk 1's text", got)
	}
}
