// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	commit = "18a90b4ed962cc56abc9087e305da5c18a3c7275"
	// pnpm 12.29.0's dist.integrity on the npm registry, and its hex, for
	// @pnpm/exe.linux-x64, @pnpm/exe.linux-arm64 and the pnpm package
	// that wraps them.
	integrity        = "sha512-mDruKCmsGUqjfdPn8UuE8f/AyzOnM4jOOcV+biMlUwTZ2JnmZJ2z0Jn0aszNxaMiBR7np8qKvUq+hp+zHYbTQQ=="
	sum              = "983aee2829ac194aa37dd3e7f14b84f1ffc0cb33a73388ce39c57e6e23255304d9d899e6649db3d099f46acccdc5a322051ee7a7ca8abd4abe869fb31d86d341"
	armIntegrity     = "sha512-tejnXtwjwGTI/vmQU5oX5ixkL0EWtLh0Hdi2o+ULaMNxMHMX4nYmV6WXOI4btYxHpC1bz3vx9XhVl4urDg5I3g=="
	armSum           = "b5e8e75edc23c064c8fef990539a17e62c642f4116b4b8741dd8b6a3e50b68c371307317e2762657a597388e1bb58c47a42d5bcf7bf1f57855978bab0e0e48de"
	wrapperIntegrity = "sha512-3q6a4pKKUXx0tiL0aCmoYSZcAk2KJvCQDVUaiU8CaVG4w6i/oJzM2hUtNUra4p/eozZn9nrWsZwHlFClI5oocQ=="
	wrapperSum       = "deae9ae2928a517c74b622f46829a861265c024d8a26f0900d551a894f026951b8c3a8bfa09cccda152d354adae29fdea33667f67ad6b19c079450a5239a2871"
	// packageJSON names pnpm 12.29.0 and admits Node 22.
	packageJSON = `{"name": "template", "private": true, "engines": {"node": "^22.0.0"}, "packageManager": "pnpm@12.29.0"}`
)

// containerfile is a Containerfile with the lines the command reads, its
// pnpm lines set to version and the two hashes.
func containerfile(version, amd64, arm64 string) string {
	return "# a comment\nARG APP_VERSION=1.0.0\nARG APP_COMMIT=" + commit + "\n" +
		"ARG PNPM_VERSION=" + version + "\nARG PNPM_SHA512_AMD64=" + amd64 + "\nARG PNPM_SHA512_ARM64=" + arm64 + "\nFROM scratch\n"
}

// pinnedFile is the Containerfile pinned to pnpm 12.29.0.
func pinnedFile() string {
	return containerfile("12.29.0", sum, armSum)
}

// staleFile is the Containerfile pinned to an older pnpm.
func staleFile() string {
	return containerfile("12.28.0", "00", "00")
}

// registry answers for pnpm 12.29.0's @pnpm/exe.linux-x64 with integ as
// its dist.integrity, and for its @pnpm/exe.linux-arm64 and pnpm with
// their own, serves upstream as an upstream's package.json at the commit,
// and 404s anything else, over TLS. It returns the sources that read it,
// whose origin is its own.
func registry(t *testing.T, integ, upstream string) sources {
	t.Helper()
	mux := http.NewServeMux()
	for name, integ := range map[string]string{
		"@pnpm/exe.linux-x64": integ, "@pnpm/exe.linux-arm64": armIntegrity, "pnpm": wrapperIntegrity,
	} {
		base := name[strings.LastIndex(name, "/")+1:]
		mux.HandleFunc("GET /registry/"+name+"/12.29.0", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"name":"` + name + `","version":"12.29.0","dist":{"integrity":"` + integ +
				`","tarball":"https://registry.npmjs.org/` + name + `/-/` + base + `-12.29.0.tgz"}}`))
		})
	}
	mux.HandleFunc("GET /upstream/"+commit+"/package.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(upstream))
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	return sources{registry: srv.URL + "/registry", client: srv.Client()}
}

// origin is the stub's own scheme and host.
func origin(src sources) string {
	return strings.TrimSuffix(src.registry, "/registry")
}

