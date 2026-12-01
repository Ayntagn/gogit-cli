package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func TestPrintCell(t *testing.T) {
	for _, tt := range []struct {
		name  string
		count int
		want  string
	}{
		{"zero", 0, "\033[0;37;30m  - \033[0m"},
		{"one", 1, "\033[1;30;47m  1 \033[0m"},
		{"five", 5, "\033[1;30;43m  5 \033[0m"},
		{"ten", 10, "\033[1;30;42m 10 \033[0m"},
		{"ninety-nine", 99, "\033[1;30;42m 99 \033[0m"},
		{"one hundred", 100, "\033[1;30;42m100 \033[0m"},
		{"nine hundred ninety-nine", 999, "\033[1;30;42m999 \033[0m"},
		{"one thousand", 1000, "\033[1;30;42m999+\033[0m"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			printCell(&out, tt.count, false, true)
			if got := out.String(); got != tt.want {
				t.Errorf("printCell(%d) = %q, want %q", tt.count, got, tt.want)
			}
		})
	}
}

func TestCountDaysSinceDateAcrossDST(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name string
		now  time.Time
		date time.Time
		want int
	}{
		{
			"spring forward across two dates in less than 24 hours",
			time.Date(2024, time.March, 11, 0, 15, 0, 0, loc),
			time.Date(2024, time.March, 9, 23, 30, 0, 0, loc),
			2,
		},
		{
			"fall back across one date in more than 24 hours",
			time.Date(2024, time.November, 4, 0, 15, 0, 0, loc),
			time.Date(2024, time.November, 3, 0, 30, 0, 0, loc),
			1,
		},
		{
			"same local day across UTC midnight",
			time.Date(2024, time.November, 3, 23, 0, 0, 0, loc),
			time.Date(2024, time.November, 4, 2, 0, 0, 0, time.UTC),
			0,
		},
		{
			"future local day",
			time.Date(2024, time.March, 10, 23, 0, 0, 0, loc),
			time.Date(2024, time.March, 11, 5, 0, 0, 0, time.UTC),
			-1,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := countDaysSinceDate(tt.now, tt.date); got != tt.want {
				t.Errorf("countDaysSinceDate(%s, %s) = %d, want %d", tt.now, tt.date, got, tt.want)
			}
		})
	}
}

func TestPrintCommitsStatsAcrossWeekdays(t *testing.T) {
	const (
		todayColor = "\033[1;37;45m"
		gutter     = 5
		cellWidth  = 4
		columns    = 27
	)
	colors := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	rows := []string{"     ", " Mon ", "     ", " Wed ", "     ", " Fri ", "     "}
	sunday := time.Date(2025, time.January, 26, 12, 0, 0, 0, time.UTC)
	monthLabels := map[int]string{0: "Aug", 5: "Sep", 9: "Oct", 13: "Nov", 18: "Dec", 22: "Jan"}

	grid := make(calendarGrid, columns)
	for column := range grid {
		for day := range grid[column] {
			grid[column][day] = column*7 + day + 1
		}
	}
	for weekday := range rows {
		now := sunday.AddDate(0, 0, weekday)
		t.Run(now.Weekday().String(), func(t *testing.T) {
			var out bytes.Buffer
			if err := printCommitsStats(&out, now, grid, true); err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
			if len(lines) != 8 {
				t.Fatalf("got %d lines, want 1 month header and 7 weekday rows", len(lines))
			}
			if got := strings.Count(out.String(), todayColor); got != 1 {
				t.Errorf("got %d today highlights, want exactly one", got)
			}

			header := lines[0]
			if len(header) != gutter+columns*cellWidth {
				t.Fatalf("month header width = %d, want %d", len(header), gutter+columns*cellWidth)
			}
			if header[:gutter] != "     " {
				t.Errorf("month header gutter = %q, want five spaces", header[:gutter])
			}
			for column := 0; column < columns; column++ {
				label := monthLabels[column]
				if column == 26 && weekday == 6 {
					label = "Feb"
				}
				start := gutter + column*cellWidth
				if got, want := header[start:start+cellWidth], fmt.Sprintf("%-4s", label); got != want {
					t.Errorf("month label in column %d = %q, want %q", column, got, want)
				}
			}

			for day, label := range rows {
				raw := lines[day+1]
				line := colors.ReplaceAllString(raw, "")
				var want strings.Builder
				want.WriteString(label)
				for column := 0; column < columns; column++ {
					if column == 26 && day > weekday {
						want.WriteString("    ")
					} else {
						fmt.Fprintf(&want, "%3d ", column*7+day+1)
					}
				}
				if line != want.String() {
					t.Errorf("row %d = %q, want %q", day, line, want.String())
				}
				if day == weekday {
					wantToday := fmt.Sprintf("%s%3d \033[0m", todayColor, 26*7+day+1)
					if !strings.HasSuffix(raw, wantToday) {
						t.Errorf("row %d does not highlight today in the last column: %q", day, raw)
					}
				}
			}
		})
	}
}

