package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func getDotFilePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(home, ".gogitlocalstats"), nil
}

func configPath(path string) (string, error) {
	if path == "" {
		return getDotFilePath()
	}
	return expandHome(path)
}

func expandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") && !strings.HasPrefix(path, "~"+string(filepath.Separator)) {
		return path, nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if path == "~" {
		return home, nil
	}

	return filepath.Join(home, path[2:]), nil
}

func normalizePath(path string) (string, error) {
	expanded, err := expandHome(path)
	if err != nil {
		return "", err
	}

	// Abs also cleans the path.
	return filepath.Abs(expanded)
}

func parseFileLinesToSlice(filePath string) ([]string, error) {
	content, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var lines []string
	seen := make(map[string]bool)
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		lines = append(lines, line)
	}

	return lines, nil
}

func dumpStringsSliceToFile(repos []string, filePath string) error {
	content := strings.Join(repos, "\n")
	if len(repos) > 0 {
		content += "\n"
	}
	return os.WriteFile(filePath, []byte(content), 0o600)
}

func addNewSliceElementsToFile(filePath string, newRepos []string) error {
	existingRepos, err := parseFileLinesToSlice(filePath)
	if err != nil {
		return err
	}

	var repos []string
	seen := make(map[string]bool)
	for _, path := range append(existingRepos, newRepos...) {
		normalized, err := normalizePath(path)
		if err != nil {
			return fmt.Errorf("normalize repository path %q: %w", path, err)
		}
		if seen[normalized] {
			continue
		}
		seen[normalized] = true
		repos = append(repos, normalized)
	}

	return dumpStringsSliceToFile(repos, filePath)
}

func recursiveScanFolder(folder string, warnings io.Writer) ([]string, error) {
	root, err := normalizePath(folder)
	if err != nil {
		return nil, fmt.Errorf("normalize scan root %q: %w", folder, err)
	}

	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("scan root %q: %w", root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("scan root %q is not a directory", root)
	}

	var repositories []string
	if err := scanGitFolders(root, warnings, &repositories); err != nil {
		return nil, fmt.Errorf("scan root %q: %w", root, err)
	}
	return repositories, nil
}

func scan(folder, filePath string, out, warnings io.Writer) error {
	repositories, err := recursiveScanFolder(folder, warnings)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprint(out, "Found folders:\n\n"); err != nil {
		return err
	}
	for _, repository := range repositories {
		if _, err := fmt.Fprintln(out, repository); err != nil {
			return err
		}
	}

	if err := addNewSliceElementsToFile(filePath, repositories); err != nil {
		return err
	}
	_, err = fmt.Fprint(out, "\n\nSuccessfully added\n\n")
	return err
}

func listRepositories(filePath string, out io.Writer) error {
	repos, err := parseFileLinesToSlice(filePath)
	if err != nil {
		return err
	}
	if len(repos) == 0 {
		_, err := fmt.Fprintln(out, "No repositories tracked. Use -add <dir> to get started.")
		return err
	}
	_, err = fmt.Fprintln(out, strings.Join(repos, "\n"))
	return err
}

func removeRepository(filePath, path string, out io.Writer) error {
	target, err := normalizePath(path)
	if err != nil {
		return fmt.Errorf("normalize repository path %q: %w", path, err)
	}
	repos, err := parseFileLinesToSlice(filePath)
	if err != nil {
		return err
	}

	kept := repos[:0]
	for _, repo := range repos {
		normalized, err := normalizePath(repo)
		if err != nil {
			return fmt.Errorf("normalize repository path %q: %w", repo, err)
		}
		if normalized != target {
			kept = append(kept, repo)
		}
	}
	if len(kept) == len(repos) {
		_, err := fmt.Fprintf(out, "Repository not found: %s\n", target)
		return err
	}
	if err := dumpStringsSliceToFile(kept, filePath); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Removed repository: %s\n", target)
	return err
}

func pruneRepositories(filePath string, out io.Writer) error {
	repos, err := parseFileLinesToSlice(filePath)
	if err != nil {
		return err
	}

	kept := repos[:0]
	var pruned []string
	for _, repo := range repos {
		path, err := normalizePath(repo)
		if err != nil {
			return fmt.Errorf("normalize repository path %q: %w", repo, err)
		}
		// Match the directory and worktree-file markers used by discovery.
		marker, err := os.Lstat(filepath.Join(path, ".git"))
		switch {
		case errors.Is(err, os.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
			pruned = append(pruned, repo)
		case err != nil:
			return fmt.Errorf("check repository %q: %w", repo, err)
		case isGitMarker(marker.Mode()):
			kept = append(kept, repo)
		default:
			pruned = append(pruned, repo)
		}
	}
	if len(pruned) == 0 {
		_, err := fmt.Fprintln(out, "No repositories to prune.")
		return err
	}
	if err := dumpStringsSliceToFile(kept, filePath); err != nil {
		return err
	}
	for _, repo := range pruned {
		if _, err := fmt.Fprintf(out, "Pruned repository: %s\n", repo); err != nil {
			return err
		}
	}
	return nil
}

func isGitMarker(mode os.FileMode) bool {
	return mode.IsDir() || mode.IsRegular()
}

func scanGitFolders(folder string, warnings io.Writer, repositories *[]string) error {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if entry.Name() == ".git" && isGitMarker(entry.Type()) {
			*repositories = append(*repositories, folder)
			break
		}
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		switch entry.Name() {
		case ".git", "vendor", "node_modules":
			continue
		}

		path := filepath.Join(folder, entry.Name())
		if err := scanGitFolders(path, warnings, repositories); err != nil {
			fmt.Fprintf(warnings, "warning: %v\n", err)
		}
	}
	return nil
}