// repo writes a Containerfile with text, and app/package.json with pkg
// unless it is empty, into a new directory, and returns the directory.
func repo(t *testing.T, text, pkg string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Containerfile"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if pkg != "" {
		if err := os.Mkdir(filepath.Join(dir, "app"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "app", "package.json"), []byte(pkg), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// runIn runs the command in dir with args, reading src, and returns its
// exit code, output, and the Containerfile afterwards.
func runIn(t *testing.T, src sources, dir string, args ...string) (code int, stdout, stderr, after string) {
	t.Helper()
	var out, errs strings.Builder
	code = run(t.Context(), append([]string{"-C", dir}, args...), src, &out, &errs)
	b, err := os.ReadFile(filepath.Join(dir, "Containerfile")) //nolint:gosec // G304: the test's own temporary directory
	if err != nil {
		t.Fatal(err)
	}
	return code, out.String(), errs.String(), string(b)
}

// TestWritesPnpmPin checks stale pnpm lines are is replaced by the version the
// app's package.json names and the registry's sha512 of it, and nothing
// else in the Containerfile changes.
func TestWritesPnpmPin(t *testing.T) {
	t.Parallel()
	src := registry(t, integrity, "")
	dir := repo(t, staleFile(), packageJSON)
	code, stdout, stderr, after := runIn(t, src, dir)
	if code != 0 {
		t.Fatalf("exit %d, want 0; stderr:\n%s", code, stderr)
	}
	if want := pinnedFile(); after != want {
		t.Errorf("the Containerfile is\n%s\nwant\n%s", after, want)
	}
	if !strings.HasPrefix(stdout, "wrote Containerfile:\nARG PNPM_VERSION=12.29.0\n") {
		t.Errorf("stdout:\n%s", stdout)
	}
	// Run again: nothing left to change, and -check agrees.
	if code, _, stderr, _ = runIn(t, src, dir, "-check"); code != 0 {
		t.Errorf("-check after writing: exit %d, want 0; stderr:\n%s", code, stderr)
	}
}

// TestReadsUpstreamPackage checks -package takes an https URL, with the
// Containerfile's ARGs written as ${NAME} in it, and reads the
// package.json there, as an app built from an upstream reads the
// upstream's at the commit it pins.
func TestReadsUpstreamPackage(t *testing.T) {
	t.Parallel()
	src := registry(t, integrity, packageJSON)
	dir := repo(t, staleFile(), "")
	code, _, stderr, after := runIn(t, src, dir, "-package", origin(src)+"/upstream/${APP_COMMIT}/package.json")
	if code != 0 || after != pinnedFile() {
		t.Errorf("exit %d, Containerfile:\n%s\nstderr:\n%s", code, after, stderr)
	}
}

// TestCheckFailsOnMismatch checks -check exits 1 on stale pnpm lines,
// shows them and the current ones, and writes nothing.
func TestCheckFailsOnMismatch(t *testing.T) {
	t.Parallel()
	src := registry(t, integrity, "")
	for name, text := range map[string]string{
		"version":    containerfile("12.28.0", sum, armSum),
		"amd64 hash": containerfile("12.29.0", strings.Repeat("0", 128), armSum),
		"arm64 hash": containerfile("12.29.0", sum, strings.Repeat("0", 128)),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := repo(t, text, packageJSON)
			code, stdout, _, after := runIn(t, src, dir, "-check")
			if code != 1 {
				t.Errorf("exit %d, want 1", code)
			}
			if after != text {
				t.Errorf("-check wrote the Containerfile:\n%s", after)
			}
			if !strings.Contains(stdout, "+ARG PNPM_VERSION=12.29.0\n+ARG PNPM_SHA512_AMD64="+sum+"\n+ARG PNPM_SHA512_ARM64="+armSum+"\n") {
				t.Errorf("stdout does not show the lines it wants:\n%s", stdout)
			}
		})
	}
}

