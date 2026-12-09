package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/tools/cover"
)

// tally is the coverage of one unit. Go's cover tool counts statements in
// basic blocks and has no branch coverage; gobco adds condition outcomes.
type tally struct {
	Covered     int `json:"coveredStatements"`
	Total       int `json:"statements"`
	ArmsCovered int `json:"coveredBranchArms"`
	Arms        int `json:"branchArms"`
	branches    bool
}

// ratio is statement coverage, or the lower of statement and branch-arm
// coverage when branch data was given, as crap-typescript and the TypeScript gate do.
func (t tally) ratio() float64 {
	cov := fraction(t.Covered, t.Total)
	if t.branches {
		cov = min(cov, fraction(t.ArmsCovered, t.Arms))
	}
	return cov
}

func fraction(covered, total int) float64 {
	if total == 0 {
		return 1
	}
	return float64(covered) / float64(total)
}

// condition is one entry of a gobco -stats file.
type condition struct {
	Start      string
	Code       string
	TrueCount  int
	FalseCount int
}

// site is one gobco condition: where it starts and its text. Two conditions
// can start at the same place (case a && b), so the text is part of the key.
type site struct {
	line, col int
	code      string
}

// outcomes records which outcomes of one condition some test produced.
type outcomes struct{ sawTrue, sawFalse bool }

// branchData is merged gobco output and the time its oldest file was written.
type branchData struct {
	points  map[string]map[site]outcomes
	written time.Time
}

// readBranches merges gobco -stats files, or every .json file in a directory,
// keyed by absolute file path and then by condition position, so the same
// condition seen in two runs is counted once. gobco writes paths relative to
// the directory it ran in, so run it from the same directory as crapgate.
func readBranches(args []string) (*branchData, error) {
	if len(args) == 0 {
		return nil, nil
	}
	paths, err := expandDirs(args)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("read branch coverage: no .json files in %s", strings.Join(args, ", "))
	}
	bd := &branchData{points: map[string]map[site]outcomes{}}
	points := bd.points
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("read branch coverage: %w", err)
		}
		if bd.written.IsZero() || info.ModTime().Before(bd.written) {
			bd.written = info.ModTime()
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read branch coverage: %w", err)
		}
		var conds []condition
		if err := json.Unmarshal(data, &conds); err != nil {
			return nil, fmt.Errorf("read branch coverage %s: %w", path, err)
		}
		for _, c := range conds {
			file, line, col, err := splitPosition(c.Start)
			if err != nil {
				return nil, fmt.Errorf("read branch coverage %s: %w", path, err)
			}
			abs, err := filepath.Abs(file)
			if err != nil {
				return nil, err
			}
			key := canonical(abs)
			if points[key] == nil {
				points[key] = map[site]outcomes{}
			}
			at := site{line, col, c.Code}
			o := points[key][at]
			o.sawTrue = o.sawTrue || c.TrueCount > 0
			o.sawFalse = o.sawFalse || c.FalseCount > 0
			points[key][at] = o
		}
	}
	return bd, nil
}

func expandDirs(args []string) ([]string, error) {
	var paths []string
	for _, arg := range args {
		info, err := os.Stat(arg)
		if err != nil {
			return nil, fmt.Errorf("read branch coverage: %w", err)
		}
		if !info.IsDir() {
			paths = append(paths, arg)
			continue
		}
		entries, err := os.ReadDir(arg)
		if err != nil {
			return nil, fmt.Errorf("read branch coverage: %w", err)
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
				paths = append(paths, filepath.Join(arg, e.Name()))
			}
		}
	}
	return paths, nil
}

func splitPosition(pos string) (string, int, int, error) {
	colAt := strings.LastIndex(pos, ":")
	lineAt := strings.LastIndex(pos[:max(colAt, 0)], ":")
	if colAt < 0 || lineAt < 0 {
		return "", 0, 0, fmt.Errorf("bad position %q", pos)
	}
	line, err1 := strconv.Atoi(pos[lineAt+1 : colAt])
	col, err2 := strconv.Atoi(pos[colAt+1:])
	if err1 != nil || err2 != nil {
		return "", 0, 0, fmt.Errorf("bad position %q", pos)
	}
	return pos[:lineAt], line, col, nil
}

type profile struct {
	byName  map[string]*cover.Profile
	written time.Time
}

func readProfile(path string) (*profile, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("read coverage profile: %w", err)
	}
	profiles, err := cover.ParseProfiles(path)
	if err != nil {
		return nil, fmt.Errorf("read coverage profile: %w", err)
	}
	p := &profile{byName: make(map[string]*cover.Profile, len(profiles)), written: info.ModTime()}
	for _, fp := range profiles {
		p.byName[fp.FileName] = fp
	}
	return p, nil
}

