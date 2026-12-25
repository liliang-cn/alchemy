package ontology

import (
	"fmt"
	"strings"
)

// Vocabulary returns the closed list of types declared for one part.
//
// It is the only way into a part, and it takes the part by name on purpose:
// there is no method that returns every type the ontology declares, so a
// caller building a prose extractor cannot reach the code vocabulary without
// having asked for PartCode in as many words. §2.1's third lesson is a
// property of this signature rather than a convention.
//
// An undeclared part is an error, never a zero Vocabulary. Returning an empty
// one would let an extractor run against a vocabulary that constrains nothing,
// which §5 refuses: "Supplying an ontology is required for document sources.
// There is no unconstrained mode."
func (o *Ontology) Vocabulary(p Part) (Vocabulary, error) {
	v, ok := o.parts[p]
	if !ok {
		return Vocabulary{}, fmt.Errorf("ontology %q: declares no %q part (it declares %s)", o.ID, p, joinParts(o.partNames()))
	}
	return v.clone(), nil
}

// clone deep-copies the slices a caller could otherwise append to or overwrite.
// A Vocabulary handed out is a statement of what the ontology allows, and a
// caller that can edit it can widen the rules verification will later apply.
func (v Vocabulary) clone() Vocabulary {
	out := Vocabulary{
		Entities:  make([]EntityType, len(v.Entities)),
		Relations: make([]RelationType, len(v.Relations)),
	}
	for i, e := range v.Entities {
		e.Attributes = append([]string(nil), e.Attributes...)
		e.Examples = append([]string(nil), e.Examples...)
		e.Supers = append([]string(nil), e.Supers...)
		out.Entities[i] = e
	}
	for i, r := range v.Relations {
		r.From = append([]string(nil), r.From...)
		r.To = append([]string(nil), r.To...)
		r.Examples = append([]string(nil), r.Examples...)
		out.Relations[i] = r
	}
	return out
}

func joinParts(parts []Part) string {
	names := make([]string, len(parts))
	for i, p := range parts {
		names[i] = string(p)
	}
	return joinQuoted(names)
}

// AllowsEntity reports whether this part declares the entity type.
func (v Vocabulary) AllowsEntity(t string) bool {
	_, ok := v.CanonicalEntity(t)
	return ok
}

// CanonicalEntity returns the spelling the ontology declares for an entity
// type, matching case-insensitively.
//
// It exists because folding without canonicalising only moves the problem: a
// graph that accepted Cluster, cluster and CLUSTER carries three node types
// where the ontology declares one, and a traversal keyed on the type name
// finds a third of the graph. The verifier normalises to this spelling, so
// what folding buys in tolerance it does not spend in graph consistency.
func (v Vocabulary) CanonicalEntity(t string) (string, bool) {
	if e, ok := v.entity(t); ok {
		return e.Name, true
	}
	return "", false
}

func (v Vocabulary) entity(t string) (EntityType, bool) {
	key := fold(t)
	for _, e := range v.Entities {
		if fold(e.Name) == key {
			return e, true
		}
	}
	return EntityType{}, false
}

// IsSubtypeOf reports whether sub is the same declared entity type as sup or
// inherits from sup transitively through EntityType.Supers. Both sub and sup
// must be declared in this vocabulary.
func (v Vocabulary) IsSubtypeOf(sub, sup string) bool {
	subEnt, ok := v.entity(sub)
	if !ok {
		return false
	}
	supEnt, ok := v.entity(sup)
	if !ok {
		return false
	}
	supKey := fold(supEnt.Name)
	if fold(subEnt.Name) == supKey {
		return true
	}
	for _, anc := range v.Ancestors(subEnt.Name) {
		if fold(anc) == supKey {
			return true
		}
	}
	return false
}

// Ancestors returns the canonical names of all transitive supertypes of name
// in deterministic breadth-first order without duplicates. It returns nil when
// name is undeclared or declares no supertypes.
func (v Vocabulary) Ancestors(name string) []string {
	start, ok := v.entity(name)
	if !ok || len(start.Supers) == 0 {
		return nil
	}
	seen := map[string]struct{}{fold(start.Name): {}}
	queue := append([]string(nil), start.Supers...)
	var out []string
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		ent, ok := v.entity(cur)
		if !ok {
			continue
		}
		key := fold(ent.Name)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, ent.Name)
		queue = append(queue, ent.Supers...)
	}
	return out
}

