package media

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestLocalStorage_KeysNeverLeaveTheRoot is the invariant that matters, and it is not the one I
// first wrote. A key like "../../etc/passwd" is not refused — filepath.Clean("/"+key) collapses it
// to "/etc/passwd" and Join puts it back under the root as root/etc/passwd. The file it names does
// not exist and cannot be reached, so refusing it would be theatre. What must hold for every key,
// hostile or not, is that the resolved path stays inside the root. That is what this checks.
func TestLocalStorage_KeysNeverLeaveTheRoot(t *testing.T) {
	root := t.TempDir()
	ls := &LocalStorage{rootDir: root}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{
		"products/a.jpg",
		"../../etc/passwd",
		"../outside.txt",
		"a/../../b",
		"/etc/passwd",
		"....//....//etc/passwd",
		"",
	} {
		p, err := ls.objectPath(key)
		if err != nil {
			continue // refused is also safe
		}
		rel, relErr := filepath.Rel(absRoot, p)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Fatalf("key %q resolved to %q, outside root %q", key, p, absRoot)
		}
	}
}
