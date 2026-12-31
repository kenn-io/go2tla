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
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// No test here reaches the network. The proxy is read once in a process.
func TestMain(m *testing.M) {
	os.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	os.Exit(m.Run())
}

// packed is an archive as a release has it: the Windows one holds a second
// file under the name the other platforms use.
func packed(t testing.TB, files ...[2]string) []byte {
	t.Helper()
	var out bytes.Buffer
	zipped := gzip.NewWriter(&out)
	entries := tar.NewWriter(zipped)
	for _, f := range files {
		if err := entries.WriteHeader(&tar.Header{Name: f[0], Mode: 0o755, Size: int64(len(f[1])), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := entries.Write([]byte(f[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(entries.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// served is a copy to install from a server of the test's, and the number of
// downloads.
func served(t testing.TB, data []byte, answer http.HandlerFunc) (copyOf, *atomic.Int32) {
	t.Helper()
	var asked atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if answer != nil {
			answer(w, r)
			return
		}
		w.Write(data)
	}))
	t.Cleanup(server.Close)
	sum := sha256.Sum256(data)
	return copyOf{
		archive: archive{"checker.tar.gz", "v1", hex.EncodeToString(sum[:])},
		url:     server.URL + "/checker.tar.gz", dir: filepath.Join(t.TempDir(), "made", "by install"), binary: "everystate",
	}, &asked
}

func readFile(t testing.TB, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// parts lists what a failed write left behind.
func parts(t testing.TB, dir string) []string {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(dir, "*.part"))
	if err != nil {
		t.Fatal(err)
	}
	return left
}

func TestInstallFetchesOnceAndSaysSo(t *testing.T) {
	c, asked := served(t, packed(t, [2]string{"everystate.exe", "the other"}, [2]string{"everystate", "the checker"}), nil)
	var notes strings.Builder
	path, err := install(t.Context(), disk{}, &notes, c)
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != "the checker" {
		t.Errorf("installed %q", got)
	}
	if said := notes.String(); strings.Count(said, "\n") != 1 || !strings.Contains(said, c.url) || !strings.Contains(said, c.dir) {
		t.Errorf("want one line that says what is fetched and where it goes, got %q", said)
	}
	if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o755 {
		t.Errorf("the checker cannot run: %v %v", info.Mode(), err)
	}
	notes.Reset()
	if again, err := install(t.Context(), disk{}, &notes, c); err != nil || again != path || asked.Load() != 1 || notes.Len() != 0 {
		t.Errorf("want the copy used again without a word, got %q %v after %d downloads: %q", again, err, asked.Load(), notes.String())
	}
}

// Nothing that differs from the release's bytes is unpacked, kept or run,
// whether it came from the network or was in the directory.
func TestInstallRefusesWhatIsNotTheRelease(t *testing.T) {
	good := packed(t, [2]string{"everystate", "the checker"})
	evil := packed(t, [2]string{"everystate", "another program"})
	t.Run("downloaded", func(t *testing.T) {
		c, _ := served(t, good, func(w http.ResponseWriter, _ *http.Request) { w.Write(evil) })
		_, err := install(t.Context(), disk{}, new(strings.Builder), c)
		if !errors.Is(err, ErrChecksum) || errors.Is(err, ErrNone) {
			t.Errorf("want a checksum that does not match, and no missing checker, got %v", err)
		}
		if _, err := os.Stat(c.dir); !os.IsNotExist(err) {
			t.Errorf("something was kept: %v", err)
		}
	})
	for _, file := range []string{"checker.tar.gz", "everystate"} {
		t.Run("damaged "+file, func(t *testing.T) {
			c, asked := served(t, good, nil)
			path, err := install(t.Context(), disk{}, new(strings.Builder), c)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(c.dir, file), evil, 0o755); err != nil {
				t.Fatal(err)
			}
			if _, err := install(t.Context(), disk{}, new(strings.Builder), c); err != nil {
				t.Fatal(err)
			}
			want := int32(1)
			if file == c.name {
				want = 2
			}
			if got := readFile(t, path); got != "the checker" || asked.Load() != want {
				t.Errorf("the checker is %q after %d downloads, want %d", got, asked.Load(), want)
			}
		})
	}
	t.Run("damaged, and no network", func(t *testing.T) {
		c, _ := served(t, good, nil)
		if _, err := install(t.Context(), disk{}, new(strings.Builder), c); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(c.dir, c.name), good[:len(good)/2], 0o644); err != nil {
			t.Fatal(err)
		}
		c.url = "http://127.0.0.1:1/checker.tar.gz"
		if _, err := install(t.Context(), disk{}, new(strings.Builder), c); !errors.Is(err, ErrChecksum) || errors.Is(err, ErrNone) {
			t.Errorf("want the damage reported, and no missing checker, got %v", err)
		}
	})
}

// Each of these leaves the machine without a checker: a test may skip.
func TestInstallSaysWhyThereIsNoChecker(t *testing.T) {
	good := packed(t, [2]string{"everystate", "the checker"})
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		change func(t *testing.T, c *copyOf)
		want   string
	}{
		"no network":      {change: func(_ *testing.T, c *copyOf) { c.url = "http://127.0.0.1:1/checker.tar.gz" }, want: "could not be fetched"},
		"no such release": {answer: http.NotFound, want: "404 Not Found"},
		"a download that stops": {answer: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1000")
			w.Write(good[:10])
		}, want: "the download stopped after 10 bytes"},
		"a directory that is a file": {change: func(t *testing.T, c *copyOf) {
			c.dir = filepath.Join(t.TempDir(), "file", "below")
			if err := os.WriteFile(filepath.Dir(c.dir), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, want: "it cannot be kept in"},
		"a directory that is read-only": {change: func(t *testing.T, c *copyOf) {
			c.dir = t.TempDir()
			if err := os.Chmod(c.dir, 0o500); err != nil {
				t.Fatal(err)
			}
			if os.WriteFile(filepath.Join(c.dir, "probe"), nil, 0o600) == nil {
				// The directory's mode does not bind root, nor Windows.
				os.Remove(filepath.Join(c.dir, "probe"))
				c.dir = filepath.Join(c.dir, "\x00")
			}
		}, want: "it cannot be kept in"},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := served(t, good, tc.answer)
			if tc.change != nil {
				tc.change(t, &c)
			}
			_, err := install(t.Context(), disk{}, new(strings.Builder), c)
			if !errors.Is(err, ErrNone) || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "EVERYSTATE_BIN") {
				t.Errorf("want no checker, because %q, and what to do, got %v", tc.want, err)
			}
			if left := parts(t, c.dir); len(left) > 0 {
				t.Errorf("left %q", left)
			}
		})
	}
	t.Run("a test that ends", func(t *testing.T) {
		c, _ := served(t, good, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if _, err := install(ctx, disk{}, new(strings.Builder), c); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("want the download to end with the test, got %v", err)
		}
	})
}

