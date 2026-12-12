package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/model"
	"github.com/liliang-cn/alchemy/pkg/ontology"
	"github.com/liliang-cn/alchemy/pkg/pipeline"
)

// runLocal executes the alchemy pipeline directly on local files without
// starting a network server or requiring a bearer token.
func runLocal(args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("alchemy run", flag.ContinueOnError)
	fs.SetOutput(stderr)

	kindFlag := fs.String("kind", "", "source kind override: ddl, document, tabular, graph (empty: infer from extension)")
	partFlag := fs.String("part", "", "ontology part: prose, schema, tabular, code (empty: infer)")
	ontoPath := fs.String("ontology", "", "path to ontology JSON file")
	llmEndpoint := fs.String("llm-endpoint", getenv("OPENAI_BASE_URL"), "OpenAI-compatible LLM endpoint URL")
	llmModel := fs.String("llm-model", getenv("OPENAI_MODEL"), "LLM model name")
	llmKeyFile := fs.String("llm-key-file", "", "file containing the LLM API key")
	embEndpoint := fs.String("embed-endpoint", "", "optional OpenAI-compatible embedding endpoint URL")
	embModel := fs.String("embed-model", "", "optional embedding model name")
	embKeyFile := fs.String("embed-key-file", "", "file containing the embedding API key")
	outPath := fs.String("out", "", "write result JSON to this file instead of stdout")

	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("alchemy run: pass one or more input file paths")
	}

	var sources []pipeline.Source
	inferredPart := ontology.Part("")
	for _, p := range fs.Args() {
		path := p
		k, err := resolveKind(*kindFlag, path)
		if err != nil {
			return err
		}
		if inferredPart == "" {
			inferredPart = defaultPartForKind(k)
		}
		sources = append(sources, pipeline.Source{
			Name: filepath.Base(path),
			Kind: k,
			Open: func() (io.ReadCloser, error) { return os.Open(path) },
		})
	}

	var onto *ontology.Ontology
	if *ontoPath != "" {
		f, err := os.Open(*ontoPath)
		if err != nil {
			return fmt.Errorf("alchemy run: open ontology: %w", err)
		}
		onto, err = ontology.Load(f)
		f.Close()
		if err != nil {
			return fmt.Errorf("alchemy run: %w", err)
		}
	}

	part := ontology.Part(strings.TrimSpace(*partFlag))
	if part == "" {
		part = inferredPart
	}

	var models alchemy.Models
	if *llmEndpoint != "" || *llmModel != "" {
		key, err := optionalKey(*llmKeyFile, getenv("OPENAI_API_KEY"))
		if err != nil {
			return err
		}
		llm, err := model.NewLLM(model.Endpoint{
			Name:    *llmModel,
			BaseURL: *llmEndpoint,
			APIKey:  key,
			Options: map[string]string{"temperature": "0", "timeout": "300s"},
		})
		if err != nil {
			return fmt.Errorf("alchemy run: llm: %w", err)
		}
		models.LLM = llm
	}
	if *embEndpoint != "" || *embModel != "" {
		key, err := optionalKey(*embKeyFile, getenv("OPENAI_API_KEY"))
		if err != nil {
			return err
		}
		emb, err := model.NewEmbedder(model.Endpoint{
			Name:    *embModel,
			BaseURL: *embEndpoint,
			APIKey:  key,
		})
		if err != nil {
			return fmt.Errorf("alchemy run: embedder: %w", err)
		}
		models.Embedder = emb
	}

	res, err := pipeline.Run(context.Background(), pipeline.Request{
		Sources:  sources,
		Ontology: onto,
		Part:     part,
		Models:   models,
	}, nil)
	held := false
	if err != nil {
		var he *pipeline.HeldError
		if errors.As(err, &he) {
			held = true
			res = he.Pending
		} else {
			return fmt.Errorf("alchemy run: %w", err)
		}
	}

	raw, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if *outPath != "" {
		if err := os.WriteFile(*outPath, raw, 0o644); err != nil {
			return fmt.Errorf("alchemy run: write %s: %w", *outPath, err)
		}
	} else if _, err := stdout.Write(raw); err != nil {
		return err
	}

	fmt.Fprintf(stderr, "alchemy run: %d entities, %d relations (%d deterministic, %d inferred), %d violations, %d conflicts, %d proposals",
		res.Counts.Entities, res.Counts.Relations, res.Counts.Deterministic, res.Counts.Inferred,
		res.Counts.Violations, res.Counts.Conflicts, len(res.Proposals))
	if held {
		fmt.Fprint(stderr, " [HELD FOR REVIEW]")
	}
	fmt.Fprintln(stderr)
	return nil
}

