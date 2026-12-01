package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestParseFileLinesToSliceMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats")
	got, err := parseFileLinesToSlice(path)
	if err != nil || got != nil {
		t.Fatalf("parseFileLinesToSlice(%q) = %q, %v, want nil, nil", path, got, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat after reading missing file = %v, want file to remain absent", err)
	}
}

func TestParseFileLinesToSliceTrimsAndDeduplicates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats")
	writeScanTestFile(t, path, "  second repo \r\n\nfirst repo\n\tsecond repo\t\n \t\nthird repo")
	got, err := parseFileLinesToSlice(path)
	want := []string{"second repo", "first repo", "third repo"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("parseFileLinesToSlice(%q) = %q, %v, want %q, nil", path, got, err, want)
	}
}

func TestParseFileLinesToSliceReturnsReadError(t *testing.T) {
	path := t.TempDir()
	if _, err := parseFileLinesToSlice(path); err == nil {
		t.Fatalf("parseFileLinesToSlice(%q) succeeded for a directory", path)
	}
}

func TestDumpStringsSliceToFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats")
	want := []string{"second repo", "first repo"}
	if err := dumpStringsSliceToFile(want, path); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "second repo\nfirst repo\n" {
		t.Fatalf("file contents = %q, want both paths and a trailing newline", content)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); runtime.GOOS != "windows" && mode != 0o600 {
		t.Errorf("file permissions = %#o, want %#o", mode, 0o600)
	}
	got, err := parseFileLinesToSlice(path)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("parseFileLinesToSlice(%q) = %q, %v, want %q, nil", path, got, err, want)
	}
	if err := dumpStringsSliceToFile(nil, path); err != nil {
		t.Fatal(err)
	}
	content, err = os.ReadFile(path)
	if err != nil || len(content) != 0 {
		t.Fatalf("empty write left file contents %q, read error %v", content, err)
	}
}

func TestDumpStringsSliceToFileReturnsWriteError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "stats")
	if err := dumpStringsSliceToFile([]string{"repo"}, path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dumpStringsSliceToFile(%q) error = %v, want os.ErrNotExist", path, err)
	}
}

func TestAddNewSliceElementsToFileNormalizesAndDeduplicates(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	path := filepath.Join(root, "stats")
	first := filepath.Join(root, "first")
	second := filepath.Join(root, "second")
	third := filepath.Join(root, "third")
	writeScanTestFile(t, path, "first\n"+first+"\n"+second+"\n")

	secondAlias := strings.Join([]string{".", "other", "..", "second"}, string(filepath.Separator))
	if err := addNewSliceElementsToFile(path, []string{secondAlias, "third", third}); err != nil {
		t.Fatal(err)
	}
	got, err := parseFileLinesToSlice(path)
	want := []string{first, second, third}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("stored paths = %q, %v, want %q, nil", got, err, want)
	}
}

func TestRecursiveScanFolderFindsRepositoriesAndPrunesExcludedDirectories(t *testing.T) {
	root := t.TempDir()
	standard := filepath.Join(root, "standard")
	worktree := filepath.Join(root, "worktree")
	nested := filepath.Join(standard, "nested")
	makeScanTestDir(t, filepath.Join(standard, ".git", "hidden", ".git"))
	makeScanTestDir(t, filepath.Join(nested, ".git"))
	makeScanTestDir(t, worktree)
	writeScanTestFile(t, filepath.Join(worktree, ".git"), "gitdir: ../metadata\n")
	makeScanTestDir(t, filepath.Join(root, "vendor", "dependency", ".git"))
	makeScanTestDir(t, filepath.Join(standard, "node_modules", "dependency", ".git"))

	var warnings bytes.Buffer
	got, err := recursiveScanFolder(root, &warnings)
	want := []string{standard, nested, worktree}
	slices.Sort(got)
	slices.Sort(want)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("recursiveScanFolder(%q) = %q, %v, want %q, nil", root, got, err, want)
	}
	if warnings.Len() != 0 {
		t.Errorf("unexpected scan warnings: %s", &warnings)
	}
}

func TestRecursiveScanFolderNormalizesRelativePath(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	repo := filepath.Join(root, "repo")
	makeScanTestDir(t, filepath.Join(repo, ".git"))
	input := strings.Join([]string{".", "other", "..", "repo", ""}, string(filepath.Separator))

	var warnings bytes.Buffer
	got, err := recursiveScanFolder(input, &warnings)
	if want := []string{repo}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("recursiveScanFolder(%q) = %q, %v, want %q, nil", input, got, err, want)
	}
}

func TestExpandHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, test := range []struct{ input, want string }{
		{"~", home},
		{"~/repo", filepath.Join(home, "repo")},
		{"~relative", "~relative"},
	} {
		got, err := expandHome(test.input)
		if err != nil || got != test.want {
			t.Errorf("expandHome(%q) = %q, %v, want %q, nil", test.input, got, err, test.want)
		}
	}
}