const installIn = "GO2TLA_TEST_INSTALL_IN"

// Processes that start at the same time with no copy each get the whole
// checker, whichever wrote it last, and run it. Each is a real process of this
// test's binary, and the checker is a script that says it is whole on its last
// line.
func TestProcessesInstallAtTheSameTime(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the checker of this test is a shell script")
	}
	script := "#!/bin/sh\n" + strings.Repeat("# a long file is written in many parts\n", 100_000) + "echo whole\n"
	const processes = 12
	data := packed(t, [2]string{"everystate", script})
	// No download ends before every process has asked for one.
	var waiting sync.WaitGroup
	waiting.Add(processes)
	c, asked := served(t, data, func(w http.ResponseWriter, _ *http.Request) {
		waiting.Done()
		waiting.Wait()
		w.Write(data)
	})
	if where := os.Getenv(installIn); where != "" {
		c.dir, c.url, _ = strings.Cut(where, "|")
		for range 5 {
			path, err := install(t.Context(), disk{}, os.Stderr, c)
			if err != nil {
				t.Fatal(err)
			}
			if out, err := exec.CommandContext(t.Context(), path).CombinedOutput(); err != nil || string(out) != "whole\n" {
				t.Fatalf("ran a checker that is not whole: %v %s", err, out)
			}
		}
		return
	}
	var all sync.WaitGroup
	for range processes {
		all.Go(func() {
			again := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestProcessesInstallAtTheSameTime$")
			again.Env = append(os.Environ(), installIn+"="+c.dir+"|"+c.url)
			if out, err := again.CombinedOutput(); err != nil {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
	all.Wait()
	if left := parts(t, c.dir); len(left) > 0 || asked.Load() != processes {
		t.Errorf("left %q after %d downloads", left, asked.Load())
	}
}

// fake writes a checker that gives its version and nothing else.
func fake(t *testing.T, dir, version string) string {
	t.Helper()
	path := filepath.Join(dir, "everystate")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho 'a shim warns' >&2\necho 'everystate "+version+" - a TLA+ model checker'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFindTakesTheCheckerInOrder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the checkers of this test are shell scripts")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("EVERYSTATE_BIN", "")
	system := os.Getenv("PATH")
	on := func(version string) string {
		dir := t.TempDir()
		t.Setenv("PATH", dir+string(filepath.ListSeparator)+system)
		return fake(t, dir, version)
	}
	exact := on(Version)
	if got, err := Find(t.Context(), new(strings.Builder)); err != nil || got != (Checker{Path: exact, From: OnPath}) {
		t.Errorf("want the release on PATH, got %v %v", got, err)
	}
	// Control: any other version on PATH is passed over, for a download.
	for _, version := range []string{"0.4.6", Version + "0"} {
		on(version)
		var notes strings.Builder
		if got, err := Find(t.Context(), &notes); !errors.Is(err, ErrNone) || !strings.Contains(err.Error(), "127.0.0.1:1") || !strings.Contains(notes.String(), "fetching") {
			t.Errorf("want %s on PATH passed over for a download through the proxy, got %v %v", version, got, err)
		}
	}
	// With no home directory there is no place to keep one.
	home, cache := os.Getenv("HOME"), os.Getenv("XDG_CACHE_HOME")
	os.Unsetenv("HOME")
	os.Unsetenv("XDG_CACHE_HOME")
	if _, err := Find(t.Context(), new(strings.Builder)); !errors.Is(err, ErrNone) || !strings.Contains(err.Error(), "there is no cache directory") {
		t.Errorf("want no checker without a cache directory, got %v", err)
	}
	os.Setenv("HOME", home)
	os.Setenv("XDG_CACHE_HOME", cache)
	// The user's own choice comes first, at any version.
	chosen := fake(t, t.TempDir(), "0.4.6")
	t.Setenv("EVERYSTATE_BIN", chosen)
	if got, err := Find(t.Context(), new(strings.Builder)); err != nil || got != (Checker{Path: chosen, From: Chosen}) {
		t.Errorf("want the checker EVERYSTATE_BIN names, got %v %v", got, err)
	}
	t.Setenv("EVERYSTATE_BIN", chosen+"-missing")
	if got, err := Find(t.Context(), new(strings.Builder)); !errors.Is(err, ErrNone) {
		t.Errorf("want no other checker in place of the one chosen, got %v %v", got, err)
	}
}

// Callers that overlap share one fetch. One that is cancelled does not wait for
// a fetch that is stuck.
func TestCallersShareOneFetchAndCanGiveUp(t *testing.T) {
	s := search{turn: make(chan struct{}, 1), by: map[string]outcome{}}
	want := Checker{Path: "checker", From: Cached}
	stuck, looking := make(chan struct{}), make(chan struct{})
	var fetched atomic.Int32
	look := func() (Checker, error) {
		if fetched.Add(1) == 1 {
			close(looking)
		}
		<-stuck
		return want, nil
	}
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			if got, err := s.once(t.Context(), "key", look); err != nil || got != want {
				t.Errorf("got %v %v", got, err)
			}
		})
	}
	<-looking
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.once(ctx, "key", look); !errors.Is(err, context.Canceled) {
		t.Errorf("want the cancelled caller to give up, got %v", err)
	}
	close(stuck)
	all.Wait()
	if n := fetched.Load(); n != 1 {
		t.Errorf("fetched %d times", n)
	}
}

