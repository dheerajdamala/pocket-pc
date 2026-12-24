package files

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const fileAttributeReparsePoint = 0x0400

// Policy defines the explicit filesystem access boundary for remote file operations.
type Policy struct {
	AllowedRoots     []string
	BlockedPaths     []string
	MaxFileSizeBytes int64
	AllowDelete      bool
	AllowSymlinks    bool
}

// DefaultPolicy restricts access to the current user's profile directory and blocks system paths.
func DefaultPolicy() Policy {
	home, err := os.UserHomeDir()
	var roots []string
	if err == nil && home != "" {
		roots = append(roots, home)
	}
	return Policy{
		AllowedRoots: roots,
		BlockedPaths: []string{
			`C:\Windows`,
			`C:\Program Files`,
			`C:\Program Files (x86)`,
			`C:\ProgramData`,
		},
		MaxFileSizeBytes: 4 * 1024 * 1024 * 1024, // 4 GiB default limit
		AllowDelete:      true,
		AllowSymlinks:    false,
	}
}

// ValidatePath canonicalizes rawPath, resolves existing symlinks/junctions, and enforces Policy.
func (p *Policy) ValidatePath(rawPath string) (string, error) {
	if strings.TrimSpace(rawPath) == "" {
		return "", fmt.Errorf("empty path")
	}
	if strings.ContainsRune(rawPath, 0) {
		return "", fmt.Errorf("invalid null byte in path")
	}

	abs, err := filepath.Abs(filepath.Clean(rawPath))
	if err != nil {
		return "", fmt.Errorf("invalid path: %w", err)
	}

	// Resolve symlinks on the deepest existing ancestor to prevent symlink/junction escapes
	// even when creating a new file or directory inside a symlinked folder.
	resolved, err := resolveWithAncestor(abs)
	if err != nil {
		return "", fmt.Errorf("path resolution failed: %w", err)
	}

	if !p.AllowSymlinks {
		if err := checkNoReparsePoints(abs); err != nil {
			return "", err
		}
		if err := checkNoReparsePoints(resolved); err != nil {
			return "", err
		}
	}

	for _, blocked := range p.BlockedPaths {
		bAbs, err := filepath.Abs(filepath.Clean(blocked))
		if err == nil && isWithinRoot(resolved, bAbs) {
			return "", fmt.Errorf("access denied: protected system path")
		}
	}

	if len(p.AllowedRoots) == 0 {
		return "", fmt.Errorf("access denied: no allowed roots configured")
	}

	for _, root := range p.AllowedRoots {
		rAbs, err := filepath.Abs(filepath.Clean(root))
		if err != nil {
			continue
		}
		rResolved, err := resolveWithAncestor(rAbs)
		if err != nil {
			rResolved = rAbs
		}
		if isWithinRoot(resolved, rResolved) {
			return resolved, nil
		}
	}

	return "", fmt.Errorf("access denied: path outside authorized directories")
}

func (p *Policy) IsRootPath(canonicalPath string) bool {
	for _, root := range p.AllowedRoots {
		rAbs, err := filepath.Abs(filepath.Clean(root))
		if err != nil {
			continue
		}
		rResolved, err := resolveWithAncestor(rAbs)
		if err != nil {
			rResolved = rAbs
		}
		if strings.EqualFold(filepath.Clean(canonicalPath), filepath.Clean(rResolved)) {
			return true
		}
	}
	return false
}

func isWithinRoot(target, root string) bool {
	t := strings.ToLower(filepath.Clean(target))
	r := strings.ToLower(filepath.Clean(root))
	if t == r {
		return true
	}
	if !strings.HasSuffix(r, string(filepath.Separator)) {
		r += string(filepath.Separator)
	}
	return strings.HasPrefix(t, r)
}

func resolveWithAncestor(abs string) (string, error) {
	cur := abs
	var tail []string
	for {
		if _, err := os.Lstat(cur); err == nil {
			realBase, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return "", err
			}
			for i := len(tail) - 1; i >= 0; i-- {
				realBase = filepath.Join(realBase, tail[i])
			}
			return filepath.Clean(realBase), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs), nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func checkNoReparsePoints(abs string) error {
	cur := abs
	for {
		ptr, err := syscall.UTF16PtrFromString(cur)
		if err == nil {
			attrs, err := syscall.GetFileAttributes(ptr)
			if err == nil && (attrs&fileAttributeReparsePoint) != 0 {
				return fmt.Errorf("access denied: symbolic link or junction not permitted (%s)", cur)
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return nil
}
