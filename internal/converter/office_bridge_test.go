package converter

import (
	"strings"
	"testing"
)

// ============================================================================
// office_bridge_test.go — pure-function tests for the LibreOffice bridge.
//
// These tests exercise ONLY the parts of office_bridge.go that do not
// spawn a subprocess:
//
//   • resolveOfficeFilter       — which --convert-to filter to use
//   • officeFallbackFilter      — what to do when no explicit entry exists
//   • officeInputExts           — the source-extension lookup table
//   • CheckBridgeDependencies   — the startup dependency probe
//
// Nothing here requires soffice, gs, qpdf, img2pdf, cjpeg, pngquant,
// oxipng, or magick to be installed. They run on every machine, every
// CI runner, every developer laptop — Windows, macOS, Linux, Alpine,
// bare-metal, containerized. If any of them fail, the failure is
// attributable to a code bug, not to a missing dependency.
//
// The counterpart file — xlsx_test.go — covers the paths that DO invoke
// soffice, and it skips cleanly when soffice is absent. This file never
// skips.
// ============================================================================

// ---------------------------------------------------------------------------
// resolveOfficeFilter — the map that decides which LibreOffice filter runs
// ---------------------------------------------------------------------------

func TestResolveOfficeFilter_KnownMappings(t *testing.T) {
	// Each row asserts one (from, to) → filter mapping that exists in
	// officeOutputFilters. When a mapping is added, changed, or removed,
	// exactly one row here will tell you which one.
	cases := []struct {
		name     string
		from     string
		to       string
		want     string
	}{
		// ---- Document → PDF ----
		{name: "docx→pdf writer", from: "docx", to: "pdf", want: "writer_pdf_Export"},
		{name: "odt→pdf writer", from: "odt", to: "pdf", want: "writer_pdf_Export"},
		{name: "rtf→pdf writer", from: "rtf", to: "pdf", want: "writer_pdf_Export"},
		{name: "txt→pdf writer", from: "txt", to: "pdf", want: "writer_pdf_Export"},
		{name: "html→pdf writer", from: "html", to: "pdf", want: "writer_pdf_Export"},

		// ---- Spreadsheet → PDF ----
		{name: "xlsx→pdf calc", from: "xlsx", to: "pdf", want: "calc_pdf_Export"},
		{name: "xls→pdf calc", from: "xls", to: "pdf", want: "calc_pdf_Export"},
		{name: "ods→pdf calc", from: "ods", to: "pdf", want: "calc_pdf_Export"},
		{name: "csv→pdf calc", from: "csv", to: "pdf", want: "calc_pdf_Export"},

		// ---- Presentation → PDF ----
		{name: "pptx→pdf impress", from: "pptx", to: "pdf", want: "impress_pdf_Export"},
		{name: "ppt→pdf impress", from: "ppt", to: "pdf", want: "impress_pdf_Export"},
		{name: "odp→pdf impress", from: "odp", to: "pdf", want: "impress_pdf_Export"},

		// ---- Document → DOCX ----
		{name: "docx→docx", from: "docx", to: "docx", want: "MS Word 2007 XML"},
		{name: "odt→docx", from: "odt", to: "docx", want: "MS Word 2007 XML"},
		{name: "html→docx", from: "html", to: "docx", want: "MS Word 2007 XML"},

		// ---- Spreadsheet → XLSX ----
		{name: "xlsx→xlsx", from: "xlsx", to: "xlsx", want: "Calc MS Excel 2007 XML"},
		{name: "ods→xlsx", from: "ods", to: "xlsx", want: "Calc MS Excel 2007 XML"},
		{name: "csv→xlsx", from: "csv", to: "xlsx", want: "Calc MS Excel 2007 XML"},

		// ---- Spreadsheet → CSV ----
		//
		// CSV is not an output filter key in officeOutputFilters — it is
		// a fallback target, so resolveOfficeFilter returns "" and lets
		// LibreOffice pick its built-in CSV exporter. The actual
		// xlsx → csv conversion is verified end-to-end in xlsx_test.go
		// (TestConvertXLSXtoCSV) and in the Playwright persona suite.
		{name: "xlsx→csv (fallback)", from: "xlsx", to: "csv", want: ""},
		{name: "ods→csv (fallback)", from: "ods", to: "csv", want: ""},

		// ---- Presentation → PPTX ----
		{name: "pptx→pptx", from: "pptx", to: "pptx", want: "Impress MS PowerPoint 2007 XML"},
		{name: "odp→pptx", from: "odp", to: "pptx", want: "Impress MS PowerPoint 2007 XML"},

		// ---- Text / CSV ----
		{name: "txt→txt", from: "txt", to: "txt", want: "Text (encoded):UTF8"},
		{name: "csv→txt", from: "csv", to: "txt", want: "Text - txt - csv (StarCalc)"},

		// ---- Markup / legacy ----
		{name: "html→html", from: "html", to: "html", want: "HTML (StarWriter)"},
		{name: "rtf→rtf", from: "rtf", to: "rtf", want: "Rich Text Format"},
		{name: "odt→odt", from: "odt", to: "odt", want: "writer8"},
		{name: "ods→ods", from: "ods", to: "ods", want: "calc8"},
		{name: "odp→odp", from: "odp", to: "odp", want: "impress8"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveOfficeFilter(tc.from, tc.to)
			if got != tc.want {
				t.Fatalf("resolveOfficeFilter(%q, %q) = %q, want %q",
					tc.from, tc.to, got, tc.want)
			}
		})
	}
}

