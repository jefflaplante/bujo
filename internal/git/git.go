// Package git wraps git operations for the bujo data directory.
// Every JSON mutation in bujo triggers a git commit via this package.
// All git commands are attributed to "bujo <bujo@local>" regardless of
// the host user's git config.
package git

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// bujoEnv is the environment appended to every git command so commits are
// attributed to the tool, not the human running it.
var bujoEnv = []string{
	"GIT_AUTHOR_NAME=bujo",
	"GIT_AUTHOR_EMAIL=bujo@local",
	"GIT_COMMITTER_NAME=bujo",
	"GIT_COMMITTER_EMAIL=bujo@local",
}

// LogEntry is a single structured git log entry.
type LogEntry struct {
	Hash      string
	Message   string
	Timestamp time.Time
}

// runResult holds the output of a git command including stderr, even on failure.
type runResult struct {
	stdout string
	stderr string
}

// runCmd executes a git command in dir with bujo attribution env vars merged
// into the current process environment. It always returns stdout/stderr so
// callers can make nuanced decisions about certain known error conditions.
func runCmd(dir string, args ...string) (runResult, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), bujoEnv...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	res := runResult{
		stdout: strings.TrimRight(stdout.String(), "\n"),
		stderr: stderr.String(),
	}
	if err != nil {
		return res, fmt.Errorf("git %s: %w\nstderr: %s", strings.Join(args, " "), err, res.stderr)
	}
	return res, nil
}

// run is a convenience wrapper that returns only stdout on success.
func run(dir string, args ...string) (string, error) {
	res, err := runCmd(dir, args...)
	return res.stdout, err
}

// IsRepo reports whether dir is the root of a git repository by checking for
// the presence of a .git directory.
func IsRepo(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil && info.IsDir()
}

// Init runs `git init` in dir when it is not already a repository.
// It is a no-op (returns nil) when .git already exists.
func Init(dir string) error {
	if IsRepo(dir) {
		return nil
	}
	if _, err := run(dir, "init"); err != nil {
		return fmt.Errorf("git.Init: %w", err)
	}
	return nil
}

// Status returns the output of `git status --porcelain` for dir.
func Status(dir string) (string, error) {
	out, err := run(dir, "status", "--porcelain")
	if err != nil {
		return "", fmt.Errorf("git.Status: %w", err)
	}
	return out, nil
}

// Commit stages all changes in dir and creates a commit with the given message
// prefixed with "bujo: ".  If the working tree is clean (nothing to commit)
// it returns nil without creating an empty commit.
func Commit(dir string, message string) error {
	// Stage everything.
	if _, err := run(dir, "add", "-A"); err != nil {
		return fmt.Errorf("git.Commit add: %w", err)
	}

	// Check whether there is actually anything staged before committing.
	status, err := Status(dir)
	if err != nil {
		return fmt.Errorf("git.Commit status: %w", err)
	}
	if status == "" {
		// Nothing to commit — clean working tree.
		return nil
	}

	fullMessage := "bujo: " + message
	if _, err := run(dir, "commit", "-m", fullMessage); err != nil {
		return fmt.Errorf("git.Commit commit: %w", err)
	}
	return nil
}

// Log returns the last n commits in dir as structured LogEntry values.
// Returns an empty slice (not an error) when the repository has no commits yet.
func Log(dir string, n int) ([]LogEntry, error) {
	// Format: <hash>\x1f<unix-timestamp>\x1f<subject>\x1e
	// Unit separator (0x1f) between fields, record separator (0x1e) between entries.
	format := "--pretty=format:%H\x1f%ct\x1f%s\x1e"
	res, err := runCmd(dir, "log", "-n", strconv.Itoa(n), format)
	if err != nil {
		// git exits 128 with this message when the branch has no commits yet.
		// That is a valid empty-repo state, not a real error.
		if strings.Contains(res.stderr, "does not have any commits yet") {
			return []LogEntry{}, nil
		}
		return nil, fmt.Errorf("git.Log: %w", err)
	}

	if res.stdout == "" {
		return []LogEntry{}, nil
	}

	var entries []LogEntry
	// Split on record separator; trailing empty element after last \x1e is expected.
	records := strings.Split(res.stdout, "\x1e")
	for _, rec := range records {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		parts := strings.SplitN(rec, "\x1f", 3)
		if len(parts) != 3 {
			continue
		}
		hash := parts[0]
		tsRaw := parts[1]
		subject := parts[2]

		unixSec, err := strconv.ParseInt(tsRaw, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("git.Log: bad timestamp %q: %w", tsRaw, err)
		}
		entries = append(entries, LogEntry{
			Hash:      hash,
			Message:   subject,
			Timestamp: time.Unix(unixSec, 0).UTC(),
		})
	}
	return entries, nil
}
