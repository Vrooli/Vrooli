package formats

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDOCXFileRoundTrip(t *testing.T) {
	original := "Jordan Lee\n# EXPERIENCE\n**Senior engineer** & *team lead*\n• Built reliable systems."
	docx, err := makeDOCX(original, "resume", "Jordan Lee")
	require.NoError(t, err)
	require.Greater(t, len(docx), 400)
	got, err := docxText(docx, false)
	require.NoError(t, err)
	require.Equal(t, original, got)
	plain, err := docxText(docx, true)
	require.NoError(t, err)
	require.Equal(t, "Jordan Lee\nEXPERIENCE\nSenior engineer & team lead\n• Built reliable systems.", plain)
	require.Contains(t, wordRuns("**bold** *italic*"), "<w:b/>")
	require.Contains(t, wordRuns("**bold** *italic*"), "<w:i/>")
	_, err = zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	require.NoError(t, err)
}

func TestPDFRenderedFileCanBeExtracted(t *testing.T) {
	if _, err := exec.LookPath("libreoffice"); err != nil {
		t.Skip("LibreOffice required for PDF rendering")
	}
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext required for PDF import check")
	}
	pdf, err := renderPDF(t.Context(), "Jordan Lee\nExperienced product designer — Αθήνα\nLed a 12-person team.\n| Designer | 2022–2024 |", "resume", "Resume")
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(pdf, []byte("%PDF-")), "export should be a real PDF")
	f, err := multipartFile("resume.pdf", pdf)
	require.NoError(t, err)
	doc, err := extract(t.Context(), f, &multipart.FileHeader{Filename: "resume.pdf"}, false, false)
	require.NoError(t, err)
	got := doc.Text
	require.Contains(t, got, "Jordan Lee")
	require.Contains(t, got, "12-person team")
	require.Contains(t, got, "Αθήνα")
	require.Regexp(t, `Designer[ \t]+2022–2024`, got)
}

func TestRegisteredImportAndExportEndpoints(t *testing.T) {
	docx, err := makeDOCX("Editable content", "general", "Notes")
	require.NoError(t, err)
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("file", "notes.docx")
	require.NoError(t, err)
	_, err = part.Write(docx)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	mux := http.NewServeMux()
	Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/formats/import", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, req)
	require.Equal(t, http.StatusOK, res.Code)
	var imported map[string]string
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &imported))
	require.Equal(t, "Editable content", imported["text"])

	bad := httptest.NewRequest(http.MethodPost, "/api/v1/formats/export", strings.NewReader(`{"text":"x","format":"rtf"}`))
	bad.Header.Set("Content-Type", "application/json")
	res = httptest.NewRecorder()
	mux.ServeHTTP(res, bad)
	require.Equal(t, http.StatusBadRequest, res.Code)
	good := httptest.NewRequest(http.MethodPost, "/api/v1/formats/export", strings.NewReader(`{"text":"Downloadable content","format":"docx","title":"Sample Resume","style":"resume"}`))
	good.Header.Set("Content-Type", "application/json")
	res = httptest.NewRecorder()
	mux.ServeHTTP(res, good)
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", res.Header().Get("Content-Type"))
	require.Contains(t, res.Header().Get("Content-Disposition"), "SampleResume.docx")
	got, err := docxText(res.Body.Bytes(), false)
	require.NoError(t, err)
	require.Equal(t, "Downloadable content", got)
}

