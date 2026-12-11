// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package main

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/divbast/oci-image-template/layers/python/internal/pins"
)

const commit = "ffc619947b5ba4e6520e3a0bc70680024e184b2f"

// containerfile is the start of an app's Containerfile, as the tool reads
// it: the commit of the upstream it builds, and DHI's Python.
const containerfile = `ARG APP_VERSION=1.2.0
ARG APP_COMMIT=` + commit + `
ARG RUNTIME_IMAGE=dhi.io/python:3.15.2-debian13@sha256:c6c9414d78bd285be1a4dacfb94ae61732c77019605b1678792823e319b720f6
FROM dhi.io/python:3.15.2-debian13-dev@sha256:c73e2cb9e8d56cfab7f01b99f67b2c830e84e7397dfe666d8bfaf5a69ad0ce85 AS deps
FROM ${RUNTIME_IMAGE}
`

const upstreamPath = "/owner/app/" + commit + "/requirements.txt"

// wheel writes a pure wheel of name at version into dir, as a package
// index would serve it.
func wheel(t *testing.T, dir, name, version string) {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	info := name + "-" + version + ".dist-info/"
	for path, text := range map[string]string{
		name + "/__init__.py": "",
		info + "METADATA":     "Metadata-Version: 2.1\nName: " + name + "\nVersion: " + version + "\n",
		info + "WHEEL":        "Wheel-Version: 1.0\nGenerator: test\nRoot-Is-Purelib: true\nTag: py3-none-any\n",
		info + "RECORD":       "",
	} {
		w, err := z.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+"-"+version+"-py3-none-any.whl"), buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fixture is a repository whose upstream's requirements.txt is upstream,
// until set changes it, served by a stand-in for GitHub, and a uv that
// resolves offline from a directory of wheels alone, which holds demo 1.0
// and 2.0, and setuptools for the build group.
func fixture(t *testing.T, upstream string) (up *pins.Upstream, dir string, set func(string)) {
	t.Helper()
	var mu sync.Mutex
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != upstreamPath {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		_, _ = w.Write([]byte(upstream))
	}))
	t.Cleanup(srv.Close)
	wheels := t.TempDir()
	wheel(t, wheels, "demo", "1.0")
	wheel(t, wheels, "demo", "2.0")
	wheel(t, wheels, "setuptools", "80.0")
	dir = t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "python"), 0o750); err != nil {
		t.Fatal(err)
	}
	sources := `requirements = ["` + srv.URL + `/owner/app/${APP_COMMIT}/requirements.txt"]
extra = []
build = ["setuptools"]
`
	for name, text := range map[string]string{"Containerfile": containerfile, "python/sources.toml": sources} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// uv resolves from the fixture's wheels alone: offline, so no index is
	// read, and with a cache of its own, so nothing another run cached
	// counts as available
	env := []string{"UV_OFFLINE=1", "UV_FIND_LINKS=" + wheels, "UV_CACHE_DIR=" + t.TempDir()}
	set = func(text string) {
		mu.Lock()
		defer mu.Unlock()
		upstream = text
	}
	return &pins.Upstream{Client: srv.Client(), UV: pins.UV{Path: "uv", Env: env}}, dir, set
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name))) //nolint:gosec // G304: the test's own temporary file
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// runIn runs the command in dir, and returns its exit code, stdout and
// stderr.
func runIn(t *testing.T, up *pins.Upstream, dir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errs bytes.Buffer
	code = run(t.Context(), append([]string{"-C", dir}, args...), up, &out, &errs)
	return code, out.String(), errs.String()
}