// TestRefuses checks each input the pin cannot be made from fails, exit 1,
// with the Containerfile left as it was.
func TestRefuses(t *testing.T) {
	t.Parallel()
	good := staleFile()
	for name, c := range map[string]struct {
		pkg, integrity, containerfile, want string
		args                                []string
	}{
		"lines apart": {
			pkg: packageJSON, integrity: integrity,
			containerfile: strings.Replace(good, "\nARG PNPM_SHA512_ARM64", "\n# between\nARG PNPM_SHA512_ARM64", 1), want: "0 sets",
		},
		"no package.json":   {integrity: integrity, containerfile: good, want: "package.json"},
		"not json":          {pkg: "packageManager: pnpm", integrity: integrity, containerfile: good, want: "app/package.json"},
		"not pnpm":          {pkg: `{"packageManager":"yarn@4.0.0","engines":{"node":"^22.0.0"}}`, integrity: integrity, containerfile: good, want: "not of the form pnpm@X.Y.Z"},
		"no packageManager": {pkg: `{"name":"x"}`, integrity: integrity, containerfile: good, want: `packageManager ""`},
		"sha256 hash": {
			pkg: `{"packageManager":"pnpm@12.29.0+sha256.` + strings.Repeat("a", 64) + `"}`, integrity: integrity,
			containerfile: good, want: "not of the form pnpm@X.Y.Z",
		},
		"no release":     {pkg: `{"packageManager":"pnpm@12.99.0"}`, integrity: integrity, containerfile: good, want: "404"},
		"sha1 integrity": {pkg: packageJSON, integrity: "sha1-AAAAAAAAAAAAAAAAAAAAAAAAAAA=", containerfile: good, want: "not one sha512"},
		"corepack hash differs": {
			pkg:       `{"packageManager":"pnpm@12.29.0+sha512.` + sum + `"}`,
			integrity: integrity, containerfile: good, want: "hashes pnpm 12.29.0 as",
		},
		"no engines.node":     {pkg: `{"packageManager":"pnpm@12.29.0"}`, integrity: integrity, containerfile: good, want: "no engines.node"},
		"engines.node unread": {pkg: `{"packageManager":"pnpm@12.29.0","engines":{"node":"~22.19.0"}}`, integrity: integrity, containerfile: good, want: "cannot read"},
		"an ARG the Containerfile lacks": {
			integrity: integrity, containerfile: good, want: "ARG OTHER_COMMIT",
			args: []string{"-package", "https://example.invalid/${OTHER_COMMIT}/package.json"},
		},
		"plain http": {
			integrity: integrity, containerfile: good, want: "neither a path in the repository nor an https URL",
			args: []string{"-package", "http://example.invalid/package.json"},
		},
		"a path outside": {
			integrity: integrity, containerfile: good, want: "package.json",
			args: []string{"-package", "../package.json"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := repo(t, c.containerfile, c.pkg)
			code, _, stderr, after := runIn(t, registry(t, c.integrity, ""), dir, c.args...)
			if code != 1 {
				t.Errorf("exit %d, want 1", code)
			}
			if !strings.Contains(stderr, c.want) {
				t.Errorf("stderr does not say %q:\n%s", c.want, stderr)
			}
			if after != c.containerfile {
				t.Errorf("the Containerfile changed:\n%s", after)
			}
			if _, err := os.Stat(filepath.Join(dir, boundsFile)); err == nil {
				t.Errorf("%s was written", boundsFile)
			}
		})
	}
}

// TestCorepackHashMatches checks a packageManager with the registry's own
// sha512 of the pnpm package appended, as corepack writes it, gives the
// same pin.
func TestCorepackHashMatches(t *testing.T) {
	t.Parallel()
	dir := repo(t, staleFile(), `{"packageManager":"pnpm@12.29.0+sha512.`+wrapperSum+`","engines":{"node":"^22.0.0"}}`)
	if code, _, stderr, after := runIn(t, registry(t, integrity, ""), dir); code != 0 || after != pinnedFile() {
		t.Errorf("exit %d, Containerfile:\n%s\nstderr:\n%s", code, after, stderr)
	}
}

// TestUsage checks a stray argument is exit 2.
func TestUsage(t *testing.T) {
	t.Parallel()
	var out, errs strings.Builder
	if code := run(t.Context(), []string{"extra"}, sources{}, &out, &errs); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
}