// A failed download is not tried again by each test of the process. What a
// cancelled caller got, and a damaged copy, say nothing about the next caller.
func TestCallersShareThatThereIsNoChecker(t *testing.T) {
	cancelled, cancel := context.WithCancel(t.Context())
	defer cancel()
	for name, tc := range map[string]struct {
		ctx  context.Context
		err  error
		want int
	}{
		"no checker":         {t.Context(), fmt.Errorf("%w: no network", ErrNone), 1},
		"a cancelled caller": {cancelled, fmt.Errorf("%w: %w", ErrNone, context.Canceled), 2},
		"a damaged copy":     {t.Context(), errors.New("wrong checksum"), 2},
	} {
		s, looked := search{turn: make(chan struct{}, 1), by: map[string]outcome{}}, 0
		look := func() (Checker, error) {
			looked++
			if tc.ctx == cancelled {
				cancel()
			}
			return Checker{}, tc.err
		}
		for _, ctx := range []context.Context{tc.ctx, t.Context()} {
			if _, err := s.once(ctx, "key", look); !errors.Is(err, tc.err) {
				t.Errorf("%s: want the failure, got %v", name, err)
			}
		}
		if looked != tc.want {
			t.Errorf("%s: looked %d times, want %d", name, looked, tc.want)
		}
	}
}
