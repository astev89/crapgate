// Command crapgate fails when a function's CRAP score is above a threshold.
//
// CRAP(m) = comp(m)^2 * (1 - cov(m))^3 + comp(m) (Savoia and Evans, 2007),
// with comp from gocyclo, the same counter as golangci-lint's gocyclo linter,
// and cov the statement coverage from a go test -coverprofile run.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	exitOK     = 0
	exitFailed = 1
	exitError  = 2
	tolerance  = 0.05
)

type options struct {
	profile       string
	branches      []string
	threshold     float64
	baseline      string
	writeBaseline bool
	changedSince  string
	jsonOut       string
	tags          string
	patterns      []string
}

// result is one scored function.
type result struct {
	unit
	tally
	Coverage float64 `json:"coverage"`
	CRAP     float64 `json:"crap"`
	Status   string  `json:"status"`
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	opts, err := parseOptions(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitError
	}
	results, err := measure(opts)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	if opts.writeBaseline {
		return writeBaseline(results, opts, stdout, stderr)
	}
	baseline, err := readBaseline(opts.baseline)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	classify(results, opts.threshold, baseline)
	if opts.jsonOut != "" {
		if err := writeJSON(opts.jsonOut, results); err != nil {
			fmt.Fprintln(stderr, err)
			return exitError
		}
	}
	if printReport(stdout, results, opts.threshold) > 0 {
		return exitFailed
	}
	return exitOK
}

func parseOptions(args []string, stderr io.Writer) (options, error) {
	var opts options
	fs := flag.NewFlagSet("crapgate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.profile, "coverprofile", "coverage.out", "coverage profile from go test -coverprofile")
	fs.Func("branches", "gobco -stats file (repeatable): use the lower of statement and branch coverage", func(path string) error {
		opts.branches = append(opts.branches, path)
		return nil
	})
	fs.Float64Var(&opts.threshold, "threshold", 30, "a function fails when its CRAP score is above this")
	fs.StringVar(&opts.baseline, "baseline", "", "JSON file of functions allowed at or below their recorded score")
	fs.BoolVar(&opts.writeBaseline, "write-baseline", false, "record every function above the threshold in -baseline, then exit 0")
	fs.StringVar(&opts.changedSince, "changed-since", "", "only check functions whose lines changed since the merge base with this git ref")
	fs.StringVar(&opts.jsonOut, "json", "", "also write every scored function to this JSON file")
	fs.StringVar(&opts.tags, "tags", "", "build tags the tests ran with, comma separated")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: crapgate [flags] [packages]   (default ./...)")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return opts, err
	}
	if opts.writeBaseline && opts.baseline == "" {
		fmt.Fprintln(stderr, "-write-baseline needs -baseline <file>")
		return opts, errors.New("missing -baseline")
	}
	opts.patterns = fs.Args()
	if len(opts.patterns) == 0 {
		opts.patterns = []string{"./..."}
	}
	return opts, nil
}

func measure(opts options) ([]*result, error) {
	prof, err := readProfile(opts.profile)
	if err != nil {
		return nil, err
	}
	branches, err := readBranches(opts.branches)
	if err != nil {
		return nil, err
	}
	var buildFlags []string
	if opts.tags != "" {
		buildFlags = []string{"-tags=" + opts.tags}
	}
	s, err := loadScope(opts.patterns, buildFlags)
	if err != nil {
		return nil, err
	}
	if len(s.files) == 0 {
		return nil, fmt.Errorf("no Go files to measure in %s with this build (check the patterns and -tags)", strings.Join(opts.patterns, " "))
	}
	tallies, err := attribute(s, prof, branches)
	if err != nil {
		return nil, err
	}
	changed, err := changedSince(opts.changedSince, s.files)
	if err != nil {
		return nil, err
	}
	var results []*result
	for _, f := range s.files {
		ranges := changed[canonical(f.path)]
		for _, u := range f.units {
			if changed != nil && !touches(u, ranges) {
				continue
			}
			t := tallies[u]
			cov := t.ratio()
			results = append(results, &result{unit: *u, tally: t, Coverage: cov, CRAP: crap(u.Complexity, cov)})
		}
	}
	return results, nil
}

