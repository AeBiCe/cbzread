package comic

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// Entry is a comic found by Scan.
type Entry struct {
	Path string
	// ID identifies the comic even if the file moves; see File.Fingerprint. It
	// is empty if the file cannot be read.
	ID string
	// Group is the series the comic belongs to: the one it names itself or,
	// failing that, the folder it is in. It is empty if there is neither.
	Group string
	// Root is the folder given to Scan that the comic is in. If there are several, it
	// is the innermost. It is empty for a comic that was given itself.
	Root  string
	Info  Info
	Pages int
	Added time.Time // when the file was last changed, which is close enough
	// Err is set if the file cannot be read as a comic.
	Err error
}

// Scan finds the CBZ files under the given files and folders and passes each
// one to found. It does not follow symbolic links inside a folder. Paths that
// cannot be read are passed to problem.
func Scan(ctx context.Context, roots []string, found func(Entry), problem func(error)) {
	ScanSome(ctx, roots, roots, found, problem)
}

// ScanSome looks only in some of the roots.
func ScanSome(ctx context.Context, roots, some []string, found func(Entry), problem func(error)) {
	seen := map[string]bool{}
	reals := make([]string, len(roots))
	for i, root := range roots {
		// The user named the root, so it may itself be a link.
		real, err := filepath.EvalSymlinks(root)
		if err == nil {
			real, err = filepath.Abs(real)
		}
		if err != nil {
			problem(err)
			continue
		}
		reals[i] = real
	}
	innermost := func(p string) string {
		best := -1
		for i, real := range reals {
			if real != "" && strings.HasPrefix(p, strings.TrimSuffix(real, "/")+"/") && (best < 0 || len(real) > len(reals[best])) {
				best = i
			}
		}
		if best < 0 {
			return ""
		}
		return roots[best]
	}
	add := func(p, root string, added time.Time) {
		if seen[p] {
			return
		}
		seen[p] = true
		e := Entry{Path: p, Added: added}
		if root != "" {
			e.Root = innermost(p)
		}
		b, err := Open(p)
		if err != nil {
			e.Err = err
			e.Info.Title = titleFromPath(p)
		} else {
			e.ID, e.Info, e.Pages = b.Fingerprint(), b.Info(), b.PageCount()
			b.Close()
		}
		e.Group = e.Info.Series
		if dir := filepath.Dir(p); e.Group == "" && root != "" && dir != root {
			e.Group = Clean(filepath.Base(dir))
		}
		found(e)
	}
	for i, real := range reals {
		if real == "" || !slices.Contains(some, roots[i]) {
			continue
		}
		if st, err := os.Stat(real); err == nil && !st.IsDir() {
			add(real, "", st.ModTime())
			continue
		}
		if files, ok, err := listOutside(real); ok {
			if err != nil {
				problem(&fs.PathError{Op: "open", Path: real, Err: err})
			}
			for _, f := range files {
				if ctx.Err() != nil {
					return
				}
				add(filepath.Join(real, f.Name), real, f.Added)
			}
			continue
		}
		filepath.WalkDir(real, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				problem(err)
				return nil
			}
			if d.Type().IsRegular() && strings.EqualFold(filepath.Ext(p), ".cbz") {
				added := time.Time{}
				if info, err := d.Info(); err == nil {
					added = info.ModTime()
				}
				add(p, real, added)
			}
			return nil
		})
	}
}

// Series is a group of comics that belong together, in reading order.
type Series struct {
	Name   string
	Root   string // see Entry
	Issues []Entry
}

// GroupSeries sorts comics into series. A comic without a group becomes a
// series of its own. Comics in different roots are never in the same series.
func GroupSeries(es []Entry) []Series {
	var all []Series
	index := map[string]int{}
	for _, e := range es {
		name := e.Group
		key := strings.ToLower(name)
		if name == "" {
			name, key = e.Info.Name(), "\x00"+e.Path
		}
		key = e.Root + "\x00" + key
		i, ok := index[key]
		if !ok {
			i = len(all)
			index[key] = i
			all = append(all, Series{Name: name, Root: e.Root})
		}
		all[i].Issues = append(all[i].Issues, e)
	}
	for _, s := range all {
		sort.SliceStable(s.Issues, func(i, j int) bool {
			a, b := s.Issues[i], s.Issues[j]
			if a.Info.Number != b.Info.Number {
				return naturalLess(a.Info.Number, b.Info.Number)
			}
			return naturalLess(a.Path, b.Path)
		})
	}
	sort.SliceStable(all, func(i, j int) bool {
		if !strings.EqualFold(all[i].Name, all[j].Name) {
			return naturalLess(all[i].Name, all[j].Name)
		}
		return naturalLess(all[i].Issues[0].Path, all[j].Issues[0].Path)
	})
	return all
}

// Cover returns the issue whose cover stands for the series: the first one that
// can be read.
func (s Series) Cover() Entry {
	for _, e := range s.Issues {
		if e.Err == nil {
			return e
		}
	}
	return s.Issues[0]
}

// Details describes the series in a few short lines, put together from its
// issues.
func (s Series) Details() []string {
	// list joins the different values of a field, which may itself be a list.
	list := func(field func(Info) string) string {
		var all []string
		for _, e := range s.Issues {
			for v := range strings.SplitSeq(field(e.Info), ",") {
				if v = strings.TrimSpace(v); v != "" && !slices.Contains(all, v) {
					all = append(all, v)
				}
			}
		}
		if len(all) > 4 {
			return strings.Join(all[:4], ", ") + " and others"
		}
		return strings.Join(all, ", ")
	}
	i := Info{
		Writer:    list(func(i Info) string { return i.Writer }),
		Artist:    list(func(i Info) string { return i.Artist }),
		Publisher: list(func(i Info) string { return i.Publisher }),
		Genre:     list(func(i Info) string { return i.Genre }),
	}
	first, last := "", ""
	for _, e := range s.Issues {
		y := e.Info.Year
		if y == "" {
			continue
		}
		if first == "" || naturalLess(y, first) {
			first = y
		}
		if naturalLess(last, y) {
			last = y
		}
	}
	i.Year = first
	if first != last {
		i.Year += "–" + last
	}
	return i.Details()
}

// Matches reports whether every word of query occurs in the series' name or in
// the names, writers, artists or publishers of its issues. Case is ignored, and
// an empty query matches everything.
func (s Series) Matches(query string) bool {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return true
	}
	var b strings.Builder
	b.WriteString(s.Name)
	for _, e := range s.Issues {
		for _, field := range []string{e.Info.Name(), e.Info.Writer, e.Info.Artist, e.Info.Publisher} {
			b.WriteString("\n")
			b.WriteString(field)
		}
	}
	text := strings.ToLower(b.String())
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}
