package everystate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Test processes run at the same time and share one directory, and any of them
// may be the first. No lock goes between them. Each takes these steps:
//
//  1. Read the archive in the directory. If its checksum is the one in this
//     package, go to 3.
//  2. Fetch the archive, test its checksum, and put it in the directory.
//  3. Unpack the executable from the bytes that were tested, in memory. If the
//     file in the directory has the same bytes, run it. If not, put it there.
//
// To put a file there is to write it under a name of its own in the same
// directory and to rename it. So a name holds a whole file or none, and two
// processes that both fetch put the same bytes there. Nothing is unpacked from
// bytes that were not tested, and nothing runs that differs from them.

// copyOf is what install puts on the machine.
type copyOf struct {
	archive
	url, dir, binary string
}

// ErrChecksum reports an archive that is not the one Everystate released.
var ErrChecksum = errors.New("the checksum does not match")

const (
	releases = "https://github.com/mattzcarey/everystate/releases/download/"

	fetchTimeout = 2 * time.Minute
	// The files are about 2 MB, and 5 MB unpacked.
	maxFile = 64 << 20
)

func install(ctx context.Context, on files, notes io.Writer, c copyOf) (string, error) {
	kept := c.file(c.name)
	packed, readErr := on.read(kept)
	if readErr != nil || !c.matches(packed) {
		if readErr == nil {
			fmt.Fprintf(notes, "go2tla: %s is damaged, so it is fetched again\n", kept)
		}
		var err error
		if packed, err = c.fetch(ctx, notes); err != nil {
			if readErr == nil && !errors.Is(err, ErrChecksum) {
				// A damaged file is no missing checker: it never skips a test.
				return "", fmt.Errorf("go2tla: %w: %s is damaged, and it could not be fetched again: %v", ErrChecksum, kept, err)
			}
			return "", err
		}
		if err := put(on, kept, packed, 0o644); err != nil {
			return "", cannotKeep(c.dir, err)
		}
	}
	binary, err := unpack(packed, c.binary)
	if err != nil {
		return "", fmt.Errorf("go2tla: %s: %w", c.name, err)
	}
	path := c.file(c.binary)
	if have, err := on.read(path); err == nil && bytes.Equal(have, binary) {
		return path, nil
	}
	if err := put(on, path, binary, 0o755); err != nil {
		return "", cannotKeep(c.dir, err)
	}
	return path, nil
}

// file gives the path of a file in the directory.
func (c copyOf) file(name string) string { return filepath.Join(c.dir, name) }

func cannotKeep(dir string, err error) error {
	return fmt.Errorf("%w: it cannot be kept in %s: %w: make that directory writable, %s", ErrNone, dir, err, instead)
}

func (a archive) matches(data []byte) bool {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) == a.sha256
}

// fetch downloads the archive and tests its checksum. The proxy comes from the
// environment.
func (c copyOf) fetch(ctx context.Context, notes io.Writer) ([]byte, error) {
	fmt.Fprintf(notes, "go2tla: fetching the Everystate %s checker from %s into %s\n", Version, c.url, c.dir)
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	data, err := get(ctx, c.url)
	if err != nil {
		return nil, fmt.Errorf("%w: Everystate %s could not be fetched: %w: run the test again with a connection to github.com, %s", ErrNone, Version, err, instead)
	}
	if !c.matches(data) {
		return nil, fmt.Errorf("go2tla: %w: %s gave %d bytes with SHA-256 %x, and Everystate %s has %s: nothing was unpacked. A proxy may have answered in place of github.com", ErrChecksum, c.url, len(data), sha256.Sum256(data), Version, c.sha256)
	}
	return data, nil
}

// Checksum fetches a file of a release, tests that it holds a checker, and
// gives the SHA-256 of its bytes. The command pin calls it.
func Checksum(ctx context.Context, tag, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	data, err := get(ctx, releases+tag+"/"+name)
	if err != nil {
		return "", err
	}
	goos := "linux"
	if strings.Contains(name, "-win32-") {
		goos = "windows"
	}
	if _, err := unpack(data, executable(goos)); err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFile))
	if err != nil {
		return nil, fmt.Errorf("the download stopped after %d bytes: %w", len(data), err)
	}
	return data, nil
}

// unpack gives the one file called name in a .tar.gz. The archive may hold
// others.
func unpack(packed []byte, name string) ([]byte, error) {
	unzipped, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	for entries := tar.NewReader(unzipped); ; {
		entry, err := entries.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("the archive has no file %s", name)
		}
		if err != nil {
			return nil, err
		}
		if entry.Name != name || entry.Typeflag != tar.TypeReg {
			continue
		}
		if entry.Size > maxFile {
			return nil, fmt.Errorf("%s has %d bytes", name, entry.Size)
		}
		return io.ReadAll(entries)
	}
}

// files is the file system. The check of install stands in for it.
type files interface {
	read(path string) ([]byte, error)
	// reserve makes an empty file in the directory of path, under a name no
	// other process has.
	reserve(path string) (string, error)
	// fill writes a file that is there, and closes it: Windows does not rename
	// an open file, and Linux does not run one that is open to write.
	fill(part string, data []byte, mode fs.FileMode) error
	rename(from, to string) error
	remove(path string)
}

// put writes the whole file or none of it.
func put(on files, path string, data []byte, mode fs.FileMode) error {
	part, err := on.reserve(path)
	if err != nil {
		return err
	}
	if err := on.fill(part, data, mode); err != nil {
		on.remove(part)
		return err
	}
	if err := on.rename(part, path); err != nil {
		on.remove(part)
		// Windows does not replace a file another process runs. That process
		// put the same bytes there.
		if have, readErr := on.read(path); readErr == nil && bytes.Equal(have, data) {
			return nil
		}
		return err
	}
	return nil
}

type disk struct{}

func (disk) read(path string) ([]byte, error) { return os.ReadFile(path) }
func (disk) rename(from, to string) error     { return os.Rename(from, to) }
func (disk) remove(path string)               { os.Remove(path) }

func (disk) reserve(path string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	part, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.part")
	if err != nil {
		return "", err
	}
	return part.Name(), part.Close()
}

func (disk) fill(part string, data []byte, mode fs.FileMode) error {
	if err := os.WriteFile(part, data, 0o600); err != nil {
		return err
	}
	return os.Chmod(part, mode)
}
