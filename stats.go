package main

import (
	"errors"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

const (
	weeksInLastSixMonths = 26
	daysInWeek           = 7
	blankCell            = "    "
	dayGutter            = "     "
	maxRepositoryWorkers = 8
)

// Columns run oldest to newest, with Sunday at row 0 of each week.
type calendarGrid [][daysInWeek]int

type matchedCommit struct {
	hash  plumbing.Hash
	index int
}

type repositoryResult struct {
	matches []matchedCommit
	err     error
}

func renderStats(filePath string, emails []string, weeks int, color bool, now time.Time, out, warnings io.Writer) error {
	repos, err := parseFileLinesToSlice(filePath)
	if err != nil {
		return err
	}
	commits, scanned, skipped := processRepositories(emails, repos, weeks, now, warnings)
	if err := printCommitsStats(out, now, commits, color); err != nil {
		return err
	}
	return printSummary(out, now, commits, scanned, skipped)
}

func processRepositories(emails []string, repos []string, weeks int, now time.Time, warnings io.Writer) (grid calendarGrid, scanned, skipped int) {
	lastDay := todayIndex(now, weeks)
	results := make([]repositoryResult, len(repos))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for range min(len(repos), runtime.GOMAXPROCS(0), maxRepositoryWorkers) {
		workers.Go(func() {
			for index := range jobs {
				matches, err := scanRepository(emails, repos[index], now, lastDay)
				results[index] = repositoryResult{matches: matches, err: err}
			}
		})
	}
	for index := range repos {
		jobs <- index
	}
	close(jobs)
	workers.Wait()

	grid = make(calendarGrid, weeks+1)
	seen := make(map[plumbing.Hash]struct{})
	// Merge in config order so warnings follow the tracked repository list.
	for index, result := range results {
		if result.err != nil {
			fmt.Fprintf(warnings, "warning: repository %q: %v\n", repos[index], result.err)
			skipped++
			continue
		}

		scanned++
		for _, commit := range result.matches {
			if _, duplicate := seen[commit.hash]; duplicate {
				continue
			}
			seen[commit.hash] = struct{}{}
			grid[commit.index/daysInWeek][commit.index%daysInWeek]++
		}
	}
	return grid, scanned, skipped
}

func scanRepository(emails []string, path string, now time.Time, lastDay int) ([]matchedCommit, error) {
	repo, err := git.PlainOpenWithOptions(path, &git.PlainOpenOptions{EnableDotGitCommonDir: true})
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}

	ref, err := repo.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, fmt.Errorf("resolve HEAD (repository is empty or HEAD is missing): %w", err)
	}
	if err != nil {
		return nil, fmt.Errorf("resolve HEAD: %w", err)
	}

	shallow, err := repo.Storer.Shallow()
	if err != nil {
		return nil, fmt.Errorf("read shallow boundaries: %w", err)
	}
	boundaries := make(map[plumbing.Hash]struct{}, len(shallow))
	for _, hash := range shallow {
		boundaries[hash] = struct{}{}
	}

	head := ref.Hash()
	pending := []plumbing.Hash{head}
	seen := make(map[plumbing.Hash]struct{})
	var matches []matchedCommit
	for len(pending) > 0 {
		last := len(pending) - 1
		hash := pending[last]
		pending = pending[:last]
		if _, visited := seen[hash]; visited {
			continue
		}
		seen[hash] = struct{}{}

		c, err := repo.CommitObject(hash)
		if err != nil {
			if hash == head {
				return nil, fmt.Errorf("open history: %w", err)
			}
			return nil, fmt.Errorf("read history: %w", err)
		}
		// A shallow commit is reachable itself, but Git treats it as a root.
		if _, isShallow := boundaries[hash]; !isShallow {
			pending = append(pending, c.ParentHashes...)
		}

		author := strings.TrimSpace(c.Author.Email)
		if !slices.ContainsFunc(emails, func(email string) bool { return strings.EqualFold(author, email) }) {
			continue
		}

		// Use author dates because committer dates can fall outside the window
		// even when the author's date is within it.
		daysAgo := countDaysSinceDate(now, c.Author.When)
		if daysAgo >= 0 && daysAgo <= lastDay {
			matches = append(matches, matchedCommit{hash: hash, index: lastDay - daysAgo})
		}
	}
	return matches, nil
}