func TestProcessRepositoriesFiltersByLocalAuthorDateAndEmail(t *testing.T) {
	path, worktree := newStatsTestRepository(t)
	west := time.FixedZone("UTC-7", -7*60*60)
	east := time.FixedZone("UTC+14", 14*60*60)
	now := time.Date(2026, time.June, 5, 12, 0, 0, 0, west)

	for _, commit := range []struct {
		message string
		email   string
		when    time.Time
	}{
		{"ancient", "alice@example.com", time.Date(2000, time.January, 1, 0, 0, 0, 0, west)},
		{"one minute before the window", "alice@example.com", time.Date(2025, time.November, 29, 23, 59, 0, 0, west)},
		{"first day of the window", "alice@example.com", time.Date(2025, time.November, 30, 0, 0, 0, 0, west)},
		{"Friday UTC stays Thursday locally", "alice@example.com", time.Date(2026, time.June, 5, 5, 0, 0, 0, time.UTC)},
		{"Saturday in source timezone stays Friday locally", "alice@example.com", time.Date(2026, time.June, 6, 5, 0, 0, 0, east)},
		{"mixed-case author", " Alice@Example.com ", now},
		{"another author", "bob@example.com", now},
		{"future day in the same week", "alice@example.com", time.Date(2026, time.June, 6, 0, 0, 0, 0, west)},
		{"future week", "alice@example.com", time.Date(2026, time.June, 7, 0, 0, 0, 0, west)},
	} {
		addStatsTestCommit(t, worktree, commit.message, commit.email, commit.when)
	}

	var warnings bytes.Buffer
	got, _, _ := processRepositories([]string{"alice@example.com"}, []string{path}, weeksInLastSixMonths, now, &warnings)
	want := calendarGrid{0: {0: 1}, 26: {4: 1, 5: 2}}
	if !slices.Equal(got, want) {
		t.Errorf("commit grid = %v, want %v", got, want)
	}
	if warnings.Len() != 0 {
		t.Errorf("unexpected warnings: %s", &warnings)
	}
}