func TestResolveOfficeFilter_XLSXToTXT(t *testing.T) {
	// This test exists specifically to pin the fix applied in
	// office_bridge.go that added `"xlsx": "Text - txt - csv (StarCalc)"`
	// under the "txt" output key. Without that mapping, resolveOfficeFilter
	// would fall through to officeFallbackFilter("txt") and return "",
	// leaving LibreOffice to auto-detect which text filter to use — a
	// behaviour that has shifted between LO 6.x, 7.x, and 24.x.
	//
	// If someone accidentally removes that map entry, this test fails
	// loudly with the exact pair that regressed.
	got := resolveOfficeFilter("xlsx", "txt")
	want := "Text - txt - csv (StarCalc)"
	if got != want {
		t.Fatalf(
			"resolveOfficeFilter(\"xlsx\", \"txt\") = %q, want %q — "+
				"the explicit xlsx→txt filter mapping in office_bridge.go "+
				"has been removed or changed. See the comment above that "+
				"entry for why it must use the Calc text exporter rather "+
				"than fall through to the empty fallback.",
			got, want,
		)
	}
}

func TestResolveOfficeFilter_CaseAndWhitespaceInsensitive(t *testing.T) {
	// resolveOfficeFilter lowercases and trims both arguments. A client
	// sending "XLSX" or " xlsx " must resolve to the same filter as
	// "xlsx".
	cases := []struct {
		from, to string
	}{
		{"XLSX", "TXT"},
		{" xlsx ", " txt "},
		{"\tXlsx\n", "Txt"},
	}
	for _, c := range cases {
		got := resolveOfficeFilter(c.from, c.to)
		want := "Text - txt - csv (StarCalc)"
		if got != want {
			t.Errorf("resolveOfficeFilter(%q, %q) = %q, want %q",
				c.from, c.to, got, want)
		}
	}
}

func TestResolveOfficeFilter_UnknownPairFallsBack(t *testing.T) {
	// An unmapped pair returns the empty string — which tells
	// OfficeConvert to pass `--convert-to <ext>` without a filter
	// name, letting LibreOffice pick its default exporter for that
	// extension. This is the intended behaviour for pairs we have
	// not explicitly specialised.
	cases := []struct {
		from, to string
	}{
		{"docx", "xlsx"},  // Writer → Calc: no sensible filter
		{"pptx", "csv"},   // Impress → Calc: no sensible filter
		{"rtf", "yaml"},   // Nothing maps rtf→yaml
		{"madeup", "pdf"}, // Unknown source
	}
	for _, c := range cases {
		got := resolveOfficeFilter(c.from, c.to)
		if got != "" {
			t.Errorf("resolveOfficeFilter(%q, %q) = %q, want empty string (fallback)",
				c.from, c.to, got)
		}
	}
}

// ---------------------------------------------------------------------------
// officeFallbackFilter — always returns ""
// ---------------------------------------------------------------------------

func TestOfficeFallbackFilter_AlwaysEmpty(t *testing.T) {
	// The fallback intentionally returns "" so that LibreOffice picks
	// its default exporter for the requested extension. Do not "fix"
	// this to return a hardcoded filter — the whole point is that
	// unknown targets defer to LibreOffice.
	for _, to := range []string{"pdf", "docx", "csv", "xlsx", "txt", "html", "unknown"} {
		if got := officeFallbackFilter(to); got != "" {
			t.Errorf("officeFallbackFilter(%q) = %q, want empty string", to, got)
		}
	}
}

// ---------------------------------------------------------------------------
// officeInputExts — source-extension lookup
// ---------------------------------------------------------------------------

