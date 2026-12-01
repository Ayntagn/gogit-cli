package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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
			printCell(&out, tt.count, false)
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

	var grid calendarGrid
	for column := range grid {
		for day := range grid[column] {
			grid[column][day] = column*7 + day + 1
		}
	}
	for weekday := range rows {
		now := sunday.AddDate(0, 0, weekday)
		t.Run(now.Weekday().String(), func(t *testing.T) {
			var out bytes.Buffer
			if err := printCommitsStats(&out, now, grid); err != nil {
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
	got := processRepositories("\t alice@example.com ", []string{path}, now, &warnings)
	want := calendarGrid{0: {0: 1}, 26: {4: 1, 5: 2}}
	if got != want {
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
	addStatsTestCommit(t, brokenWorktree, "child", "bob@example.com", now)
	hash := parent.String()
	if err := os.Remove(filepath.Join(broken, ".git", "objects", hash[:2], hash[2:])); err != nil {
		t.Fatal(err)
	}

	valid, validWorktree := newStatsTestRepository(t)
	addStatsTestCommit(t, validWorktree, "valid", "alice@example.com", now)

	var warnings bytes.Buffer
	got := processRepositories("alice@example.com", []string{empty, nonRepo, missing, broken, valid}, now, &warnings)
	if want := (calendarGrid{26: {5: 1}}); got != want {
		t.Errorf("commit grid = %v, want %v", got, want)
	}
	for _, tt := range []struct {
		path   string
		reason string
	}{
		{empty, "resolve HEAD (repository is empty"},
		{nonRepo, "open"},
		{missing, "open"},
		{broken, "read history"},
	} {
		if want := fmt.Sprintf("warning: repository %q: %s", tt.path, tt.reason); !strings.Contains(warnings.String(), want) {
			t.Errorf("missing warning starting with %q in %q", want, &warnings)
		}
	}
	if strings.Contains(warnings.String(), strconv.Quote(valid)) {
		t.Errorf("unexpected warning for valid repository %q: %s", valid, &warnings)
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
	if err := renderStats(statsFile, "alice@example.com", now, &out, &warnings); err != nil {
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
