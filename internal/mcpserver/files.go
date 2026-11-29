package mcpserver

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultMaxFileBytes caps any local file read by MCP tools (32 MiB).
	DefaultMaxFileBytes int64 = 32 << 20
	// DefaultMaxMessageBytes caps one incoming JSON-RPC message line (32 MiB).
	DefaultMaxMessageBytes int64 = 32 << 20
)

type fileAccess struct {
	rootDir  string
	root     *os.Root
	maxBytes int64
}

func newFileAccess(rootDir string, maxBytes int64) (*fileAccess, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxFileBytes
	}
	fa := &fileAccess{maxBytes: maxBytes}
	if rootDir != "" {
		absRoot, err := filepath.Abs(rootDir)
		if err != nil {
			return nil, fmt.Errorf("resolve root directory %q: %w", rootDir, err)
		}
		root, err := os.OpenRoot(absRoot)
		if err != nil {
			return nil, fmt.Errorf("open root directory %q: %w", rootDir, err)
		}
		fa.rootDir = absRoot
		fa.root = root
	}
	return fa, nil
}

func (fa *fileAccess) Close() error {
	if fa == nil || fa.root == nil {
		return nil
	}
	return fa.root.Close()
}

func (fa *fileAccess) readFile(ctx context.Context, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("file path must be non-empty")
	}
	var (
		file *os.File
		err  error
	)
	if fa.root != nil {
		rel, relErr := fa.relativeToRoot(path)
		if relErr != nil {
			return nil, relErr
		}
		file, err = fa.root.Open(rel)
		if err != nil {
			return nil, fmt.Errorf("open %q: %w", path, err)
		}
	} else {
		file, err = os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("open %q: %w", path, err)
		}
	}
	defer file.Close()

	limited := io.LimitReader(file, fa.maxBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", path, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if int64(len(data)) > fa.maxBytes {
		return nil, fmt.Errorf("file %q exceeds maximum size of %d bytes", path, fa.maxBytes)
	}
	return data, nil
}

func (fa *fileAccess) relativeToRoot(path string) (string, error) {
	cleaned := filepath.Clean(path)
	var rel string
	if filepath.IsAbs(cleaned) {
		var err error
		rel, err = filepath.Rel(fa.rootDir, cleaned)
		if err != nil {
			return "", fmt.Errorf("path %q is outside configured root", path)
		}
	} else {
		rel = cleaned
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path %q escapes configured root", path)
	}
	return rel, nil
}
