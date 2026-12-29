package share

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	bodyVersion = 2
	schema      = 1
	maxFile     = 4 << 20
	maxBody     = 16 << 20
	maxEntries  = 20000
	maxText     = 400000
	maxToolText = 64000
)

var (
	invalid   = errors.New("share/invalid")
	tooLarge  = errors.New("share/too-large")
	newer     = errors.New("share/newer")
	wrongKind = errors.New("share/kind")
	review    = errors.New("share/review")
)

// The original codec uses six bytes of the digest for JSON, nine for images.
// These are integrity checks. A matching digest never grants execution rights.
func checksum(data []byte, size int) string {
	hash := sha256.Sum256(data)
	return base64.RawURLEncoding.EncodeToString(hash[:size])
}

func encodeCode(body []byte) (string, error) {
	if len(body) > maxBody {
		return "", tooLarge
	}
	var compressed bytes.Buffer
	w, err := flate.NewWriter(&compressed, flate.BestCompression)
	if err != nil {
		return "", invalid
	}
	if _, err = w.Write(body); err != nil || w.Close() != nil {
		return "", invalid
	}
	if base64.RawURLEncoding.EncodedLen(compressed.Len())+9 > maxFile {
		return "", tooLarge
	}
	return base64.RawURLEncoding.EncodeToString(compressed.Bytes()) + "." + checksum(body, 6), nil
}

func decodeCode(code string) ([]byte, error) {
	return decodeCodeLimit(code, maxBody)
}

func decodeCodeLimit(code string, limit int) ([]byte, error) {
	data, sum, ok := strings.Cut(strings.TrimSpace(code), ".")
	if !ok || data == "" || len(sum) != 8 || strings.ContainsAny(data, "\n\r") {
		return nil, invalid
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(data)
	if err != nil {
		return nil, invalid
	}
	source := bytes.NewReader(raw)
	z := flate.NewReader(source)
	defer z.Close()
	body, err := io.ReadAll(io.LimitReader(z, int64(limit)+1))
	if len(body) > limit {
		return nil, tooLarge
	}
	if err != nil || source.Len() != 0 || !utf8.Valid(body) || sum != checksum(body, 6) {
		return nil, invalid
	}
	return body, nil
}

// Decode accepts a complete .dshgo envelope, never a link, a bare code or an
// HTML page. Only the checksummed body determines its type and display title.
func Decode(file []byte) (*Replay, error) {
	if len(file) > maxFile {
		return nil, tooLarge
	}
	if !utf8.Valid(file) {
		return nil, invalid
	}
	header := asObject(file)
	if _, err := strconv.Atoi(string(header["dshgo"])); err != nil {
		return nil, invalid
	}
	body, err := decodeCode(text(header["code"]))
	if err != nil {
		return nil, err
	}
	replay, err := readBody(body)
	if err != nil {
		return nil, err
	}
	replay.Assets = readAssets(header["assets"], replay.Entries)
	return replay, nil
}

func readAssets(raw json.RawMessage, entries []Entry) map[string]Asset {
	assets := make(map[string]Asset)
	wanted := make(map[string]bool)
	for _, e := range entries {
		for _, img := range e.Images {
			wanted[img.ID] = true
		}
	}
	if len(wanted) == 0 {
		return assets
	}
	for id, raw := range asObject(raw) {
		if !wanted[id] {
			continue
		}
		a := asObject(raw)
		kind := text(a["type"])
		switch kind {
		case "image/png", "image/jpeg", "image/webp", "image/gif":
		default:
			continue
		}
		data, err := base64.StdEncoding.DecodeString(text(a["data"]))
		if err != nil || checksum(data, 9) != id || http.DetectContentType(data) != kind {
			continue
		}
		assets[id] = Asset{Type: kind, Data: base64.StdEncoding.EncodeToString(data), W: number(a["w"]), H: number(a["h"])}
	}
	return assets
}

// DecodeDocument accepts only a file envelope. A pasted code remains an
// explicit option of the settings tool, never a system file-open request.
func DecodeDocument(file []byte) (*Replay, *Profile, error) {
	if len(file) > maxFile {
		return nil, nil, tooLarge
	}
	file = bytes.TrimPrefix(file, []byte("\ufeff"))
	replay, err := Decode(file)
	if !errors.Is(err, wrongKind) {
		return replay, nil, err
	}
	// A profile has tighter limits for both code and expanded JSON, and a
	// separate allowlist. Never use the unauthenticated header's kind.
	profile, err := DecodeProfile(file)
	return nil, profile, err
}
