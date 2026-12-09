package tools

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/unicode"
)

// Limits mirrored from ZCode's Read contract.
const (
	// readMaxFileBytes is the largest whole-file read returned inline. A
	// larger file must be read by range.
	readMaxFileBytes = 256 << 10
	// readMaxOutputTokens is the token budget of one read result.
	readMaxOutputTokens = 25_000
	// readDefaultMaxLines is the default line window.
	readDefaultMaxLines = 2000
	// readMaxOutputBytes is the absolute byte cap of the formatted result.
	readMaxOutputBytes = 8 << 20
	// editMaxFileBytes is the largest file Edit accepts.
	editMaxFileBytes = 1024 << 20
	// writeMaxFileBytes protects Write from a runaway value.
	writeMaxFileBytes = 1 << 30
)

// TextEncoding names a preserved source encoding.
type TextEncoding string

const (
	EncodingUTF8    TextEncoding = "utf-8"
	EncodingUTF8BOM TextEncoding = "utf-8-bom"
	EncodingUTF16LE TextEncoding = "utf-16le"
	EncodingUTF16BE TextEncoding = "utf-16be"
	EncodingGB18030 TextEncoding = "gb18030"
)

// TextFile is a decoded file plus everything needed to write it back in the
// same shape.
type TextFile struct {
	Text       string
	Encoding   TextEncoding
	LineEnding string // "\n" or "\r\n"
	Size       int64
	Mode       os.FileMode
	ModTime    int64 // unix nano, for staleness checks
}

var ErrBinaryFile = errors.New("file is binary")

// ReadTextFile reads and decodes a text file. A binary file returns
// ErrBinaryFile, which callers translate into a model-visible instruction.
func ReadTextFile(path string) (TextFile, error) {
	info, err := os.Stat(path)
	if err != nil {
		return TextFile{}, err
	}
	if info.IsDir() {
		return TextFile{}, fmt.Errorf("%s is a directory", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return TextFile{}, err
	}
	text, enc, err := decodeText(data)
	if err != nil {
		return TextFile{}, err
	}
	return TextFile{
		Text:       text,
		Encoding:   enc,
		LineEnding: detectLineEnding(text),
		Size:       info.Size(),
		Mode:       info.Mode(),
		ModTime:    info.ModTime().UnixNano(),
	}, nil
}

// decodeText detects the encoding of data and returns UTF-8 text. The detector
// prefers a BOM, then valid UTF-8, then UTF-16 by NUL pattern, then GB18030.
// Anything that still looks binary is rejected instead of being shown as mojibake.
func decodeText(data []byte) (string, TextEncoding, error) {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		body := data[3:]
		if !utf8.Valid(body) {
			return "", "", ErrBinaryFile
		}
		return string(body), EncodingUTF8BOM, nil
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		return decodeUTF16(data[2:], unicode.LittleEndian, EncodingUTF16LE)
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		return decodeUTF16(data[2:], unicode.BigEndian, EncodingUTF16BE)
	}
	if len(data) == 0 {
		return "", EncodingUTF8, nil
	}
	if utf8.Valid(data) {
		if looksBinary(data) {
			return "", "", ErrBinaryFile
		}
		return string(data), EncodingUTF8, nil
	}
	// A UTF-16 file saved without a BOM is common on Windows; the NUL
	// distribution is a reliable signal before trying a legacy code page.
	if enc, ok := sniffUTF16(data); ok {
		return decodeUTF16(data, enc, map[bool]TextEncoding{true: EncodingUTF16LE, false: EncodingUTF16BE}[enc == unicode.LittleEndian])
	}
	decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(data)
	if err == nil && !bytes.ContainsRune(decoded, utf8.RuneError) && !looksBinary(decoded) {
		return string(decoded), EncodingGB18030, nil
	}
	return "", "", ErrBinaryFile
}

func decodeUTF16(body []byte, endian unicode.Endianness, name TextEncoding) (string, TextEncoding, error) {
	if len(body)%2 != 0 {
		body = body[:len(body)-1]
	}
	decoded, err := unicode.UTF16(endian, unicode.IgnoreBOM).NewDecoder().Bytes(body)
	if err != nil {
		return "", "", ErrBinaryFile
	}
	if !utf8.Valid(decoded) {
		return "", "", ErrBinaryFile
	}
	return string(decoded), name, nil
}

// sniffUTF16 guesses endianness from where the zero bytes fall.
func sniffUTF16(data []byte) (unicode.Endianness, bool) {
	if len(data) < 4 {
		return false, false
	}
	var evenZero, oddZero int
	for i := 0; i < len(data); i++ {
		if data[i] != 0 {
			continue
		}
		if i%2 == 0 {
			evenZero++
		} else {
			oddZero++
		}
	}
	total := len(data) / 2
	switch {
	case oddZero > total/3 && evenZero < total/10:
		return unicode.LittleEndian, true
	case evenZero > total/3 && oddZero < total/10:
		return unicode.BigEndian, true
	}
	return false, false
}

// looksBinary reports a NUL or a high share of non-text control bytes.
func looksBinary(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	sample := data
	if len(sample) > 8000 {
		sample = sample[:8000]
	}
	control := 0
	for _, b := range sample {
		switch {
		case b == 0:
			return true
		case b < 0x09, b > 0x0D && b < 0x20, b == 0x7F:
			control++
		}
	}
	return control*100 > len(sample)*5
}

