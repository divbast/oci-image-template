// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Package pins generates the image's Python project, pyproject.toml, from
// what python/sources.toml names and the DHI Python the Containerfile
// pins, and has uv lock it into uv.lock.
//
// Upstream's own requirements files are the app's requirements, at the
// commit the Containerfile builds, with the app's extra ones added, each
// with its reason. uv resolves the whole set, so nothing here chooses a
// version.
package pins

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The files Generate reads and writes, by their paths in the repository.
const (
	ContainerfilePath = "Containerfile"
	PyprojectPath     = "pyproject.toml"
	LockPath          = "uv.lock"
)

// maxIncludes bounds how many requirements files one source's -r lines
// may reach, so a loop of them ends.
const maxIncludes = 16

// pinnedByCommit is a full commit SHA, as a path segment of a URL.
var pinnedByCommit = regexp.MustCompile(`/[0-9a-f]{40}/`)

// Generate reads the Containerfile, sources.toml and ty.toml in root, and
// returns what pyproject.toml must hold, and ty.toml, nil when root has
// none, with its python-version the Containerfile's Python. It fetches
// each requirements file sources.toml names, and those their -r lines
// name. It runs nothing: Lock does.
func Generate(ctx context.Context, up *Upstream, root *os.Root) (pyproject, ty []byte, err error) {
	cf, err := root.ReadFile(ContainerfilePath)
	if err != nil {
		return nil, nil, err
	}
	args, err := ReadArgs(cf)
	if err != nil {
		return nil, nil, err
	}
	ty, err = root.ReadFile(TyPath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		ty = nil
	case err != nil:
		return nil, nil, err
	default:
		if ty, err = TyConfig(ty, args.PythonVersion); err != nil {
			return nil, nil, err
		}
	}
	data, err := root.ReadFile(SourcesPath)
	if err != nil {
		return nil, nil, err
	}
	src, err := ParseSources(data)
	if err != nil {
		return nil, nil, err
	}
	var deps []string
	add := func(r string) {
		if !slices.Contains(deps, r) {
			deps = append(deps, r)
		}
	}
	for _, raw := range src.Requirements {
		u, expandErr := Expand(cf, raw)
		if expandErr != nil {
			return nil, nil, fmt.Errorf("%s: requirements %s: %w", SourcesPath, raw, expandErr)
		}
		reqs, fetchErr := up.requirements(ctx, u)
		if fetchErr != nil {
			return nil, nil, fetchErr
		}
		for _, r := range reqs {
			add(r)
		}
	}
	for _, e := range src.Extra {
		r, reqErr := NormalizeRequirement(e.Requirement)
		if reqErr != nil {
			return nil, nil, fmt.Errorf("%s: extra: %w", SourcesPath, reqErr)
		}
		add(r)
	}
	var build []string
	for _, b := range src.Build {
		r, reqErr := NormalizeRequirement(b)
		if reqErr != nil {
			return nil, nil, fmt.Errorf("%s: build: %w", SourcesPath, reqErr)
		}
		if !slices.Contains(build, r) {
			build = append(build, r)
		}
	}
	pyproject, err = Pyproject(Project{Python: args.PythonVersion, Dependencies: deps, Build: build})
	if err != nil {
		return nil, nil, err
	}
	return pyproject, ty, nil
}

// requirements fetches the requirements file at u, which must be https at
// a full commit, and each one its -r lines name, relative to it, and
// returns their requirements, in order.
func (up *Upstream) requirements(ctx context.Context, u string) ([]string, error) {
	var out, seen []string
	queue := []string{u}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if slices.Contains(seen, cur) {
			continue
		}
		if seen = append(seen, cur); len(seen) > maxIncludes {
			return nil, fmt.Errorf("%s: its -r lines reach more than %d files", u, maxIncludes)
		}
		switch {
		case !strings.HasPrefix(cur, "https://"):
			return nil, fmt.Errorf("%s names %s, which is not https", SourcesPath, cur)
		case !pinnedByCommit.MatchString(cur):
			return nil, fmt.Errorf("%s names %s, at no full commit: name one by the Containerfile's ARG, as ${APP_COMMIT}", SourcesPath, cur)
		}
		text, err := up.get(ctx, cur)
		if err != nil {
			return nil, err
		}
		reqs, includes, err := ParseRequirements(text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", cur, err)
		}
		out = append(out, reqs...)
		base, err := url.Parse(cur)
		if err != nil {
			return nil, err
		}
		for _, inc := range includes {
			ref, err := url.Parse(inc)
			if err != nil {
				return nil, fmt.Errorf("%s: -r %s: %w", cur, inc, err)
			}
			queue = append(queue, base.ResolveReference(ref).String())
		}
	}
	return out, nil
}

// Lock resolves pyproject, the contents of pyproject.toml, with uv, in a
// directory of its own that also holds lock, the uv.lock there is now,
// nil for none, so that every version it allows stays. It returns the
// uv.lock uv writes, and writes nothing in the repository, so a set uv
// cannot resolve leaves every file as it was.
func Lock(ctx context.Context, up *Upstream, pyproject, lock []byte) ([]byte, error) {
	dir, err := os.MkdirTemp("", "divbast-pins-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }() // a temporary copy, nothing to lose
	if err := os.WriteFile(filepath.Join(dir, PyprojectPath), pyproject, 0o600); err != nil {
		return nil, err
	}
	if lock != nil {
		if err := os.WriteFile(filepath.Join(dir, LockPath), lock, 0o600); err != nil {
			return nil, err
		}
	}
	if err := up.UV.Lock(ctx, dir); err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(dir, LockPath)) //nolint:gosec // G304: the file uv just wrote in this function's own directory
}
