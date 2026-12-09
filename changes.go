package main

import (
	"errors"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// lineRange is a run of changed lines, or a pure deletion after line deletedAfter.
type lineRange struct {
	from, to     int
	deletedAfter int
	deletion     bool
}

var (
	hunkHeader = regexp.MustCompile(`(?m)^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@`)
	wholeFile  = []lineRange{{from: 1, to: math.MaxInt}}
	// A changed build constraint can bring a whole file into the build.
	buildConstraintChanged = regexp.MustCompile(`(?m)^[-+]\x{FEFF}?\s*//(go:build|\s*\+build)`)
)

func git(root string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", root, "--literal-pathspecs", "-c", "core.quotePath=false"}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(exit.Stderr)))
		}
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}

func gitRoot(dir string) (string, error) {
	out, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return canonical(strings.TrimSpace(out)), nil
}

func parseHunks(diff string) []lineRange {
	var ranges []lineRange
	for _, m := range hunkHeader.FindAllStringSubmatch(diff, -1) {
		start, _ := strconv.Atoi(m[1])
		count := 1
		if m[2] != "" {
			count, _ = strconv.Atoi(m[2])
		}
		if count == 0 {
			ranges = append(ranges, lineRange{deletion: true, deletedAfter: start})
			continue
		}
		ranges = append(ranges, lineRange{from: start, to: start + count - 1})
	}
	return ranges
}

type changedFile struct {
	paths   []string
	current string
}

// parseNameStatus reads NUL-separated git diff --name-status -z output. A
// rename or copy carries two paths, the new one last.
func parseNameStatus(out string) []changedFile {
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	var files []changedFile
	for i := 0; i+1 < len(fields); {
		status := fields[i]
		if strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C") {
			if i+2 >= len(fields) {
				break
			}
			files = append(files, changedFile{paths: fields[i+1 : i+3], current: fields[i+2]})
			i += 3
			continue
		}
		files = append(files, changedFile{paths: fields[i+1 : i+2], current: fields[i+1]})
		i += 2
	}
	return files
}

// changedLines maps each absolute file path changed between the merge base of
// ref and HEAD to its changed line ranges in HEAD. A file moved to another
// directory moved to another package, so all of it counts as new there.
func changedLines(ref, root string) (map[string][]lineRange, error) {
	span := ref + "...HEAD"
	out, err := git(root, "diff", "--name-status", "-z", "-M", "--diff-filter=AMRT", "--no-ext-diff", span)
	if err != nil {
		return nil, err
	}
	changed := map[string][]lineRange{}
	for _, f := range parseNameStatus(out) {
		path := filepath.Join(root, f.current)
		if len(f.paths) == 2 && (filepath.Dir(f.paths[0]) != filepath.Dir(f.paths[1]) || isTest(f.paths[0]) != isTest(f.paths[1])) {
			changed[path] = wholeFile
			continue
		}
		diff, err := git(root, append([]string{"diff", "--unified=0", "--no-color", "--text", "--no-ext-diff", "--no-textconv", "-M", span, "--"}, f.paths...)...)
		if err != nil {
			return nil, err
		}
		if buildConstraintChanged.MatchString(diff) {
			changed[path] = wholeFile
			continue
		}
		changed[path] = parseHunks(diff)
	}
	return changed, nil
}

func isTest(path string) bool {
	return strings.HasSuffix(path, "_test.go")
}

// checkCommitted refuses files outside the repository, whose changes this
// mode cannot see, and changed Go files with uncommitted edits (including
// deletion), whose measured lines would not line up with the committed diff.
func checkCommitted(root string, files []*sourceFile, changed map[string][]lineRange) error {
	var problems []string
	for _, f := range files {
		if rel, err := filepath.Rel(root, canonical(f.path)); err != nil || strings.HasPrefix(rel, "..") {
			problems = append(problems, fmt.Sprintf("%s is outside the repository at %s", f.path, root))
		}
	}
	for path := range changed {
		if !strings.HasSuffix(path, ".go") || isTest(path) {
			continue
		}
		if _, err := git(root, "diff", "--quiet", "HEAD", "--", path); err != nil {
			problems = append(problems, fmt.Sprintf("%s has uncommitted changes", path))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("-changed-since needs every checked file committed and inside one repository:\n  %s", strings.Join(problems, "\n  "))
	}
	return nil
}

func touches(u *unit, ranges []lineRange) bool {
	for _, r := range ranges {
		if r.deletion {
			if u.Line <= r.deletedAfter && r.deletedAfter < u.EndLine {
				return true
			}
			continue
		}
		if r.from <= u.EndLine && r.to >= u.Line {
			return true
		}
	}
	return false
}
