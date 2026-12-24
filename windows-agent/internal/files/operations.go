package files

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func Rename(policy *Policy, rawPath, newName string) (string, error) {
	if newName == "" || strings.ContainsAny(newName, `/\:*?"<>|`) {
		return "", fmt.Errorf("invalid new name")
	}
	src, err := policy.ValidatePath(rawPath)
	if err != nil {
		return "", err
	}
	if policy.IsRootPath(src) {
		return "", fmt.Errorf("cannot rename an authorized root directory")
	}
	dstRaw := filepath.Join(filepath.Dir(src), newName)
	dst, err := policy.ValidatePath(dstRaw)
	if err != nil {
		return "", err
	}
	if err := os.Rename(src, dst); err != nil {
		return "", fmt.Errorf("rename failed: %w", err)
	}
	return dst, nil
}

func Move(policy *Policy, rawSrc, rawDst string, overwrite bool) (string, error) {
	src, err := policy.ValidatePath(rawSrc)
	if err != nil {
		return "", err
	}
	if policy.IsRootPath(src) {
		return "", fmt.Errorf("cannot move an authorized root directory")
	}
	dst, err := policy.ValidatePath(rawDst)
	if err != nil {
		return "", err
	}
	if !overwrite {
		if _, err := os.Stat(dst); err == nil {
			dst = resolveDuplicatePath(dst)
		}
	}
	if err := os.Rename(src, dst); err == nil {
		return dst, nil
	}
	// Cross-volume move fallback: copy then delete
	if _, err := Copy(policy, src, dst, overwrite); err != nil {
		return "", err
	}
	if err := os.RemoveAll(src); err != nil {
		return "", fmt.Errorf("move cleanup failed: %w", err)
	}
	return dst, nil
}

func Copy(policy *Policy, rawSrc, rawDst string, overwrite bool) (string, error) {
	src, err := policy.ValidatePath(rawSrc)
	if err != nil {
		return "", err
	}
	dst, err := policy.ValidatePath(rawDst)
	if err != nil {
		return "", err
	}
	if !overwrite {
		if _, err := os.Stat(dst); err == nil {
			dst = resolveDuplicatePath(dst)
		}
	}

	info, err := os.Lstat(src)
	if err != nil {
		return "", fmt.Errorf("stat source: %w", err)
	}
	if info.IsDir() {
		if err := copyDir(src, dst); err != nil {
			return "", err
		}
		return dst, nil
	}
	if err := copyFile(src, dst); err != nil {
		return "", err
	}
	return dst, nil
}

func Delete(policy *Policy, rawPath string, confirm bool) error {
	if !confirm {
		return fmt.Errorf("delete requires explicit confirmation")
	}
	if !policy.AllowDelete {
		return fmt.Errorf("delete disabled by policy")
	}
	target, err := policy.ValidatePath(rawPath)
	if err != nil {
		return err
	}
	if policy.IsRootPath(target) {
		return fmt.Errorf("cannot delete an authorized root directory")
	}
	return os.RemoveAll(target)
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

func copyDir(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		s := filepath.Join(src, e.Name())
		d := filepath.Join(dst, e.Name())
		if e.IsDir() {
			if err := copyDir(s, d); err != nil {
				return err
			}
		} else {
			if err := copyFile(s, d); err != nil {
				return err
			}
		}
	}
	return nil
}

func resolveDuplicatePath(path string) string {
	dir := filepath.Dir(path)
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(filepath.Base(path), ext)
	for i := 1; i < 10000; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return path
}