// runDiff compares two alchemy.Result JSON files and prints added, removed and
// changed entities and relations.
func runDiff(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("alchemy diff", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "emit diff as JSON")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 2 {
		return errors.New("alchemy diff: usage: alchemy diff [-json] <old.json> <new.json>")
	}

	oldRes, err := loadResultFile(fs.Arg(0))
	if err != nil {
		return err
	}
	newRes, err := loadResultFile(fs.Arg(1))
	if err != nil {
		return err
	}

	diff := computeDiff(oldRes, newRes)
	if *asJSON {
		b, err := json.MarshalIndent(diff, "", "  ")
		if err != nil {
			return err
		}
		_, err = stdout.Write(append(b, '\n'))
		return err
	}

	fmt.Fprintf(stdout, "Entities:  +%d added, -%d removed, ~%d changed\n",
		len(diff.AddedEntities), len(diff.RemovedEntities), len(diff.ChangedEntities))
	fmt.Fprintf(stdout, "Relations: +%d added, -%d removed\n",
		len(diff.AddedRelations), len(diff.RemovedRelations))
	for _, e := range diff.AddedEntities {
		fmt.Fprintf(stdout, "  + entity %s (%s) %q\n", e.ID, e.Type, e.Name)
	}
	for _, e := range diff.RemovedEntities {
		fmt.Fprintf(stdout, "  - entity %s (%s) %q\n", e.ID, e.Type, e.Name)
	}
	for _, c := range diff.ChangedEntities {
		fmt.Fprintf(stdout, "  ~ entity %s (%s): %s\n", c.ID, c.Type, strings.Join(c.Fields, ", "))
	}
	for _, r := range diff.AddedRelations {
		fmt.Fprintf(stdout, "  + relation %s -[%s]-> %s\n", r.From, r.Type, r.To)
	}
	for _, r := range diff.RemovedRelations {
		fmt.Fprintf(stdout, "  - relation %s -[%s]-> %s\n", r.From, r.Type, r.To)
	}
	return nil
}

type entityChange struct {
	ID     string   `json:"id"`
	Type   string   `json:"type"`
	Name   string   `json:"name"`
	Fields []string `json:"fields"`
}

type resultDiff struct {
	AddedEntities    []alchemy.Entity   `json:"added_entities"`
	RemovedEntities  []alchemy.Entity   `json:"removed_entities"`
	ChangedEntities  []entityChange     `json:"changed_entities"`
	AddedRelations   []alchemy.Relation `json:"added_relations"`
	RemovedRelations []alchemy.Relation `json:"removed_relations"`
}