// Subtypes returns the canonical name of name followed by all transitive
// subtypes declared in this vocabulary, in deterministic breadth-first order
// without duplicates. It returns nil when name is undeclared.
func (v Vocabulary) Subtypes(name string) []string {
	root, ok := v.entity(name)
	if !ok {
		return nil
	}
	children := make(map[string][]EntityType)
	for _, e := range v.Entities {
		for _, sup := range e.Supers {
			if supEnt, ok := v.entity(sup); ok {
				k := fold(supEnt.Name)
				children[k] = append(children[k], e)
			}
		}
	}
	seen := map[string]struct{}{fold(root.Name): {}}
	out := []string{root.Name}
	queue := []string{fold(root.Name)}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, child := range children[cur] {
			key := fold(child.Name)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, child.Name)
			queue = append(queue, key)
		}
	}
	return out
}

// EffectiveAttributes returns the union of declared attributes on name and all
// of its transitive ancestors, preserving declaration order (own attributes
// first, then ancestors in Ancestors order) and deduplicating
// case-insensitively. It returns nil when name is undeclared or neither it nor
// any ancestor declares attributes.
func (v Vocabulary) EffectiveAttributes(name string) []string {
	ent, ok := v.entity(name)
	if !ok {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	addAttrs := func(attrs []string) {
		for _, a := range attrs {
			key := fold(a)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, a)
		}
	}
	addAttrs(ent.Attributes)
	for _, ancName := range v.Ancestors(ent.Name) {
		if anc, ok := v.entity(ancName); ok {
			addAttrs(anc.Attributes)
		}
	}
	return out
}

// CanonicalRelation returns the spelling the ontology declares for a relation
// type, matching case-insensitively.
func (v Vocabulary) CanonicalRelation(t string) (string, bool) {
	if r, ok := v.relation(t); ok {
		return r.Name, true
	}
	return "", false
}

// RunsBothWays reports whether this part declares relType and declares that it
// may run either way between one pair — see RelationType.BothWays.
//
// An undeclared type is false, which is not the same answer as a declared
// one-way type gives: it means the question does not apply, and a caller that
// needs "was this type claimed to be one-way" must ask RunsOneWay rather than
// negate this.
func (v Vocabulary) RunsBothWays(relType string) bool {
	r, ok := v.relation(relType)
	return ok && r.BothWays
}

// RunsOneWay reports whether this part declares relType and leaves it running
// in one direction only.
//
// It is the question verify's direction check has to ask before it reports two
// records running opposite ways as a contradiction, because that report is an
// assertion that the type is asymmetric, and only an ontology can make one. An
// undeclared type is false for the same reason an absent ontology breaks no
// rules: nobody claimed it, so there is nothing to have been broken, and
// holding a job on it would ask a person a question the vocabulary gave them no
// way to answer.
//
// The undeclared type is not thereby ignored — where a vocabulary is in force
// it is already an alchemy.ViolationUnknownRelationType, which names it,
// attributes it, and leaves the rest of the graph usable (§7.3). That is the
// finding it was always owed; a conflict was one it was not.
func (v Vocabulary) RunsOneWay(relType string) bool {
	r, ok := v.relation(relType)
	return ok && !r.BothWays
}

// HoldsAtMostOneIn and HoldsAtMostOneOut report the cardinality this
// vocabulary declares for a relation type: whether a node may be on the `to`
// end, or the `from` end, of more than one edge of it.
//
// They are here rather than left to the caller to read off RelationType for
// RunsOneWay's reason. The matching is the part that drifts — a type named in
// one spelling and declared in another has to resolve the same way in every
// caller — and pkg/verify's first version of this read the two bools itself
// after asking CanonicalRelation, which is the loop this package exists to
// stop the second caller from writing again.
//
// An undeclared type constrains nothing, which is the same answer RunsOneWay
// gives it and the right one: a type the ontology does not know is already a
// violation, and making it also a cardinality conflict would report one fault
// twice and ask a person about the second.
func (v Vocabulary) HoldsAtMostOneIn(relType string) bool {
	r, ok := v.relation(relType)
	return ok && r.AtMostOneIn
}

