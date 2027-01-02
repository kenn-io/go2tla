// Command pin writes the version and the checksums of an Everystate release
// into this repository, or checks the ones that are there.
//
//	go run ./internal/everystate/pin 0.4.14   move to that release
//	go run ./internal/everystate/pin          check every file against GitHub
//
// CI runs the check, so a wrong or a missing checksum fails there.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"regexp"

	"go.kenn.io/go2tla/internal/everystate"
)

const (
	release = "internal/everystate/release.go"
	mise    = "mise.toml"
)

var (
	constant = regexp.MustCompile(`(const Version = ")([^"]+)(")`)
	line     = regexp.MustCompile(`(\{"(everystate-[^"]+\.tar\.gz)", ")(v[^"]+)(", ")([0-9a-f]*)("\})`)
	pin      = regexp.MustCompile(`(\[tools\."github:mattzcarey/everystate"\]\r?\nversion = ")([^"]+)(")`)
	number   = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "pin:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	version := everystate.Version
	if len(args) > 0 {
		version = args[0]
	}
	if len(args) > 1 || !number.MatchString(version) {
		return errors.New("usage: go run ./internal/everystate/pin [VERSION], as 0.4.14, from the root of the repository")
	}
	was := map[string]string{}
	now := map[string]string{}
	for _, name := range []string{release, mise} {
		text, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		was[name] = string(text)
	}
	if !constant.MatchString(was[release]) || !line.MatchString(was[release]) || !pin.MatchString(was[mise]) {
		return fmt.Errorf("%s and %s do not have the lines this command writes", release, mise)
	}
	sums := map[string]string{}
	for _, m := range line.FindAllStringSubmatch(was[release], -1) {
		sum, err := everystate.Checksum(ctx, "v"+version, m[2])
		if err != nil {
			return err
		}
		sums[m[2]] = sum
		fmt.Println(sum, m[2])
	}
	now[mise] = pin.ReplaceAllString(was[mise], "${1}"+version+"${3}")
	now[release] = constant.ReplaceAllString(was[release], "${1}"+version+"${3}")
	now[release] = line.ReplaceAllStringFunc(now[release], func(text string) string {
		m := line.FindStringSubmatch(text)
		return m[1] + "v" + version + m[4] + sums[m[2]] + m[6]
	})
	for _, name := range []string{release, mise} {
		switch {
		case now[name] == was[name]:
		case len(args) == 0:
			return fmt.Errorf("%s does not match the files of Everystate %s: run go run ./internal/everystate/pin %[2]s", name, version)
		default:
			if err := os.WriteFile(name, []byte(now[name]), 0o644); err != nil {
				return err
			}
			fmt.Println("wrote", name)
		}
	}
	return nil
}
