package domains

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

type extractedDocument struct {
	Comparison     *draftComparison `json:"draftComparison,omitempty"`
	Header, Footer string
	Text           string
	Difference     *readingDifference `json:"readingDifference"`
}

// Raw text and Markdown exports must preserve the draft byte for byte.
// A clean .txt export is a reader copy, not source-equivalent.
func (o *documentOptions) verifyText(data []byte) error {
	if o.verb != "export" || o.clean || (o.format != ".txt" && o.format != ".md") {
		return nil
	}
	if !bytes.Equal(data, []byte(o.text)) {
		return errors.New("exported bytes do not exactly match the selected draft")
	}
	o.report.Comparison = &draftComparison{Matches: true}
	return nil
}

func isDocument(data []byte, ext string) bool {
	switch ext {
	case ".pdf":
		return bytes.HasPrefix(data, []byte("%PDF-"))
	case ".txt", ".md":
		return validText(string(data))
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	for _, entry := range archive.File {
		if entry.Name == "word/document.xml" {
			return true
		}
	}
	return false
}

func extractForInspect(core *cliapp.ScenarioApp, data []byte, ext, draft string) (extractedDocument, error) {
	// Plain UTF-8 text is already the reader view. Do not upload it or treat
	// literal Markdown punctuation as formatting.
	if ext == ".txt" {
		return extractedDocument{Text: string(data)}, nil
	}
	fields := map[string]string{}
	// Raw Markdown is compared byte for byte before this step. Passing it as a
	// draft would compare visible words with source punctuation.
	if ext != ".md" && draft != "" {
		fields["draft"] = draft
	}
	raw, err := cliapp.UploadFile(core, "/formats/import?view=reader", fields, cliapp.UploadedFile{Name: "document" + ext, Reader: bytes.NewReader(data)})
	if err != nil {
		return extractedDocument{}, fmt.Errorf("extract document text: %w", err)
	}
	var extracted extractedDocument
	if err = json.Unmarshal(raw, &extracted); err != nil || !validText(extracted.Text) {
		return extractedDocument{}, errors.New("no readable text extracted")
	}
	return extracted, nil
}

func verifyReaderAnalysis(raw json.RawMessage, text string) error {
	var result struct{ ReaderText string }
	if json.Unmarshal(raw, &result) != nil || result.ReaderText != strings.TrimSpace(text) {
		return errors.New("reader analysis did not match extracted document text")
	}
	return nil
}
