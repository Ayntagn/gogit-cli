package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	gitconfig "github.com/go-git/go-git/v5/plumbing/format/config"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("gogit-cli", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	config := flags.String("config", "", "repository list file (default ~/.gogitlocalstats)")
	add := flags.String("add", "", "add a new folder to scan for Git repositories")
	list := flags.Bool("list", false, "list tracked Git repositories")
	remove := flags.String("remove", "", "remove a tracked Git repository")
	prune := flags.Bool("prune", false, "remove missing paths and paths without Git metadata")
	weeks := flags.Int("weeks", weeksInLastSixMonths, "number of past full weeks to show (1..104)")
	noColor := flags.Bool("no-color", false, "disable heatmap colors (also disabled by NO_COLOR)")
	email := flags.String("email", "", "comma-separated author emails (default Git user.email)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			flags.SetOutput(stderr)
			flags.Usage()
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if *weeks < 1 || *weeks > 104 {
		return fmt.Errorf("-weeks must be in the range 1..104 (got %d)", *weeks)
	}

	var addSet, removeSet bool
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "add":
			addSet = true
		case "remove":
			removeSet = true
		}
	})
	actions := 0
	for _, enabled := range []bool{addSet, *list, removeSet, *prune} {
		if enabled {
			actions++
		}
	}
	if actions > 1 {
		return errors.New("-add, -list, -remove, and -prune are mutually exclusive")
	}

	filePath, err := configPath(*config)
	if err != nil {
		return fmt.Errorf("resolve repository list path: %w", err)
	}
	switch {
	case addSet:
		if *add == "" {
			return errors.New("-add requires a directory")
		}
		return scan(*add, filePath, stdout, stderr)
	case *list:
		return listRepositories(filePath, stdout)
	case removeSet:
		if *remove == "" {
			return errors.New("-remove requires a repository path")
		}
		return removeRepository(filePath, *remove, stdout)
	case *prune:
		return pruneRepositories(filePath, stdout)
	}

	emails := parseEmails(*email)
	if len(emails) == 0 {
		const emailHelp = "Pass -email <emails> or run git config --global user.email <email>."
		detected, err := detectGitEmail()
		if err != nil {
			return fmt.Errorf("%w. %s", err, emailHelp)
		}
		if detected == "" {
			return errors.New("No Git user.email configured. " + emailHelp)
		}
		emails = []string{detected}
	}
	color := !*noColor && os.Getenv("NO_COLOR") == ""
	return renderStats(filePath, emails, *weeks, color, time.Now(), stdout, stderr)
}

func parseEmails(value string) []string {
	var emails []string
	for _, email := range strings.Split(value, ",") {
		if email = strings.TrimSpace(email); email != "" {
			emails = append(emails, email)
		}
	}
	return emails
}

func detectGitEmail() (string, error) {
	// Prefer Git's resolved configuration, including any repository-local settings.
	if output, err := exec.Command("git", "config", "--get", "user.email").Output(); err == nil {
		if email := strings.TrimSpace(string(output)); email != "" {
			return email, nil
		}
	}

	if path := os.Getenv("GIT_CONFIG_GLOBAL"); path != "" {
		return readGitConfigEmail(path)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	email, err := readGitConfigEmail(filepath.Join(home, ".gitconfig"))
	if email != "" || err != nil {
		return email, err
	}
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		xdg = filepath.Join(home, ".config")
	}
	return readGitConfigEmail(filepath.Join(xdg, "git", "config"))
}

func readGitConfigEmail(path string) (string, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer file.Close()

	config := gitconfig.New()
	if err := gitconfig.NewDecoder(file).Decode(config); err != nil {
		return "", fmt.Errorf("read Git configuration %q: %w", path, err)
	}
	return strings.TrimSpace(config.Section("user").Option("email")), nil
}
