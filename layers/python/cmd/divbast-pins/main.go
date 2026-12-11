// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Command divbast-pins writes the image's Python project and its lock
// from what the repository names.
//
// Usage:
//
//	go run ./cmd/divbast-pins [-check] [-C DIR]
//
// It reads, in DIR, the repository's root by default:
//   - the Containerfile's dhi.io/python images, which must be one Python;
//   - python/sources.toml: requirements, the URLs of upstream's own
//     requirements files, each https at a full commit, written with the
//     Containerfile's ARGs as ${NAME}; extra, the requirements the app adds,
//     each with its reason; and build, the build backends the source
//     releases need.
//
// It fetches each requirements file, and each its -r lines name, with
// three attempts, and writes:
//   - pyproject.toml: upstream's requirements, normalised, then extra's,
//     as the project's dependencies; build as the dependency group build;
//     requires-python the Containerfile's Python; and [tool.uv]
//     exclude-newer = "3 days", so no resolve takes a release younger;
//   - uv.lock, which uv lock resolves from it, keeping every version the
//     uv.lock already there allows. A set uv cannot resolve fails with
//     uv's own message, and nothing is written;
//   - ty.toml, when DIR has one: its python-version, set to that Python.
//
// uv comes from PATH, as mise.toml pins it, and needs that Python, which
// mise.toml pins too; uv lock downloads one where none is found.
//
// Renovate runs it in each pull request that moves the app or the DHI
// Python. With -check it writes nothing: it prints a unified diff of
// pyproject.toml and ty.toml where they differ from what the sources give,
// and then has uv check, offline, that uv.lock is what pyproject.toml
// resolves to; it exits 1 if either is stale.
//
// Exit codes:
//
//	0  the files written, or, with -check, already current
//	1  a file is stale, with -check; or the sources, a requirements
//	   file's server or uv refused what the files need, or a file could
//	   not be read or written
//	2  the command line is wrong
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"syscall"

	"github.com/divbast/oci-image-template/layers/python/internal/pins"
)

const name = "divbast-pins"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], pins.DefaultUpstream(os.Stderr), os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run is the command, reading upstream through up.
func run(ctx context.Context, args []string, up *pins.Upstream, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	check := flags.Bool("check", false, "write nothing; print a diff of each stale file, have uv check uv.lock, and exit 1 if any is stale")
	dir := flags.String("C", ".", "the repository's root `DIR`")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() > 0 {
		complain(stderr, "unexpected argument %q", flags.Arg(0))
		flags.Usage()
		return 2
	}
	root, err := os.OpenRoot(*dir)
	if err != nil {
		complain(stderr, "%v", err)
		return 1
	}
	defer func() { _ = root.Close() }() // every write is checked where it is made
	pyproject, ty, err := pins.Generate(ctx, up, root)
	if err != nil {
		complain(stderr, "%v", err)
		return 1
	}
	files := map[string][]byte{pins.PyprojectPath: pyproject}
	if ty != nil {
		files[pins.TyPath] = ty
	}
	old := map[string][]byte{}
	for _, p := range []string{pins.PyprojectPath, pins.TyPath, pins.LockPath} {
		data, readErr := root.ReadFile(p)
		if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
			complain(stderr, "%v", readErr)
			return 1
		}
		old[p] = data
	}
	if *check {
		return checkFiles(ctx, up, *dir, files, old, stdout, stderr)
	}
	lock, err := pins.Lock(ctx, up, pyproject, old[pins.LockPath])
	if err != nil {
		complain(stderr, "%v", err)
		return 1
	}
	files[pins.LockPath] = lock
	// uv has resolved the set, so every file is written, or the first
	// write that fails is named
	for _, p := range []string{pins.PyprojectPath, pins.LockPath, pins.TyPath} {
		data, ok := files[p]
		if !ok || bytes.Equal(old[p], data) {
			continue
		}
		if err = root.WriteFile(p, data, 0o644); err != nil {
			complain(stderr, "%v", err)
			return 1
		}
		if _, err = fmt.Fprintf(stdout, "wrote %s\n", p); err != nil {
			complain(stderr, "write what was written: %v", err)
			return 1
		}
	}
	return 0
}

// checkFiles prints a diff of each of files that differs from old, and
// when none does, has uv check uv.lock in dir; it returns 1 if anything
// is stale.
func checkFiles(ctx context.Context, up *pins.Upstream, dir string, files, old map[string][]byte, stdout, stderr io.Writer) int {
	stale := 0
	for _, p := range []string{pins.PyprojectPath, pins.TyPath} {
		data, ok := files[p]
		if !ok || bytes.Equal(old[p], data) {
			continue
		}
		stale++
		if _, err := io.WriteString(stdout, pins.Diff(p, old[p], data)); err != nil {
			complain(stderr, "write the diff: %v", err)
			return 1
		}
	}
	switch {
	case stale > 0:
		complain(stderr, "%d file(s) do not match python/sources.toml and the Containerfile: run go run ./cmd/%s, and commit what it writes", stale, name)
		return 1
	case old[pins.LockPath] == nil:
		complain(stderr, "there is no %s: run go run ./cmd/%s, and commit what it writes", pins.LockPath, name)
		return 1
	}
	if err := up.UV.Check(ctx, dir); err != nil {
		complain(stderr, "%s is not what %s resolves to: run go run ./cmd/%s, and commit what it writes\n%v", pins.LockPath, pins.PyprojectPath, name, err)
		return 1
	}
	return 0
}

// complain writes one line to stderr, after the command's name.
func complain(stderr io.Writer, format string, args ...any) {
	// A failed write to stderr leaves nowhere better to report it.
	_, _ = fmt.Fprintln(stderr, name+":", fmt.Sprintf(format, args...))
}
