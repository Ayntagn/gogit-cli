package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
)

func isolateCLIConfig(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return home
}

func runCLI(t *testing.T, args ...string) string {
	t.Helper()
	var out, warnings bytes.Buffer
	if err := run(args, &out, &warnings); err != nil {
		t.Fatalf("run(%q): %v\nstderr: %s", args, err, &warnings)
	}
	if warnings.Len() > 0 {
		t.Errorf("run(%q) wrote to stderr: %s", args, &warnings)
	}
	return out.String()
}

func TestRunRepositoryManagement(t *testing.T) {
	home := isolateCLIConfig(t)
	t.Setenv("PATH", t.TempDir())
	root := filepath.Join(home, "projects")
	first := filepath.Join(root, "first")
	lost := filepath.Join(root, "lost")
	missing := filepath.Join(root, "missing")
	last := filepath.Join(root, "second")
	for _, path := range []string{first, lost, missing, last} {
		if _, err := git.PlainInit(path, false); err != nil {
			t.Fatal(err)
		}
	}

	config := filepath.Join(home, "repos")
	runWithConfig := func(args ...string) string {
		t.Helper()
		return runCLI(t, append([]string{"-config", "~/repos"}, args...)...)
	}

	if got := runWithConfig("-list"); !strings.Contains(got, "No repositories") {
		t.Errorf("missing config list = %q, want a friendly empty state", got)
	}
	if _, err := os.Stat(config); !os.IsNotExist(err) {
		t.Fatalf("list of missing config left a file or unexpected error: %v", err)
	}

	if got := runWithConfig("-add", "~/projects", "-email", "legacy@example.com"); !strings.Contains(got, "Successfully added") {
		t.Errorf("add = %q, want success message", got)
	}
	wantAll := strings.Join([]string{first, lost, missing, last}, "\n") + "\n"
	if got := runWithConfig("-list"); got != wantAll {
		t.Errorf("list after add = %q, want %q", got, wantAll)
	}

	alias := "~/projects/./first"
	if got := runWithConfig("-remove", alias); !strings.Contains(got, "Removed") || !strings.Contains(got, first) {
		t.Errorf("remove = %q, want removal of %q", got, first)
	}
	if got := runWithConfig("-remove", alias); !strings.Contains(got, "not found") {
		t.Errorf("repeat remove = %q, want not found message", got)
	}

	if err := os.Rename(filepath.Join(lost, ".git"), filepath.Join(lost, "old-metadata")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(missing, filepath.Join(home, "moved-repo")); err != nil {
		t.Fatal(err)
	}
	if got := runWithConfig("-prune"); !strings.Contains(got, lost) || !strings.Contains(got, missing) || strings.Contains(got, last) {
		t.Errorf("prune = %q, want only %q and %q removed", got, lost, missing)
	}
	if got := runWithConfig("-list"); got != last+"\n" {
		t.Errorf("list after prune = %q, want %q", got, last+"\n")
	}
	if got, err := os.ReadFile(config); err != nil || string(got) != last+"\n" {
		t.Errorf("selected config = %q, %v, want %q", got, err, last+"\n")
	}
	if _, err := os.Stat(filepath.Join(home, ".gogitlocalstats")); !os.IsNotExist(err) {
		t.Errorf("custom config action affected default config: %v", err)
	}
}

func TestRunUsesDefaultConfig(t *testing.T) {
	home := isolateCLIConfig(t)
	repo, _ := newStatsTestRepository(t)

	runCLI(t, "-add", repo)
	if got := runCLI(t, "-list"); got != repo+"\n" {
		t.Errorf("list from default config = %q, want %q", got, repo+"\n")
	}
	if got, err := os.ReadFile(filepath.Join(home, ".gogitlocalstats")); err != nil || string(got) != repo+"\n" {
		t.Errorf("default config = %q, %v, want %q", got, err, repo+"\n")
	}
}

func TestRunRejectsInvalidFlags(t *testing.T) {
	isolateCLIConfig(t)
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"-add", "repo", "-list"}, "mutually exclusive"},
		{[]string{"-add", "repo", "-remove", "repo"}, "mutually exclusive"},
		{[]string{"-add", "repo", "-prune"}, "mutually exclusive"},
		{[]string{"-list", "-remove", "repo"}, "mutually exclusive"},
		{[]string{"-list", "-prune"}, "mutually exclusive"},
		{[]string{"-remove", "repo", "-prune"}, "mutually exclusive"},
		{[]string{"-weeks", "0"}, "1..104"},
		{[]string{"-weeks", "-1"}, "1..104"},
		{[]string{"-weeks", "105"}, "1..104"},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			var out, stderr bytes.Buffer
			err := run(tt.args, &out, &stderr)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("run(%q) error = %v, want %q", tt.args, err, tt.want)
			}
			if out.Len() != 0 {
				t.Errorf("stdout = %q, want no output", &out)
			}
		})
	}
}