// Markdown, DOCX, PDF, and legacy DOC must all reach the same editable reader.
func TestEveryDisplayedFormatImportsText(t *testing.T) {
	body := "# Jordan Lee\n**Senior engineer**\n• Built tools."

	markdown, err := multipartFile("resume.md", []byte(body))
	require.NoError(t, err)
	md, err := extract(context.Background(), markdown, &multipart.FileHeader{Filename: "resume.md"}, false, false)
	require.NoError(t, err)
	require.Equal(t, body, md.Text)

	docxData, err := makeDOCX(body, "resume", "Jordan Lee")
	require.NoError(t, err)
	docxFile, err := multipartFile("resume.docx", docxData)
	require.NoError(t, err)
	word, err := extract(context.Background(), docxFile, &multipart.FileHeader{Filename: "resume.docx"}, false, false)
	require.NoError(t, err)
	require.Equal(t, body, word.Text)

	if _, err := exec.LookPath("libreoffice"); err != nil {
		t.Skip("LibreOffice required to build and read a legacy .doc")
	}
	legacy, err := convertViaLibreOffice(context.Background(), docxData, "input.docx", "doc")
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(legacy, []byte{0xd0, 0xcf, 0x11, 0xe0}), "a legacy .doc is an OLE2 file")
	docFile, err := multipartFile("resume.doc", legacy)
	require.NoError(t, err)
	docResult, err := extract(context.Background(), docFile, &multipart.FileHeader{Filename: "resume.doc"}, false, false)
	require.NoError(t, err)
	require.Equal(t, body, docResult.Text)

	pdf, err := renderPDF(context.Background(), body, "resume", "Jordan Lee")
	require.NoError(t, err)
	pdfFile, err := multipartFile("resume.pdf", pdf)
	require.NoError(t, err)
	pdfResult, err := extract(context.Background(), pdfFile, &multipart.FileHeader{Filename: "resume.pdf"}, false, false)
	require.NoError(t, err)
	require.Contains(t, pdfResult.Text, "Jordan Lee")
	require.Contains(t, pdfResult.Text, "Built tools")
}

func multipartFile(name string, data []byte) (multipart.File, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	p, err := w.CreateFormFile("file", name)
	if err != nil {
		return nil, err
	}
	if _, err = p.Write(data); err != nil {
		return nil, err
	}
	_ = w.Close()
	r := multipart.NewReader(&body, w.Boundary())
	form, err := r.ReadForm(int64(len(data)) + 1024)
	if err != nil {
		return nil, err
	}
	f, err := form.File["file"][0].Open()
	return f, err
}

func TestCareerDocument(t *testing.T) {
	const target = "https://example.org/work?project=one&year=2025"
	const original = "Jordan Lee\n[Portfolio](" + target + ")\t[Email](mailto:lee@example.org)\n# Projects\n• ***Designed*** checkout\n• Tested keyboard navigation"
	data, err := makeDOCX(original, "resume", "Jordan")
	require.NoError(t, err)
	doc, err := docxText(data, false)
	require.NoError(t, err)
	require.Equal(t, original, doc)
	reader, err := docxText(data, true)
	require.NoError(t, err)
	require.Equal(t, "Jordan Lee\nPortfolio\tEmail\nProjects\n• Designed checkout\n• Tested keyboard navigation", reader)
	for _, target := range []string{"file:///tmp/test", "javascript:alert", "https://name@example.org", "mailto:a@example.org?bcc=other", "//example.org"} {
		require.NotContains(t, wordRuns("[Portfolio]("+target+")"), "w:hyperlink")
	}
	if _, err := exec.LookPath("pdfinfo"); err != nil {
		t.Skip("pdfinfo unavailable")
	}
	if _, err := exec.LookPath("libreoffice"); err != nil {
		t.Skip("LibreOffice unavailable")
	}
	pdf, err := renderPDF(t.Context(), original, "resume", "Jordan")
	require.NoError(t, err)
	cmd := exec.Command("pdfinfo", "-url", "-")
	cmd.Stdin = bytes.NewReader(pdf)
	urls, err := cmd.CombinedOutput()
	require.NoError(t, err, string(urls))
	require.Contains(t, string(urls), target)
	require.Contains(t, string(urls), "mailto:lee@example.org")
}

func TestTableRetainsRowsAndInlineStyles(t *testing.T) {
	source := "Taylor\n| **Role** | Dates |\n| Design &#124; QA | 2023–2026 |\n| [Work](https://example.org) |  |\n# Education"
	data, err := makeDOCX(source, "resume", "Taylor")
	require.NoError(t, err)
	edited, err := docxText(data, false)
	require.NoError(t, err)
	require.Equal(t, source, edited)
	plain, err := docxText(data, true)
	require.NoError(t, err)
	require.Equal(t, "Taylor\nRole\tDates\nDesign | QA\t2023–2026\nWork\t\nEducation", plain)
	require.Nil(t, tableCells("| no columns |"))
	require.Nil(t, tableCells(strings.Repeat("|", 18)))
}

