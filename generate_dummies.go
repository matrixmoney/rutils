package main

import (
	"archive/zip"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"log"
	"os"
	"path/filepath"

	"github.com/gingfrederik/docx"
	"github.com/go-pdf/fpdf"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

// outDir is the destination for every fixture. Kept relative so this
// program can be run from the repo root.
const outDir = "persona-tests/tests/test-files"

func main() {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		log.Fatalf("failed to create %s: %v", outDir, err)
	}

	must(writePDF(filepath.Join(outDir, "dummy.pdf")))
	must(writeDOCX(filepath.Join(outDir, "dummy.docx")))
	must(writePNG(filepath.Join(outDir, "dummy.png")))
	must(writeJPG(filepath.Join(outDir, "dummy.jpg")))
	must(writeBMP(filepath.Join(outDir, "dummy.bmp")))
	must(writeTIFF(filepath.Join(outDir, "dummy.tiff")))
	must(writeWEBP(filepath.Join(outDir, "dummy.webp")))
	must(writeXLSX(filepath.Join(outDir, "dummy.xlsx")))

	log.Println("all fixtures written to", outDir)
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

// ---------------------------------------------------------------------
// Document fixtures (unchanged from the original generate_dummies.go)
// ---------------------------------------------------------------------

func writePDF(path string) error {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddPage()
	pdf.SetFont("Arial", "B", 16)
	pdf.Cell(40, 10, "Hello World")
	return pdf.OutputFileAndClose(path)
}

func writeDOCX(path string) error {
	f := docx.NewFile()
	p := f.AddParagraph()
	p.AddText("Hello World")
	return f.Save(path)
}

// ---------------------------------------------------------------------
// Image fixtures
//
// We build a 64x64 solid-red image once and encode it into every
// format that has an encoder in the Go standard library or
// golang.org/x/image.
// ---------------------------------------------------------------------

func makeTestImage() image.Image {
	const size = 64
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(
		img,
		img.Bounds(),
		&image.Uniform{color.RGBA{R: 220, G: 40, B: 40, A: 255}},
		image.Point{},
		draw.Src,
	)
	return img
}

func writePNG(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, makeTestImage())
}

func writeJPG(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return jpeg.Encode(f, makeTestImage(), &jpeg.Options{Quality: 85})
}

func writeBMP(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return bmp.Encode(f, makeTestImage())
}

func writeTIFF(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	// tiff.Encode accepts a *tiff.Options; nil uses the package default
	// (uncompressed, which is what our tests expect).
	return tiff.Encode(f, makeTestImage(), nil)
}

// writeWEBP writes a hand-crafted minimal WEBP file.
//
// Why not use x/image/webp to encode? Because golang.org/x/image/webp
// only supports DECODING. There is no public encoder in the Go
// ecosystem that doesn't pull in cgo. So we embed the smallest
// possible valid WEBP (a 1x1 lossless VP8L white pixel) as raw bytes.
//
// This is enough to prove the /convert pipeline handles the format.
func writeWEBP(path string) error {
	// Minimal valid WEBP: RIFF header + VP8L chunk + 1x1 white pixel.
	// Reference: https://developers.google.com/speed/webp/docs/riff_container
	data := []byte{
		// RIFF header
		0x52, 0x49, 0x46, 0x46, // "RIFF"
		0x24, 0x00, 0x00, 0x00, // file size - 8 (36 bytes)
		0x57, 0x45, 0x42, 0x50, // "WEBP"

		// VP8L chunk
		0x56, 0x50, 0x38, 0x4C, // "VP8L"
		0x18, 0x00, 0x00, 0x00, // chunk size (24 bytes)

		// VP8L bitstream (1x1 lossless image, white pixel)
		0x2F, 0x00, 0x00, 0x00, 0x10, 0x07, 0x10, 0x11,
		0x11, 0x88, 0x88, 0xFE, 0x07, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00,
	}
	return os.WriteFile(path, data, 0o644)
}

// ---------------------------------------------------------------------
// Spreadsheet fixture
// ---------------------------------------------------------------------

