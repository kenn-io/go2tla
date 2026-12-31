// Package everystate finds the Everystate checker, and fetches the release
// go2tla is tested against where the machine has none.
package everystate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Checker is an Everystate executable.
type Checker struct {
	Path string
	// From says how it was found.
	From Origin
	// Passed names a checker on PATH that is not used, and its version, or
	// what is wrong with it.
	Passed string
}

// Origin is where a checker comes from.
type Origin string

const (
	Chosen Origin = "EVERYSTATE_BIN"
	OnPath Origin = "PATH"
	Cached Origin = "go2tla's own copy"
)

// ErrNone reports that there is no checker to run. A checker that is there and
// must not run, as one with a wrong checksum, is another error.
var ErrNone = errors.New("go2tla has no Everystate checker to run")

const instead = "or install Everystate " + Version + " yourself and set EVERYSTATE_BIN to its path"

// found keeps the checker, or that there is none, for the rest of the process,
// by what it depends on.
// The caller that has the turn may fetch one, and the others wait for what it
// finds, so tests that run at the same time in one process fetch it once. A
// mutex would hold a caller that is cancelled until that fetch ends.
var found = search{turn: make(chan struct{}, 1), by: map[string]outcome{}}

type search struct {
	turn chan struct{}
	by   map[string]outcome
}

type outcome struct {
	checker Checker
	err     error
}

// once gives what is kept under key, or what look gives. It keeps a checker,
// and ErrNone: a download that gets no answer takes minutes to fail, and tests
// that each waited for their own would run into the time limit of go test. It
// does not keep what a caller that was cancelled got.
func (s *search) once(ctx context.Context, key string, look func() (Checker, error)) (Checker, error) {
	select {
	case s.turn <- struct{}{}:
	case <-ctx.Done():
		return Checker{}, ctx.Err()
	}
	defer func() { <-s.turn }()
	if kept, ok := s.by[key]; ok {
		return kept.checker, kept.err
	}
	c, err := look()
	if err == nil || errors.Is(err, ErrNone) && ctx.Err() == nil {
		s.by[key] = outcome{c, err}
	}
	return c, err
}

// Find gives the checker to run: the one EVERYSTATE_BIN names, or the one on
// PATH if it is the release go2tla is tested against, or go2tla's own copy of
// that release. It fetches the copy on first use, and says so in one line on
// notes. An older checker on PATH is passed over: it may miss a violation.
func Find(ctx context.Context, notes io.Writer) (Checker, error) {
	if name := os.Getenv("EVERYSTATE_BIN"); name != "" {
		path, err := exec.LookPath(name)
		if err != nil {
			return Checker{}, fmt.Errorf("%w: EVERYSTATE_BIN names none: %w: correct it, or unset it to have go2tla fetch Everystate %s", ErrNone, err, Version)
		}
		return Checker{Path: path, From: Chosen}, nil
	}
	onPath, _ := exec.LookPath("everystate")
	dir, dirErr := os.UserCacheDir()
	return found.once(ctx, onPath+"\x00"+dir, func() (Checker, error) {
		return find(ctx, notes, onPath, dir, dirErr)
	})
}

func find(ctx context.Context, notes io.Writer, onPath, dir string, dirErr error) (Checker, error) {
	passed := ""
	if onPath != "" {
		version, err := VersionOf(ctx, onPath)
		switch {
		case err != nil:
			passed = err.Error()
		case version == Version:
			return Checker{Path: onPath, From: OnPath}, nil
		default:
			passed = "everystate " + version + " at " + onPath
		}
	}
	if err := ctx.Err(); err != nil {
		return Checker{}, err
	}
	platform := runtime.GOOS + "/" + runtime.GOARCH
	file, ok := archives[platform]
	if !ok {
		return Checker{}, fmt.Errorf("%w: Everystate has no release for %s: build Everystate %s from https://github.com/mattzcarey/everystate and set EVERYSTATE_BIN to its path", ErrNone, platform, Version)
	}
	if dirErr != nil {
		return Checker{}, fmt.Errorf("%w: there is no cache directory to keep one in: %w: set one, %s", ErrNone, dirErr, instead)
	}
	path, err := install(ctx, disk{}, notes, copyOf{
		archive: file,
		url:     releases + file.tag + "/" + file.name,
		dir:     filepath.Join(dir, "go2tla", "everystate-"+Version+"-"+runtime.GOOS+"-"+runtime.GOARCH),
		binary:  executable(runtime.GOOS),
	})
	return Checker{path, Cached, passed}, err
}

func executable(goos string) string {
	if goos == "windows" {
		return "everystate.exe"
	}
	return "everystate"
}

// VersionOf asks a checker for its version. The first line of its help is
// "everystate VERSION - ...". It reads standard output alone: a version
// manager's shim may print warnings on standard error.
func VersionOf(ctx context.Context, path string) (string, error) {
	help, err := exec.CommandContext(ctx, path, "-help").Output()
	first, _, _ := bytes.Cut(help, []byte("\n"))
	fields := strings.Fields(string(first))
	if len(fields) < 2 || fields[0] != "everystate" {
		said := first
		if exit, ok := errors.AsType[*exec.ExitError](err); ok && len(bytes.TrimSpace(said)) == 0 {
			said = exit.Stderr
		}
		return "", fmt.Errorf("%s -help did not report a version (%v): %s", path, err, bytes.TrimSpace(said))
	}
	return fields[1], nil
}
