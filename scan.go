package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func getDotFilePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(home, ".gogitlocalstats"), nil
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

func scan(folder string) error {
	repositories, err := recursiveScanFolder(folder, os.Stderr)
	if err != nil {
		return err
	}
	fmt.Print("Found folders:\n\n")
	for _, repository := range repositories {
		fmt.Println(repository)
	}

	filePath, err := getDotFilePath()
	if err != nil {
		return err
	}
	if err := addNewSliceElementsToFile(filePath, repositories); err != nil {
		return err
	}
	fmt.Print("\n\nSuccessfully added\n\n")
	return nil
}

func scanGitFolders(folder string, warnings io.Writer, repositories *[]string) error {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if entry.Name() == ".git" && (entry.IsDir() || entry.Type().IsRegular()) {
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
