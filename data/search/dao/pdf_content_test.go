package dao

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestExtractPDFTextMixedPages(t *testing.T) {
	for _, name := range []string{"pdftotext", "pdftoppm", "tesseract"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("missing PDF indexing dependency: %s", name)
		}
	}

	pdf, err := os.Open("testdata/search-mixed.pdf")
	if err != nil {
		t.Fatal(err)
	}
	defer pdf.Close()

	text, err := extractPDFText(context.Background(), pdf)
	if err != nil {
		t.Fatal(err)
	}

	first := strings.Index(text, "NATIVE TEXT ANCHOR")
	scanned := strings.Index(text, "SCANNED ORCHARD")
	footer := strings.Index(text, "Page 3 of 4")
	withFooter := strings.Index(text, "SCANNED BLUEBERRY")
	last := strings.Index(text, "FINAL TEXT ANCHOR")
	if first < 0 || scanned <= first || footer <= scanned || withFooter <= footer || last <= withFooter {
		t.Fatalf("expected native and OCR text in page order, got %q", text)
	}
}

func TestExtractPDFTextRejectsOversize(t *testing.T) {
	r := io.LimitReader(repeatingPDFInput{}, maxPDFBytes+1)
	text, err := extractPDFText(context.Background(), r)
	if err == nil || text != "" || !strings.Contains(err.Error(), "50 MiB") {
		t.Fatalf("oversize file: text = %q, error = %v", text, err)
	}
}

type repeatingPDFInput struct{}

func (repeatingPDFInput) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}
