package review

import (
	"strings"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

// A Rule is a class of question that has already been answered: either by a
// reviewer who pressed `always` on an item, or by a person who wrote the rule
// down before any job ran (see authored.go).
//
// §5c is explicit that it is recorded with the decision that produced it. A
// rule without an origin is an unexplainable policy — six months on, the only
// available reading of "Widget entities are accepted" is that somebody must
// have had a reason, and the queue quietly shrinks for reasons nobody can
// audit. With the decision attached, the rule answers who, when, about what,
// and with what note. An authored rule has no decision to point at, so the
// same requirement lands on the author, the stated reason and the date, and
// Validate refuses one that is missing any of them.
type Rule struct {
	// Shape is the class this rule covers. An item is suppressed when its
	// Shape is equal to this one — see shapeOf for what that equality means.
	Shape string `json:"shape"`
	// Kind is the kind of item the rule was made from, carried separately so a
	// rule can be read without decomposing its shape.
	Kind Kind `json:"kind"`
	// Origin is which warrant this rule has: a finding somebody decided, or a
	// declaration somebody wrote. The zero value is a reviewer's rule; see
	// Origin for why silence has to mean that one.
	Origin Origin `json:"origin,omitempty"`
	// From is the decision that produced the rule, whole. For an authored rule
	// it is the declaration itself — the same four things, verb, person, note
	// and moment, asserted in advance rather than in answer to an item, and
	// carrying no ItemID because no item was answered.
	From Decision `json:"from"`
	// Because is why this rule exists, in a sentence. For a reviewer's rule it
	// is the item the decision was made on, rendered: the item itself is gone
	// by the time anybody reads the rule — the job it belonged to expired — so
	// the sentence the reviewer was looking at travels with it. For an
	// authored rule it is the reason the author stated, which is the whole of
	// what a later reader has instead of a finding, and is required.
	Because string `json:"because"`
}

// Covers reports whether this rule already answered this item — whether the
// item is one "like" the item the rule was made from.
//
// It is exported because a suppression nobody can attribute is the same
// failure as a policy nobody can explain, one step earlier: a queue that is
// three items shorter than the findings should be able to say which rule took
// each of the three away, and who made it.
//
// Equality on the shape string, and nothing else. A rule that matched by
// prefix or by subset would grow silently as new shapes appeared underneath
// it, and "the queue got shorter and nobody changed anything" is exactly what
// this package exists to prevent.
func (r Rule) Covers(it Item) bool {
	if r.Shape == "" || r.Shape != it.Shape {
		return false
	}
	// §7.3's refusal, enforced in the matching and not only in the validator.
	// A conflict is the one thing this design will not let a caller opt out of
	// a person for, and the rule it permits came from somebody who had seen
	// one. An authored rule about a conflict is a declaration about a
	// disagreement nobody has read, so no route into the process — a rule
	// file, the wire, a Rule literal built in Go — can use one to resolve a
	// conflict. See conflictAuthored for the full argument.
	if r.Authored() && it.Kind == KindConflict {
		return false
	}
	return true
}

// ruleFor returns the first rule covering an item, or nil. First rather than
// most-specific: shapes are matched whole, so two rules covering one item are
// two people who wrote down the same policy, and either explains it.
func ruleFor(it Item, rules []Rule) *Rule {
	for i, r := range rules {
		if r.Covers(it) {
			return &rules[i]
		}
	}
	return nil
}

// The shape functions below decide what "an item like this one" means, which
// is the central design decision of this package. The boundary is the same in
// all of them but one — see duplicateShape, which keeps what the others drop,
// and says why:
//
//	A shape carries everything the reviewer relied on to answer the class of
//	question, and drops what identifies the individual instance.
//
// Dropped, in every kind: the entity ID, the edge's endpoints, the chunk index
// and the row. Those are what make a queue a thousand items instead of twelve,
// and they are exactly what §5c wants generalised over — "reviewing the twelve
// kinds of mistake" is only possible if the identity of the thousandth
// instance is not part of the rule.
//
// Kept, in every kind: the producer, and the model when there is one. The
// producer is why the reviewer believed the item. A rule made about a schema
// import must not go on to accept a model's proposal, and one made about last
// quarter's model must not cover the model swapped in next week — that is a
// different extractor with a different failure mode wearing the same rule.
//
// Kept, per kind: the type name, the ontology rule, the mapped field. Those
// are the class itself. "Widget is not in this ontology" is a decision about
// Widget; letting it cover Gadget would accept a type nobody ever saw.
func conflictShape(c alchemy.Conflict, attribute string) string {
	// Both producers, in the order verify wrote them — left is the incumbent
	// and, for a contradiction, the deterministic side. The pair is the class:
	// "when the schema and the model disagree about an entity's type, the
	// schema wins" is a policy an operator can state and defend, where "when
	// anything disagrees with anything" is not.
	//
	// The attribute name is in when there is one, because disagreeing about a
	// name and disagreeing about a capacity are different questions with
	// different right answers.
	return join("conflict", string(c.Kind), attribute,
		"between="+string(c.Left.Provenance.Producer)+"|"+string(c.Right.Provenance.Producer),
		modelOf(c.Right.Provenance))
}

func violationShape(v alchemy.Violation, targets []Ref) string {
	// The offending type, taken from the record rather than from the message,
	// so the shape does not depend on how a sentence is worded.
	//
	// Endpoints stay out even for relation_not_allowed, where they are part of
	// the rule that was broken. That is the deliberate widening in this kind:
	// "DEPLOYED_ON is not allowed between the types this model keeps giving it"
	// is the mistake, and a rule pinned to one pair of endpoints would have to
	// be made again for every pair — which is the thousand-item queue §5c says
	// nobody sustains.
	return join("violation", string(v.Kind), typeOf(targets),
		"producer="+string(v.Provenance.Producer), modelOf(v.Provenance))
}

func guessShape(g alchemy.Guess) string {
	// Field and chosen mapping, not the source file. A guess is a decision
	// about a column, and the nightly re-import §5c describes — "a nightly
	// re-import of a table whose mapping was approved last month should not
	// ask again" — is the same column arriving in a file that may well have
	// been renamed by the date in it.
	//
	// The chosen mapping is in, so a rule stops covering the guess the moment
	// the mapper starts choosing differently. That is the case where the
	// approval no longer means what it meant.
	return join("guess", "field="+g.Field, "chosen="+g.ChosenAs,
		"producer="+string(g.Provenance.Producer), modelOf(g.Provenance))
}

// duplicateShape is the narrowest shape this package builds, and the one place
// where the general rule — carry the class, drop the instance — is deliberately
// not applied to the names.
//
// Everywhere else the names and ids are what make a queue a thousand items
// rather than twelve, and dropping them is how "reviewing the twelve kinds of
// mistake" becomes possible. Here the two names *are* the class. A reviewer who
// said "document" and "document package" are one package said nothing whatever
// about "language" and "language model", and a shape that generalised over the
// names would take one person's judgement about one pair and merge every
// affix-matched pair in the corpus — which is the silent merge this whole
// finding exists to refuse, arriving through the rule system instead of through
// a normaliser.
//
// What it does drop is the chunk each side came from, which is what makes the
// rule survive the nightly re-import §5c asks about: the same document
// re-chunked proposes the same two names from different chunks, and that is the
// same question, already answered.
//
// Both producers, in the order the finding wrote them, exactly as
// conflictShape does it and for the same reason: "a schema's table and a
// model's node are the same thing" is a different judgement from "two of this
// model's nodes are the same thing", and one rule must not make itself the
// other.
func duplicateShape(d alchemy.Duplicate) string {
	return join("duplicate", string(d.Signal), "type="+d.Left.Type,
		"left="+foldName(d.Left.Name), "right="+foldName(d.Right.Name),
		"between="+string(d.Left.Provenance.Producer)+"|"+string(d.Right.Provenance.Producer),
		modelOf(d.Right.Provenance))
}

// foldName is how a name enters a shape: lowercased, with runs of whitespace
// collapsed. It matches the folding that decides identity in the first place,
// so a rule about "SQL dumps" still covers the run whose model wrote "SQL
// Dumps" — two spellings that were always going to be one node.
func foldName(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func lowConfidenceShape(refKind, typ string, p alchemy.Provenance) string {
	// The narrowest of the four, and on purpose: this is the kind where a
	// rule accepts records nobody looked at one by one, so it is pinned to one
	// type from one model. "This model's low-confidence PART_OF edges are
	// fine" is a claim an operator can hold; "this model's low-confidence
	// output is fine" is a claim that turns review off while leaving it
	// switched on.
	//
	// The confidence value itself is not in the shape. It is a continuous
	// number, so including it would make every item its own class and no rule
	// would ever match a second item.
	return join("low_confidence", refKind, "type="+typ,
		"producer="+string(p.Producer), modelOf(p))
}

// uncheckedShape is as narrow as lowConfidenceShape and for the same reason:
// an `always` here accepts records nobody will read one by one, so it is
// pinned to one type from one model.
func uncheckedShape(refKind, typ string, p alchemy.Provenance) string {
	return join("unchecked", refKind, "type="+typ,
		"producer="+string(p.Producer), modelOf(p))
}

func modelOf(p alchemy.Provenance) string {
	if p.Model == "" {
		return ""
	}
	return "model=" + p.Model
}

func typeOf(targets []Ref) string {
	if len(targets) == 0 {
		return "type="
	}
	return "type=" + targets[0].Type
}

func join(parts ...string) string {
	out := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		if out != "" {
			out += "/"
		}
		out += p
	}
	return out
}