// changedSince is nil when every function is checked.
func changedSince(ref string, files []*sourceFile) (map[string][]lineRange, error) {
	if ref == "" {
		return nil, nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	root, err := gitRoot(wd)
	if err != nil {
		return nil, err
	}
	changed, err := changedLines(ref, root)
	if err != nil {
		return nil, err
	}
	changed = canonicalKeys(changed)
	if err := checkCommitted(root, files, changed); err != nil {
		return nil, err
	}
	return changed, nil
}

func crap(complexity int, coverage float64) float64 {
	c, uncovered := float64(complexity), 1-coverage
	return c*c*uncovered*uncovered*uncovered + c
}

func canonical(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

func canonicalKeys(m map[string][]lineRange) map[string][]lineRange {
	out := make(map[string][]lineRange, len(m))
	for path, ranges := range m {
		out[canonical(path)] = ranges
	}
	return out
}

func readBaseline(path string) (map[string]float64, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read baseline: %w", err)
	}
	var baseline map[string]float64
	if err := json.Unmarshal(data, &baseline); err != nil {
		return nil, fmt.Errorf("read baseline %s: %w", path, err)
	}
	return baseline, nil
}

func classify(results []*result, threshold float64, baseline map[string]float64) {
	for _, r := range results {
		allowed, listed := baseline[r.Key]
		switch {
		case r.CRAP <= threshold:
			r.Status = "pass"
		case r.Key != "" && listed && r.CRAP <= allowed+tolerance:
			r.Status = "baselined"
		default:
			r.Status = "fail"
		}
	}
}

func writeBaseline(results []*result, opts options, stdout, stderr io.Writer) int {
	entries := map[string]float64{}
	unkeyed := 0
	for _, r := range results {
		if r.CRAP <= opts.threshold {
			continue
		}
		if r.Key == "" {
			unkeyed++
			continue
		}
		entries[r.Key] = float64(int(r.CRAP*100+0.5)) / 100
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err == nil {
		err = os.WriteFile(opts.baseline, append(data, '\n'), 0o644)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	fmt.Fprintf(stdout, "Baseline written with %d functions above CRAP %g.\n", len(entries), opts.threshold)
	if unkeyed > 0 {
		fmt.Fprintf(stdout, "%d share a name with another function in their package (init, _) and cannot be baselined.\n", unkeyed)
	}
	return exitOK
}

func writeJSON(path string, results []*result) error {
	data, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func printReport(w io.Writer, results []*result, threshold float64) int {
	var over []*result
	failed := 0
	for _, r := range results {
		if r.Status == "pass" {
			continue
		}
		over = append(over, r)
		if r.Status == "fail" {
			failed++
		}
	}
	sort.SliceStable(over, func(i, j int) bool { return over[i].CRAP > over[j].CRAP })
	wd, _ := os.Getwd()
	for _, r := range over {
		where := r.File
		if rel, err := filepath.Rel(wd, r.File); err == nil {
			where = rel
		}
		arms := ""
		if r.branches {
			arms = fmt.Sprintf(", branch arms %d/%d", r.ArmsCovered, r.Arms)
		}
		fmt.Fprintf(w, "%-10scrap=%6.1f cc=%3d cov=%4.0f%% (stmts %d/%d%s)  %s  %s:%d\n",
			upper(r.Status), r.CRAP, r.Complexity, 100*r.Coverage, r.Covered, r.Total, arms, r.Name, where, r.Line)
	}
	percent := 0.0
	if len(results) > 0 {
		percent = 100 * float64(len(over)) / float64(len(results))
	}
	fmt.Fprintf(w, "%d functions checked, %d above CRAP %g (%.1f%%; Savoia & Evans treat more than 5%% as a crappy project), %d failing.\n",
		len(results), len(over), threshold, percent, failed)
	return failed
}

func upper(status string) string {
	switch status {
	case "fail":
		return "FAIL"
	case "baselined":
		return "BASELINED"
	}
	return status
}