// EncodeText writes text back in the file's original encoding and line
// endings, so an edit never silently rewrites a whole file's bytes.
func EncodeText(text string, enc TextEncoding, lineEnding string) ([]byte, error) {
	text = applyLineEnding(text, lineEnding)
	switch enc {
	case EncodingUTF8BOM:
		return append([]byte{0xEF, 0xBB, 0xBF}, []byte(text)...), nil
	case EncodingUTF16LE:
		out, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().Bytes([]byte(text))
		return out, err
	case EncodingUTF16BE:
		out, err := unicode.UTF16(unicode.BigEndian, unicode.UseBOM).NewEncoder().Bytes([]byte(text))
		return out, err
	case EncodingGB18030:
		return simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(text))
	default:
		return []byte(text), nil
	}
}

func detectLineEnding(text string) string {
	crlf := strings.Count(text, "\r\n")
	lf := strings.Count(text, "\n") - crlf
	if crlf > lf {
		return "\r\n"
	}
	return "\n"
}

func toLF(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

func applyLineEnding(text, ending string) string {
	text = toLF(text)
	if ending == "\r\n" {
		return strings.ReplaceAll(text, "\n", "\r\n")
	}
	return text
}

// AtomicWrite replaces a file through a temporary sibling, so a crash never
// leaves a half-written file and a watcher never sees a truncated one.
func AtomicWrite(path string, data []byte, mode os.FileMode) error {
	if mode == 0 {
		mode = 0o644
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".veylo-write-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() {
		_ = os.Remove(name)
	}()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, mode); err != nil && !errors.Is(err, os.ErrPermission) {
		return err
	}
	return os.Rename(name, path)
}

// splitLines splits on LF after normalizing CRLF; the trailing empty element
// of a file that ends with a newline is kept, so writing the join back is
// lossless.
func splitLines(text string) []string {
	return strings.Split(toLF(text), "\n")
}

// joinLines is the inverse of splitLines.
func joinLines(lines []string) string {
	return strings.Join(lines, "\n")
}

func estimateTokens(text string) int {
	if text == "" {
		return 0
	}
	return len([]rune(text))/4 + 1
}

// truncateRunes cuts s to n runes without splitting one.
func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n])
}

// truncateBytes cuts s to at most n bytes on a rune boundary.
func truncateBytes(s string, n int) string {
	if n >= len(s) {
		return s
	}
	if n <= 0 {
		return ""
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func formatSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// levenshteinDistance is the edit distance used for "did you mean" hints.
func levenshteinDistance(a, b string) int {
	ar, br := []rune(a), []rune(b)
	if len(ar) == 0 {
		return len(br)
	}
	prev := make([]int, len(br)+1)
	cur := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		cur[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			cur[j] = min3(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(br)]
}

func min3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}

// isBinaryExtension lists formats no text tool should try to decode.
func isBinaryExtension(ext string) bool {
	switch ext {
	case ".7z", ".a", ".bin", ".bz2", ".class", ".dll", ".dmg", ".dylib",
		".exe", ".gz", ".jar", ".o", ".pyc", ".rar", ".so", ".tar", ".tgz",
		".wasm", ".zip", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp",
		".ico", ".pdf", ".mp3", ".mp4", ".mov", ".webm", ".mkv", ".avi",
		".woff", ".woff2", ".ttf", ".otf", ".eot", ".sqlite", ".db":
		return true
	}
	return false
}

// isBlockingDevicePath names device or process files that never terminate a
// read.
func isBlockingDevicePath(path string) bool {
	switch path {
	case "/dev/console", "/dev/fd/0", "/dev/fd/1", "/dev/fd/2", "/dev/full",
		"/dev/random", "/dev/stderr", "/dev/stdin", "/dev/stdout", "/dev/tty",
		"/dev/urandom", "/dev/zero":
		return true
	}
	return false
}

// validateReadablePath rejects a binary extension or a device file before any
// IO, so the model gets a usable instruction instead of a decode failure.
func validateReadablePath(path string) error {
	ext := strings.ToLower(filepath.Ext(path))
	if isBinaryExtension(ext) {
		return fmt.Errorf("This tool cannot read binary files. The file appears to be a binary %s file. Use a skill for this file type if one is available, or a shell command or script that can read the format.", ext)
	}
	if isBlockingDevicePath(strings.ToLower(path)) {
		return fmt.Errorf("Cannot read %q: this path names a device or process file that this tool does not read.", path)
	}
	return nil
}

// suggestSimilarFile finds the nearest name in the same directory for a
// not-found read or edit.
func suggestSimilarFile(path string) string {
	dir := filepath.Dir(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	target := filepath.Base(path)
	targetStem := strings.TrimSuffix(target, filepath.Ext(target))
	best := ""
	bestDistance := 4
	for _, entry := range entries {
		name := entry.Name()
		if name == target {
			continue
		}
		if strings.TrimSuffix(name, filepath.Ext(name)) == targetStem {
			return name
		}
		if d := levenshteinDistance(name, target); d < bestDistance {
			best, bestDistance = name, d
		}
	}
	return best
}

// readLineWindow returns lines [offset, offset+limit) from text, one-indexed,
// plus the total line count.
func readLineWindow(text string, offset, limit int) (window []string, start, total int) {
	lines := splitLines(text)
	total = len(lines)
	if total > 0 && lines[total-1] == "" {
		total--
	}
	if offset < 1 {
		offset = 1
	}
	start = offset - 1
	if start > total {
		return nil, start + 1, total
	}
	end := total
	if limit > 0 && start+limit < end {
		end = start + limit
	}
	if start >= len(lines) {
		return nil, start + 1, total
	}
	return lines[start:min(end, len(lines))], start + 1, total
}

// numberedLines renders lines in cat -n form. ZCode uses a tab between the
// number and the text, which is what the model is trained on.
func numberedLines(lines []string, startLine int) string {
	var b strings.Builder
	for i, line := range lines {
		fmt.Fprintf(&b, "%d\t%s\n", startLine+i, line)
	}
	return b.String()
}