// nodeRule reads the bounds file in dir, which must hold one rule, and
// returns it.
func nodeRule(t *testing.T, dir string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, boundsFile)) //nolint:gosec // G304: the test's own temporary directory
	if err != nil {
		t.Fatal(err)
	}
	var preset struct {
		Schema       string           `json:"$schema"`
		PackageRules []map[string]any `json:"packageRules"`
	}
	if err := json.Unmarshal(b, &preset); err != nil {
		t.Fatalf("%s: %v\n%s", boundsFile, err, b)
	}
	if preset.Schema != "https://docs.renovatebot.com/renovate-schema.json" || len(preset.PackageRules) != 1 {
		t.Fatalf("%s is not a preset of one rule:\n%s", boundsFile, b)
	}
	return preset.PackageRules[0]
}

// withEngines is packageJSON with engines.node set to engines.
func withEngines(engines string) string {
	return `{"name": "template", "private": true, "engines": {"node": "` + engines + `"}, "packageManager": "pnpm@12.29.0"}`
}

// TestWritesNodeBounds checks the bounds file holds DHI's Node images to
// the even majors engines.node admits, and that -check then finds
// nothing stale.
func TestWritesNodeBounds(t *testing.T) {
	t.Parallel()
	src := registry(t, integrity, "")
	for engines, want := range map[string]string{
		"^22.0.0":            `/^22\./`,
		"^22.0.0 || ^24.0.0": `/^(22|24)\./`,
	} {
		t.Run(engines, func(t *testing.T) {
			t.Parallel()
			dir := repo(t, pinnedFile(), withEngines(engines))
			if code, _, stderr, _ := runIn(t, src, dir); code != 0 {
				t.Fatalf("exit %d, want 0; stderr:\n%s", code, stderr)
			}
			rule := nodeRule(t, dir)
			if got := rule["allowedVersions"]; got != want {
				t.Errorf("allowedVersions %v, want %s", got, want)
			}
			names, _ := json.Marshal(rule["matchPackageNames"])
			if string(names) != `["dhi.io/node"]` {
				t.Errorf("matchPackageNames %s", names)
			}
			if d, _ := rule["description"].(string); !strings.Contains(d, engines) {
				t.Errorf("the description does not name engines.node %q: %q", engines, d)
			}
			if code, stdout, stderr, _ := runIn(t, src, dir, "-check"); code != 0 {
				t.Errorf("-check after writing: exit %d, want 0; stdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
		})
	}
}

// TestCheckFailsOnStaleBounds checks -check exits 1 when the bounds file
// is missing or holds another bound, while the Containerfile is current,
// and writes nothing.
func TestCheckFailsOnStaleBounds(t *testing.T) {
	t.Parallel()
	src := registry(t, integrity, "")
	pkg := withEngines("^22.0.0 || ^24.0.0")
	written := repo(t, pinnedFile(), pkg)
	if code, _, stderr, _ := runIn(t, src, written); code != 0 {
		t.Fatalf("exit %d; stderr:\n%s", code, stderr)
	}
	current, err := os.ReadFile(filepath.Join(written, boundsFile)) //nolint:gosec // G304: the test's own temporary directory
	if err != nil {
		t.Fatal(err)
	}
	stale := strings.Replace(string(current), `/^(22|24)\\./`, `/^22\\./`, 1)
	if stale == string(current) {
		t.Fatalf("the bound to replace is not in:\n%s", current)
	}
	for name, text := range map[string]*string{"missing": nil, "another bound": &stale} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := repo(t, pinnedFile(), pkg)
			path := filepath.Join(dir, boundsFile)
			if text != nil {
				if err := os.WriteFile(path, []byte(*text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			code, stdout, _, after := runIn(t, src, dir, "-check")
			if code != 1 {
				t.Errorf("exit %d, want 1", code)
			}
			if !strings.Contains(stdout, boundsFile+" is stale") || !strings.Contains(stdout, `/^(22|24)\\./`) {
				t.Errorf("stdout does not show the bound it wants:\n%s", stdout)
			}
			if after != pinnedFile() {
				t.Errorf("the Containerfile changed:\n%s", after)
			}
			b, err := os.ReadFile(path) //nolint:gosec // G304: the test's own temporary directory
			switch {
			case text == nil && err == nil:
				t.Errorf("-check wrote %s", boundsFile)
			case text != nil && string(b) != *text:
				t.Errorf("-check rewrote %s:\n%s", boundsFile, b)
			}
		})
	}
}