func TestOfficeInputExts_ContainsExpectedFormats(t *testing.T) {
	// Every format that OfficeConvert might receive as a `from` must
	// have an entry in officeInputExts, or OfficeConvert returns
	// "unsupported input format" before ever invoking soffice.
	want := []string{
		"docx", "doc", "odt", "rtf", "txt",
		"xlsx", "xls", "ods", "csv",
		"pptx", "ppt", "odp",
		"html", "htm",
	}
	for _, name := range want {
		ext, ok := officeInputExts[name]
		if !ok {
			t.Errorf("officeInputExts is missing key %q", name)
			continue
		}
		if ext == "" {
			t.Errorf("officeInputExts[%q] is empty", name)
		}
	}
}

func TestOfficeInputExts_XLSXResolvesToXLSX(t *testing.T) {
	// The XLSX-specific assertion: LibreOffice uses the extension to
	// decide which import filter to open the file with. If this entry
	// were ever changed to e.g. "xls", LibreOffice would try to open
	// modern OOXML workbooks as legacy BIFF files and fail.
	if got := officeInputExts["xlsx"]; got != "xlsx" {
		t.Fatalf("officeInputExts[\"xlsx\"] = %q, want \"xlsx\"", got)
	}
}

func TestOfficeInputExts_HTMLVariantsShareExtension(t *testing.T) {
	// Both "html" and "htm" are valid source names but must map to
	// the same on-disk extension "html" — LibreOffice does not
	// recognise ".htm" as a distinct import format.
	if got := officeInputExts["html"]; got != "html" {
		t.Errorf("officeInputExts[\"html\"] = %q, want \"html\"", got)
	}
	if got := officeInputExts["htm"]; got != "html" {
		t.Errorf("officeInputExts[\"htm\"] = %q, want \"html\"", got)
	}
}

// ---------------------------------------------------------------------------
// CheckBridgeDependencies — startup probe
// ---------------------------------------------------------------------------

func TestCheckBridgeDependencies_ReturnsSlice(t *testing.T) {
	// The function must always return a non-nil slice (possibly empty).
	// A nil return would be a bug: the caller (cmd/server/main.go) does
	// `if missing := converter.CheckBridgeDependencies(); len(missing) > 0`
	// and nil works there, but downstream consumers might call
	// `strings.Join(missing, ",")` or iterate without the len() guard.
	//
	// We don't assert on the *contents* — whether soffice is present
	// depends on the test machine. We only assert on the shape.
	got := CheckBridgeDependencies()
	if got == nil {
		t.Fatal("CheckBridgeDependencies returned nil, want a (possibly empty) slice")
	}
	// Every element must be a non-empty string naming a real tool.
	for _, name := range got {
		if strings.TrimSpace(name) == "" {
			t.Errorf("CheckBridgeDependencies returned an empty tool name")
		}
	}
}

func TestCheckBridgeDependencies_SofficePresenceMatchesProbe(t *testing.T) {
	// If OfficeAvailable() says soffice is missing, CheckBridgeDependencies
	// must include "soffice" in its list — and vice versa. This is the
	// invariant main.go relies on when it logs the "conversion toolchain
	// incomplete" warning.
	missing := CheckBridgeDependencies()

	hasSofficeInList := false
	for _, name := range missing {
		if name == "soffice" {
			hasSofficeInList = true
			break
		}
	}

	available := OfficeAvailable()

	if available && hasSofficeInList {
		t.Fatal("OfficeAvailable()=true but CheckBridgeDependencies lists soffice as missing")
	}
	if !available && !hasSofficeInList {
		t.Fatal("OfficeAvailable()=false but CheckBridgeDependencies does not list soffice")
	}
}

// ---------------------------------------------------------------------------
// Sentinel error identification — sanity check on the typed errors
// ---------------------------------------------------------------------------

func TestOfficeBridgeSentinels_AreDistinct(t *testing.T) {
	// The HTTP layer distinguishes these sentinels when mapping to
	// status codes (ErrToolNotInstalled → 503, ErrConversionTimeout →
	// 504, ErrOfficeConversionFailed → 400). They must all be
	// different values. If two were ever accidentally aliased (e.g.
	// `var ErrX = ErrY`), the status mapping would silently collapse.
	sentinels := []error{
		ErrToolNotInstalled,
		ErrConversionTimeout,
		ErrOfficeConversionFailed,
		ErrEmptyOutput,
		ErrEmptyInput,
	}
	for i := range sentinels {
		for j := i + 1; j < len(sentinels); j++ {
			if sentinels[i] == sentinels[j] {
				t.Errorf("sentinel errors at index %d and %d are the same value (%v)",
					i, j, sentinels[i])
			}
		}
	}
}