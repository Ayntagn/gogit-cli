package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

const (
	weeksInLastSixMonths = 26
	daysInWeek           = 7
	blankCell            = "    "
	dayGutter            = "     "
)

// Columns run oldest to newest, with Sunday at row 0 of each week.
type calendarGrid [weeksInLastSixMonths + 1][daysInWeek]int

func stats(email string) error {
	filePath, err := getDotFilePath()
	if err != nil {
		return err
	}
	return renderStats(filePath, email, time.Now(), os.Stdout, os.Stderr)
}

func renderStats(filePath, email string, now time.Time, out, warnings io.Writer) error {
	repos, err := parseFileLinesToSlice(filePath)
	if err != nil {
		return err
	}
	commits := processRepositories(email, repos, now, warnings)
	return printCommitsStats(out, now, commits)
}

func processRepositories(email string, repos []string, now time.Time, warnings io.Writer) calendarGrid {
	// go-git filters on committer time. Leave a buffer before the first local
	// date and apply the exact author-date window when populating the cells.
	year, month, day := calendarStart(now).AddDate(0, 0, -2).Date()
	cutoff := time.Date(year, month, day, 0, 0, 0, 0, now.Location())
	email = strings.TrimSpace(email)

	var commits calendarGrid
	for _, path := range repos {
		if err := fillCommits(email, path, now, cutoff, &commits); err != nil {
			fmt.Fprintf(warnings, "warning: repository %q: %v\n", path, err)
		}
	}
	return commits
}

func fillCommits(email, path string, now, cutoff time.Time, commits *calendarGrid) error {
	repo, err := git.PlainOpen(path)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}

	ref, err := repo.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return fmt.Errorf("resolve HEAD (repository is empty or HEAD is missing): %w", err)
	}
	if err != nil {
		return fmt.Errorf("resolve HEAD: %w", err)
	}

	iterator, err := repo.Log(&git.LogOptions{From: ref.Hash(), Since: &cutoff})
	if err != nil {
		return fmt.Errorf("open history: %w", err)
	}
	defer iterator.Close()

	todayIndex := weeksInLastSixMonths*daysInWeek + int(now.Weekday())
	err = iterator.ForEach(func(c *object.Commit) error {
		if !strings.EqualFold(strings.TrimSpace(c.Author.Email), email) {
			return nil
		}

		daysAgo := countDaysSinceDate(now, c.Author.When)
		if daysAgo < 0 || daysAgo > todayIndex {
			return nil
		}

		index := todayIndex - daysAgo
		commits[index/daysInWeek][index%daysInWeek]++
		return nil
	})
	if err != nil {
		return fmt.Errorf("read history: %w", err)
	}
	return nil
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

func calendarStart(now time.Time) time.Time {
	return calendarDate(now).AddDate(0, 0, -weeksInLastSixMonths*daysInWeek-int(now.Weekday()))
}

func printCommitsStats(out io.Writer, now time.Time, commits calendarGrid) error {
	var graph strings.Builder
	printMonths(&graph, now)
	today := int(now.Weekday())

	for day := 0; day < daysInWeek; day++ {
		printDayCol(&graph, day)
		for week, column := range commits {
			currentWeek := week == weeksInLastSixMonths
			if currentWeek && day > today {
				graph.WriteString(blankCell)
				continue
			}
			printCell(&graph, column[day], currentWeek && day == today)
		}
		graph.WriteByte('\n')
	}

	_, err := io.WriteString(out, graph.String())
	return err
}

func printMonths(out io.Writer, now time.Time) {
	today := calendarDate(now)
	sunday := calendarStart(now)
	fmt.Fprint(out, dayGutter)
	for week := 0; week <= weeksInLastSixMonths; week++ {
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

func printCell(out io.Writer, val int, today bool) {
	escape := "\033[0;37;30m"
	switch {
	case today:
		escape = "\033[1;37;45m"
	case val >= 10:
		escape = "\033[1;30;42m"
	case val >= 5:
		escape = "\033[1;30;43m"
	case val > 0:
		escape = "\033[1;30;47m"
	}

	const reset = "\033[0m"
	switch {
	case val >= 1000:
		fmt.Fprint(out, escape, "999+", reset)
	case val == 0:
		fmt.Fprint(out, escape, "  - ", reset)
	default:
		fmt.Fprintf(out, "%s%3d %s", escape, val, reset)
	}
}