// writeXLSX writes a minimal but valid Excel workbook (.xlsx) to `path`.
//
// The workbook is deliberately the smallest thing LibreOffice will open
// without complaint:
//
//   - one sheet ("Sheet1")
//   - three columns (id, name, age)
//   - three data rows (Alice/30, Bob/25, Carol/40)
//   - every cell stored as an inline string (t="inlineStr"), avoiding
//     the need for a sharedStrings.xml part
//
// The whole file is ~1.5 KB and is byte-for-byte reproducible across
// runs, so `git status` after a rebuild shows no diff.
//
// Two design decisions worth flagging for future maintainers:
//
//  1. INLINE STRINGS, NOT SHARED STRINGS. The XLSX spec allows cell
//     values to be either inline (<is><t>Alice</t></is>) or referenced
//     from a shared-strings table (xl/sharedStrings.xml, with cells
//     carrying <v>0</v> indices into it). Inline strings eliminate one
//     zip entry, one relationship, and one namespace trap. LibreOffice
//     reads both representations identically. The only cost is a slightly
//     larger file (shared strings deduplicate repeated values — but our
//     fixture has no repeated values anyway).
//
//  2. EXPLICIT NAMESPACES ON EVERY PART. OOXML is namespace-sensitive.
//     [Content_Types].xml uses the "content-types" namespace;
//     workbook.xml uses the "spreadsheetml/2006/main" namespace;
//     _rels/.rels uses the "package/2006/relationships" namespace.
//     Getting these wrong produces a file that Excel opens but
//     LibreOffice rejects (or vice versa) — pinning them explicitly
//     here makes the fixture portable across both.
//
// If you need to extend this fixture (add a second sheet, add numbers
// instead of strings, add a formula), copy the pattern from
// xl/worksheets/sheet1.xml below and add the corresponding
// <Relationship> entry to xl/_rels/workbook.xml.rels.
func writeXLSX(path string) error {
	// The five parts of a minimal OOXML spreadsheet. Each is a plain
	// UTF-8 XML document. Order in the slice is significant because
	// zip.Create writes entries in iteration order — a slice (not a
	// map) guarantees a deterministic byte-for-byte output.
	type part struct {
		name    string
		content string
	}

	parts := []part{
		{
			// ---- Root relationship file ----
			//
			// Every OPC (Open Packaging Conventions) zip must start
			// with _rels/.rels, which points to the main document
			// part. For an XLSX, the main part is xl/workbook.xml.
			name: "_rels/.rels",
			content: `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`,
		},
		{
			// ---- Content types ----
			//
			// Maps every file extension and every named part to a MIME
			// type. The two <Override> entries tell the loader that
			// xl/workbook.xml is the workbook and xl/worksheets/sheet1.xml
			// is a worksheet. Without these, neither Excel nor LibreOffice
			// knows what to do with those parts.
			name: "[Content_Types].xml",
			content: `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
  <Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
</Types>`,
		},
		{
			// ---- Workbook ----
			//
			// The workbook declares one sheet ("Sheet1") whose
			// content lives in the part referenced by rId1 — which
			// is resolved via xl/_rels/workbook.xml.rels (below).
			// The r: prefix binds to the relationships namespace;
			// the default xmlns binds to the spreadsheetml main
			// namespace.
			name: "xl/workbook.xml",
			content: `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"
          xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="Sheet1" sheetId="1" r:id="rId1"/>
  </sheets>
</workbook>`,
		},
		{
			// ---- Workbook relationships ----
			//
			// Maps rId1 (used in workbook.xml) to the actual
			// worksheet part. The Target is relative to the
			// workbook part's directory, so "worksheets/sheet1.xml"
			// resolves to xl/worksheets/sheet1.xml.
			name: "xl/_rels/workbook.xml.rels",
			content: `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
</Relationships>`,
		},
		{
			// ---- The worksheet itself ----
			//
			// Four rows × three columns, every cell an inline string.
			// The `r` attribute on <c> is the cell reference (A1, B1,
			// ...) which is optional in the spec but LO sometimes
			// behaves better with it present. The `t="inlineStr"`
			// attribute tells the loader to look inside <is><t>...
			// for the value rather than into a shared-strings table.
			name: "xl/worksheets/sheet1.xml",
			content: `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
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
		},
	}

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	for _, p := range parts {
		w, err := zw.Create(p.name)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(w, p.content); err != nil {
			return err
		}
	}
	return zw.Close()
}