func TestReadingOrderDifference(t *testing.T) {
	require.Nil(t, compareReadings("Designer\n2023–2026", "Designer   2023–2026"))
	diff := compareReadings("Designer\nBuilt checkout\n2023–2026", "Designer   2023–2026\nBuilt checkout")
	require.NotNil(t, diff)
	require.Contains(t, diff.Reader, "Designer Built")
	require.Contains(t, diff.Layout, "Designer 2023")
	require.NotNil(t, compareReadings("Designer", "Designer 2023"))
}

func TestWordSeparatesReferencedMarginsFromBody(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, value := range map[string]string{
		"word/document.xml":            `<document><p><t>Go and SQL</t></p><sectPr><sectPrChange><sectPr><headerReference id="unused"/></sectPr></sectPrChange><headerReference id="a"/><headerReference id="a"/><footerReference id="b"/><headerReference id="external"/></sectPr></document>`,
		"word/_rels/document.xml.rels": `<Relationships><Relationship Id="a" Type="word/header" Target="header2.xml"/><Relationship Id="b" Type="word/footer" Target="/word/footer.xml"/><Relationship Id="unused" Type="word/header" Target="old.xml"/><Relationship Id="external" Type="word/header" TargetMode="External" Target="private.xml"/></Relationships>`,
		"word/header2.xml":             `<hdr><p><t>Jordan Lee</t></p><p><t>jordan@example.org</t></p></hdr>`,
		"word/footer.xml":              `<ftr><p><t>Portfolio</t></p></ftr>`,
		"word/old.xml":                 `<hdr><t>old</t></hdr>`,
		"word/private.xml":             `<hdr><t>private</t></hdr>`,
	} {
		f, err := z.Create(name)
		require.NoError(t, err)
		_, err = f.Write([]byte(value))
		require.NoError(t, err)
	}
	require.NoError(t, z.Close())
	for _, reader := range []bool{true, false} {
		var got importedDocument
		require.NoError(t, importWord(buf.Bytes(), reader, &got))
		require.Equal(t, "Go and SQL", got.Text)
		require.Equal(t, "Jordan Lee\njordan@example.org", got.Header)
		require.Equal(t, "Portfolio", got.Footer)
	}
}

func TestExplicitPageBreaks(t *testing.T) {
	source := "Jordan Lee\n# Experience\nBuilt tools.\n[[page-break]]\n# Education\nDesign"
	doc, err := makeDOCX(source, "resume", "Resume")
	require.NoError(t, err)
	got, err := docxText(doc, false)
	require.NoError(t, err)
	require.Equal(t, source, got)
	plain, err := docxText(doc, true)
	require.NoError(t, err)
	require.Equal(t, ReaderText(source), plain)
	if _, err := exec.LookPath("libreoffice"); err != nil {
		t.Skip("needs LibreOffice")
	}
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("needs pdftotext")
	}
	pdf, err := renderPDF(t.Context(), source, "resume", "Resume")
	require.NoError(t, err)
	for _, reader := range []bool{false, true} {
		f, err := multipartFile("resume.pdf", pdf)
		require.NoError(t, err)
		got, err := extract(t.Context(), f, &multipart.FileHeader{Filename: "resume.pdf"}, reader, false)
		require.NoError(t, err)
		if reader {
			require.NotContains(t, got.Text, pageBreak)
			require.Nil(t, got.Difference)
			continue
		}
		pages := strings.Split(got.Text, pageBreak)
		require.Len(t, pages, 2)
		require.Contains(t, pages[0], "Built tools.")
		require.NotContains(t, pages[0], "Education")
		require.Contains(t, pages[1], "Education")
	}
}

