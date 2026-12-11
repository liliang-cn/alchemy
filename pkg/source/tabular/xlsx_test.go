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
