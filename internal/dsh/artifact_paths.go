package dsh

import (
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

var (
	artifactLink   = regexp.MustCompile(`\]\(\s*(?:<([^>\n]+)>|([^)\s]+))`)
	artifactDrive  = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
	artifactScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
)

func artifactName(p string) string {
	return p[strings.LastIndexAny(p, "/\\")+1:]
}

// Explicit present calls may declare any filename. The looser create/link
// heuristics exclude source, configuration, Markdown and plain text.
func isArtifactPath(p string) bool {
	name := artifactName(p)
	i := strings.LastIndexByte(name, '.')
	if i <= 0 {
		return false
	}
	switch strings.ToLower(name[i+1:]) {
	case "png", "jpg", "jpeg", "gif", "webp", "bmp", "heic", "heif", "avif", "tif", "tiff", "ico", "svg",
		"pdf", "doc", "docx", "odt", "rtf", "pages", "wps", "epub", "xls", "xlsx", "ods", "csv", "tsv", "numbers", "et",
		"ppt", "pptx", "odp", "key", "dps", "zip", "tar", "gz", "tgz", "bz2", "xz", "7z", "rar", "zst", "apk",
		"mp3", "wav", "aac", "flac", "ogg", "opus", "amr", "m4a", "mid", "midi", "mp4", "mov", "webm", "mkv", "avi", "m4v", "3gp",
		"html", "htm", "mhtml", "ics", "vcf":
		return true
	}
	return false
}

// A Markdown target is URI-encoded. A plain path in a tool record is a
// filename and may contain literal percent escapes or boundary spaces.
func artifactPath(raw, cwd string, link bool) string {
	if raw == "" || strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, `\\`) {
		return ""
	}
	if link {
		if i := strings.IndexAny(raw, "?#"); i >= 0 {
			raw = raw[:i]
		}
	}
	p := raw
	if artifactScheme.MatchString(raw) && !artifactDrive.MatchString(raw) {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "file" || u.User != nil || (u.Host != "" && !strings.EqualFold(u.Host, "localhost")) {
			return ""
		}
		p = u.Path
	} else if link {
		var err error
		p, err = url.PathUnescape(raw)
		if err != nil {
			return ""
		}
	}
	if strings.TrimSpace(p) == "" || strings.HasPrefix(p, "//") || strings.HasPrefix(p, `\\`) || privacy.UnsafeLabel(p) || previewHidden.MatchString(p) {
		return ""
	}
	if artifactDrive.MatchString(p) {
		return p
	}
	if artifactScheme.MatchString(p) {
		return ""
	}
	if path.IsAbs(p) {
		return path.Clean(p)
	}
	if path.IsAbs(cwd) {
		p = path.Join(cwd, p)
		if privacy.UnsafeLabel(p) {
			return ""
		}
	}
	return p
}

func linkedArtifacts(reply, cwd string) []string {
	if !strings.Contains(reply, "](") {
		return nil
	}
	text := previewProse(previewHidden.ReplaceAllString(reply, " "))
	var out []string
	for _, m := range artifactLink.FindAllStringSubmatch(text, -1) {
		raw := strings.TrimSpace(m[1] + m[2])
		if p := artifactPath(raw, cwd, true); p != "" {
			out = append(out, p)
		}
	}
	return out
}