func TestWordPageBreakBeforeHeadingAndInlineBreak(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	f, err := z.Create("word/document.xml")
	require.NoError(t, err)
	_, err = f.Write([]byte(`<document><p><r><t>First</t><br type="page"/><t>Second</t></r></p><p><pPr><pStyle val="Heading1"/><pageBreakBefore/></pPr><r><t>Third</t></r></p><p><pPr><pageBreakBefore val="0"/></pPr><r><t>Other</t></r></p></document>`))
	require.NoError(t, err)
	require.NoError(t, z.Close())
	got, err := docxText(buf.Bytes(), false)
	require.NoError(t, err)
	require.Equal(t, "First\n[[page-break]]\nSecond\n[[page-break]]\n# Third\nOther", got)
	plain, err := docxText(buf.Bytes(), true)
	require.NoError(t, err)
	require.Equal(t, "First\nSecond\nThird\nOther", plain)
}

func TestCompareDraftReadingOrder(t *testing.T) {
	source := "# **Lee**\n• [Portfolio](https://example.com/private)\n[[page-break]]\n| Go | 2024 |"
	require.Equal(t, &draftComparison{Matches: true}, compareDraft(source, "Lee\nPortfolio\fGo  2024"))
	require.Equal(t, &draftComparison{Position: 3, Draft: "Go", Reader: "2024"}, compareDraft(source, "Lee Portfolio 2024 Go"))
	require.Equal(t, &draftComparison{Position: 4, Draft: "2024"}, compareDraft(source, "Lee Portfolio Go"))
	require.Equal(t, &draftComparison{Position: 5, Reader: "Python"}, compareDraft(source, "Lee Portfolio Go 2024 Python"))
	require.Equal(t, &draftComparison{Position: 2, Draft: "12%", Reader: "12"}, compareDraft("Improved 12%", "Improved 12"))
}

func TestCompareExportedFile(t *testing.T) {
	data, err := makeDOCX("Lee\n• Managed 3 launches", "resume", "Résumé")
	require.NoError(t, err)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	require.NoError(t, form.WriteField("draft", "Lee\n• Managed **4** launches"))
	part, err := form.CreateFormFile("file", "application.docx")
	require.NoError(t, err)
	_, err = part.Write(data)
	require.NoError(t, err)
	require.NoError(t, form.Close())
	req := httptest.NewRequest("POST", "/api/v1/formats/import?view=reader", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	res := httptest.NewRecorder()
	importHandler(res, req)
	require.Equal(t, 200, res.Code)
	var got importedDocument
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &got))
	require.Equal(t, &draftComparison{Position: 3, Draft: "4", Reader: "3"}, got.Comparison)
	require.Contains(t, got.Text, "Managed 3 launches")
}

func TestWordRevisionAndRunBoundaries(t *testing.T) {
	doc, err := archiveDOCX(map[string]string{
		"word/document.xml": `<document>
 <p><pPr><pageBreakBefore val="off"/><pStyle val="Heading1"/></pPr>
 <del><r><t>Private edit</t></r></del>
 <r><rPr><b/><i val="false"/></rPr><t>First</t></r><r><t> draft</t></r>
 <moveFrom><t>Private address</t></moveFrom></p>
 <p><hyperlink id="source"><r><t>Source</t></r></hyperlink><r><tab/><t>Page two</t></r></p>
 </document>`,
		"word/_rels/document.xml.rels": `<Relationships><Relationship Id="source" Type="word/hyperlink" TargetMode="External" Target="https://example.com/source"/></Relationships>`,
	})
	require.NoError(t, err)
	editable, err := docxText(doc, false)
	require.NoError(t, err)
	require.Equal(t, "# **First** draft\n[Source](https://example.com/source)\tPage two", editable)
	visible, err := docxText(doc, true)
	require.NoError(t, err)
	require.Equal(t, "First draft\nSource\tPage two", visible)
}

func TestWordRejectsBrokenRevisionHistory(t *testing.T) {
	doc, err := archiveDOCX(map[string]string{"word/document.xml": "<document><del><r><t>old</t></del></document>"})
	require.NoError(t, err)
	_, err = docxText(doc, true)
	require.Error(t, err)
}
