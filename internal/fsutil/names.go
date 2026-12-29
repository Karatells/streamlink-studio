package fsutil

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Karatells/streamlink-studio/internal/httpx"
)

// ValidName checks one path segment typed by the user (file or folder name).
func ValidName(n string) error {
	if n == "" || n != strings.TrimSpace(n) {
		return httpx.BadRequest("invalid name")
	}
	if len(n) > 255 || !utf8.ValidString(n) || n == "." || n == ".." || strings.HasPrefix(n, ".") ||
		strings.ContainsAny(n, "/\\\x00") || strings.HasSuffix(n, ".") {
		return httpx.BadRequest("invalid name")
	}
	for _, r := range n {
		if r < 0x20 || r == 0x7f {
			return httpx.BadRequest("invalid name")
		}
	}
	return nil
}

// CleanRel validates a relative path inside the Saved tree ("" = the root).
func CleanRel(rel string) (string, error) {
	rel = strings.Trim(rel, "/")
	if rel == "" {
		return "", nil
	}
	for _, seg := range strings.Split(rel, "/") {
		if ValidName(seg) != nil {
			return "", httpx.BadRequest("invalid path")
		}
	}
	return rel, nil
}

// SafeJoin resolves rel below root and makes sure that neither the path nor a
// symlink in it leads outside root.
func SafeJoin(root, rel string) (string, error) {
	rel, err := CleanRel(rel)
	if err != nil {
		return "", err
	}
	abs := root
	if rel != "" {
		abs = filepath.Join(root, filepath.FromSlash(rel))
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	// resolve the deepest existing ancestor
	p := abs
	for {
		real, err := filepath.EvalSymlinks(p)
		if err == nil {
			if real != realRoot && !strings.HasPrefix(real, realRoot+string(filepath.Separator)) {
				return "", httpx.BadRequest("invalid path")
			}
			break
		}
		next := filepath.Dir(p)
		if next == p {
			return "", httpx.BadRequest("invalid path")
		}
		p = next
	}
	return abs, nil
}

// UniqueTarget returns a name that does not exist in dir yet ("a.mp4" -> "a_2.mp4").
func UniqueTarget(dir, name string, isDir bool) string {
	if !Exists(filepath.Join(dir, name)) {
		return name
	}
	ext := ""
	base := name
	if !isDir {
		ext = filepath.Ext(name)
		base = strings.TrimSuffix(name, ext)
	}
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s_%d%s", base, i, ext)
		if !Exists(filepath.Join(dir, cand)) {
			return cand
		}
	}
}

func Within(parent, child string) bool {
	return child == parent || strings.HasPrefix(child, parent+string(filepath.Separator))
}

var badChars = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]+`)

// Sanitize removes characters that are unsafe in file names.
func Sanitize(s string) string {
	s = badChars.ReplaceAllString(s, "_")
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, " .")
	r := []rune(s)
	if len(r) > 150 {
		s = string(r[:150])
	}
	if s == "" {
		s = "recording"
	}
	return s
}

// UniqueName returns name, or name_2, name_3... if it already exists in dir.
func UniqueName(dir, name string) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	cand := name
	for i := 2; ; i++ {
		// the name is taken if the same base exists in any media container
		taken := false
		for _, e := range mediaExts {
			if _, err := os.Stat(filepath.Join(dir, strings.TrimSuffix(cand, ext)+e)); err == nil {
				taken = true
				break
			}
		}
		if !taken {
			return cand
		}
		cand = base + "_" + strconv.Itoa(i) + ext
	}
}

var NameMu sync.Mutex

// ReserveName picks a free name (see uniqueName) and atomically creates an empty
// placeholder file for it, so concurrent jobs can never pick the same name.
// The placeholder gets the extension placeholderExt (e.g. ".ts" for recordings).
func ReserveName(dir, name, placeholderExt string) (string, error) {
	NameMu.Lock()
	defer NameMu.Unlock()
	n := UniqueName(dir, name)
	ph := strings.TrimSuffix(n, filepath.Ext(n)) + placeholderExt
	f, err := os.OpenFile(filepath.Join(dir, ph), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		return "", err
	}
	return n, f.Close()
}

var mediaExts = []string{".mp4", ".ts", ".mkv", ".flv", ".webm", ".m4v", ".mov"}

func IsMedia(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	for _, e := range mediaExts {
		if e == ext {
			return true
		}
	}
	return false
}

// SafeName validates a single path segment coming from the client.
func SafeName(name string) bool {
	return name != "" && name == filepath.Base(name) && !strings.HasPrefix(name, ".") &&
		!strings.ContainsAny(name, `/\`) && IsMedia(name)
}