func TestRecursiveScanFolderRejectsInvalidRoot(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file")
	writeScanTestFile(t, file, "not a directory")
	missing := filepath.Join(root, "missing")

	var warnings bytes.Buffer
	if _, err := recursiveScanFolder(missing, &warnings); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("recursiveScanFolder(%q) error = %v, want os.ErrNotExist", missing, err)
	}
	if _, err := recursiveScanFolder(file, &warnings); err == nil {
		t.Errorf("recursiveScanFolder(%q) succeeded for a file", file)
	}
}

func TestRecursiveScanFolderContinuesPastUnreadableSubdirectory(t *testing.T) {
	root := t.TempDir()
	blocked := filepath.Join(root, "blocked")
	makeScanTestDir(t, filepath.Join(blocked, "hidden", ".git"))
	if err := os.Chmod(blocked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(blocked, 0o755); err != nil {
			t.Error(err)
		}
	})
	if _, err := os.ReadDir(blocked); err == nil {
		t.Skip("the current user can read directories with mode 0000")
	} else if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("checking unreadable fixture: %v", err)
	}

	repo := filepath.Join(root, "repo")
	makeScanTestDir(t, filepath.Join(repo, ".git"))
	var warnings bytes.Buffer
	got, err := recursiveScanFolder(root, &warnings)
	if want := []string{repo}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("recursiveScanFolder(%q) = %q, %v, want %q, nil", root, got, err, want)
	}
	if !strings.Contains(warnings.String(), blocked) {
		t.Errorf("warning does not identify %q: %q", blocked, &warnings)
	}
}

func makeScanTestDir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeScanTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestConfigPathUsesDefaultAndExpandsHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, tt := range []struct{ input, want string }{
		{"", filepath.Join(home, ".gogitlocalstats")},
		{"~/repos", filepath.Join(home, "repos")},
		{"relative-repos", "relative-repos"},
	} {
		got, err := configPath(tt.input)
		if err != nil || got != tt.want {
			t.Errorf("configPath(%q) = %q, %v, want %q, nil", tt.input, got, err, tt.want)
		}
	}
}

func TestRemoveRepositoryMatchesLegacyAliases(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	config := filepath.Join(root, "stats")
	remove := filepath.Join(root, "remove")
	writeScanTestFile(t, config, "remove\nkeep\n"+remove+"\n~/remove\n")

	var out bytes.Buffer
	if err := removeRepository(config, "~/remove", &out); err != nil {
		t.Fatal(err)
	}
	if got, err := parseFileLinesToSlice(config); err != nil || !slices.Equal(got, []string{"keep"}) {
		t.Fatalf("repositories after removal = %q, %v, want [keep], nil", got, err)
	}
	if !strings.Contains(out.String(), remove) {
		t.Errorf("removal output lacks repository path: %q", &out)
	}
}

func TestPruneRepositoriesKeepsDirectoryAndFileMarkers(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	config := filepath.Join(root, "stats")
	makeScanTestDir(t, filepath.Join(root, "repo", ".git"))
	makeScanTestDir(t, filepath.Join(root, "worktree"))
	writeScanTestFile(t, filepath.Join(root, "worktree", ".git"), "gitdir: ../repo/.git/worktrees/worktree\n")
	makeScanTestDir(t, filepath.Join(root, "untracked"))
	writeScanTestFile(t, filepath.Join(root, "file"), "regular file")
	writeScanTestFile(t, config, "missing\nrepo\nuntracked\nfile\nworktree\n")

	var out bytes.Buffer
	if err := pruneRepositories(config, &out); err != nil {
		t.Fatal(err)
	}
	if got, err := parseFileLinesToSlice(config); err != nil || !slices.Equal(got, []string{"repo", "worktree"}) {
		t.Fatalf("repositories after prune = %q, %v, want [repo worktree], nil", got, err)
	}
	report := out.String()
	missing, untracked, file := strings.Index(report, "missing"), strings.Index(report, "untracked"), strings.Index(report, "file")
	if !(missing >= 0 && missing < untracked && untracked < file) {
		t.Errorf("prune output does not report removed paths in input order: %q", report)
	}
}

func TestPruneRepositoriesPreservesListOnPermissionError(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(root, "stats")
	blocked := filepath.Join(root, "blocked")
	makeScanTestDir(t, filepath.Join(blocked, ".git"))
	if err := os.Chmod(blocked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(blocked, 0o755); err != nil {
			t.Error(err)
		}
	})
	if _, err := os.Lstat(filepath.Join(blocked, ".git")); err == nil {
		t.Skip("the current user can access entries in directories with mode 0000")
	} else if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("checking inaccessible fixture: %v", err)
	}

	missing := filepath.Join(root, "missing")
	writeScanTestFile(t, config, missing+"\n"+blocked+"\n")
	var out bytes.Buffer
	if err := pruneRepositories(config, &out); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("prune error = %v, want os.ErrPermission", err)
	}
	if got, err := parseFileLinesToSlice(config); err != nil || !slices.Equal(got, []string{missing, blocked}) {
		t.Fatalf("repositories after failed prune = %q, %v, want original entries", got, err)
	}
	if out.Len() != 0 {
		t.Errorf("failed prune emitted output: %q", &out)
	}
}