// attribute charges each coverage block, and each gobco condition, to the
// innermost unit containing its start. Anything that suggests the data does
// not describe this source and build makes the result incomplete: a source
// file changed after the profile was written, an in-scope file with code that
// the profile lacks, a profiled file this build leaves out (other build tags),
// a block outside every function, or a function with statements and no blocks.
func attribute(s *scope, p *profile, branches *branchData) (map[*unit]tally, error) {
	tallies := map[*unit]tally{}
	var problems []string
	for name := range p.byName {
		pkgPath := path.Dir(name)
		switch {
		case s.excluded[name]:
			problems = append(problems, fmt.Sprintf("%s is in the profile but not in this build (pass the same -tags as the test run)", name))
		case !s.loaded[pkgPath] && s.matches(pkgPath):
			problems = append(problems, fmt.Sprintf("package %s is in the profile but this build has none of its files (pass the same -tags as the test run)", pkgPath))
		}
	}
	for _, f := range s.files {
		problems = append(problems, attributeFile(f, p, tallies)...)
		if branches != nil {
			problems = append(problems, attributeBranches(f, branches, tallies)...)
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("coverage data does not match the source (rerun the tests, and gobco when using -branches):\n  %s", strings.Join(problems, "\n  "))
	}
	return tallies, nil
}

func attributeFile(f *sourceFile, p *profile, tallies map[*unit]tally) []string {
	var problems []string
	if info, err := os.Stat(f.path); err == nil && info.ModTime().After(p.written) {
		problems = append(problems, fmt.Sprintf("%s changed after the coverage profile was written", f.path))
	}
	fp := p.byName[f.profileName]
	for _, u := range f.units {
		tallies[u] = tally{}
	}
	if fp == nil {
		for _, u := range f.units {
			if u.hasBody {
				return append(problems, fmt.Sprintf("%s has code but is not in the coverage profile", f.path))
			}
		}
		return problems
	}
	seen := map[*unit]bool{}
	for _, b := range fp.Blocks {
		u := innermost(f.units, b.StartLine, b.StartCol)
		if u == nil || b.EndLine > f.lines {
			problems = append(problems, fmt.Sprintf("%s:%d.%d is outside every function", f.path, b.StartLine, b.StartCol))
			continue
		}
		t := tallies[u]
		t.Total += b.NumStmt
		if b.Count > 0 {
			t.Covered += b.NumStmt
		}
		tallies[u] = t
		seen[u] = true
	}
	for _, u := range f.units {
		if u.hasBody && !seen[u] {
			problems = append(problems, fmt.Sprintf("%s:%d %s has no coverage blocks", f.path, u.Line, u.Name))
		}
	}
	return problems
}

// attributeBranches charges gobco's condition outcomes to units. A function
// with conditions but no gobco data was not instrumented, which would silently
// fall back to statement coverage, so it is reported instead.
func attributeBranches(f *sourceFile, bd *branchData, tallies map[*unit]tally) []string {
	var problems []string
	if info, err := os.Stat(f.path); err == nil && info.ModTime().After(bd.written) {
		problems = append(problems, fmt.Sprintf("%s changed after the branch coverage was written", f.path))
	}
	for at, o := range bd.points[canonical(f.path)] {
		if inIgnored(f, at) {
			continue
		}
		u := innermost(f.units, at.line, at.col)
		if u == nil {
			problems = append(problems, fmt.Sprintf("%s:%d.%d (branch data) is outside every function", f.path, at.line, at.col))
			continue
		}
		t := tallies[u]
		t.Arms += 2
		if o.sawTrue {
			t.ArmsCovered++
		}
		if o.sawFalse {
			t.ArmsCovered++
		}
		tallies[u] = t
	}
	for _, u := range f.units {
		t := tallies[u]
		t.branches = true
		tallies[u] = t
		if u.conditions > 0 && t.Arms == 0 {
			problems = append(problems, fmt.Sprintf("%s:%d %s has %d conditions but no branch data (run gobco on its package)", f.path, u.Line, u.Name, u.conditions))
		}
	}
	return problems
}

func inIgnored(f *sourceFile, at site) bool {
	for _, s := range f.ignored {
		if contains(&unit{start: s.start, end: s.end}, at.line, at.col) && innermost(f.units, at.line, at.col) == nil {
			return true
		}
	}
	return false
}

func innermost(units []*unit, line, col int) *unit {
	var best *unit
	for _, u := range units {
		if !contains(u, line, col) {
			continue
		}
		if best == nil || span(u) < span(best) {
			best = u
		}
	}
	return best
}

func contains(u *unit, line, col int) bool {
	after := line > u.start.Line || (line == u.start.Line && col >= u.start.Column)
	before := line < u.end.Line || (line == u.end.Line && col <= u.end.Column)
	return after && before
}

func span(u *unit) int {
	return u.end.Offset - u.start.Offset
}