func TestRunMatchesMultipleEmails(t *testing.T) {
	home := isolateCLIConfig(t)
	t.Setenv("NO_COLOR", "1")
	repo, worktree := newStatsTestRepository(t)
	config := filepath.Join(home, "repos")
	writeScanTestFile(t, config, repo+"\n")
	writeScanTestFile(t, filepath.Join(home, ".gitconfig"), "[user]\nemail = other@example.com\n")

	now := time.Now()
	addStatsTestCommit(t, worktree, "first author", "A@EXAMPLE.COM", now)
	addStatsTestCommit(t, worktree, "second author", "b@example.com", now)
	addStatsTestCommit(t, worktree, "other author", "other@example.com", now)
	if got := runCLI(t, "-config", config, "-email", "a@example.com, B@Example.com"); !strings.Contains(got, "Summary: 2 commits") {
		t.Errorf("multi-email stats = %q, want two commits", got)
	}
}

func TestRunDetectsEmailWithoutGit(t *testing.T) {
	for _, tt := range []struct {
		name     string
		override bool
		explicit bool
	}{
		{name: "home config"},
		{name: "override with explicit empty email", override: true, explicit: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home := isolateCLIConfig(t)
			t.Setenv("PATH", t.TempDir())
			t.Setenv("NO_COLOR", "1")
			gitConfig := filepath.Join(home, ".gitconfig")
			if tt.override {
				writeScanTestFile(t, gitConfig, "[user]\nemail = wrong@example.com\n")
				gitConfig = filepath.Join(t.TempDir(), "global-config")
				t.Setenv("GIT_CONFIG_GLOBAL", gitConfig)
			} else {
				t.Setenv("GIT_CONFIG_GLOBAL", "")
			}
			writeScanTestFile(t, gitConfig, "[user]\nemail = \"Auto@Example.com\" # comment\n")
			repo, worktree := newStatsTestRepository(t)
			addStatsTestCommit(t, worktree, "auto author", "auto@example.com", time.Now())
			config := filepath.Join(home, "repos")
			writeScanTestFile(t, config, repo+"\n")

			args := []string{"-config", config}
			if tt.explicit {
				args = append(args, "-email", "")
			}
			if got := runCLI(t, args...); !strings.Contains(got, "Summary: 1 commits") {
				t.Errorf("auto email stats = %q, want one commit", got)
			}
		})
	}
}

func TestRunReportsMissingEmail(t *testing.T) {
	home := isolateCLIConfig(t)
	t.Setenv("PATH", t.TempDir())
	writeScanTestFile(t, filepath.Join(home, ".gitconfig"), "[user]\nname = Fixture\n")
	var out, stderr bytes.Buffer
	err := run([]string{"-config", filepath.Join(home, "repos")}, &out, &stderr)
	if err == nil || !strings.Contains(err.Error(), "-email") || !strings.Contains(err.Error(), "git config --global user.email") {
		t.Errorf("missing email error = %v, want instructions for both ways to provide an email", err)
	}
	if out.Len() > 0 {
		t.Errorf("stdout = %q, want no heatmap for missing email", &out)
	}
}

func TestRunNoColorPreservesAlignment(t *testing.T) {
	home := isolateCLIConfig(t)
	config := filepath.Join(home, "repos")
	repo, worktree := newStatsTestRepository(t)
	addStatsTestCommit(t, worktree, "one contribution", "fixture@example.com", time.Now())
	writeScanTestFile(t, config, repo+"\n")

	for _, tt := range []struct {
		weeks string
		width int
	}{{"1", 13}, {"104", 425}} {
		t.Run(tt.weeks+" weeks", func(t *testing.T) {
			args := []string{"-config", config, "-email", "fixture@example.com", "-weeks", tt.weeks}
			t.Setenv("NO_COLOR", "")
			if colored := runCLI(t, args...); !strings.Contains(colored, "\033[") {
				t.Fatal("default heatmap is missing ANSI colors")
			}

			for _, mode := range []struct {
				name  string
				env   string
				flags []string
			}{
				{name: "flag", flags: []string{"-no-color"}},
				{name: "environment", env: "1"},
			} {
				t.Run(mode.name, func(t *testing.T) {
					t.Setenv("NO_COLOR", mode.env)
					plain := runCLI(t, append(args, mode.flags...)...)
					if strings.Contains(plain, "\033[") {
						t.Errorf("plain heatmap contains an ANSI escape: %q", plain)
					}
					lines := strings.Split(strings.TrimSuffix(plain, "\n"), "\n")
					if len(lines) != 9 {
						t.Fatalf("output has %d lines, want a header, seven rows and summary", len(lines))
					}
					for i, line := range lines[:8] {
						if len(line) != tt.width {
							t.Errorf("heatmap line %d has width %d, want %d", i+1, len(line), tt.width)
						}
					}
				})
			}
		})
	}
}

func TestHeatmapColorPreservesText(t *testing.T) {
	now := time.Date(2026, time.June, 10, 12, 0, 0, 0, time.UTC)
	grid := calendarGrid{{0, 1, 5, 10, 100, 999, 1000}, {1, 0, 3, 1}}
	var colored, plain bytes.Buffer
	if err := printCommitsStats(&colored, now, grid, true); err != nil {
		t.Fatal(err)
	}
	if err := printCommitsStats(&plain, now, grid, false); err != nil {
		t.Fatal(err)
	}
	colors := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	if want := colors.ReplaceAllString(colored.String(), ""); plain.String() != want {
		t.Errorf("plain heatmap = %q, want %q", &plain, want)
	}
}