// calendarDate represents the local date at UTC midnight so that each
// successive date is one UTC day apart, even across time zone transitions.
func calendarDate(t time.Time) time.Time {
	year, month, day := t.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func countDaysSinceDate(now, date time.Time) int {
	const secondsPerDay = 24 * 60 * 60
	today := calendarDate(now).Unix() / secondsPerDay
	otherDay := calendarDate(date.In(now.Location())).Unix() / secondsPerDay
	return int(today - otherDay)
}

func todayIndex(now time.Time, weeks int) int {
	return weeks*daysInWeek + int(now.Weekday())
}

func calendarStart(now time.Time, weeks int) time.Time {
	return calendarDate(now).AddDate(0, 0, -todayIndex(now, weeks))
}

func printSummary(out io.Writer, now time.Time, grid calendarGrid, scanned, skipped int) error {
	lastDay := todayIndex(now, len(grid)-1)
	total, activeDays, longest, current := 0, 0, 0, 0
	for index := range lastDay + 1 {
		count := grid[index/daysInWeek][index%daysInWeek]
		if count == 0 {
			// When today has no commits, keep the streak ending yesterday.
			if index != lastDay {
				current = 0
			}
			continue
		}

		total += count
		activeDays++
		current++
		longest = max(longest, current)
	}

	_, err := fmt.Fprintf(out, "Summary: %d commits across %d active days | longest streak: %dd | current streak: %dd | repos: %d (%d skipped)\n",
		total, activeDays, longest, current, scanned, skipped)
	return err
}

func printCommitsStats(out io.Writer, now time.Time, commits calendarGrid, color bool) error {
	var graph strings.Builder
	printMonths(&graph, now, len(commits)-1)
	today := int(now.Weekday())

	for day := 0; day < daysInWeek; day++ {
		printDayCol(&graph, day)
		for week, column := range commits {
			currentWeek := week == len(commits)-1
			if currentWeek && day > today {
				graph.WriteString(blankCell)
				continue
			}
			printCell(&graph, column[day], currentWeek && day == today, color)
		}
		graph.WriteByte('\n')
	}

	_, err := io.WriteString(out, graph.String())
	return err
}

func printMonths(out io.Writer, now time.Time, weeks int) {
	today := calendarDate(now)
	sunday := calendarStart(now, weeks)
	fmt.Fprint(out, dayGutter)
	for range weeks + 1 {
		lastDay := sunday.AddDate(0, 0, daysInWeek-1)
		if lastDay.After(today) {
			lastDay = today
		}
		if sunday.Day() == 1 || sunday.Month() != lastDay.Month() {
			fmt.Fprintf(out, "%s ", lastDay.Month().String()[:3])
		} else {
			fmt.Fprint(out, blankCell)
		}
		sunday = sunday.AddDate(0, 0, daysInWeek)
	}
	fmt.Fprintln(out)
}

func printDayCol(out io.Writer, day int) {
	label := dayGutter
	switch time.Weekday(day) {
	case time.Monday:
		label = " Mon "
	case time.Wednesday:
		label = " Wed "
	case time.Friday:
		label = " Fri "
	}
	fmt.Fprint(out, label)
}

func printCell(out io.Writer, val int, today, color bool) {
	var escape, reset string
	if color {
		reset = "\033[0m"
		switch {
		case today:
			escape = "\033[1;37;45m"
		case val >= 10:
			escape = "\033[1;30;42m"
		case val >= 5:
			escape = "\033[1;30;43m"
		case val > 0:
			escape = "\033[1;30;47m"
		default:
			escape = "\033[0;37;30m"
		}
	}

	switch {
	case val >= 1000:
		fmt.Fprint(out, escape, "999+", reset)
	case val == 0:
		fmt.Fprint(out, escape, "  - ", reset)
	default:
		fmt.Fprintf(out, "%s%3d %s", escape, val, reset)
	}
}