// TestGenerateAndCheck writes the project and its lock, then holds them:
// -check passes on what it wrote, names the difference in a
// pyproject.toml edited by hand, and fails, with uv's word, on a uv.lock
// edited by hand; -check writes nothing.
func TestGenerateAndCheck(t *testing.T) {
	t.Parallel()
	up, dir, _ := fixture(t, "demo>=1\n")

	if code, out, _ := runIn(t, up, dir, "-check"); code != 1 || !strings.Contains(out, "+++ pyproject.toml") {
		t.Errorf("-check before any project = %d, %q; want 1 and a diff creating pyproject.toml", code, out)
	}
	if code, out, errs := runIn(t, up, dir); code != 0 || !strings.Contains(out, "wrote pyproject.toml\nwrote uv.lock\n") {
		t.Fatalf("generate = %d, %q; stderr: %s; want 0, and both written", code, out, errs)
	}
	lock := read(t, dir, "uv.lock")
	if !strings.Contains(lock, "name = \"demo\"\nversion = \"2.0\"") || !strings.Contains(lock, `exclude-newer-span = "P3D"`) {
		t.Errorf("uv.lock =\n%s\nwant demo 2.0, held 3 days", lock)
	}
	if code, out, errs := runIn(t, up, dir, "-check"); code != 0 || out != "" {
		t.Errorf("-check when current = %d, %q (stderr %q); want 0 and nothing", code, out, errs)
	}

	// pyproject.toml edited by hand
	pyproject := read(t, dir, "pyproject.toml")
	write(t, dir, "pyproject.toml", strings.Replace(pyproject, `"demo>=1"`, `"demo>=1,<2"`, 1))
	code, out, errs := runIn(t, up, dir, "-check")
	if code != 1 || !strings.Contains(out, `-    "demo>=1,<2",`) || !strings.Contains(out, `+    "demo>=1",`) || !strings.Contains(errs, "python/sources.toml") {
		t.Errorf("-check of an edited pyproject.toml = %d,\n%s\n%s\nwant 1 and a diff naming the change", code, out, errs)
	}
	if read(t, dir, "pyproject.toml") == pyproject {
		t.Error("-check rewrote pyproject.toml")
	}

	// uv.lock edited by hand
	write(t, dir, "pyproject.toml", pyproject)
	write(t, dir, "uv.lock", strings.Replace(lock, `name = "setuptools"`, `name = "setuptool"`, 1))
	if code, _, errs = runIn(t, up, dir, "-check"); code != 1 || !strings.Contains(errs, "uv.lock is not what pyproject.toml resolves to") {
		t.Errorf("-check of an edited uv.lock = %d, %q; want 1, naming uv.lock", code, errs)
	}
}

// TestKeepsLockedVersions is upstream widening a range: the version
// uv.lock holds still meets it, so it stays, and only a resolve that
// Renovate's lock maintenance runs moves it.
func TestKeepsLockedVersions(t *testing.T) {
	t.Parallel()
	up, dir, set := fixture(t, "demo<2\n")
	if code, _, errs := runIn(t, up, dir); code != 0 {
		t.Fatalf("generate = %d; stderr: %s", code, errs)
	}
	set("demo>=1\n")
	if code, out, errs := runIn(t, up, dir); code != 0 || out != "wrote pyproject.toml\nwrote uv.lock\n" {
		t.Fatalf("generate after upstream moved = %d, %q; stderr: %s", code, out, errs)
	}
	if lock := read(t, dir, "uv.lock"); !strings.Contains(lock, "name = \"demo\"\nversion = \"1.0\"") {
		t.Errorf("uv.lock =\n%s\nwant demo 1.0 kept", lock)
	}
}

// TestUnsatisfiable is an upstream no release satisfies: the command
// fails with uv's message, and writes nothing.
func TestUnsatisfiable(t *testing.T) {
	t.Parallel()
	up, dir, _ := fixture(t, "demo>=3\n")
	code, out, errs := runIn(t, up, dir)
	if code != 1 || !strings.Contains(errs, "No solution found") || !strings.Contains(errs, "demo") {
		t.Errorf("generate = %d, %q; want 1 and uv's message naming demo", code, errs)
	}
	if out != "" {
		t.Errorf("stdout = %q; want nothing written", out)
	}
	for _, f := range []string{"pyproject.toml", "uv.lock"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Errorf("%s was written", f)
		}
	}
}

func TestUsage(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"extra"}, &pins.Upstream{}, &stdout, &stderr); code != 2 {
		t.Errorf("run(extra) = %d, want 2", code)
	}
}

// TestTyFollowsPython checks ty.toml's python-version is the
// Containerfile's Python, held by -check and written with the project, so
// the pull request that brings a new DHI Python minor moves it too; and a
// repository with no ty.toml gets none.
func TestTyFollowsPython(t *testing.T) {
	t.Parallel()
	up, dir, _ := fixture(t, "demo\n")
	if code, out, errs := runIn(t, up, dir); code != 0 || strings.Contains(out, "ty.toml") {
		t.Fatalf("generate with no ty.toml = %d, %q; stderr: %s; want 0, and no ty.toml", code, out, errs)
	}
	const ty = "[environment]\npython-version = \"3.14\"\n\n[terminal]\nerror-on-warning = true\n"
	write(t, dir, "ty.toml", ty)
	if code, out, _ := runIn(t, up, dir, "-check"); code != 1 || !strings.Contains(out, "--- ty.toml") || !strings.Contains(out, `+python-version = "3.15"`) {
		t.Errorf("-check of ty.toml on 3.14 = %d,\n%s\nwant 1 and a diff moving it to the Containerfile's 3.15", code, out)
	}
	if code, out, errs := runIn(t, up, dir); code != 0 || !strings.Contains(out, "wrote ty.toml") {
		t.Fatalf("generate = %d, %q; stderr: %s; want 0, and ty.toml written", code, out, errs)
	}
	if got, want := read(t, dir, "ty.toml"), strings.Replace(ty, "3.14", "3.15", 1); got != want {
		t.Errorf("ty.toml = %q, want %q", got, want)
	}
}