func TestProcessRepositoriesWarnsAndContinues(t *testing.T) {
	now := time.Date(2026, time.June, 5, 12, 0, 0, 0, time.UTC)
	empty, _ := newStatsTestRepository(t)
	nonRepo := t.TempDir()
	missing := filepath.Join(t.TempDir(), "missing")

	broken, brokenWorktree := newStatsTestRepository(t)
	parent := addStatsTestCommit(t, brokenWorktree, "parent", "bob@example.com", now.AddDate(0, 0, -1))
	addStatsTestCommit(t, brokenWorktree, "child", "alice@example.com", now)
	hash := parent.String()
	if err := os.Remove(filepath.Join(broken, ".git", "objects", hash[:2], hash[2:])); err != nil {
		t.Fatal(err)
	}

	valid, validWorktree := newStatsTestRepository(t)
	addStatsTestCommit(t, validWorktree, "valid", "alice@example.com", now)

	var warnings bytes.Buffer
	got, scanned, skipped := processRepositories([]string{"alice@example.com"}, []string{empty, nonRepo, missing, broken, valid}, weeksInLastSixMonths, now, &warnings)
	if want := (calendarGrid{26: {5: 1}}); !slices.Equal(got, want) {
		t.Errorf("commit grid = %v, want %v", got, want)
	}
	if scanned != 1 || skipped != 4 {
		t.Errorf("scanned %d and skipped %d; want 1 scanned and 4 skipped", scanned, skipped)
	}
	lines := strings.Split(strings.TrimSuffix(warnings.String(), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("got %d warning lines, want 4: %s", len(lines), &warnings)
	}
	for i, tt := range []struct {
		path   string
		reason string
	}{
		{empty, "resolve HEAD (repository is empty"},
		{nonRepo, "open"},
		{missing, "open"},
		{broken, "read history"},
	} {
		if want := fmt.Sprintf("warning: repository %q: %s", tt.path, tt.reason); !strings.HasPrefix(lines[i], want) {
			t.Errorf("warning %d = %q, want prefix %q", i+1, lines[i], want)
		}
	}
}

func TestRenderStatsReadsSpecifiedStatsFile(t *testing.T) {
	now := time.Date(2026, time.June, 5, 12, 0, 0, 0, time.UTC)
	path, worktree := newStatsTestRepository(t)
	addStatsTestCommit(t, worktree, "today", "alice@example.com", now)

	statsFile := filepath.Join(t.TempDir(), "stats")
	if err := os.WriteFile(statsFile, []byte(path+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, warnings bytes.Buffer
	if err := renderStats(statsFile, []string{"alice@example.com"}, weeksInLastSixMonths, true, now, &out, &warnings); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "\x1b[1;37;45m  1 \x1b[0m") {
		t.Errorf("missing highlighted commit count in %q", &out)
	}
	if warnings.Len() != 0 {
		t.Errorf("unexpected warnings: %s", &warnings)
	}
}

func newStatsTestRepository(t *testing.T) (string, *git.Worktree) {
	t.Helper()
	path := t.TempDir()
	repo, err := git.PlainInit(path, false)
	if err != nil {
		t.Fatal(err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	return path, worktree
}

func addStatsTestCommit(t *testing.T, worktree *git.Worktree, message, email string, when time.Time) plumbing.Hash {
	t.Helper()
	const name = "fixture.txt"
	if err := os.WriteFile(filepath.Join(worktree.Filesystem.Root(), name), []byte(message), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := worktree.Add(name); err != nil {
		t.Fatal(err)
	}
	hash, err := worktree.Commit(message, &git.CommitOptions{
		Author: &object.Signature{Name: "Stats Fixture", Email: email, When: when},
	})
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestRenderStatsReportsStreaks(t *testing.T) {
	now := time.Date(2026, time.June, 7, 12, 0, 0, 0, time.UTC) // Sunday
	path, worktree := newStatsTestRepository(t)
	for i, daysAgo := range []int{200, 9, 8, 7, 6, 2, 1, 1, -3} {
		addStatsTestCommit(t, worktree, fmt.Sprintf("commit %d", i), "alice@example.com", now.AddDate(0, 0, -daysAgo))
	}

	statsFile := filepath.Join(t.TempDir(), "stats")
	missing := filepath.Join(t.TempDir(), "missing")
	if err := os.WriteFile(statsFile, []byte(path+"\n"+missing+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name string
		when time.Time
		want string
	}{
		{"ending yesterday", now, "Summary: 7 commits across 6 active days | longest streak: 4d | current streak: 2d | repos: 1 (1 skipped)"},
		{"ending today", now.AddDate(0, 0, -1), "Summary: 7 commits across 6 active days | longest streak: 4d | current streak: 2d | repos: 1 (1 skipped)"},
		{"no recent activity", now.AddDate(0, 0, 1), "Summary: 7 commits across 6 active days | longest streak: 4d | current streak: 0d | repos: 1 (1 skipped)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out, warnings bytes.Buffer
			if err := renderStats(statsFile, []string{"alice@example.com"}, weeksInLastSixMonths, false, tt.when, &out, &warnings); err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
			if len(lines) != 9 {
				t.Fatalf("renderStats printed %d lines, want 8 heatmap lines and a summary", len(lines))
			}
			if got := lines[8]; got != tt.want {
				t.Errorf("summary = %q, want %q", got, tt.want)
			}
			if !strings.Contains(warnings.String(), missing) {
				t.Errorf("missing warning for %q: %s", missing, &warnings)
			}
		})
	}
}

func TestRenderStatsUsesSelectedWeekCount(t *testing.T) {
	now := time.Date(2026, time.June, 5, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		weeks int
		start time.Time
		width int
	}{
		{1, time.Date(2026, time.May, 24, 0, 0, 0, 0, time.UTC), 13},
		{104, time.Date(2024, time.June, 2, 0, 0, 0, 0, time.UTC), 425},
	} {
		t.Run(fmt.Sprintf("%d weeks", tt.weeks), func(t *testing.T) {
			path, worktree := newStatsTestRepository(t)
			addStatsTestCommit(t, worktree, "before the calendar", "alice@example.com", tt.start.Add(-time.Second))
			addStatsTestCommit(t, worktree, "first day", "alice@example.com", tt.start)

			statsFile := filepath.Join(t.TempDir(), "stats")
			if err := os.WriteFile(statsFile, []byte(path+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			var out, warnings bytes.Buffer
			if err := renderStats(statsFile, []string{"alice@example.com"}, tt.weeks, false, now, &out, &warnings); err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
			if len(lines) != 9 {
				t.Fatalf("renderStats printed %d lines, want 8 heatmap lines and a summary", len(lines))
			}
			for i, row := range lines[:8] {
				if got := len(row); got != tt.width {
					t.Errorf("line %d width = %d, want %d", i, got, tt.width)
				}
			}
			if !strings.HasPrefix(lines[1], dayGutter+"  1 ") {
				t.Errorf("first Sunday does not show one commit: %q", lines[1])
			}
			const summary = "Summary: 1 commits across 1 active days | longest streak: 1d | current streak: 0d | repos: 1 (0 skipped)"
			if got := lines[8]; got != summary {
				t.Errorf("summary = %q, want %q", got, summary)
			}
			if warnings.Len() != 0 {
				t.Errorf("unexpected warnings: %s", &warnings)
			}
		})
	}
}

func TestProcessRepositoriesDeduplicatesClones(t *testing.T) {
	now := time.Date(2026, time.June, 7, 12, 0, 0, 0, time.UTC)
	original, worktree := newStatsTestRepository(t)
	addStatsTestCommit(t, worktree, "shared", "alice@example.com", now)

	// Copy the repository before each copy advances its branch separately.
	clone := t.TempDir()
	if err := os.CopyFS(clone, os.DirFS(original)); err != nil {
		t.Fatal(err)
	}
	clonedRepo, err := git.PlainOpen(clone)
	if err != nil {
		t.Fatal(err)
	}
	clonedWorktree, err := clonedRepo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	addStatsTestCommit(t, worktree, "original-only", "alice@example.com", now)
	addStatsTestCommit(t, clonedWorktree, "clone-only", "alice@example.com", now)

	independent, independentWorktree := newStatsTestRepository(t)
	addStatsTestCommit(t, independentWorktree, "independent", "alice@example.com", now)

	var warnings bytes.Buffer
	grid, _, _ := processRepositories([]string{"alice@example.com"}, []string{original, clone, independent}, weeksInLastSixMonths, now, &warnings)
	if count := grid[26][0]; count != 4 {
		t.Errorf("commit count with shared history = %d, want 4", count)
	}
	if warnings.Len() != 0 {
		t.Errorf("unexpected warnings: %s", &warnings)
	}
}

func TestProcessRepositoriesStopsAtShallowBoundary(t *testing.T) {
	now := time.Date(2026, time.June, 7, 12, 0, 0, 0, time.UTC)
	path, worktree := newStatsTestRepository(t)
	oldest := addStatsTestCommit(t, worktree, "excluded parent", "alice@example.com", now.AddDate(0, 0, -2)).String()
	boundary := addStatsTestCommit(t, worktree, "shallow boundary", "alice@example.com", now.AddDate(0, 0, -1))
	addStatsTestCommit(t, worktree, "tip", "alice@example.com", now)
	if err := os.Remove(filepath.Join(path, ".git", "objects", oldest[:2], oldest[2:])); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, ".git", "shallow"), []byte(boundary.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var warnings bytes.Buffer
	grid, scanned, skipped := processRepositories([]string{"alice@example.com"}, []string{path}, 1, now, &warnings)
	want := calendarGrid{0: {6: 1}, 1: {0: 1}}
	if !slices.Equal(grid, want) || scanned != 1 || skipped != 0 || warnings.Len() != 0 {
		t.Errorf("scanned %d and skipped %d, grid %v, warnings %q; want 1 scanned, 0 skipped, grid %v, no warnings",
			scanned, skipped, grid, warnings.String(), want)
	}
}

func TestProcessRepositoriesUsesAuthorDateWhenCommitterDateDiffers(t *testing.T) {
	now := time.Date(2026, time.June, 7, 12, 0, 0, 0, time.UTC)
	path, worktree := newStatsTestRepository(t)
	if _, err := worktree.Commit("skewed timestamps", &git.CommitOptions{
		AllowEmptyCommits: true,
		Author:            &object.Signature{Name: "Author", Email: "alice@example.com", When: now},
		Committer:         &object.Signature{Name: "Committer", Email: "bob@example.com", When: now.AddDate(-1, 0, 0)},
	}); err != nil {
		t.Fatal(err)
	}

	var warnings bytes.Buffer
	grid, _, _ := processRepositories([]string{"alice@example.com"}, []string{path}, weeksInLastSixMonths, now, &warnings)
	if count := grid[26][0]; count != 1 {
		t.Errorf("commit count on author date = %d, want 1", count)
	}
	if warnings.Len() != 0 {
		t.Errorf("unexpected warnings: %s", &warnings)
	}
}

func TestProcessRepositoriesReadsLinkedWorktree(t *testing.T) {
	now := time.Date(2026, time.June, 7, 12, 0, 0, 0, time.UTC)
	original, worktree := newStatsTestRepository(t)
	head := addStatsTestCommit(t, worktree, "shared", "alice@example.com", now)
	linked := t.TempDir()
	metadata := filepath.Join(original, ".git", "worktrees", "linked")
	if err := os.MkdirAll(metadata, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, contents := range map[string]string{
		filepath.Join(linked, ".git"):        "gitdir: " + metadata + "\n",
		filepath.Join(metadata, "commondir"): "../..\n",
		filepath.Join(metadata, "gitdir"):    filepath.Join(linked, ".git") + "\n",
		filepath.Join(metadata, "HEAD"):      head.String() + "\n",
	} {
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var warnings bytes.Buffer
	grid, _, _ := processRepositories([]string{"alice@example.com"}, []string{linked}, weeksInLastSixMonths, now, &warnings)
	if count := grid[26][0]; count != 1 {
		t.Errorf("commit count from linked worktree = %d, want 1", count)
	}
	if warnings.Len() != 0 {
		t.Errorf("unexpected warnings: %s", &warnings)
	}
}
