package tabular

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"
)

func buildXLSXZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func sampleXLSX(t *testing.T) []byte {
	t.Helper()
	workbook := `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"
          xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="Services" sheetId="1" r:id="rId1"/>
    <sheet name="People" sheetId="2" r:id="rId2"/>
  </sheets>
</workbook>`

	rels := `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Target="/xl/worksheets/sheet2.xml"/>
</Relationships>`

	shared := `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <si><t>id</t></si>
  <si><t>name</t></si>
  <si><t>owner_id</t></si>
  <si><t>active</t></si>
  <si><r><t>Rav</t></r><r><t>el</t></r></si>
  <si><t>svc-1</t></si>
  <si><t>p-alice</t></si>
  <si><t>svc-2</t></si>
  <si><t>Tessera</t></si>
</sst>`

	// Row 2 has all 4 cells; Row 3 skips C3 (owner_id) and omits trailing D3 (active)
	// to test sparse cell references and trailing empty cell padding.
	sheet1 := `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="s"><v>0</v></c>
      <c r="B1" t="s"><v>1</v></c>
      <c r="C1" t="s"><v>2</v></c>
      <c r="D1" t="s"><v>3</v></c>
    </row>
    <row r="2">
      <c r="A2" t="s"><v>5</v></c>
      <c r="B2" t="s"><v>4</v></c>
      <c r="C2" t="s"><v>6</v></c>
      <c r="D2" t="b"><v>1</v></c>
    </row>
    <row r="3">
      <c r="A3" t="s"><v>7</v></c>
      <c r="B3" t="s"><v>8</v></c>
    </row>
  </sheetData>
</worksheet>`

	sheet2 := `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="inlineStr"><is><t>person_id</t></is></c>
      <c r="B1" t="inlineStr"><is><t>full_name</t></is></c>
    </row>
    <row r="2">
      <c r="A2" t="inlineStr"><is><t>p-alice</t></is></c>
      <c r="B2" t="inlineStr"><is><t>Alice</t></is></c>
    </row>
  </sheetData>
</worksheet>`

	return buildXLSXZip(t, map[string]string{
		"xl/workbook.xml":            workbook,
		"xl/_rels/workbook.xml.rels": rels,
		"xl/sharedStrings.xml":       shared,
		"xl/worksheets/sheet1.xml":   sheet1,
		"xl/worksheets/sheet2.xml":   sheet2,
	})
}

func TestReadXLSXWithMappingAndSparseCells(t *testing.T) {
	data := sampleXLSX(t)
	m := &Mapping{
		EntityType: "Service",
		IDColumn:   "id",
		NameColumn: "name",
		Attributes: map[string]string{"active": "active"},
		Relations: []RelationMapping{
			{Column: "owner_id", RelationType: "OWNED_BY", TargetType: "Person"},
		},
	}

	res, err := Read(context.Background(), "inventory.xlsx", bytes.NewReader(data), Options{Mapping: m})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(res.Violations) != 0 {
		t.Fatalf("unexpected violations: %+v", res.Violations)
	}
	// 2 services + 1 referenced Person stub from owner_id.
	if len(res.Entities) != 3 {
		t.Fatalf("entities = %d, want 3: %+v", len(res.Entities), res.Entities)
	}
	if res.Entities[0].Name != "Ravel" || res.Entities[0].Attributes["active"] != "true" {
		t.Fatalf("first entity = %+v", res.Entities[0])
	}
	if res.Entities[1].Name != "Tessera" || res.Entities[1].Attributes["active"] != "" {
		t.Fatalf("second entity = %+v", res.Entities[1])
	}
	if len(res.Relations) != 1 || res.Relations[0].Type != "OWNED_BY" {
		t.Fatalf("relations = %+v", res.Relations)
	}
}

