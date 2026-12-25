package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/ontology"
)

type resolvedInput struct {
	Path string
	Name string
	Kind alchemy.SourceKind
}

// runManifest records input file SHA-256 digests and the prior result path so
// subsequent `alchemy run -manifest <path>` invocations can skip unchanged runs
// or pass the prior Result as Base for incremental chunk reuse.
type runManifest struct {
	Version      int               `json:"version"`
	OntologyHash string            `json:"ontology_hash,omitempty"`
	Model        string            `json:"model,omitempty"`  // that read the documents
	Prompt       string            `json:"prompt,omitempty"` // version it was asked with
	ResultPath   string            `json:"result_path,omitempty"`
	Files        map[string]string `json:"files"`
}

// expandInputs resolves explicit file paths and recursively walks any directory
// arguments, skipping hidden files/directories and non-supported extensions.
func expandInputs(args []string, kindFlag string, excludePaths ...string) ([]resolvedInput, error) {
	excluded := make(map[string]bool, len(excludePaths))
	for _, p := range excludePaths {
		if strings.TrimSpace(p) == "" {
			continue
		}
		if abs, err := filepath.Abs(p); err == nil {
			excluded[abs] = true
		}
	}

	dirCount := 0
	for _, arg := range args {
		if info, err := os.Stat(arg); err == nil && info.IsDir() {
			dirCount++
		}
	}

	var inputs []resolvedInput
	for _, arg := range args {
		info, err := os.Stat(arg)
		if err != nil {
			return nil, fmt.Errorf("alchemy run: %w", err)
		}
		if !info.IsDir() {
			k, err := resolveKind(kindFlag, arg)
			if err != nil {
				return nil, err
			}
			inputs = append(inputs, resolvedInput{
				Path: arg,
				Name: filepath.Base(arg),
				Kind: k,
			})
			continue
		}

		dirPrefix := ""
		if dirCount > 1 {
			dirPrefix = filepath.Base(filepath.Clean(arg)) + "/"
		}
		var discovered []resolvedInput
		err = filepath.WalkDir(arg, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if path != arg && strings.HasPrefix(d.Name(), ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if abs, err := filepath.Abs(path); err == nil && excluded[abs] {
				return nil
			}
			k, ok, err := classifyDirFile(kindFlag, path)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
			rel, err := filepath.Rel(arg, path)
			if err != nil {
				rel = filepath.Base(path)
			}
			discovered = append(discovered, resolvedInput{
				Path: path,
				Name: dirPrefix + filepath.ToSlash(rel),
				Kind: k,
			})
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("alchemy run: walk %s: %w", arg, err)
		}
		sort.Slice(discovered, func(i, j int) bool { return discovered[i].Name < discovered[j].Name })
		inputs = append(inputs, discovered...)
	}

	if len(inputs) == 0 {
		return nil, errors.New("alchemy run: no supported input files found")
	}
	return inputs, nil
}

// classifyDirFile maps a file found while walking a directory to an Alchemy
// SourceKind, returning ok=false for unsupported extensions or non-graph JSON.
func classifyDirFile(kindFlag, path string) (alchemy.SourceKind, bool, error) {
	ext := strings.ToLower(filepath.Ext(path))
	supported := false
	var inferred alchemy.SourceKind
	switch ext {
	case ".sql":
		supported, inferred = true, alchemy.SourceDDL
	case ".csv", ".tsv", ".xlsx":
		supported, inferred = true, alchemy.SourceTabular
	case ".json":
		if strings.TrimSpace(kindFlag) != "" || looksLikeGraphJSON(path) {
			supported, inferred = true, alchemy.SourceGraph
		}
	case ".md", ".txt", ".html", ".htm", ".pdf", ".docx", ".pptx", ".png", ".jpg", ".jpeg", ".webp":
		supported, inferred = true, alchemy.SourceDocument
	}
	if !supported {
		return "", false, nil
	}
	if strings.TrimSpace(kindFlag) != "" {
		k, err := resolveKind(kindFlag, path)
		if err != nil {
			return "", false, err
		}
		return k, true, nil
	}
	return inferred, true, nil
}

// looksLikeGraphJSON reports whether path holds a JSON object declaring at
// least one node/entity or edge/relation/link array, matching pkg/source/graphimport.
func looksLikeGraphJSON(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(b, &obj); err != nil {
		return false
	}
	for _, key := range []string{"nodes", "entities", "edges", "relations", "links"} {
		raw, ok := obj[key]
		if !ok {
			continue
		}
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) > 0 && trimmed[0] == '[' {
			return true
		}
	}
	return false
}

func inferBatchPart(inputs []resolvedInput) ontology.Part {
	hasDDL, hasTabular := false, false
	for _, in := range inputs {
		switch in.Kind {
		case alchemy.SourceDocument:
			return ontology.PartProse
		case alchemy.SourceTabular:
			hasTabular = true
		case alchemy.SourceDDL:
			hasDDL = true
		}
	}
	if hasTabular {
		return ontology.PartTabular
	}
	if hasDDL {
		return ontology.PartSchema
	}
	return ""
}

func hashInputs(inputs []resolvedInput) (map[string]string, error) {
	hashes := make(map[string]string, len(inputs))
	for _, in := range inputs {
		h, err := fileSHA256(in.Path)
		if err != nil {
			return nil, fmt.Errorf("alchemy run: hash %s: %w", in.Path, err)
		}
		hashes[in.Name] = h
	}
	return hashes, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func loadManifest(path string) (*runManifest, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("alchemy run: read manifest %s: %w", path, err)
	}
	var m runManifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("alchemy run: parse manifest %s: %w", path, err)
	}
	if m.Files == nil {
		m.Files = map[string]string{}
	}
	return &m, nil
}

func saveManifest(path string, m runManifest) error {
	m.Version = 1
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("alchemy run: marshal manifest: %w", err)
	}
	b = append(b, '\n')
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("alchemy run: create manifest dir: %w", err)
		}
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		return fmt.Errorf("alchemy run: write manifest %s: %w", path, err)
	}
	return nil
}

func diffManifest(prev *runManifest, current map[string]string, ontoHash string) (unchanged, changed, removed int, exactMatch bool) {
	if prev == nil {
		return 0, len(current), 0, false
	}
	for name, h := range current {
		if prev.Files[name] == h {
			unchanged++
		} else {
			changed++
		}
	}
	for name := range prev.Files {
		if _, ok := current[name]; !ok {
			removed++
		}
	}
	exactMatch = changed == 0 && removed == 0 && prev.OntologyHash == ontoHash
	return unchanged, changed, removed, exactMatch
}

func manifestResultSnapshotPath(manifestPath string) string {
	return manifestPath + ".result.json"
}

func loadManifestPreviousResult(prev *runManifest) (*alchemy.Result, bool) {
	if prev == nil || strings.TrimSpace(prev.ResultPath) == "" {
		return nil, false
	}
	res, err := loadResultFile(prev.ResultPath)
	if err != nil {
		return nil, false
	}
	return &res, true
}

func writeResultOutput(res alchemy.Result, outPath string, stdout io.Writer) ([]byte, error) {
	raw, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return nil, err
	}
	raw = append(raw, '\n')
	if outPath != "" {
		if dir := filepath.Dir(outPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("alchemy run: create output dir: %w", err)
			}
		}
		if err := os.WriteFile(outPath, raw, 0o644); err != nil {
			return nil, fmt.Errorf("alchemy run: write %s: %w", outPath, err)
		}
	} else if _, err := stdout.Write(raw); err != nil {
		return nil, err
	}
	return raw, nil
}
