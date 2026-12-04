package converter

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
)

// ============================================================================
// xlsx_test.go — end-to-end tests for the four XLSX converter functions.
//
// These tests exercise the LibreOffice bridge, so they are guarded by
// OfficeAvailable(). On any machine without `soffice` on PATH (developer
// workstations without LibreOffice, most CI runners, Windows without the
// Alpine container), every test in this file skips cleanly rather than
// failing.
//
// The XLSX fixture is built in-memory by buildMinimalXLSX (below). It is a
// valid OOXML workbook with one sheet, a header row, and three data rows —
// the smallest thing LibreOffice will happily open. No binary fixture is
// committed to the repo, so there is nothing to regenerate when the OOXML
// schema changes (it won't; it's frozen since 2006).
// ============================================================================

// ---------------------------------------------------------------------------
// Fixture: buildMinimalXLSX
// ---------------------------------------------------------------------------

// buildMinimalXLSX returns the bytes of a minimal but valid XLSX workbook.
//
// The workbook contains one sheet ("Sheet1") with:
//
//	Row 1 (header): id, name,   age
//	Row 2:          1,  Alice,  30
//	Row 3:          2,  Bob,    25
//	Row 4:          3,  Carol,  40
//
// All cells are stored as inline strings (t="inlineStr") so the fixture
// does not need a sharedStrings.xml part. This is legal OOXML and LibreOffice
// reads it fine. The whole document is ~1.5 KB.
//
// Why inline strings instead of sharedStrings?
//
//   - One fewer part to author (no xl/sharedStrings.xml, no rels entry).
//   - One fewer XML namespace trap (the shared-strings part needs the
//     relationships namespace in [Content_Types].xml).
//   - LibreOffice treats the two representations identically at the cell
//     level, so no behavioural difference in the tests.
func buildMinimalXLSX(t *testing.T) []byte {
	t.Helper()

	files := map[string]string{
		// ---- Root relationship file ----
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`,

		// ---- Content types ----
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
  <Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
</Types>`,

		// ---- Workbook ----
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"
          xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="Sheet1" sheetId="1" r:id="rId1"/>
  </sheets>
</workbook>`,

		// ---- Workbook relationships ----
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
</Relationships>`,

		// ---- Sheet 1 ----
		"xl/worksheets/sheet1.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="inlineStr"><is><t>id</t></is></c>
      <c r="B1" t="inlineStr"><is><t>name</t></is></c>
      <c r="C1" t="inlineStr"><is><t>age</t></is></c>
    </row>
    <row r="2">
      <c r="A2" t="inlineStr"><is><t>1</t></is></c>
      <c r="B2" t="inlineStr"><is><t>Alice</t></is></c>
      <c r="C2" t="inlineStr"><is><t>30</t></is></c>
    </row>
    <row r="3">
      <c r="A3" t="inlineStr"><is><t>2</t></is></c>
      <c r="B3" t="inlineStr"><is><t>Bob</t></is></c>
      <c r="C3" t="inlineStr"><is><t>25</t></is></c>
    </row>
    <row r="4">
      <c r="A4" t="inlineStr"><is><t>3</t></is></c>
      <c r="B4" t="inlineStr"><is><t>Carol</t></is></c>
      <c r="C4" t="inlineStr"><is><t>40</t></is></c>
    </row>
  </sheetData>
</worksheet>`,
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("failed to create zip entry %q: %v", name, err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			t.Fatalf("failed to write zip entry %q: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("failed to close zip writer: %v", err)
	}
	return buf.Bytes()
}

// skipIfNoOffice short-circuits a test when soffice is not installed.
// Called from every test in this file so a developer without LibreOffice
// sees four SKIPs instead of four FAILs.
func skipIfNoOffice(t *testing.T) {
	t.Helper()
	if !OfficeAvailable() {
		t.Skip("soffice not on PATH — skipping LibreOffice-backed test")
	}
}

// ---------------------------------------------------------------------------
// xlsx → csv
// ---------------------------------------------------------------------------

func TestConvertXLSXtoCSV(t *testing.T) {
	skipIfNoOffice(t)

	ctx := context.Background()
	in := bytes.NewReader(buildMinimalXLSX(t))
	var out bytes.Buffer

	if err := ConvertXLSXtoCSVCtx(ctx, in, &out); err != nil {
		t.Fatalf("ConvertXLSXtoCSVCtx failed: %v", err)
	}

	csv := out.String()
	if len(csv) == 0 {
		t.Fatal("CSV output is empty")
	}

	// LibreOffice's CSV exporter emits one row per worksheet row. With
	// a 3-column sheet and 4 rows of data we expect exactly 4 non-empty
	// lines (possibly more if LO inserts trailing newlines, so we count
	// non-empty lines rather than "\n" occurrences).
	var nonEmpty []string
	for _, line := range strings.Split(csv, "\n") {
		if strings.TrimSpace(line) != "" {
			nonEmpty = append(nonEmpty, line)
		}
	}
	if len(nonEmpty) < 4 {
		t.Fatalf("expected at least 4 non-empty CSV lines, got %d:\n%s", len(nonEmpty), csv)
	}

	// Header row must contain our column names. LibreOffice quotes
	// cells conditionally, so we look for the raw substrings rather
	// than asserting exact quoting style.
	if !strings.Contains(nonEmpty[0], "id") ||
		!strings.Contains(nonEmpty[0], "name") ||
		!strings.Contains(nonEmpty[0], "age") {
		t.Errorf("CSV header row missing expected columns: %q", nonEmpty[0])
	}

	// Data rows must contain our cell values.
	joined := strings.Join(nonEmpty[1:], "\n")
	for _, want := range []string{"Alice", "Bob", "Carol"} {
		if !strings.Contains(joined, want) {
			t.Errorf("CSV output missing cell value %q:\n%s", want, csv)
		}
	}
}

// ---------------------------------------------------------------------------
// xlsx → txt
// ---------------------------------------------------------------------------

func TestConvertXLSXtoTXT(t *testing.T) {
	skipIfNoOffice(t)

	ctx := context.Background()
	in := bytes.NewReader(buildMinimalXLSX(t))
	var out bytes.Buffer

	if err := ConvertXLSXtoTXTCtx(ctx, in, &out); err != nil {
		t.Fatalf("ConvertXLSXtoTXTCtx failed: %v", err)
	}

	txt := out.String()
	if len(txt) == 0 {
		t.Fatal("TXT output is empty")
	}

	// The Calc text exporter emits tab-delimited output by default,
	// one worksheet row per line. We assert on cell-value presence
	// rather than on the exact separator, because LibreOffice versions
	// differ on whether they insert TAB or a configurable separator.
	for _, want := range []string{"id", "name", "age", "Alice", "Bob", "Carol"} {
		if !strings.Contains(txt, want) {
			t.Errorf("TXT output missing cell value %q:\n%s", want, txt)
		}
	}

	// Sanity: we should NOT see LibreOffice's Writer-style paragraph
	// layout, which would put every cell on its own line with no
	// separators. The Calc exporter puts multiple cells per line. If
	// the whole output has more lines than cells we have a Writer-
	// filtered export (the bug office_bridge.go's "xlsx": "Text - txt
	// - csv (StarCalc)" mapping prevents).
	lines := strings.Split(strings.TrimRight(txt, "\n"), "\n")
	if len(lines) > 12 {
		// 4 rows × 3 cells = 12 cells. If we see more than 12 lines,
		// each cell landed on its own line → Writer-style export.
		t.Errorf("TXT output has %d lines (expected ≤12 for a 4×3 sheet) — "+
			"LibreOffice may have used the Writer text filter instead of the Calc "+
			"text filter:\n%s", len(lines), txt)
	}
}

// ---------------------------------------------------------------------------
// xlsx → json
// ---------------------------------------------------------------------------

func TestConvertXLSXtoJSON(t *testing.T) {
	skipIfNoOffice(t)

	ctx := context.Background()
	in := bytes.NewReader(buildMinimalXLSX(t))
	var out bytes.Buffer

	if err := ConvertXLSXtoJSONCtx(ctx, in, &out); err != nil {
		t.Fatalf("ConvertXLSXtoJSONCtx failed: %v", err)
	}

	// ConvertXLSXtoJSON chains: xlsx → CSV (soffice) → CSV → JSON
	// (native ConvertCSVtoJSON). The output is therefore a JSON array
	// of objects, one per data row.
	body := out.Bytes()
	if len(body) == 0 {
		t.Fatal("JSON output is empty")
	}

	var rows []map[string]string
	if err := json.Unmarshal(body, &rows); err != nil {
		t.Fatalf("JSON output is not a valid array of objects: %v\n%s", err, body)
	}

	if len(rows) != 3 {
		t.Fatalf("expected 3 data rows, got %d:\n%s", len(rows), body)
	}

	// First row must be Alice.
	if rows[0]["name"] != "Alice" {
		t.Errorf("expected first row name=Alice, got %q (full row: %v)", rows[0]["name"], rows[0])
	}
	if rows[0]["age"] != "30" {
		t.Errorf("expected first row age=30, got %q", rows[0]["age"])
	}

	// Every row must have exactly the three keys the header declares.
	for i, row := range rows {
		for _, key := range []string{"id", "name", "age"} {
			if _, ok := row[key]; !ok {
				t.Errorf("row %d is missing key %q (row: %v)", i, key, row)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// xlsx → pdf
// ---------------------------------------------------------------------------

func TestConvertXLSXtoPDF(t *testing.T) {
	skipIfNoOffice(t)

	ctx := context.Background()
	in := bytes.NewReader(buildMinimalXLSX(t))
	var out bytes.Buffer

	if err := ConvertXLSXtoPDFCtx(ctx, in, &out); err != nil {
		t.Fatalf("ConvertXLSXtoPDFCtx failed: %v", err)
	}

	pdf := out.Bytes()
	if len(pdf) < 8 {
		t.Fatalf("PDF output is too small to be valid: %d bytes", len(pdf))
	}

	// Every PDF begins with the ASCII magic "%PDF-".
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Errorf("output is not a PDF (missing %%PDF- magic bytes). First 16 bytes: %q",
			pdf[:min(16, len(pdf))])
	}

	// A valid PDF also ends with "%%EOF" (possibly followed by
	// trailing whitespace). We look for it in the last 1024 bytes.
	tail := pdf
	if len(tail) > 1024 {
		tail = tail[len(tail)-1024:]
	}
	if !bytes.Contains(tail, []byte("%%EOF")) {
		t.Errorf("PDF output is missing %%EOF marker in the last 1024 bytes")
	}
}

// ---------------------------------------------------------------------------
// Error paths
// ---------------------------------------------------------------------------

func TestConvertXLSXtoCSV_EmptyInput(t *testing.T) {
	// This test does NOT require soffice — the empty-input check fires
	// before OfficeConvert is called. OfficeConvert returns ErrEmptyInput
	// for zero bytes; we assert on the sentinel so the message can
	// change without breaking the test.
	if OfficeAvailable() {
		// Even with soffice present, empty input must be rejected before
		// the subprocess is spawned.
	}

	ctx := context.Background()
	var out bytes.Buffer

	err := ConvertXLSXtoCSVCtx(ctx, bytes.NewReader(nil), &out)
	if err == nil {
		t.Fatal("expected an error for empty input, got nil")
	}
	if !errors.Is(err, ErrEmptyInput) {
		// OfficeConvert may wrap the sentinel; errors.Is unwraps it.
		t.Fatalf("expected ErrEmptyInput, got %v", err)
	}
}

func TestConvertXLSXtoPDF_InvalidBytes(t *testing.T) {
	skipIfNoOffice(t)

	// Feed the LibreOffice bridge something that is definitely not an
	// XLSX. What happens next depends on the installed LibreOffice
	// version:
	//
	//   • Some versions fail cleanly and exit non-zero → err is
	//     ErrOfficeConversionFailed (or a wrapped variant).
	//   • Some versions exit 0 but write nothing → err is
	//     ErrEmptyOutput.
	//   • Some versions exit 0 AND write a small blank PDF → err is
	//     nil, but the output is tiny.
	//
	// All three are acceptable. What must NEVER happen is a silent
	// large PDF (which would indicate LibreOffice misinterpreted the
	// garbage as some other format) or a nil error with non-PDF
	// output.
	ctx := context.Background()
	var out bytes.Buffer

	err := ConvertXLSXtoPDFCtx(ctx, strings.NewReader("this is not a valid xlsx"), &out)

	if err != nil {
		// Explicit failure — accept only our known sentinels.
		if !errors.Is(err, ErrOfficeConversionFailed) && !errors.Is(err, ErrEmptyOutput) {
			t.Fatalf("expected ErrOfficeConversionFailed or ErrEmptyOutput, got %v", err)
		}
		return
	}

	// nil error — verify the output is a small, valid PDF (LibreOffice
	// was permissive).
	pdf := out.Bytes()
	if len(pdf) == 0 {
		t.Fatal("LibreOffice returned nil error and produced no output")
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("LibreOffice returned nil but output is not a PDF (first 16 bytes: %q)",
			pdf[:min(16, len(pdf))])
	}
	// LibreOffice's blank-page PDFs are 10–20 KB across LO 6.x/7.x/24.x
	// (font table, page tree, one empty content stream). Anything over
	// 50 KB means LibreOffice actually rendered *something* — either a
	// text file misinterpreted as rows of cells, or binary garbage
	// misinterpreted as an image. Either way, that's a "silently
	// mis-parsed the input" failure mode, not a "blank page" success.
	//
	// The 10 KB ceiling in an earlier revision was too tight — it fell
	// inside the legitimate blank-PDF size band. The 50 KB ceiling
	// leaves room for version drift while still catching real
	// misinterpretation.
	const maxBlankPDFSize = 50 * 1024
	if len(pdf) > maxBlankPDFSize {
		t.Fatalf("LibreOffice returned nil and produced a %d-byte PDF — "+
			"that's over the %d-byte blank-PDF ceiling; LibreOffice may have "+
			"mis-parsed the garbage as some other format (e.g. text-as-spreadsheet "+
			"or binary-as-image)", len(pdf), maxBlankPDFSize)
	}
	t.Logf("LibreOffice accepted invalid input and produced a %d-byte blank PDF "+
		"(known permissive behaviour; ceiling is %d)", len(pdf), maxBlankPDFSize)
}

// ---------------------------------------------------------------------------
// Helper
// ---------------------------------------------------------------------------

// min is a tiny local helper (Go 1.21+ has builtin min, but the project
// currently pins go 1.26 — this file still uses the explicit form to
// avoid a toolchain surprise if the module's go directive is ever
// bumped backward for any reason).
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// Unused-import guards. If a future refactor drops a test, these keep the
// imports live so the file still compiles.
var (
	_ = xml.Marshal
)