func TestReadXLSXSelectsNamedSheetAndRefusesUnknownSheet(t *testing.T) {
	data := sampleXLSX(t)
	m := &Mapping{
		EntityType: "Person",
		IDColumn:   "person_id",
		NameColumn: "full_name",
	}

	res, err := Read(context.Background(), "inventory.xlsx", bytes.NewReader(data), Options{
		Sheet:   "People",
		Mapping: m,
	})
	if err != nil {
		t.Fatalf("Read named sheet: %v", err)
	}
	if len(res.Entities) != 1 || res.Entities[0].Name != "Alice" {
		t.Fatalf("entities = %+v, want Alice", res.Entities)
	}

	_, err = Read(context.Background(), "inventory.xlsx", bytes.NewReader(data), Options{
		Sheet:   "Missing",
		Mapping: m,
	})
	if err == nil {
		t.Fatal("Read accepted unknown sheet name")
	}
	for _, want := range []string{"Missing", "Services", "People"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestReadXLSXRefusesNonXLSXZip(t *testing.T) {
	data := buildXLSXZip(t, map[string]string{"hello.txt": "world"})
	_, err := Read(context.Background(), "not-excel.xlsx", bytes.NewReader(data), Options{})
	if err == nil || !strings.Contains(err.Error(), "workbook.xml") {
		t.Fatalf("err = %v, want missing workbook.xml error", err)
	}
}

func TestReadXLSXMultiSheetWildcardAndCommaList(t *testing.T) {
	workbook := `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"
          xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="BOM" sheetId="1" r:id="rId1"/>
    <sheet name="Blank" sheetId="2" r:id="rId2"/>
    <sheet name="Parts" sheetId="3" r:id="rId3"/>
  </sheets>
</workbook>`

	rels := `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Target="worksheets/sheet2.xml"/>
  <Relationship Id="rId3" Target="worksheets/sheet3.xml"/>
</Relationships>`

	sheetBOM := `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="inlineStr"><is><t>part_id</t></is></c>
      <c r="B1" t="inlineStr"><is><t>name</t></is></c>
      <c r="C1" t="inlineStr"><is><t>parent_id</t></is></c>
    </row>
    <row r="2">
      <c r="A2" t="inlineStr"><is><t>P-100</t></is></c>
      <c r="B2" t="inlineStr"><is><t>Rotor</t></is></c>
      <c r="C2" t="inlineStr"><is><t>P-200</t></is></c>
    </row>
  </sheetData>
</worksheet>`

	sheetBlank := `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData/>
</worksheet>`

	sheetParts := `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="inlineStr"><is><t>part_id</t></is></c>
      <c r="B1" t="inlineStr"><is><t>name</t></is></c>
      <c r="C1" t="inlineStr"><is><t>parent_id</t></is></c>
    </row>
    <row r="2">
      <c r="A2" t="inlineStr"><is><t>P-200</t></is></c>
      <c r="B2" t="inlineStr"><is><t>Drive Unit</t></is></c>
    </row>
    <row r="3">
      <c r="A3" t="inlineStr"><is><t>P-300</t></is></c>
      <c r="B3" t="inlineStr"><is><t>Housing</t></is></c>
    </row>
  </sheetData>
</worksheet>`

	data := buildXLSXZip(t, map[string]string{
		"xl/workbook.xml":            workbook,
		"xl/_rels/workbook.xml.rels": rels,
		"xl/worksheets/sheet1.xml":   sheetBOM,
		"xl/worksheets/sheet2.xml":   sheetBlank,
		"xl/worksheets/sheet3.xml":   sheetParts,
	})

	m := &Mapping{
		EntityType: "Part",
		IDColumn:   "part_id",
		NameColumn: "name",
		Relations: []RelationMapping{
			{Column: "parent_id", RelationType: "PART_OF", TargetType: "Part"},
		},
	}

	t.Run("wildcard reads all non-empty sheets in workbook order with sheet provenance", func(t *testing.T) {
		res, err := Read(context.Background(), "factory.xlsx", bytes.NewReader(data), Options{
			Sheet:   "*",
			Mapping: m,
		})
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if len(res.Violations) != 0 {
			t.Fatalf("unexpected violations: %+v", res.Violations)
		}
		// P-200 was referenced by BOM and defined in Parts: no duplicate stub entity.
		if len(res.Entities) != 3 {
			t.Fatalf("entities = %d, want 3: %+v", len(res.Entities), res.Entities)
		}
		if res.Entities[0].ID != "part:P-100" || res.Entities[0].Provenance.Source != "factory.xlsx#BOM" {
			t.Errorf("entity[0] = %+v", res.Entities[0])
		}
		if res.Entities[1].ID != "part:P-200" || res.Entities[1].Name != "Drive Unit" || res.Entities[1].Provenance.Source != "factory.xlsx#Parts" {
			t.Errorf("entity[1] = %+v", res.Entities[1])
		}
		if res.Entities[2].ID != "part:P-300" || res.Entities[2].Provenance.Source != "factory.xlsx#Parts" {
			t.Errorf("entity[2] = %+v", res.Entities[2])
		}
		if len(res.Relations) != 1 || res.Relations[0].From != "part:P-100" || res.Relations[0].To != "part:P-200" {
			t.Errorf("relations = %+v", res.Relations)
		}
	})

	t.Run("comma-separated list preserves workbook order and rejects unknown sheets", func(t *testing.T) {
		res, err := Read(context.Background(), "factory.xlsx", bytes.NewReader(data), Options{
			Sheet:   "Parts, BOM",
			Mapping: m,
		})
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if len(res.Entities) != 3 || res.Entities[0].Provenance.Source != "factory.xlsx#BOM" {
			t.Fatalf("expected workbook order (BOM first), got %+v", res.Entities)
		}

		_, err = Read(context.Background(), "factory.xlsx", bytes.NewReader(data), Options{
			Sheet:   "BOM,Ghost",
			Mapping: m,
		})
		if err == nil || !strings.Contains(err.Error(), "Ghost") {
			t.Fatalf("err = %v, want missing Ghost sheet error", err)
		}
	})

	t.Run("single sheet preserves unchanged Source provenance", func(t *testing.T) {
		res, err := Read(context.Background(), "factory.xlsx", bytes.NewReader(data), Options{
			Sheet:   "Parts",
			Mapping: m,
		})
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if len(res.Entities) != 2 || res.Entities[0].Provenance.Source != "factory.xlsx" {
			t.Fatalf("single-sheet provenance changed: %+v", res.Entities)
		}
	})
}

func TestReadXLSXHeaderRowAndAutoHeaderWithBanners(t *testing.T) {
	workbook := `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"
          xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets><sheet name="BOM" sheetId="1" r:id="rId1"/></sheets>
</workbook>`
	rels := `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Target="worksheets/sheet1.xml"/>
</Relationships>`
	sheet := `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="inlineStr"><is><t>ACME SmartFactory Bill of Materials</t></is></c>
    </row>
    <row r="2">
      <c r="A2" t="inlineStr"><is><t>Revision 4 — Generated 2026-12-01</t></is></c>
    </row>
    <row r="3">
      <c r="A3" t="inlineStr"><is><t>part_id</t></is></c>
      <c r="B3" t="inlineStr"><is><t>part_name</t></is></c>
      <c r="C3" t="inlineStr"><is><t>qty</t></is></c>
    </row>
    <row r="4">
      <c r="A4" t="inlineStr"><is><t>P-01</t></is></c>
      <c r="B4" t="inlineStr"><is><t>Servo Motor</t></is></c>
      <c r="C4"><v>2</v></c>
    </row>
    <row r="5">
      <c r="A5" t="inlineStr"><is><t>P-02</t></is></c>
      <c r="B5" t="inlineStr"><is><t>Encoder</t></is></c>
    </row>
  </sheetData>
</worksheet>`

	data := buildXLSXZip(t, map[string]string{
		"xl/workbook.xml":            workbook,
		"xl/_rels/workbook.xml.rels": rels,
		"xl/worksheets/sheet1.xml":   sheet,
	})
	m := &Mapping{
		EntityType: "Part",
		IDColumn:   "part_id",
		NameColumn: "part_name",
		Attributes: map[string]string{"qty": "qty"},
	}

	for _, tc := range []struct {
		name string
		opts Options
	}{
		{"HeaderRow 3", Options{HeaderRow: 3, Mapping: m}},
		{"AutoHeader true", Options{AutoHeader: true, Mapping: m}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Read(context.Background(), "bom.xlsx", bytes.NewReader(data), tc.opts)
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if len(res.Violations) != 0 {
				t.Fatalf("unexpected violations: %+v", res.Violations)
			}
			if len(res.Entities) != 2 {
				t.Fatalf("entities = %d, want 2: %+v", len(res.Entities), res.Entities)
			}
			if res.Entities[0].ID != "part:P-01" || res.Entities[0].Name != "Servo Motor" || res.Entities[0].Attributes["qty"] != "2" {
				t.Errorf("entity[0] = %+v", res.Entities[0])
			}
			if res.Entities[1].ID != "part:P-02" || res.Entities[1].Name != "Encoder" || res.Entities[1].Attributes["qty"] != "" {
				t.Errorf("entity[1] = %+v", res.Entities[1])
			}
		})
	}
}

func TestReadXLSXFillMergedVerticalAndHorizontal(t *testing.T) {
	workbook := `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"
          xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets><sheet name="BOM" sheetId="1" r:id="rId1"/></sheets>
</workbook>`
	rels := `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Target="worksheets/sheet1.xml"/>
</Relationships>`

	// Row 1 is a merged title banner A1:D1 (tests AutoHeader + FillMerged together).
	// Row 2 is the header: assembly | part_id | material | finish.
	// Rows 3..5 vertically merge A3:A5 ("ASM-1") and Row 4 horizontally merges C4:D4 ("Steel").
	sheet := `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="inlineStr"><is><t>Merged BOM Banner</t></is></c>
    </row>
    <row r="2">
      <c r="A2" t="inlineStr"><is><t>assembly</t></is></c>
      <c r="B2" t="inlineStr"><is><t>part_id</t></is></c>
      <c r="C2" t="inlineStr"><is><t>material</t></is></c>
      <c r="D2" t="inlineStr"><is><t>finish</t></is></c>
    </row>
    <row r="3">
      <c r="A3" t="inlineStr"><is><t>ASM-1</t></is></c>
      <c r="B3" t="inlineStr"><is><t>P-1</t></is></c>
      <c r="C3" t="inlineStr"><is><t>Aluminum</t></is></c>
      <c r="D3" t="inlineStr"><is><t>Anodized</t></is></c>
    </row>
    <row r="4">
      <c r="B4" t="inlineStr"><is><t>P-2</t></is></c>
      <c r="C4" t="inlineStr"><is><t>Steel</t></is></c>
    </row>
    <row r="5">
      <c r="B5" t="inlineStr"><is><t>P-3</t></is></c>
      <c r="C5" t="inlineStr"><is><t>Brass</t></is></c>
      <c r="D5" t="inlineStr"><is><t>Raw</t></is></c>
    </row>
  </sheetData>
  <mergeCells count="3">
    <mergeCell ref="A1:D1"/>
    <mergeCell ref="A3:A5"/>
    <mergeCell ref="C4:D4"/>
  </mergeCells>
</worksheet>`

	data := buildXLSXZip(t, map[string]string{
		"xl/workbook.xml":            workbook,
		"xl/_rels/workbook.xml.rels": rels,
		"xl/worksheets/sheet1.xml":   sheet,
	})
	m := &Mapping{
		EntityType: "Part",
		IDColumn:   "part_id",
		Attributes: map[string]string{
			"assembly": "assembly",
			"material": "material",
			"finish":   "finish",
		},
	}

	res, err := Read(context.Background(), "merged-bom.xlsx", bytes.NewReader(data), Options{
		AutoHeader: true,
		FillMerged: true,
		Mapping:    m,
	})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(res.Violations) != 0 {
		t.Fatalf("unexpected violations: %+v", res.Violations)
	}
	if len(res.Entities) != 3 {
		t.Fatalf("entities = %d, want 3: %+v", len(res.Entities), res.Entities)
	}

	// Vertical merge A3:A5 filled ASM-1 on all three rows.
	for i, e := range res.Entities {
		if e.Attributes["assembly"] != "ASM-1" {
			t.Errorf("entity[%d] (%s) assembly = %q, want ASM-1", i, e.ID, e.Attributes["assembly"])
		}
	}
	// Horizontal merge C4:D4 filled Steel into both material and finish on P-2.
	p2 := res.Entities[1]
	if p2.ID != "part:P-2" || p2.Attributes["material"] != "Steel" || p2.Attributes["finish"] != "Steel" {
		t.Errorf("P-2 = %+v, want material=Steel and finish=Steel", p2)
	}
}

func TestReadXLSXMultiSheetDuplicateIDAcrossSheetsIsReported(t *testing.T) {
	workbook := `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"
          xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="Alpha" sheetId="1" r:id="rId1"/>
    <sheet name="Beta" sheetId="2" r:id="rId2"/>
  </sheets>
</workbook>`
	rels := `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Target="worksheets/sheet2.xml"/>
</Relationships>`
	sheetA := `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="A1" t="inlineStr"><is><t>id</t></is></c><c r="B1" t="inlineStr"><is><t>name</t></is></c></row>
    <row r="2"><c r="A2" t="inlineStr"><is><t>1</t></is></c><c r="B2" t="inlineStr"><is><t>Bolt</t></is></c></row>
  </sheetData>
</worksheet>`
	sheetB := `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="A1" t="inlineStr"><is><t>id</t></is></c><c r="B1" t="inlineStr"><is><t>name</t></is></c></row>
    <row r="2"><c r="A2" t="inlineStr"><is><t>1</t></is></c><c r="B2" t="inlineStr"><is><t>Nut</t></is></c></row>
    <row r="3"><c r="A3" t="inlineStr"><is><t>2</t></is></c><c r="B3" t="inlineStr"><is><t>Washer</t></is></c></row>
  </sheetData>
</worksheet>`

	data := buildXLSXZip(t, map[string]string{
		"xl/workbook.xml":            workbook,
		"xl/_rels/workbook.xml.rels": rels,
		"xl/worksheets/sheet1.xml":   sheetA,
		"xl/worksheets/sheet2.xml":   sheetB,
	})

	res, err := Read(context.Background(), "parts.xlsx", bytes.NewReader(data), Options{
		Sheet: "*",
		Mapping: &Mapping{
			EntityType: "Part",
			IDColumn:   "id",
			NameColumn: "name",
		},
	})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	// First row wins; no colliding duplicate entity ID emitted.
	if len(res.Entities) != 2 {
		t.Fatalf("entities = %d, want 2: %+v", len(res.Entities), res.Entities)
	}
	if len(res.Violations) != 1 || res.Violations[0].Kind != ViolationDuplicateID {
		t.Fatalf("violations = %+v, want 1 duplicate_id violation", res.Violations)
	}
	if !strings.Contains(res.Violations[0].Subject, "parts.xlsx#Beta") ||
		!strings.Contains(res.Violations[0].Detail, "parts.xlsx#Alpha") {
		t.Errorf("violation should name both sheets: %+v", res.Violations[0])
	}
}

func TestReadCSVHeaderRowAndAutoHeader(t *testing.T) {
	csvData := "Quarterly Report,,,\nExported 2026-12-24,,,\nid,name,owner,role\n1,Ravel,Alice,Lead\n2,Tessera,Bob,Eng\n"
	m := &Mapping{
		EntityType: "Service",
		IDColumn:   "id",
		NameColumn: "name",
		Attributes: map[string]string{"owner": "owner", "role": "role"},
	}

	for _, tc := range []struct {
		name string
		opts Options
	}{
		{"HeaderRow 3", Options{Delimiter: ',', HeaderRow: 3, Mapping: m}},
		{"AutoHeader true", Options{Delimiter: ',', AutoHeader: true, Mapping: m}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Read(context.Background(), "services.csv", strings.NewReader(csvData), tc.opts)
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if len(res.Violations) != 0 {
				t.Fatalf("unexpected violations: %+v", res.Violations)
			}
			if len(res.Entities) != 2 || res.Entities[0].Name != "Ravel" || res.Entities[1].Name != "Tessera" {
				t.Fatalf("entities = %+v", res.Entities)
			}
		})
	}
}
