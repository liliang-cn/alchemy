package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/diff"
	"github.com/liliang-cn/alchemy/pkg/extract"
	"github.com/liliang-cn/alchemy/pkg/model"
	"github.com/liliang-cn/alchemy/pkg/ontology"
	"github.com/liliang-cn/alchemy/pkg/pipeline"
	"github.com/liliang-cn/alchemy/pkg/source/tabular"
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
	knownPath := fs.String("known-entities", "", "path to JSON file containing known canonical entities")
	mappingPath := fs.String("mapping", "", "path to tabular Mapping JSON file for deterministic CSV/XLSX ingestion")
	sheetFlag := fs.String("sheet", "", "xlsx worksheet name, comma-separated list, or * for all sheets")
	headerRowFlag := fs.Int("header-row", 0, "1-indexed header row number for tabular sources")
	autoHeaderFlag := fs.Bool("auto-header", false, "auto-detect header row in tabular sources with title banners")
	fillMergedFlag := fs.Bool("fill-merged", false, "propagate top-left values across merged cells in xlsx sheets")
	ocrMixedFlag := fs.Bool("ocr-mixed", false, "run OCR on images embedded inside text-layer documents")
	manifestPath := fs.String("manifest", "", "path to incremental manifest JSON (tracks SHA-256 hashes and reuses prior results)")
	outPath := fs.String("out", "", "write result JSON to this file instead of stdout")

	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("alchemy run: pass one or more input file or directory paths")
	}

	var excludePaths []string
	excludePaths = append(excludePaths, *outPath, *manifestPath, *ontoPath, *knownPath, *mappingPath)
	if *manifestPath != "" {
		excludePaths = append(excludePaths, manifestResultSnapshotPath(*manifestPath))
	}
	inputs, err := expandInputs(fs.Args(), *kindFlag, excludePaths...)
	if err != nil {
		return err
	}

	var sources []pipeline.Source
	for _, in := range inputs {
		path := in.Path
		sources = append(sources, pipeline.Source{
			Name: in.Name,
			Kind: in.Kind,
			Open: func() (io.ReadCloser, error) { return os.Open(path) },
		})
	}
	inferredPart := inferBatchPart(inputs)

	var onto *ontology.Ontology
	var ontoHash string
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
		if *manifestPath != "" {
			ontoHash, err = fileSHA256(*ontoPath)
			if err != nil {
				return fmt.Errorf("alchemy run: hash ontology: %w", err)
			}
		}
	}

	var (
		currentHashes map[string]string
		baseRes       *alchemy.Result
	)
	if *manifestPath != "" {
		currentHashes, err = hashInputs(inputs)
		if err != nil {
			return err
		}
		prev, err := loadManifest(*manifestPath)
		if err != nil {
			return err
		}
		if prev != nil {
			unchanged, changed, removed, exactMatch := diffManifest(prev, currentHashes, ontoHash)
			// Naming no model asks for whatever is there. Naming another one
			// asks for its reading: the prior result is then at most a base,
			// whose chunks are reused if the same model read them.
			samePrompt := prev.Prompt == "" || prev.Prompt == extract.PromptVersion
			if *llmModel != "" && (prev.Model != *llmModel || !samePrompt) {
				exactMatch = false
			}
			if prevRes, ok := loadManifestPreviousResult(prev); ok {
				if exactMatch {
					raw, err := writeResultOutput(*prevRes, *outPath, stdout)
					if err != nil {
						return err
					}
					if *outPath != "" {
						resPath, err := filepath.Abs(*outPath)
						if err != nil {
							resPath = *outPath
						}
						prev.ResultPath = resPath
						_ = saveManifest(*manifestPath, *prev)
					} else if prev.ResultPath == "" {
						snap := manifestResultSnapshotPath(*manifestPath)
						if abs, err := filepath.Abs(snap); err == nil {
							snap = abs
						}
						if err := os.WriteFile(snap, raw, 0o644); err == nil {
							prev.ResultPath = snap
							_ = saveManifest(*manifestPath, *prev)
						}
					}
					fmt.Fprintf(stderr, "alchemy run: %d entities, %d relations (%d deterministic, %d inferred), %d violations, %d conflicts, %d proposals [reused from manifest]\n",
						prevRes.Counts.Entities, prevRes.Counts.Relations, prevRes.Counts.Deterministic, prevRes.Counts.Inferred,
						prevRes.Counts.Violations, prevRes.Counts.Conflicts, len(prevRes.Proposals))
					return nil
				}
				if samePrompt {
					baseRes = prevRes
				}
				fmt.Fprintf(stderr, "alchemy run: manifest loaded (%d unchanged, %d changed/added, %d removed)\n",
					unchanged, changed, removed)
			}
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

	var known []alchemy.KnownEntity
	if *knownPath != "" {
		var err error
		known, err = loadKnownEntitiesFile(*knownPath)
		if err != nil {
			return fmt.Errorf("alchemy run: %w", err)
		}
	}

	var tabMapping *tabular.Mapping
	if *mappingPath != "" {
		raw, err := os.ReadFile(*mappingPath)
		if err != nil {
			return fmt.Errorf("alchemy run: read mapping: %w", err)
		}
		var m tabular.Mapping
		if err := json.Unmarshal(raw, &m); err != nil {
			return fmt.Errorf("alchemy run: parse mapping: %w", err)
		}
		tabMapping = &m
	}

	res, err := pipeline.Run(context.Background(), pipeline.Request{
		Sources:       sources,
		Ontology:      onto,
		Part:          part,
		Models:        models,
		KnownEntities: known,
		Base:          baseRes,
		OCRMixedMedia: *ocrMixedFlag,
		Mapping:       tabMapping,
		Tabular: tabular.Options{
			Sheet:      *sheetFlag,
			HeaderRow:  *headerRowFlag,
			AutoHeader: *autoHeaderFlag,
			FillMerged: *fillMergedFlag,
		},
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

	raw, err := writeResultOutput(res, *outPath, stdout)
	if err != nil {
		return err
	}

	if *manifestPath != "" && !held {
		resPath := *outPath
		if resPath == "" {
			resPath = manifestResultSnapshotPath(*manifestPath)
			if err := os.WriteFile(resPath, raw, 0o644); err != nil {
				return fmt.Errorf("alchemy run: write manifest snapshot %s: %w", resPath, err)
			}
		}
		if abs, err := filepath.Abs(resPath); err == nil {
			resPath = abs
		}
		if err := saveManifest(*manifestPath, runManifest{
			Version:      1,
			OntologyHash: ontoHash,
			Model:        *llmModel,
			Prompt:       extract.PromptVersion,
			ResultPath:   resPath,
			Files:        currentHashes,
		}); err != nil {
			return err
		}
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

	delta := diff.Compare(oldRes.Job, newRes.Job, oldRes, newRes)
	if *asJSON {
		b, err := json.MarshalIndent(delta, "", "  ")
		if err != nil {
			return err
		}
		_, err = stdout.Write(append(b, '\n'))
		return err
	}

	fmt.Fprintf(stdout, "Entities:  +%d added, -%d removed, ~%d changed\n",
		len(delta.AddedEntities), len(delta.RemovedEntities), len(delta.ChangedEntities))
	fmt.Fprintf(stdout, "Relations: +%d added, -%d removed\n",
		len(delta.AddedRelations), len(delta.RemovedRelations))
	for _, e := range delta.AddedEntities {
		fmt.Fprintf(stdout, "  + entity %s (%s) %q\n", e.ID, e.Type, e.Name)
	}
	for _, e := range delta.RemovedEntities {
		fmt.Fprintf(stdout, "  - entity %s (%s) %q\n", e.ID, e.Type, e.Name)
	}
	for _, c := range delta.ChangedEntities {
		fmt.Fprintf(stdout, "  ~ entity %s (%s): %s\n", c.ID, c.Type, strings.Join(c.Fields, ", "))
	}
	for _, r := range delta.AddedRelations {
		fmt.Fprintf(stdout, "  + relation %s -[%s]-> %s\n", r.From, r.Type, r.To)
	}
	for _, r := range delta.RemovedRelations {
		fmt.Fprintf(stdout, "  - relation %s -[%s]-> %s\n", r.From, r.Type, r.To)
	}
	return nil
}

func loadKnownEntitiesFile(path string) ([]alchemy.KnownEntity, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading known entities %s: %w", path, err)
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var out []alchemy.KnownEntity
		if err := json.Unmarshal(trimmed, &out); err != nil {
			return nil, fmt.Errorf("parsing known entities %s: %w", path, err)
		}
		return out, nil
	}
	var wrapper struct {
		Entities []alchemy.KnownEntity `json:"entities"`
	}
	if err := json.Unmarshal(trimmed, &wrapper); err != nil {
		return nil, fmt.Errorf("parsing known entities %s: %w", path, err)
	}
	return wrapper.Entities, nil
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
