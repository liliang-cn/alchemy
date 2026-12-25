// The four writes, in the order Load runs them. They are in their own file
// because they are the only part of this package that talks to CortexDB: what
// is handed over, and in whose vocabulary, is the whole design, and it should
// be readable in one sitting without the bookkeeping around it.
package cortexdb

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/cortexdb/v2/pkg/core"
	cdb "github.com/liliang-cn/cortexdb/v2/pkg/cortexdb"
)

// writeDocuments creates one CortexDB document record per source file.
//
// It has to exist before any chunk does — an embedding's doc id is a foreign
// key — and it is also the right shape: alchemy's Provenance.Source is a file,
// CortexDB's document is a file, and once the record exists CortexDB's own
// purge-by-document and source_document_ids bookkeeping work on an alchemy
// import exactly as they do on one of its own.
//
// The record's Content is left empty on purpose. CortexDB stores a document's
// whole text there because its own ingest splits that text; alchemy split it
// already, and the chunks that survived review are the record. Writing a
// reconstructed "full text" would be inventing a document that never existed —
// the chunks may have gaps, because a page nobody could read is in Unread.
func (l *Loader) writeDocuments(ctx context.Context, p *plan, rep *Report) error {
	store := l.cortex.Vector()
	for _, src := range p.sources {
		id := documentID(l.opts.RunID, src)
		if doc, err := store.GetDocument(ctx, id); err == nil && doc != nil {
			continue
		}
		rep.Batches++
		if err := store.CreateDocument(ctx, &core.Document{
			ID: id, Title: src, SourceURL: src, Author: author, Version: 1,
		}); err != nil {
			return fmt.Errorf("cortexdb: create document %s: %w", id, err)
		}
	}
	return nil
}

// writeChunks puts alchemy's chunks, with alchemy's vectors, into a collection
// of alchemy's dimension, and returns the chunk indexes that made it.
//
// The rows are core.Embeddings and there are no chunk graph nodes: CortexDB
// creates those itself, as stubs, for exactly this caller — "an external
// pipeline with its own chunker" whose chunk text "lives in the caller's
// embedding store, under the same id". Writing them here would be a second
// answer to a question CortexDB has already answered.
//
// It takes the range of p.chunks it has not yet written rather than the whole
// slice, because pkg/sink hands this store chunks a batch at a time and a
// writer that walked everything filed so far would rewrite the corpus once per
// batch.
func (l *Loader) writeChunks(ctx context.Context, p *plan, from int, rep *Report) (map[int]bool, error) {
	written := map[int]bool{}
	if from >= len(p.chunks) {
		return written, nil
	}
	store := l.cortex.Vector()
	if p.dim > 0 {
		if _, err := store.GetCollection(ctx, l.opts.Collection); err != nil {
			if _, err := store.CreateCollection(ctx, l.opts.Collection, p.dim); err != nil {
				return nil, fmt.Errorf("cortexdb: create collection %s: %w", l.opts.Collection, err)
			}
		}
	}

	batch := make([]*core.Embedding, 0, l.opts.BatchSize)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		rep.Batches++
		if err := store.UpsertBatch(ctx, batch); err != nil {
			return fmt.Errorf("cortexdb: write chunks: %w", err)
		}
		rep.Chunks += len(batch)
		batch = batch[:0]
		return nil
	}
	for _, i := range p.chunks[from:] {
		c := p.res.Chunks[i]
		vi, ok := p.vectorFor[c.Index]
		if !ok {
			// No embedding, so no vector row — and the text still has to land
			// somewhere, because recall.Cite is the whole reason the text is
			// carried at all.
			//
			// Neither of CortexDB's two obvious homes will take it: Upsert
			// refuses an embedding with no vector ("invalid embedding: missing
			// vector") and UpsertNode refuses a node with none ("invalid node:
			// missing vector"), both measured against a live store. Inventing
			// a zero vector would put a point at the origin into somebody's
			// similarity search, which is worse than losing the text.
			//
			// A document takes it. It is already how this connector files a
			// source, it holds arbitrary Content, and nothing indexes it as a
			// vector — so the text is retrievable and the embedding store is
			// untouched. citeDocument reads it back.
			if err := l.writeChunkText(ctx, c); err != nil {
				return nil, err
			}
			rep.ChunksWithoutVectors++
			// NOT added to `written`, which is what decides whether a record
			// gets a chunk id. CortexDB's own fact_provenance resolves a chunk
			// id against the embedding store and reports one it cannot find as
			// Missing — "a citation pointing at deleted text is exactly the
			// thing worth surfacing" — so handing it an id that lives in a
			// document would turn its one honest alarm into a false one. Its
			// answer stays "a document and no chunks", which is true in
			// CortexDB's own terms; recall.Cite is the caller that knows about
			// the fallback.
			continue
		}
		meta := map[string]string{
			// CortexDB's own chunk metadata keys, so its readers behave as they
			// do for chunks it ingested itself.
			"graph_kind": "chunk", "document_id": documentID(l.opts.RunID, c.Source),
			"chunk_index": strconv.Itoa(c.Index),
		}
		pre := l.opts.ReservedPrefix
		meta[pre+keyRun] = l.opts.RunID
		meta[pre+keySource] = c.Source
		meta[pre+keyChunking] = c.Strategy
		meta[pre+keyModel] = p.res.Vectors[vi].Model
		meta[pre+"start"] = strconv.Itoa(c.Start)
		meta[pre+"end"] = strconv.Itoa(c.End)
		if c.Heading != "" {
			meta[pre+"heading"] = c.Heading
		}
		if c.Locator != "" {
			meta[pre+keyLocator] = c.Locator
		}
		batch = append(batch, &core.Embedding{
			ID: chunkNodeID(l.opts.RunID, c.Index), Collection: l.opts.Collection,
			Vector: p.res.Vectors[vi].Values, Content: c.Text,
			DocID: documentID(l.opts.RunID, c.Source), Metadata: meta,
		})
		written[c.Index] = true
		if len(batch) >= l.opts.BatchSize {
			if err := flush(); err != nil {
				return nil, err
			}
		}
	}
	return written, flush()
}

