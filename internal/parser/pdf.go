package parser

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// PDFToTextExtractor shells out to poppler's `pdftotext` CLI for reliable table layout extraction.
type PDFToTextExtractor struct {
	Binary  string
	Timeout time.Duration
}

// NewPDFToTextExtractor creates a PDFToTextExtractor using the given binary path (defaults to "pdftotext").
func NewPDFToTextExtractor(binary string) *PDFToTextExtractor {
	if strings.TrimSpace(binary) == "" {
		binary = "pdftotext"
	}
	return &PDFToTextExtractor{
		Binary:  binary,
		Timeout: 30 * time.Second,
	}
}

// ExtractText writes pdfBytes to a secure temp file and runs `pdftotext -layout -nopgbrk [-upw <password>] <file> -`.
func (e *PDFToTextExtractor) ExtractText(ctx context.Context, pdfBytes []byte, password string) (string, error) {
	tmp, err := os.CreateTemp("", "statement-*.pdf")
	if err != nil {
		return "", fmt.Errorf("create temp pdf: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	if _, err := tmp.Write(pdfBytes); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("write temp pdf: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close temp pdf: %w", err)
	}

	args := []string{"-layout", "-nopgbrk"}
	if password != "" {
		args = append(args, "-upw", password)
	}
	args = append(args, tmpPath, "-")

	runCtx, cancel := context.WithTimeout(ctx, e.Timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, e.Binary, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		errMsg := strings.ToLower(stderr.String())
		if strings.Contains(errMsg, "incorrect password") {
			if password == "" {
				return "", ErrPDFPasswordRequired
			}
			return "", ErrPDFIncorrectPassword
		}
		return "", fmt.Errorf("pdftotext failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}