func computeDiff(oldRes, newRes alchemy.Result) resultDiff {
	oldEnt := make(map[string]alchemy.Entity, len(oldRes.Entities))
	for _, e := range oldRes.Entities {
		oldEnt[e.ID] = e
	}
	newEnt := make(map[string]alchemy.Entity, len(newRes.Entities))
	for _, e := range newRes.Entities {
		newEnt[e.ID] = e
	}

	var d resultDiff
	for id, ne := range newEnt {
		oe, ok := oldEnt[id]
		if !ok {
			d.AddedEntities = append(d.AddedEntities, ne)
			continue
		}
		var changed []string
		if oe.Type != ne.Type {
			changed = append(changed, fmt.Sprintf("type %q -> %q", oe.Type, ne.Type))
		}
		if oe.Name != ne.Name {
			changed = append(changed, fmt.Sprintf("name %q -> %q", oe.Name, ne.Name))
		}
		if !reflect.DeepEqual(oe.Attributes, ne.Attributes) {
			changed = append(changed, "attributes")
		}
		if len(changed) > 0 {
			d.ChangedEntities = append(d.ChangedEntities, entityChange{ID: id, Type: ne.Type, Name: ne.Name, Fields: changed})
		}
	}
	for id, oe := range oldEnt {
		if _, ok := newEnt[id]; !ok {
			d.RemovedEntities = append(d.RemovedEntities, oe)
		}
	}

	relKey := func(r alchemy.Relation) string { return r.From + "\x00" + r.Type + "\x00" + r.To + "\x00" + r.Key }
	oldRel := make(map[string]alchemy.Relation, len(oldRes.Relations))
	for _, r := range oldRes.Relations {
		oldRel[relKey(r)] = r
	}
	newRel := make(map[string]alchemy.Relation, len(newRes.Relations))
	for _, r := range newRes.Relations {
		newRel[relKey(r)] = r
	}
	for k, nr := range newRel {
		if _, ok := oldRel[k]; !ok {
			d.AddedRelations = append(d.AddedRelations, nr)
		}
	}
	for k, or := range oldRel {
		if _, ok := newRel[k]; !ok {
			d.RemovedRelations = append(d.RemovedRelations, or)
		}
	}

	sort.Slice(d.AddedEntities, func(i, j int) bool { return d.AddedEntities[i].ID < d.AddedEntities[j].ID })
	sort.Slice(d.RemovedEntities, func(i, j int) bool { return d.RemovedEntities[i].ID < d.RemovedEntities[j].ID })
	sort.Slice(d.ChangedEntities, func(i, j int) bool { return d.ChangedEntities[i].ID < d.ChangedEntities[j].ID })
	sort.Slice(d.AddedRelations, func(i, j int) bool { return relKey(d.AddedRelations[i]) < relKey(d.AddedRelations[j]) })
	sort.Slice(d.RemovedRelations, func(i, j int) bool { return relKey(d.RemovedRelations[i]) < relKey(d.RemovedRelations[j]) })
	return d
}

func loadResultFile(path string) (alchemy.Result, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return alchemy.Result{}, fmt.Errorf("reading %s: %w", path, err)
	}
	res, err := decodeResultJSON(b)
	if err != nil {
		return alchemy.Result{}, fmt.Errorf("parsing %s: %w", path, err)
	}
	return res, nil
}

func resolveKind(flagVal, path string) (alchemy.SourceKind, error) {
	switch strings.ToLower(strings.TrimSpace(flagVal)) {
	case "ddl", "sql":
		return alchemy.SourceDDL, nil
	case "document", "doc", "prose":
		return alchemy.SourceDocument, nil
	case "tabular", "table", "csv", "xlsx":
		return alchemy.SourceTabular, nil
	case "graph":
		return alchemy.SourceGraph, nil
	case "":
		switch strings.ToLower(filepath.Ext(path)) {
		case ".sql":
			return alchemy.SourceDDL, nil
		case ".csv", ".tsv", ".xlsx":
			return alchemy.SourceTabular, nil
		case ".json":
			return alchemy.SourceGraph, nil
		default:
			return alchemy.SourceDocument, nil
		}
	default:
		return "", fmt.Errorf("alchemy run: unknown -kind %q (want ddl, document, tabular, or graph)", flagVal)
	}
}

func defaultPartForKind(k alchemy.SourceKind) ontology.Part {
	switch k {
	case alchemy.SourceDDL:
		return ontology.PartSchema
	case alchemy.SourceTabular:
		return ontology.PartTabular
	case alchemy.SourceDocument:
		return ontology.PartProse
	default:
		return ""
	}
}

func optionalKey(filePath, envVal string) (string, error) {
	if filePath != "" {
		b, err := os.ReadFile(filePath)
		if err != nil {
			return "", fmt.Errorf("alchemy run: reading key file: %w", err)
		}
		return strings.TrimSpace(string(b)), nil
	}
	return strings.TrimSpace(envVal), nil
}

// parseInterspersed parses flags anywhere in args (before or after positional
// file paths), matching standard CLI expectations like `alchemy run a.sql -out out.json`.
func parseInterspersed(fs *flag.FlagSet, args []string) error {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			pos = append(pos, a)
			continue
		}
		flags = append(flags, a)
		if strings.Contains(a, "=") {
			continue
		}
		name := strings.TrimLeft(a, "-")
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			continue
		}
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return fs.Parse(append(flags, pos...))
}