// writeEntities hands the nodes to CortexDB's own upsert, one request per
// document, because DocumentID is per-request and it is what CortexDB unions
// into an entity's source_document_ids.
func (l *Loader) writeEntities(ctx context.Context, p *plan, chunks map[int]bool, rep *Report) error {
	tools := l.cortex.GraphRAGTools()
	byDoc := map[string][]cdb.ToolEntityInput{}
	order := []string{}
	planned := map[string]bool{}
	for _, i := range p.entities {
		e := p.res.Entities[i]
		meta := provenanceMeta(e.Provenance, l.opts.ReservedPrefix)
		// The contract requires _at. provenanceMeta wrote it only when the
		// producer had one (ProducerHuman); everything else gets the moment
		// this load put it on the shelf — see plan.at for why alchemy itself
		// stamps no clock on an extraction.
		if meta[l.opts.ReservedPrefix+keyAt] == "" {
			meta[l.opts.ReservedPrefix+keyAt] = p.at
		}
		meta[l.opts.ReservedPrefix+keyRun] = l.opts.RunID
		meta[l.opts.ReservedPrefix+keyEntityID] = e.ID
		// The type alchemy's ontology declared, kept verbatim beside the
		// node_type CortexDB may canonicalise to its own spelling. Two names
		// for one thing is a question a reader must be able to ask.
		meta[l.opts.ReservedPrefix+keyDeclaredType] = e.Type
		// CortexDB keeps its own aliases under properties and resolves names
		// through them (v2.77.0). These are alchemy's, under the reserved
		// prefix, and they are kept separate on purpose: one is what this
		// import said, the other is what that brain has concluded, and a
		// reader chasing "who says so" must be able to tell them apart.
		// A JSON array in a string, the way attributeMeta encodes any value
		// this store's metadata cannot hold natively. A comma-joined list
		// would be shorter and would lose a name with a comma in it, which is
		// the sort of loss that shows up years later in one row.
		if len(e.Aliases) > 0 {
			b, err := json.Marshal(e.Aliases)
			if err != nil {
				return fmt.Errorf("entity %s: aliases: %w", e.ID, err)
			}
			meta[l.opts.ReservedPrefix+keyAliases] = string(b)
		}
		if err := entityAttributeMeta(e.Attributes, l.opts.ReservedPrefix, meta); err != nil {
			return fmt.Errorf("entity %s: %w", e.ID, err)
		}
		// The knowledge contract's answer to "how is this true", written last so
		// that it is read beside the provenance it is computed from rather than
		// instead of it. §5b's keys say who made this record; this one says what
		// kind of thing establishes it, in the vocabulary the other producers
		// writing into this store also use.
		ref := refOfEntity(e)
		grade, state, why := contractGrade(e.Provenance, p.refusal(ref))
		contractMeta(grade, state, why, l.opts.ReservedPrefix, meta)
		id := entityNodeID(l.opts.RunID, e.ID)
		// And the records this one cannot both-be-true with, if any. It is
		// almost always none for a node: alchemy's entity conflicts are two
		// claims about one id, and one id is one node here. See contract.go.
		if err := contradictsMeta(p.contradicts(ref, id), l.opts.ReservedPrefix, meta); err != nil {
			return fmt.Errorf("entity %s: %w", e.ID, err)
		}
		in := cdb.ToolEntityInput{
			ID: id, Name: e.Name, Type: e.Type, Metadata: meta,
		}
		if e.Provenance.Chunk >= 0 && chunks[e.Provenance.Chunk] {
			in.ChunkIDs = []string{chunkNodeID(l.opts.RunID, e.Provenance.Chunk)}
		}
		planned[in.ID] = true
		doc := documentID(l.opts.RunID, e.Provenance.Source)
		if _, seen := byDoc[doc]; !seen {
			order = append(order, doc)
		}
		byDoc[doc] = append(byDoc[doc], in)
	}

	for _, doc := range order {
		for _, chunk := range batches(len(byDoc[doc]), l.opts.BatchSize) {
			rep.Batches++
			resp, err := tools.UpsertEntities(ctx, cdb.ToolUpsertEntitiesRequest{
				DocumentID: doc, Entities: byDoc[doc][chunk[0]:chunk[1]],
			})
			if err != nil {
				return fmt.Errorf("cortexdb: write entities of %s: %w", doc, err)
			}
			// CortexDB decides where a node goes, and with an active schema it
			// can decide differently: an entity of a declared type whose
			// primary key is name-shaped is re-keyed to entity:<type>:<name>,
			// which drops this run's namespace and fuses two imports. It
			// happens under `vocabulary` enforcement as well as `strict`, so
			// the guard is on the ids CortexDB actually used rather than on the
			// mode — asked rather than assumed, because the rule is CortexDB's
			// to give and a copy of it would go stale in silence.
			for _, id := range resp.EntityNodeIDs {
				if !planned[id] {
					return fmt.Errorf("%w: asked for a node under run %q and it was written as %q; "+
						"load into a store whose active ontology does not key these types by name",
						ErrRekeyed, l.opts.RunID, id)
				}
			}
			rep.Entities += len(resp.EntityNodeIDs)
			rep.MentionEdges += resp.MentionEdgeCount
		}
	}
	return nil
}

