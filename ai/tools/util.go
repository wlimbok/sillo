package tools

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wlimbok/sillo/ai/spec"
)

func splitLines(text string) []string {
	if text == "" {
		return []string{}
	}
	endsWithNewline := strings.HasSuffix(text, "\n")
	lines := strings.Split(text, "\n")
	if endsWithNewline {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func decodeToolArgs(input string, dest any) error {
	decoder := json.NewDecoder(strings.NewReader(input))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	if decoder.More() {
		return fmt.Errorf("invalid arguments: extra data")
	}
	return nil
}

func toolError(err error) []spec.Part {
	return textResult("error: " + err.Error())
}

func textResult(content string) []spec.Part {
	return []spec.Part{{Type: spec.TextMessage, Content: content}}
}

func isNotebook(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".ipynb")
}

func isPDF(path string, data []byte) bool {
	return strings.EqualFold(filepath.Ext(path), ".pdf") || bytes.HasPrefix(data, []byte("%PDF-"))
}

func isImage(path string, data []byte) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	kind := http.DetectContentType(data)
	return strings.HasPrefix(kind, "image/")
}

func readImage(path string, data []byte) []spec.Part {
	kind := http.DetectContentType(data)
	if !strings.HasPrefix(kind, "image/") {
		kind = mime.TypeByExtension(filepath.Ext(path))
	}
	return []spec.Part{{Type: spec.ImageMessage, Content: "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(data)}}
}

func readPDF(data []byte, pages string) []spec.Part {
	if strings.TrimSpace(pages) == "" {
		return toolError(fmt.Errorf("pages is required for a PDF"))
	}
	if _, _, err := parsePageRange(pages); err != nil {
		return toolError(err)
	}
	return []spec.Part{{Type: spec.FileMessage, Content: "data:application/pdf;base64," + base64.StdEncoding.EncodeToString(data)}}
}

func parsePageRange(value string) (int, int, error) {
	parts := strings.Split(value, "-")
	if len(parts) > 2 {
		return 0, 0, fmt.Errorf("invalid pages")
	}
	start, err := strconv.Atoi(parts[0])
	if err != nil || start < 1 {
		return 0, 0, fmt.Errorf("invalid pages")
	}
	end := start
	if len(parts) == 2 {
		end, err = strconv.Atoi(parts[1])
		if err != nil || end < start {
			return 0, 0, fmt.Errorf("invalid pages")
		}
	}
	return start, end, nil
}

func readNotebook(data []byte) []spec.Part {
	var notebook struct {
		Cells []struct {
			CellType string `json:"cell_type"`
			Source   any    `json:"source"`
		} `json:"cells"`
	}
	if err := json.Unmarshal(data, &notebook); err != nil {
		return toolError(fmt.Errorf("invalid notebook: %w", err))
	}
	var b strings.Builder
	for i, cell := range notebook.Cells {
		fmt.Fprintf(&b, "cell %d %s\n%s\n", i+1, cell.CellType, notebookSource(cell.Source))
	}
	return textResult(b.String())
}

func notebookSource(source any) string {
	switch value := source.(type) {
	case string:
		return value
	case []any:
		var b strings.Builder
		for _, item := range value {
			fmt.Fprint(&b, item)
		}
		return b.String()
	default:
		return ""
	}
}

func resolveAllowedPath(roots []string, name string, allowMissing bool) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("file_path is required")
	}
	if !filepath.IsAbs(name) {
		return "", fmt.Errorf("file_path must be an absolute path")
	}
	resolvedRoots := make([]string, 0, len(roots))
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			return "", err
		}
		rootResolved, err := filepath.EvalSymlinks(rootAbs)
		if err != nil {
			return "", err
		}
		resolvedRoots = append(resolvedRoots, rootResolved)
	}
	full := filepath.Clean(name)
	existing, rest, err := existingAncestor(full)
	if err != nil && !os.IsNotExist(err) && err.Error() != "path not found" {
		return "", err
	}
	if existing == "" {
		if !allowMissing {
			return "", fmt.Errorf("path not found")
		}
		if len(resolvedRoots) > 0 && !insideAny(resolvedRoots, full) {
			return "", fmt.Errorf("path is not allowed")
		}
		return full, nil
	}
	resolved, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return "", err
	}
	if len(resolvedRoots) > 0 && !insideAny(resolvedRoots, resolved) {
		return "", fmt.Errorf("path is not allowed")
	}
	if rest == "" {
		return resolved, nil
	}
	if !allowMissing {
		return "", os.ErrNotExist
	}
	final := filepath.Clean(filepath.Join(resolved, rest))
	if len(resolvedRoots) > 0 && !insideAny(resolvedRoots, final) {
		return "", fmt.Errorf("path is not allowed")
	}
	return final, nil
}

func existingAncestor(path string) (existing string, rest string, err error) {
	var pending []string
	current := path
	for {
		_, statErr := os.Lstat(current)
		if statErr == nil {
			return current, filepath.Join(pending...), nil
		}
		if !os.IsNotExist(statErr) {
			return "", "", statErr
		}
		base := filepath.Base(current)
		pending = append([]string{base}, pending...)
		parent := filepath.Dir(current)
		if parent == current {
			return "", "", fmt.Errorf("path not found")
		}
		current = parent
	}
}

func insideAny(roots []string, path string) bool {
	for _, root := range roots {
		if pathInside(root, path) {
			return true
		}
	}
	return false
}

func pathInside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
