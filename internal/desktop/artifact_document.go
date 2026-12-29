package desktop

import (
	"context"
	"io"
	"os"
	"path"
	"strings"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

// OpenArtifact lets iOS preview a document or present its app chooser.
// Never fall back from preview to a different disclosure without a user action.
func (s *Service) OpenArtifact(ctx context.Context, id, scope string, endSeq int64, name string, chooser bool) error {
	if s.openDoc == nil {
		return errArtifactUnavailable
	}
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	ext := strings.ToLower(path.Ext(base))
	switch ext {
	case ".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx":
	default:
		return errArtifactUnavailable
	}
	return s.withArtifact(ctx, id, scope, endSeq, name, func(ctx context.Context, c *dsh.Client) error {
		return s.openDoc(ctx, base, chooser, func(target string) error {
			if _, err := saveDownload(ctx, c, id, name, target); err != nil {
				return err
			}
			return documentHeader(target, ext)
		})
	})
}

// Reject a renamed text file before bypassing the masked text preview.
// Quick Look decides whether it can actually render the document.
func documentHeader(file, ext string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	var header [8]byte
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return errArtifactUnavailable
	}
	switch {
	case ext == ".pdf":
		if string(header[:5]) == "%PDF-" {
			return nil
		}
	case string(header[:]) == "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1":
		// Includes encrypted Office Open XML documents.
		return nil
	case strings.HasSuffix(ext, "x") && string(header[:4]) == "PK\x03\x04":
		return nil
	}
	return errArtifactUnavailable
}