// writeRelations hands the edges over one group at a time — a group being what
// CortexDB's identity rule makes one edge (plan.go). Grouping before the write
// is what stops CortexDB's own merge from firing: it overlays scalar
// properties, so the second member of a group would silently overwrite the
// first's provenance.
func (l *Loader) writeRelations(ctx context.Context, p *plan, chunks map[int]bool, rep *Report) error {
	tools := l.cortex.GraphRAGTools()
	byDoc := map[string][]cdb.ToolRelationInput{}
	order := []string{}
	// The ids this load told a reader to go and look for, and the ids the store
	// says it actually used. They are compared after the last batch; see
	// edgeRecordID for why a copy of another package's identity is allowed to
	// exist here only under a check.
	claimed := map[string]bool{}
	used := map[string]bool{}
	for _, g := range p.groups {
		in := cdb.ToolRelationInput{From: g.from, To: g.to, Type: g.typ, Metadata: map[string]string{}}
		pre := l.opts.ReservedPrefix
		provs := make([]alchemy.Provenance, 0, len(g.members))
		seenChunk := map[string]bool{}
		var grade, state, why string
		// The edge this group becomes, named the way CortexDB names it, so that
		// a `_contradicts` on the other side can point at it and this one can
		// leave itself out of its own.
		self := edgeRecordID(g)
		disagrees := map[string]bool{}
		var validFrom, validTo string
		for _, m := range g.members {
			r := p.res.Relations[m]
			if validFrom == "" && r.ValidFrom != "" {
				validFrom = r.ValidFrom
			}
			if validTo == "" && r.ValidTo != "" {
				validTo = r.ValidTo
			}
			provs = append(provs, r.Provenance)
			// Every member's disagreements, because CortexDB's identity makes
			// the group one record and a reader of that record is owed what
			// any of the claims in it contradicts. A set, because two members
			// disagreeing with the same edge is one disagreement to a reader
			// of the one row they became.
			for _, id := range p.contradicts(refOfRelation(r), self) {
				disagrees[id] = true
			}
			// The contract's grade for the edge CortexDB will make of these,
			// folded member by member beside `inferred` below and by the same
			// rule: the group is only as established as its least established
			// claim. contract.go argues why, and why the several claims stay
			// recoverable from the `_provenance` array either way.
			grade, state, why = weakest(grade, state, why, r.Provenance, p.refusal(refOfRelation(r)))
			// CortexDB's own three fields, filled from alchemy's. `inferred` is
			// true if any member was inferred: a merged edge that one
			// deterministic source also stated is still an edge a model
			// proposed, and marking it deterministic would launder it.
			if !r.Provenance.Producer.Deterministic() {
				in.Inferred = true
			}
			if r.Provenance.Chunk >= 0 && chunks[r.Provenance.Chunk] {
				id := chunkNodeID(l.opts.RunID, r.Provenance.Chunk)
				if !seenChunk[id] {
					seenChunk[id] = true
					in.ChunkIDs = append(in.ChunkIDs, id)
				}
			}
		}
		blob, err := json.Marshal(provs)
		if err != nil {
			return fmt.Errorf("cortexdb: render relation provenance: %w", err)
		}
		in.Provenance = renderProvenance(provs[0])
		in.Metadata[pre+keyRun] = l.opts.RunID
		in.Metadata[pre+keyAssertions] = strconv.Itoa(len(g.members))
		// The whole of every member's provenance, always, so that a fused group
		// loses nothing even though only one of them can fill the flat fields.
		in.Metadata[pre+keyProvenance] = string(blob)
		contractMeta(grade, state, why, pre, in.Metadata)
		if len(disagrees) > 0 {
			ids := make([]string, 0, len(disagrees))
			for id := range disagrees {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			if err := contradictsMeta(ids, pre, in.Metadata); err != nil {
				return fmt.Errorf("relation %s-[%s]->%s: %w", g.from, g.typ, g.to, err)
			}
			// This edge is now named by the other side's array and names the
			// other side in its own, so both ids have to be ids the store
			// really used.
			claimed[self] = true
			for _, id := range ids {
				claimed[id] = true
			}
		}
		// Shelf moment first; a single member's own At (ProducerHuman) is copied
		// in below and overrides it. A fused edge has several members and no one
		// time, so it keeps the shelf moment.
		in.Metadata[pre+keyAt] = p.at
		if len(g.keys) > 0 {
			in.Metadata[pre+keyEdgeKey] = joinKeys(g.keys)
		}
		if validFrom != "" {
			in.Metadata[pre+keyValidFrom] = validFrom
		}
		if validTo != "" {
			in.Metadata[pre+keyValidTo] = validTo
		}
		if vf, vt := validCortexEventInterval(validFrom, validTo); vf != "" || vt != "" {
			in.ValidFrom, in.ValidTo = vf, vt
		}
		if len(g.members) == 1 {
			r := p.res.Relations[g.members[0]]
			for k, v := range provenanceMeta(r.Provenance, pre) {
				in.Metadata[k] = v
			}
			if err := attributeMeta(r.Attributes, pre, in.Metadata); err != nil {
				return fmt.Errorf("relation %s-[%s]->%s: %w", r.From, r.Type, r.To, err)
			}
		} else {
			attrs := make([]map[string]any, 0, len(g.members))
			for _, m := range g.members {
				attrs = append(attrs, p.res.Relations[m].Attributes)
			}
			blob, err := json.Marshal(attrs)
			if err != nil {
				return fmt.Errorf("cortexdb: render relation attributes: %w", err)
			}
			in.Metadata[pre+"attributes"] = string(blob)
		}
		if _, seen := byDoc[g.doc]; !seen {
			order = append(order, g.doc)
		}
		byDoc[g.doc] = append(byDoc[g.doc], in)
	}

	for _, doc := range order {
		for _, chunk := range batches(len(byDoc[doc]), l.opts.BatchSize) {
			rep.Batches++
			resp, err := tools.UpsertRelations(ctx, cdb.ToolUpsertRelationsRequest{
				DocumentID: doc, Relations: byDoc[doc][chunk[0]:chunk[1]],
			})
			if err != nil {
				return fmt.Errorf("cortexdb: write relations of %s: %w", doc, err)
			}
			if len(resp.Rejected) > 0 {
				return fmt.Errorf("cortexdb: the store refused %d edge(s) of %s: %v",
					len(resp.Rejected), doc, resp.Rejected)
			}
			for _, id := range resp.EdgeIDs {
				used[id] = true
			}
			rep.Relations += resp.Written
		}
	}

	// The one place this connector names a record by a rule that is CortexDB's
	// rather than its own, asked rather than assumed — the same guard
	// writeEntities puts on the ids it asked for, for the same reason: the rule
	// is the store's to give and a copy of it would go stale in silence. Here
	// the silence would be worse than a wrong grade, because a `_contradicts`
	// pointing at an id nothing has is a reader following a link to nowhere and
	// concluding the disagreement was withdrawn.
	//
	// Checked only for the ids actually written into a `_contradicts`. A store
	// that renames its edges breaks this feature and nothing else, and failing
	// every load that never used the key would be this connector refusing work
	// over a promise it had not made.
	for id := range claimed {
		if !used[id] {
			return fmt.Errorf("%w: wrote _contradicts naming %q and the store reports no such edge; "+
				"CortexDB's edge identity is no longer (from, to, type, document) rendered as this "+
				"connector renders it, so the join would resolve to nothing", ErrEdgeUnknown, id)
		}
	}
	return nil
}

// batches yields [start, end) pairs. It exists so that §8.4's "a large result
// does not fit in one write" is one loop written once.
func batches(n, size int) [][2]int {
	out := make([][2]int, 0, n/size+1)
	for start := 0; start < n; start += size {
		end := min(start+size, n)
		out = append(out, [2]int{start, end})
	}
	return out
}

func joinKeys(keys []string) string {
	out := keys[0]
	for _, k := range keys[1:] {
		out += "," + k
	}
	return out
}

// writeChunkText files one chunk's text as a document, for the chunks that
// have no embedding to carry it.
//
// The id is the chunk's own, so Cite can ask for it by name rather than
// searching, and the metadata carries what recall.Citation needs — the source
// and the offsets — because a citation without them is a quotation rather than
// evidence.
//
// Idempotent the way every other write here is: a load run twice must converge.
// CreateDocument on an id that exists is an error rather than an update, so an
// existing document is left alone — its content is derived from the same result
// under the same digest, which Begin has already checked.
func (l *Loader) writeChunkText(ctx context.Context, c alchemy.Chunk) error {
	store := l.cortex.Vector()
	id := chunkNodeID(l.opts.RunID, c.Index)
	if doc, err := store.GetDocument(ctx, id); err == nil && doc != nil {
		return nil
	}
	pre := l.opts.ReservedPrefix
	meta := map[string]any{
		"graph_kind": "chunk",
		pre + keyRun: l.opts.RunID, pre + keySource: c.Source,
		pre + "start": c.Start, pre + "end": c.End, pre + "index": c.Index,
	}
	if c.Strategy != "" {
		meta[pre+keyChunking] = c.Strategy
	}
	if c.Heading != "" {
		meta[pre+"heading"] = c.Heading
	}
	if c.Locator != "" {
		meta[pre+keyLocator] = c.Locator
	}
	if err := store.CreateDocument(ctx, &core.Document{
		ID: id, Title: c.Source, SourceURL: c.Source, Content: c.Text,
		Author: author, Version: 1, Metadata: meta,
	}); err != nil {
		return fmt.Errorf("cortexdb: write the text of chunk %d: %w", c.Index, err)
	}
	return nil
}

// validCortexEventInterval returns validFrom/validTo when they satisfy
// CortexDB's event-time parser (RFC 3339, YYYY-MM-DD, YYYY-MM, or YYYY, with
// validTo strictly after validFrom when both are present). Values outside that
// grammar are still preserved verbatim under the reserved prefix metadata.
func validCortexEventInterval(validFrom, validTo string) (string, string) {
	vf := strings.TrimSpace(validFrom)
	vt := strings.TrimSpace(validTo)
	var from, to time.Time
	var ok bool
	if vf != "" {
		from, ok = parseCortexEventBound(vf)
		if !ok {
			vf = ""
		}
	}
	if vt != "" {
		to, ok = parseCortexEventBound(vt)
		if !ok {
			vt = ""
		}
	}
	if vf != "" && vt != "" && !to.After(from) {
		return "", ""
	}
	return vf, vt
}

func parseCortexEventBound(v string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
		return t.UTC(), true
	}
	if t, err := time.Parse("2006-01-02", v); err == nil {
		return t, true
	}
	if t, err := time.Parse("2006-01", v); err == nil {
		return t, true
	}
	if len(v) == 4 {
		if y, err := strconv.Atoi(v); err == nil && y > 0 {
			return time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC), true
		}
	}
	return time.Time{}, false
}
