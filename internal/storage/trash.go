package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
)

// recycler is the system's Recycle Bin (Windows) or Trash (freedesktop).
type recycler interface {
	// noBin says why the system wouldn't really keep path in the bin
	// ("drive": the drive has none; "off": it is turned off; "size": too
	// big for it), or "". Windows deletes such files for good without a
	// word, so none of that is left to chance.
	noBin(path string) string
	recycle(path string) error
	remove(path string) error
	// restore takes the latest item deleted from path out of the bin.
	restore(path string) error
}

var (
	errNotInBin = fmt.Errorf("it's not in the %s. You can look for it in the %s", core.RecycleBinName(), core.RecycleBinName())
	errTaken    = errors.New("there's already another file with that name in its place")
)

// CanDelete says why path must not be deleted, or "". Every comparison is
// made on the real path too, so a link, a short name or another case can't
// hide a protected folder.
func (s *Service) CanDelete(path string) string {
	if path == "" || !filepath.IsAbs(path) {
		return neverTouch
	}
	return s.safety.why(filepath.Clean(path))
}

const neverTouch = "It's inside a folder ATLAS never touches."

// Trash sends files to the Recycle Bin, or deletes them for good when
// req.Permanent. A file the bin can't take is left alone and listed in
// NoBin: only a permanent delete, asked for separately, removes it.
func (s *Service) Trash(ctx context.Context, req core.StorageTrashRequest) core.StorageTrashResult {
	res := core.StorageTrashResult{Permanent: req.Permanent}
	fail := func(f core.StorageFile, why string) {
		res.Failed = append(res.Failed, core.StorageTrashFailure{File: f, Why: core.Sentence(why)})
	}
	for _, f := range req.Files {
		if ctx.Err() != nil {
			fail(f, "Stopped before this one.")
			continue
		}
		p := filepath.Clean(f.Path)
		if why := s.CanDelete(p); why != "" {
			fail(f, why)
			continue
		}
		info, err := os.Lstat(p)
		if err != nil {
			fail(f, "It no longer exists.")
			continue
		}
		if info.IsDir() {
			fail(f, "It's a folder; only files are sent from here.")
			continue
		}
		if req.Permanent {
			err = s.bin.remove(p)
		} else {
			if s.bin.noBin(p) != "" {
				res.NoBin = append(res.NoBin, f)
				continue
			}
			err = s.bin.recycle(p)
		}
		if err == nil {
			if _, statErr := os.Lstat(p); statErr == nil {
				err = errors.New("it is still there")
			}
		}
		if err != nil {
			s.log.Warn("send to the bin", "path", p, "permanent", req.Permanent, "error", err)
			if req.Permanent {
				fail(f, "It couldn't be deleted: "+core.Sentence(err.Error()))
			} else {
				fail(f, binFailure(err))
			}
			continue
		}
		res.Done = append(res.Done, f)
		res.Freed += f.Size
	}
	s.recordTrash(ctx, req, res)
	return res
}

func (s *Service) recordTrash(ctx context.Context, req core.StorageTrashRequest, res core.StorageTrashResult) {
	if len(res.Done) == 0 && len(res.Failed) == 0 {
		return // nothing was tried (all of it needs a permanent delete)
	}
	bin := core.RecycleBinName()
	var title string
	switch {
	case req.Duplicates && req.Permanent:
		title = "Duplicate copies deleted permanently"
	case req.Duplicates:
		title = "Duplicate copies sent to the " + bin
	case len(req.Files) == 1 && req.Permanent:
		title = req.Files[0].Name + " deleted permanently"
	case len(req.Files) == 1:
		title = req.Files[0].Name + " sent to the " + bin
	case req.Permanent:
		title = "Files deleted permanently"
	default:
		title = "Files sent to the " + bin
	}
	summary := core.StorageBytes(res.Freed) + " freed."
	var err error
	if len(res.Failed) > 0 {
		why := res.Failed[0].Why
		if len(res.Done) == 0 {
			err = errors.New(why)
		} else {
			summary += fmt.Sprintf(" %d couldn't be moved: %s", len(res.Failed), why)
		}
	}
	var x core.Tally
	if res.Freed > 0 && len(res.Done) > 0 {
		x = core.Tally{K: "freed", B: res.Freed}
	}
	s.recordX(ctx, "storage.trash", title, summary, err, x)
}

// Restore takes files back out of the bin, to where they were.
func (s *Service) Restore(ctx context.Context, paths []string) (int, error) {
	n := 0
	var first error
	for _, p := range paths {
		if err := s.bin.restore(filepath.Clean(p)); err != nil {
			s.log.Warn("restore from the bin", "path", p, "error", err)
			if first == nil {
				first = err
			}
			continue
		}
		n++
	}
	title := "Put back from the " + core.RecycleBinName()
	summary := fmt.Sprintf("%d of %d restored.", n, len(paths))
	if n == 0 && first != nil {
		s.record(ctx, "storage.restore", title, "", first)
	} else {
		if first != nil {
			summary += " " + core.Sentence(first.Error())
		}
		s.record(ctx, "storage.restore", title, summary, nil)
	}
	if n == 0 {
		return 0, first
	}
	return n, nil
}

func (s *Service) record(ctx context.Context, kind, title, summary string, err error) {
	s.recordX(ctx, kind, title, summary, err, core.Tally{})
}

// recordX records an activity with what it counts for the weekly report.
func (s *Service) recordX(ctx context.Context, kind, title, summary string, err error, x core.Tally) {
	if s.rec == nil {
		return
	}
	a := core.Activity{At: s.now(), Kind: kind, Title: title, Outcome: core.OutcomeSuccess, Summary: summary, X: x}
	if err != nil {
		a.Outcome, a.Summary = core.OutcomeFailed, core.Sentence(err.Error())
	}
	if _, rerr := s.rec.AddActivity(context.WithoutCancel(ctx), a); rerr != nil {
		s.log.Error("record activity", "error", rerr)
	}
}

// within is true when p is dir or inside it (both normalised).
func within(p, dir string) bool {
	if dir == "" || p == "" {
		return false
	}
	if p == dir {
		return true
	}
	sep := string(filepath.Separator)
	return strings.HasPrefix(p, strings.TrimRight(dir, sep)+sep)
}

// sizeUpTo is the size of a file or folder, stopping once it passes limit.
// Links aren't followed.
func sizeUpTo(path string, limit int64) int64 {
	info, err := os.Lstat(path)
	if err != nil {
		return 0
	}
	if !info.IsDir() {
		return info.Size()
	}
	var total int64
	stack := []string{path}
	for len(stack) > 0 {
		d := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if e.Type()&os.ModeSymlink != 0 {
				continue
			}
			p := filepath.Join(d, e.Name())
			if e.IsDir() {
				stack = append(stack, p)
				continue
			}
			if i, err := e.Info(); err == nil {
				total += i.Size()
			}
			if total > limit {
				return total
			}
		}
	}
	return total
}

// Recycle sends one file or folder to the Recycle Bin (the Trash). It
// refuses when the bin wouldn't really keep it, instead of deleting it for
// good.
func Recycle(path string) error {
	home, _ := os.UserHomeDir()
	r := newRecycler(home)
	if why := r.noBin(path); why != "" {
		return fmt.Errorf("the %s can't keep it, so it was left as is", core.RecycleBinName())
	}
	if err := r.recycle(path); err != nil {
		return err
	}
	if _, err := os.Lstat(path); err == nil {
		return errors.New("it is still there")
	}
	return nil
}
