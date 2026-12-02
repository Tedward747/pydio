package dao

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxPDFBytes       = 50 << 20
	maxPDFTextBytes   = 4 << 20
	maxPageImageBytes = 8 << 20
	maxOCRPages       = 100
	minNativePDFChars = 48
	pdfIndexTimeout   = 90 * time.Second
	ocrPageTimeout    = 10 * time.Second
)

var errPDFOutputLimit = errors.New("PDF extraction output limit exceeded")

// extractPDFText reads from a storage stream, never the original file on disk.
// A private temporary copy lets Poppler revisit individual pages for OCR.
func extractPDFText(ctx context.Context, input io.Reader) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, pdfIndexTimeout)
	defer cancel()

	file, err := os.CreateTemp("", "cells-index-*.pdf")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	size, copyErr := io.Copy(file, io.LimitReader(input, maxPDFBytes+1))
	closeErr := file.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return "", err
	}
	if size > maxPDFBytes {
		return "", errors.New("PDF exceeds the 50 MiB indexing limit")
	}

	raw, err := runPDFTool(ctx, nil, maxPDFTextBytes, "pdftotext", "-enc", "UTF-8", file.Name(), "-")
	if err != nil {
		return "", err
	}
	// pdftotext ends each page with a form feed, including image-only pages.
	pages := strings.Split(strings.TrimSuffix(string(raw), "\f"), "\f")
	var ocrErr error
	attempted := 0
	if len(raw) > 0 {
		for i, page := range pages {
			if hasEnoughNativePDFText(page) {
				continue
			}
			if ctx.Err() != nil {
				ocrErr = ctx.Err()
				break
			}
			if attempted == maxOCRPages {
				ocrErr = errors.New("PDF OCR page limit reached")
				break
			}
			attempted++
			text, err := extractScannedPDFPage(ctx, file.Name(), i+1)
			if err != nil {
				// One unreadable page should not discard the rest of the PDF.
				ocrErr = err
				continue
			}
			native, scanned := strings.TrimSpace(page), strings.TrimSpace(text)
			if scanned != "" && scanned != native {
				// Keep selectable text even if OCR misses or misreads it.
				pages[i] = strings.TrimSpace(native + "\n" + scanned)
			}
		}
	}

	result := strings.TrimSpace(strings.Join(pages, "\n"))
	if len(result) > maxPDFTextBytes {
		// Keep the index size bounded without splitting a UTF-8 character.
		end := maxPDFTextBytes
		for !utf8.RuneStart(result[end]) {
			end--
		}
		result = result[:end]
		ocrErr = errPDFOutputLimit
	}
	return result, ocrErr
}

// A page number, header or short stamp can be selectable on a scanned page.
// Treat sparse selectable text as a reason to try OCR, not to skip it.
func hasEnoughNativePDFText(page string) bool {
	count := 0
	for _, r := range page {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			count++
			if count >= minNativePDFChars {
				return true
			}
		}
	}
	return false
}

func extractScannedPDFPage(ctx context.Context, path string, page int) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, ocrPageTimeout)
	defer cancel()

	number := fmt.Sprint(page)
	image, err := runPDFTool(ctx, nil, maxPageImageBytes, "pdftoppm", "-f", number, "-l", number, "-singlefile", "-scale-to", "2500", "-gray", "-png", path)
	if err != nil {
		return "", err
	}
	text, err := runPDFTool(ctx, image, 256<<10, "tesseract", "stdin", "stdout", "-l", "eng")
	return string(text), err
}

type limitedPDFOutput struct {
	buffer bytes.Buffer
	limit  int
}

func (w *limitedPDFOutput) Write(p []byte) (int, error) {
	if len(p) > w.limit-w.buffer.Len() {
		return 0, errPDFOutputLimit
	}
	return w.buffer.Write(p)
}

func runPDFTool(ctx context.Context, input []byte, limit int, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = bytes.NewReader(input)
	if name == "tesseract" {
		cmd.Env = append(cmd.Environ(), "OMP_THREAD_LIMIT=1")
	}
	out := limitedPDFOutput{limit: limit}
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return out.buffer.Bytes(), nil
}