func (v Vocabulary) HoldsAtMostOneOut(relType string) bool {
	r, ok := v.relation(relType)
	return ok && r.AtMostOneOut
}

func (v Vocabulary) relation(t string) (RelationType, bool) {
	for _, r := range v.Relations {
		if fold(r.Name) == fold(t) {
			return r, true
		}
	}
	return RelationType{}, false
}

// AllowsRelation reports whether this part allows relType between fromType and
// toType, and says why not when it does not.
//
// The reason is not a debugging string: it becomes the Detail of an
// alchemy.Violation, which §5c puts at the top of the review queue, so it is
// written for the person who has to act on it. The three failures are three
// different jobs — widen the ontology, fix the extraction, or fix an entity
// type that is already wrong somewhere else — and a single "not allowed" would
// send all three to the same wrong place.
func (v Vocabulary) AllowsRelation(relType, fromType, toType string) (bool, string) {
	r, ok := v.relation(relType)
	if !ok {
		return false, fmt.Sprintf("relation type %q is not declared by this vocabulary; it declares %s",
			relType, joinQuoted(v.relationNames()))
	}
	// An endpoint that is not an entity type at all is reported before the
	// direction, because it is a different fault with a different fix: the
	// entity carrying that type is itself a violation, and saying the relation
	// "runs the wrong way" would point at the edge instead of at its end.
	for _, end := range []struct{ field, typ string }{{"from", fromType}, {"to", toType}} {
		if !v.AllowsEntity(end.typ) {
			return false, fmt.Sprintf("%q is not a declared entity type, so it cannot be the %s end of %q",
				end.typ, end.field, r.Name)
		}
	}
	if v.matchesEnd(r.From, fromType) && v.matchesEnd(r.To, toType) {
		return true, ""
	}
	// A both-ways relation is allowed with its ends swapped, because that is
	// what the declaration says. Refusing it here would let the ontology
	// contradict the checker that read it one field over: the direction
	// conflict would stop firing and every reverse edge of a mutual pair would
	// come back as a violation instead — the same noise under a different
	// heading, and this time one that says a rule was broken when the rule
	// itself permits it.
	if r.BothWays && v.matchesEnd(r.From, toType) && v.matchesEnd(r.To, fromType) {
		return true, ""
	}
	return false, fmt.Sprintf("relation type %q is declared, but not from %q to %q; it runs %s -> %s%s",
		r.Name, fromType, toType, endList(r.From), endList(r.To), eitherWay(r.BothWays))
}

// eitherWay tells the person acting on a refusal that the ends may be swapped,
// so they do not read "it runs file -> class" as the reason and reverse an edge
// that was never the problem.
func eitherWay(bothWays bool) string {
	if bothWays {
		return " (either direction)"
	}
	return ""
}

// matchesEnd reports whether typ may sit on this end, matching declared types
// directly or via subtype inheritance (IsSubtypeOf).
//
// An empty end list means "any entity type this part declares", which is why
// the caller checks AllowsEntity first: open is bounded by the part's entity
// vocabulary, never unbounded. Declaring ends is optional per relation because
// a relation that genuinely runs between anything — MENTIONS, RELATES_TO — can
// only be enumerated by copying the entity list, and that copy rots silently
// in the direction that turns valid edges into violations.
func (v Vocabulary) matchesEnd(declared []string, typ string) bool {
	if len(declared) == 0 {
		return true
	}
	for _, d := range declared {
		if v.IsSubtypeOf(typ, d) {
			return true
		}
	}
	return false
}

// endList renders one end for a person, naming openness rather than printing
// an empty list: "none" would read as "nothing may sit here".
func endList(declared []string) string {
	if len(declared) == 0 {
		return "any declared entity type"
	}
	return strings.Join(declared, "|")
}

func (v Vocabulary) relationNames() []string {
	names := make([]string, len(v.Relations))
	for i, r := range v.Relations {
		names[i] = r.Name
	}
	return names
}
