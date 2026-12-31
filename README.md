<!-- SPDX-License-Identifier: BSD-2-Clause -->
<!-- SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee> -->

# oci-image-template

A minimal working divbast app: one page, served by a stdlib Go server, in
an image that runs at zero Linux capabilities, with no new privileges, on a
read-only root filesystem as a non-root user. It goes through divbast/ci's shared pipeline exactly as
a real app does: lint, a build for amd64 and arm64, the confinement
contract and its own acceptance suite under Docker and rootless Podman, a
vulnerability scan, and a daily rehearsed publish.

Every new divbast image repository starts as a copy of this one, whatever
its app is written in. A Go app keeps the Go core. A PHP app served by
FrankenPHP moves the PHP layer, `layers/php`, into place: the same page as
a FrankenPHP app, linted here but not built. A .NET app moves the .NET
layer, `layers/dotnet`, into place: the same page again, from ASP.NET Core,
also linted here but not built. A Python app moves the Python layer,
`layers/python`, into place: the same page from Python's standard
library, linted here and not built either. A Node app moves the Node
layer, `layers/node`, into place: the same page from Node's standard
library, run by a Go PID 1, and likewise linted but not built.
[Making a new app](#making-a-new-app) lists what to change, in order.

Its publish job rehearses: it runs every step of a real publish against a
registry it starts inside the job, so nothing reaches ghcr.io and there is
no image to pull. [Publishing](#publishing) says how.

## Base

The image is one static Go binary, `/usr/local/bin/template`, on
[distroless](https://github.com/GoogleContainerTools/distroless)'s
`static-debian13`, which holds nothing else but CA certificates, time zones
and the `nonroot` user. The binary is built in a `golang` stage, at the
newest stable Go, with the standard library alone. Both images are pinned by
digest, and CI builds nothing until it has checked that the distroless
project signed the runtime's digest.

The PHP layer runs [FrankenPHP](https://github.com/php/frankenphp) instead:
PHP 8.5 and Caddy in one binary, built by
[divbast/frankenphp](https://github.com/divbast/frankenphp) and copied in
by digest, on `cc-debian13`, as divbast's PHP apps do.

The .NET layer runs a framework-dependent ASP.NET Core app on
[Docker Hardened Images](https://docs.docker.com/dhi/)' ASP.NET Core
runtime, which holds the .NET runtime, ICU and OpenSSL, and no shell or
package manager. The app is built in their .NET SDK image, and its health
probe, a static Go binary on the standard library, in their Go image. All
three are pinned by digest, and CI checks Docker's signature on each before
the lint runs any of them.

The Python layer runs a Python app on Docker Hardened Images' Python
runtime, which holds Python and no shell or package manager, from a venv
built in their Python `-dev` image. The venv's packages are a uv project:
divbast/ci's `divbast-pins` writes `pyproject.toml` from upstream's own
requirements files and the app's extra ones, which
`python/sources.toml` names, and uv resolves it into `uv.lock`, taking
the newest release that fits. Its build backends are what each source
release `uv.lock` takes asks for in its `[build-system]`, read from the
release itself, so they move with the lock. The build fetches every file `uv.lock`
names by its sha256; then, with no network, the pure packages install
from their wheels and the ones with C or Rust code build from source,
and a test imports every module the venv installs. The demo needs
none. Its health
probe is a static Go binary on the standard library, built in their Go
image. All three are pinned by digest, and CI checks Docker's signature
on each before the lint reads any of them.

The Node layer runs a Node app on Docker Hardened Images' Node
runtime, which holds Node and no shell or package manager, with its
dependencies installed in their Node `-dev` image by the pnpm its
`package.json` names, pinned by version and by the registry's sha512:
fetched by the lockfile's hashes, then installed with no network and no
install script run. Native modules, which the demo has none of, are
built there from source against the image's own Node headers, by blocks
the Containerfile keeps commented until an app enables them. PID 1 is a
static Go binary, `divbast-template`, on the standard library and
divbast/ci's package `supervise`, built in their Go image: it checks the
`/config` volume, runs Node, passes a stop on to it, and is the health
probe. All three images are pinned by digest, and CI checks Docker's
signature on each before the lint reads any of them.

## Container Features

| Property | Value |
|---|---|
| Capabilities | none (`--cap-drop ALL`) |
| Privileges | no new ones (`--security-opt no-new-privileges`), under the engine's seccomp filter |
| Root filesystem | read-only |
| User | uid/gid 65532 (`nonroot`) |
| Port | 8080 (the page), 8081 (health, do not publish), and nothing else listens |
| tmpfs required | `/tmp`, 16 MiB, which nothing can run from (`--tmpfs /tmp:size=16m,noexec,nosuid,nodev`) |
| Volume | none |
| Processes | one: the app, `template serve`, as PID 1 |
| Shell in image | none |
| Package manager | none |
| Outbound network | none |
| Healthy | the shipped probe: `/healthz` 200 **and** `GET /` from loopback exactly `Hello from oci-image-template` |

The app writes nothing, so `/tmp` stays empty: the contract grants one
tmpfs, and 16 MiB is what the acceptance suite gives every container it
runs.

Nothing in the image opens a connection out.

## Running

There is no published image, so build one first, with Podman to match the
command below: `just setup`, then `ENGINE=podman just build`, which tags it
`localhost/oci-image-template:dev`.

```bash
podman run -d --name oci-image-template \
  --cap-drop ALL --read-only --read-only-tmpfs=false \
  --security-opt no-new-privileges \
  --user 65532:65532 \
  --tmpfs /tmp:size=16m,noexec,nosuid,nodev \
  -p 8080:8080 \
  localhost/oci-image-template:dev
```

`--read-only-tmpfs=false` is Podman's alone: without it, Podman mounts
writable tmpfs of its own at `/run`, `/var/tmp` and elsewhere beside the
read-only root. Docker takes the same command without it.

What is served on 8080 is an allowlist: `/`, the page,
`Hello from oci-image-template`. Everything else is a 404 with an empty
body. The acceptance suite checks the page, `/index.php`, `/healthz` and a
path nothing names.

Each request is logged to stdout as JSON. A stop ends the server at once:
it takes SIGTERM, finishes what it is answering within 5 seconds, and exits
0.

## Health

A server that answers can still be broken, so the image ships its own probe
and declares a `HEALTHCHECK`. Docker runs it with no configuration.

Podman does not. Podman's `libimage` reads a healthcheck only out of a
Docker-media-type manifest, and divbast images are published as an OCI
index, so Podman's inspection path never looks at the config's healthcheck
field — [podman/podman#25454](https://github.com/containers/podman/issues/25454)
and [#18904](https://github.com/containers/podman/issues/18904) track it. A
Podman user passes it explicitly:

```bash
podman run -d --health-cmd '["/usr/local/bin/template","health"]' localhost/oci-image-template:dev
```

Under a Quadlet, the equivalent is:

```
HealthCmd=["/usr/local/bin/template","health"]
```

The array above has no leading `"CMD"` on purpose: Podman before 5.8.0
re-splits an array that starts with `"CMD"` into one useless token, so
omitting it is what makes the check work across versions.

| | |
|---|---|
| `/usr/local/bin/template health` | The in-container probe `HEALTHCHECK` runs. Asserts `/healthz` is 200 **and** `GET /` on 8080 answers exactly the page. Prints nothing when healthy; otherwise one line, `<check>: <reason>`, for each half that failed, and exits 1 |
| `http://127.0.0.1:8081/healthz` | 200 `ok` while the server runs |

`/healthz` never goes through 8080's routes, so only the page's exact
answer shows the app port serves the app. The probe asks both. Port 8081
serves nothing else and is meant to stay unpublished.

There is no shell in this image, so a health command given as a plain
string, which Docker and Podman both run through `/bin/sh -c`, can never
pass.

## The pipeline

Three workflows, each a short caller of divbast/ci's reusable workflow of
the same purpose, at one pinned release of it:

- `build.yml` calls `app-check.yml` on every pull request, merge queue
  run, daily slot and button run: lint, the image built for amd64 and arm64
  once every image the Containerfile builds from is verified, the
  acceptance suite against each under Docker and rootless Podman, and the
  scan. Its `required` job is the one check `main`'s ruleset requires. From
  the daily slot and the button, on `main`, it then calls
  `app-publish.yml`.
- `renovate.yml` runs Renovate, as below.
- `stall.yml` fails, and GitHub emails you, when a Renovate pull request
  has been open more than 14 days or red or pending for more than a day, or
  when Renovate has not succeeded in a day.

### Publishing

A merge never publishes. The daily slot publishes `main` when `main` moved
since the commit the published `:latest` was built from, and the button, a
manual run of `build` from `main`, publishes at once.

Here, the publish job calls `app-publish.yml` with `rehearse: true`. It
decides against `ghcr.io/divbast/oci-image-template`, which has never been
published, so every slot and button run publishes. It then starts a
registry inside the job and publishes there instead: it pushes each
architecture, merges them into one index under a staging tag, attests the
index and verifies that attestation, then tags it with the version and
`latest`, and checks both tags as an anonymous client. The attestation is
real, signed for this repository with Sigstore. The run says
`rehearsal: nothing was published to ghcr.io` in a warning and on its
summary.

Only this repository may rehearse: since divbast/ci v2, `rehearse: true`
fails the publish job anywhere else.

## Dependency updates

Every input the Containerfile names is pinned by digest: the `golang`
builder and the distroless runtime. The app is the standard library alone.
The root `go.mod` requires divbast/ci and nothing else, for its package
`supervise`, which the Node layer's PID 1 imports; `test/go.mod` and
`layers/python/test/go.mod` require it for its harness, which the tests
import. All three take it from the checkout in `.ci`, which Renovate's
clone lacks: Renovate ignores the last two, and updates the root module.
The PHP layer's fragment pins the FrankenPHP binary by the digest of
`ghcr.io/divbast/frankenphp:baikal`,
and the .NET, Python and Node layers' Containerfiles their Docker Hardened
Images by tag and digest; the Node layer's pnpm is pinned by version and
sha512, which `divbast-pins` writes from the demo's `package.json`. The
Python layer's toolchain installs the Debian packages
`layers/python/apt.toml` names, and only those builds: divbast/ci's
`divbast-apt-lock` resolves them, every dependency included, for amd64 and arm64, into
`layers/python/apt.lock.json`, each at its exact build and with its
`.deb`'s sha256, and ci's `apt-locked` installs exactly that list.

A pin only moves through a pull request, and
[Renovate](https://docs.renovatebot.com/) opens those. It is scheduled every
6 hours, and runs after every merge to `main`, whenever CI finishes on one
of its branches and when the Dependency Dashboard issue is edited, from
`.github/workflows/renovate.yml`, as the divbast org's `divbast-renovate`
GitHub App. Its settings are divbast/renovate-config's shared presets, and
`renovate.json` adds five rules to them: four for the Python layer's apt
lock and its generated files, of which the one for divbast/ci's pins also
keeps each `go.mod` tidy, and one for the root `go.mod`.
The pull requests Renovate opens here are:

- A new Go release, as a `golang` image, arrives as a pull request that
  moves the builder's tag and digest. A new distroless image arrives as one
  that moves its digest, and CI verifies its signature before it builds.
- A new `:baikal` binary arrives as a pull request that moves the PHP
  layer's digest, and a new `cc-debian13` image as one that moves the PHP
  layer's runtime digest.
- A new .NET SDK or ASP.NET Core image arrives as a pull request of its
  own, since the layer builds with `TargetLatestRuntimePatch` off: the app
  asks for x.0.0 and runs on the runtime image's newest patch, so the two
  patches need not match. A new .NET major moves both of the layer's pins
  in one pull request. A new Go image for its probe is one of its own.
  dhi.io answers nothing without a login, so `renovate.yml` passes Renovate
  the DHI login divbast/infra keeps here. The demo has no `global.json`,
  and its target framework follows its SDK, so a .NET major moves nothing
  else in the template.
- A release of divbast/ci arrives as one pull request that moves every
  workflow's pin of it together, and runs `go mod tidy` in the root
  module, which follows ci's `supervise`, and in `test` and
  `layers/python/test`, which follow its harness.
- A new Go minor on the root `go.mod`'s `go` line arrives as a pull
  request that runs `go run ./cmd/divbast-ci-checkout`, then `go mod tidy`,
  which needs the `.ci` that command makes.
- The toolchain in `mise.toml` and PHPStan in `layers/php/composer.lock`
  move by pull requests of their own.
- The Python and Node layers' pins move by the app preset's rules for
  their paths. A new DHI Python arrives in the org preset's "DHI images
  and packages" pull request, for both of the Python layer's images and
  `mise.toml`'s Python, which runs `go run ./cmd/divbast-ci-checkout` and
  `go -C .ci run ./cmd/divbast-pins -C ../layers/python`, so
  `pyproject.toml`, `uv.lock` and `ty.toml`'s `python-version` move to
  that Python in the same pull request. Renovate's `pep621` manager moves
  `uv.lock` within `pyproject.toml`'s ranges, and never the ranges, which
  are generated, and its lock file maintenance runs `uv lock --upgrade`
  on Mondays and Tuesdays, and the resolve takes the newest releases
  (`pyproject.toml` sets no `exclude-newer`). uv in `mise.toml` and the
  Containerfile's uv image share the group "uv", but the image's bump
  may come alone. The Python layer's
  `apt.toml` moves by the org preset's managers, in that same pull
  request: its roots, its `-dev` image with the Containerfile's, and
  DHI's index date at most once a day, since the roots and the images
  can each need the other's new build. That pull request runs
  `go run ./cmd/divbast-ci-checkout`, then
  `go -C .ci run ./cmd/divbast-apt-lock -C ../layers/python`, so
  `apt.lock.json` moves with it, by `renovate.json`'s one rule: the
  preset's own rule runs the same for an `apt.toml` at the root alone.
  `cmd/divbast-ci-checkout/main.go` is a copy of divbast/ci's, byte for
  byte, which `just lint` checks. A new DHI Node arrives as one pull
  request for both of
  the Node layer's images and the demo's `engines.node`, a new pnpm in
  its `packageManager` as one that runs the layer's
  `go run ./layers/node/cmd/divbast-pins -C layers/node`, so the
  Containerfile's pnpm pin moves with it. divbast/ci's Renovate allows
  each of these commands.

Renovate adds its pull requests to the merge queue once every check on one
has passed, while the repository variable `OCI_IMAGE_TEMPLATE_AUTOMERGE` is
`enabled`. Five kinds first wait for someone to approve them on the
Dependency Dashboard: a new major version of divbast/ci, a raise of
`go.mod`'s `go` line, a .NET major, a Node major and a pnpm major. A Node
major waits for the demo's `engines.node`; a pnpm major waits for someone
to read its settings that refuse another pnpm, which
`build/containerfile_test.go` fails until they are added. Any other value
of the variable, or none, stops queueing from the next run, and Renovate
goes on opening and rebasing pull requests for a person to merge:

    gh variable set OCI_IMAGE_TEMPLATE_AUTOMERGE --body disabled

Each green update joins the merge queue of `main`, which tests it on top of
`main` and merges it with a squash, which GitHub signs, because `main`
accepts only signed commits. Renovate rebases an open update only when it
conflicts with `main`. A pull request that fails in the queue is marked red
until its next commit. A scheduled Renovate run rebuilds a failed Renovate
pull request, up to 3 times in 7 days, and then it waits for a person.

The App, the `renovate` environment holding its key,
`OCI_IMAGE_TEMPLATE_AUTOMERGE` and this repository's rulesets are all
managed from [divbast/infra](https://github.com/divbast/infra).

## Making a new app

The repository is made from this template by its entry in divbast/infra,
which names this repository as its `template` and also gives it its
rulesets, its `renovate` environment and its kill switch. divbast/infra's
README says how. The copy arrives as one commit, and nothing in it is
renamed for you. Then, in this order:

0. **Go, PHP, .NET, Python or Node.** Choose once, first, since every
   step after names the files of one of them. Each of the five deletes
   `layers/`, so
   `.dockerignore`'s `layers/` line goes too, with its comment. In
   `renovate.json`, `ignorePaths` keeps `test/go.mod`, the acceptance
   suite's own module, and drops `layers/python/test/go.mod`. Of its
   `packageRules`, the fourth, for divbast/ci, stays in every app, and so
   does `cmd/divbast-ci-checkout`, which it runs: it keeps `test/go.mod`
   tidy. The first three, the Python layer's, go, and so does what the
   divbast/ci rule has of that layer's: the `divbast-pins`
   and `go -C layers/python/test mod tidy` commands, the `layers/python/` paths in `fileFilters`, and `python` and
   `uv` in `installTools`. A Python app keeps some of these at its root, as
   its steps say.
   Only a Node app's root module imports divbast/ci, for its PID 1. So a
   Node app keeps `go.mod` as it is, the fifth rule, for the root
   `go.mod`, and the `go mod tidy` command, `go.mod` and `go.sum` of the
   divbast/ci rule. Any other app deletes all of these: from `go.mod`, the
   `require` and `replace` lines for divbast/ci, with the comment between
   them, by hand, since `go mod tidy` leaves the `replace` line and no lint
   fails on it; from `renovate.json`, the fifth rule, and from the
   divbast/ci rule the `go mod tidy` command, not `go -C test mod tidy`,
   and `go.mod` and `go.sum` in `fileFilters`, not `test/go.mod` and
   `test/go.sum`. The descriptions follow, and so does what this README
   and `CLAUDE.md` say of the root module.
   With `layers/` goes the lint and verification of each layer
   the app does not move. The
   .NET layer's are the justfile's `dotnet-lint` recipe and the three
   `lint` lines after PHPStan's, which run it, hadolint and
   `docker build --check` on the layer. The Python layer's are the
   justfile's `python-lint` recipe, the import test's Go gates in it
   included, and the three `lint` lines after those, which run it,
   hadolint and `docker build --check` on that layer, and `mise.toml`'s
   ruff, ty, uv and Python, with their comments. The Node
   layer's are the justfile's `node-lint` recipe and the `lint` line after
   those, which runs it. What `lint`'s comment
   says of the layers, dhi.io and the network goes with them, and so does
   `verify-containerfiles` on `build.yml`'s `check` job, with its comment.
   An app other than a .NET one drops the lines for a local dotnet build's
   output as well,
   `src/**/bin` and `src/**/obj` in `.dockerignore` and `**/src/**/bin/`
   and `**/src/**/obj/` in `.gitignore`, each pair with its comment: kept,
   they would hide any `bin/` or `obj/` under a `src/` of the app's own
   from git and the build.
   - **A Go app** keeps the Go core: `cmd/template`, `internal/server` and
     the Containerfile as they are. Delete `layers/`, the justfile's
     `composer install` and PHPStan lines, and `php: true` on
     `build.yml`'s `check` job.
   - **A PHP app** served by FrankenPHP moves `layers/php` into place:
     `git mv layers/php/* .` (its `caddy/`, `php/`, `public/`, `rootfs/`,
     `phpstan.neon` and Composer's files), then deletes `cmd/template`,
     `internal/` and `layers/`, so the root module is
     `cmd/divbast-ci-checkout` alone, whose binary `go build ./...` then
     writes at the root: add `/divbast-ci-checkout` to `.gitignore`. In the
     Containerfile, the
     fragment's lines replace the Go app's, each where its comment says: the
     `RUNTIME_IMAGE` `ARG`, the build stage and the `COPY` from it, the
     `HEALTHCHECK` and the `ENTRYPOINT`. Its `FROM ${RUNTIME_IMAGE}` is
     the Containerfile's own, already there, which stands in the fragment
     for Renovate alone. The justfile's `setup` and
     `lint` go back to `composer install` and
     `vendor/bin/phpstan analyse --no-progress` at the root.
     `test/acceptance/contract_test.go`'s `PID1`, `HealthCmd` and `Exec`
     become FrankenPHP's, as the fragment's `ENTRYPOINT` and
     `HEALTHCHECK` give them, with `Exec` its `version`.
     [Baikal](https://github.com/divbast/baikal-oci-image) and
     [LibreSpeed](https://github.com/divbast/librespeed-oci-image) are
     the fully tested PHP apps to follow.
   - **A .NET app** moves `layers/dotnet` into place, over the Go core;
     [Prowlarr](https://github.com/divbast/prowlarr-oci-image) is the fully
     tested .NET app to follow. The layer's `Containerfile` is a whole one,
     written for the layout this leaves. From the repository's root:
     1. `git rm -r cmd/template internal layers/php layers/python layers/node Containerfile`.
     2. `git mv layers/dotnet/test/* test/`, beside `test/acceptance`, whose
        module, `test/go.mod`, they join, and
        `git mv layers/dotnet/cmd/* cmd/`.
     3. `git mv layers/dotnet/Containerfile layers/dotnet/internal layers/dotnet/src .`
        Then delete the Containerfile's opening comment, on the layer and
        this move, which no longer holds.
     4. `rm -rf layers`: nothing tracked is left in it, but PHPStan's
        `vendor/` may be.
     5. In `cmd/divbast-template/main.go` and
        `internal/probe/probe_test.go`, drop `/layers/dotnet` from the
        probe's import path, which leaves
        `github.com/divbast/oci-image-template/internal/probe` for step 1
        to rename with the module.
     6. In the justfile, delete `composer install` from `setup` and
        PHPStan from its comment, every `lint` line but the first, and
        the `dotnet-lint`, `python-lint` and `node-lint` recipes. The
        first line's `app-lint` lints the root Containerfile, now the
        .NET one, so
        `lint`'s comment says the Docker daemon must be logged in to
        dhi.io for its images.
     7. On `build.yml`'s `check` job, delete `php: true` and
        `verify-containerfiles`, each with its comment. `dhi-username` and
        `DHI_TOKEN` stay, since the build reads dhi.io now.
     8. In `test/acceptance/contract_test.go`, health moves to the app
        port, beside the page: delete the `healthPort` constant and
        `HealthOnly404`, and set `HealthPort: 0` and
        `HealthPath: "/healthz"`. `binary` becomes the probe,
        `/usr/local/bin/divbast-template`, which `Exec` and `healthCmd`
        run, and `serverArgv`, PID 1's argv, the apphost alone:
        `[]string{"/app/bin/Template"}`. Their comments follow.
     9. In `test/acceptance/serves_test.go`, delete `"/healthz"` from
        `refused`, and check with `harness.StatusIs` that GET `/healthz`
        answers 200. The comments follow here too.
     10. Give the app's entry in divbast/infra `dhi = true`, which writes
         the DHI login the workflows pass.
   - **A Python app** moves `layers/python` into place, over the Go core;
     [SABnzbd](https://github.com/divbast/sabnzbd-oci-image) is the fully
     tested Python app to follow. The layer's `Containerfile` is a whole
     one, written for the layout this leaves. From the repository's root:
     1. `git rm -r cmd/template internal layers/php layers/dotnet layers/node Containerfile`.
     2. `git mv layers/python/cmd/* cmd/`, then
        `git mv layers/python/Containerfile layers/python/apt.toml layers/python/apt.lock.json layers/python/apt.lock.json.license layers/python/pyproject.toml layers/python/pyproject.toml.license layers/python/uv.lock layers/python/uv.lock.license layers/python/internal layers/python/app layers/python/python layers/python/ruff.toml layers/python/ty.toml .`
        and `git mv layers/python/test/acceptance/imports test/acceptance/`,
        where the import test joins the suite's module, `test/go.mod`, and
        `git rm layers/python/test/go.mod`.
        Then delete the Containerfile's opening comment, on the layer and
        this move, which no longer holds. In `apt.toml`'s opening comment,
        delete its last sentence, on step 0, and in the command above it
        change `-C ../layers/python` to `-C ..`: at the root,
        `go -C .ci run ./cmd/divbast-apt-lock -C ..` writes the lock, and
        `app-lint` checks it.
     3. `rm -rf layers`: nothing tracked is left in it, but PHPStan's
        `vendor/` may be.
     4. In `cmd/divbast-template/main.go` and
        `internal/probe/probe_test.go`, drop `/layers/python` from the
        import paths, which leaves
        `github.com/divbast/oci-image-template/internal/…` for step 1 to
        rename with the module.
     5. In the justfile, delete `composer install` from `setup` and
        PHPStan from its comment, every `lint` line but the first, and the
        `dotnet-lint` and `node-lint` recipes. Of `python-lint`, keep only
        its first line, without `cd layers/python && `, so it lints the
        root, and run it from `lint`, after the first line, whose own Go
        gates now reach the import test. The first
        line's `app-lint` lints the root Containerfile, now the Python
        one, and its apt lock, so `lint`'s comment says
        the Docker daemon must be logged in to dhi.io for its images, and
        that the lint needs the network, for upstream's requirements
        files. In `ruff.toml`, the import test's script moves with it:
        its per-file ignore names `test/acceptance/imports/imports.py`.
     6. On `build.yml`'s `check` job, delete `php: true` and
        `verify-containerfiles`, each with its comment. `dhi-username` and
        `DHI_TOKEN` stay, since the build reads dhi.io now.
     7. In `test/acceptance/contract_test.go`, health moves to the app
        port, beside the page: delete the `healthPort` constant and
        `HealthOnly404`, and set `HealthPort: 0` and
        `HealthPath: "/healthz"`. `binary` becomes the probe,
        `/usr/local/bin/divbast-template`, which `Exec` and `healthCmd`
        run, and `serverArgv`, PID 1's argv, the demo on the venv's Python:
        `[]string{"/app/venv/bin/python", "-OO", "/app/template/server.py"}`.
        Their comments follow.
     8. In `test/acceptance/serves_test.go`, delete `"/healthz"` from
        `refused`, and check with `harness.StatusIs` that GET `/healthz`
        answers 200. The comments follow here too.
     9. In `renovate.json`, add the app preset's rule for
        `layers/python/pyproject.toml` with the path at the root: the
        `pep621` manager for `pyproject.toml`, with `rangeStrategy`
        `in-range-only`, since divbast-pins generates its ranges. Then
        keep three of its rules for the layer, the ones that run
        divbast/ci's divbast-pins, their paths at the root and `-C ..` in
        place of `-C ../layers/python`, so each runs
        `go run ./cmd/divbast-ci-checkout`, then
        `go -C .ci run ./cmd/divbast-pins -C ..`, both of which divbast/ci's
        Renovate allows: the one for each `pep621` update of
        `pyproject.toml` and its lock file maintenance, with
        `fileFilters` `pyproject.toml` and `uv.lock`, so the build group
        follows the source releases the lock moves to; the one for a pull
        request that moves `dhi.io/python`, so `pyproject.toml`'s
        `requires-python`, `uv.lock` and `ty.toml`'s `python-version`
        move to the new Python, with `fileFilters` `pyproject.toml`,
        `uv.lock`, `ty.toml` and `ruff.toml`; and the one for the pull
        request that moves divbast/ci's pins, with the same
        `fileFilters`, so the files follow a new divbast-pins, which also
        keeps `go -C test mod tidy` last, and `test/go.mod` and
        `test/go.sum` in its `fileFilters`. Each sets
        `installTools` to `{ "golang": {}, "python": {}, "uv": {} }`:
        Renovate's containerbase installs uv as a pip tool, which needs
        Python installed first, so a rule that names uv alone fails with
        a missing parent tool. The rule for the DHI Python image matches
        `matchFileNames: ["Containerfile"]` alone, so it never replaces
        the org preset's rule for `apt.toml`. The org preset moves
        `apt.toml` and regenerates `apt.lock.json` at the root with no rule
        of the app's.
        A root DHI has since deleted fails the lock until Renovate's first
        run moves it.
     10. Give the app's entry in divbast/infra `dhi = true`, which writes
         the DHI login the workflows pass.
   - **A Node app** moves `layers/node` into place, over the Go core;
     [Seerr](https://github.com/divbast/seerr-oci-image) is the fully
     tested Node app to follow. The layer's `Containerfile` is a whole
     one, written for the layout this leaves. From the repository's root:
     1. `git rm -r cmd/template internal layers/php layers/dotnet layers/python Containerfile`.
     2. `git mv layers/node/test/* test/`, beside `test/acceptance`, whose
        module, `test/go.mod`, they join, and
        `git mv layers/node/cmd/* cmd/`.
     3. `git mv layers/node/Containerfile layers/node/internal layers/node/app layers/node/build layers/node/renovate-bounds.json layers/node/renovate-bounds.json.license .`
        Then delete the Containerfile's opening comment, on the layer and
        this move, which no longer holds.
     4. `rm -rf layers`: nothing tracked is left in it, but PHPStan's
        `vendor/` may be.
     5. In `cmd/divbast-template/main.go`, drop `/layers/node` from the
        import paths, which leaves
        `github.com/divbast/oci-image-template/internal/…` for step 1 to
        rename with the module.
     6. In the justfile, delete `composer install` from `setup` and
        PHPStan from its comment, every `lint` line but the first, and the
        `dotnet-lint` and `python-lint` recipes. Of `node-lint`, keep only
        its last line, with `./layers/node` as `.` and no
        `-C layers/node`, and run it from `lint`, after the first line:
        the first line's own gates now reach the rest, and its
        `app-lint` lints the root Containerfile, now the Node one. So
        `lint`'s comment says the Docker daemon must be logged in to
        dhi.io for its images, and that the lint needs the network, for
        the npm registry.
     7. On `build.yml`'s `check` job, delete `php: true` and
        `verify-containerfiles`, each with its comment. `dhi-username` and
        `DHI_TOKEN` stay, since the build reads dhi.io now.
     8. In `test/acceptance/contract_test.go`, health moves to the app
        port, beside the page, and the app keeps its state on a volume at
        `/config`, which PID 1 refuses to start without: delete the
        `healthPort` constant and `HealthOnly404`, set `HealthPort: 0`
        and `HealthPath: "/healthz"`, and add a `configDir = "/config"`
        constant and a `configVolume(tb testing.TB, e harness.Engine)`
        helper the other tests share, which returns a new volume from the
        engine at `configDir` (`e.Volume`, then `harness.Mount{Source:
        name, Target: configDir, Volume: true}`). `Mounts` is a function,
        `func(tb testing.TB) []harness.Mount`, which returns that one
        mount. `binary` becomes PID 1 and the probe,
        `/usr/local/bin/divbast-template`, which `serverArgv`
        (`[]string{binary, "serve"}`), `Exec` and `healthCmd` run. Their
        comments follow.
     9. In `test/acceptance/serves_test.go`, delete `"/healthz"` from
        `refused`, and check with `harness.StatusIs` that GET `/healthz`
        answers 200. There and in `stop_test.go`, give the `RunSpec`
        `Mounts: []harness.Mount{configVolume(t, e)}`. The comments
        follow here too.
     10. The app preset already puts `app/package.json`'s `engines.node`
         in the "DHI Node" group, holds its major and a pnpm major for
         Dashboard approval, and runs `go run ./cmd/divbast-pins` when
         `app/package.json`'s pnpm moves. Its rules for the images name
         the template's layer alone, so in `renovate.json`, add the rule
         that moves DHI's Node runtime and its `-dev` image in that group,
         in one pull request with `engines.node`, with no
         `allowedVersions`:

         ```json
         {
           "description": "DHI's Node runtime and -dev images move together, in one pull request, with engines.node. renovate-bounds.json, which this file extends, holds them to the even Node majors engines.node admits; no rule here may set their allowedVersions, as a later rule would replace that one.",
           "matchDatasources": ["docker"],
           "matchPackageNames": ["dhi.io/node"],
           "groupName": "DHI Node",
           "commitMessagePrefix": "build:"
         }
         ```

         The images are held to the Node majors `engines.node` admits,
         never by a fixed regex: `go run ./cmd/divbast-pins` also writes
         `renovate-bounds.json`, which step 3 moved to the root, from
         `engines.node`, the even (LTS) majors the range admits, and
         `-check` holds it there. Add
         `github>divbast/<repository>//renovate-bounds` to
         `renovate.json`'s `extends`, naming this repository, as Seerr's
         does, so a new Node major is proposed once the app admits it,
         and never before. The template's own `renovate.json` extends
         none: the file is for the app. The app preset's post-upgrade
         `divbast-pins` runs when `app/package.json`'s pnpm or
         `engines.node` moves, so the bound moves with them. An app
         built from an upstream has no `package.json` of its own, so its
         upstream's manager runs `go run ./cmd/divbast-pins` as a
         post-upgrade task, as Seerr's does (step 4), and the bound
         moves with each release. An app that enables the native blocks
         also writes the `apt.toml` its first block's comment shows, as
         Seerr's, and generates `apt.lock.json` from it; the org preset
         then moves both, with no rule of the app's.
     11. Give the app's entry in divbast/infra `dhi = true`, which writes
         the DHI login the workflows pass.
1. **Names.** Pick the app's name, `<app>`: the image will be
   `ghcr.io/divbast/<app>`. Set it in:
   - `go.mod`'s module path, `github.com/divbast/<repository>`, and every
     import of it, in `cmd/` and `internal/` and their tests, of which a
     PHP app has none; and `test/go.mod`'s, the same with `/test` after
     it. A suite that imports the root module also needs
     `replace github.com/divbast/<repository> => ../` there, and Seerr's
     `renovate.json` rule for the root `go.mod`, which also keeps
     `test/go.mod` tidy after a Go update of the root module: in a Node
     app it replaces the one step 0 kept, and any other app leaves out its
     `go mod tidy` command, and `go.mod` and `go.sum` in `fileFilters`. The
     description follows;
   - the justfile's `APP`, from which `IMAGE`, `ARCHIVE` and `PUBLISHED`
     follow;
   - the Containerfile: `TEMPLATE_VERSION`, renamed `<APP>_VERSION` and set
     to the app's version, the `LABEL`s, and the paths below;
   - a Go app's binary, `cmd/<app>`, and `/usr/local/bin/<app>` wherever
     the Containerfile and `test/acceptance/contract_test.go` name it;
   - a PHP app's health probe and its endpoint,
     `rootfs/usr/local/bin/<app>-health` and
     `rootfs/usr/local/share/<app>-health/`, `php/<app>.ini` and the
     served tree, `/var/www/<app>`, everywhere each is named: the
     Containerfile, the Caddyfile, `phpstan.neon`, the probe's messages
     and `test/acceptance/contract_test.go`;
   - a .NET app's probe, `cmd/divbast-template` and
     `/usr/local/bin/divbast-template`, as `divbast-<app>`, everywhere it
     is named: the Containerfile, the probe's messages and
     `test/acceptance/contract_test.go`. The demo keeps its names,
     `src/Template`, `Template.csproj` and `/app/bin/Template`, until step
     6 replaces it with the app, whose project file's name is its
     apphost's, and so PID 1's path;
   - a Python app's probe, `cmd/divbast-template` and
     `/usr/local/bin/divbast-template`, as `divbast-<app>`, everywhere it
     is named: the Containerfile, the probe's messages and
     `test/acceptance/contract_test.go`; and the app's tree,
     `/app/template`, as `/app/<app>`, in the Containerfile and
     `serverArgv`;
   - a Node app's PID 1 and probe, `cmd/divbast-template` and
     `/usr/local/bin/divbast-template`, as `divbast-<app>`, everywhere
     it is named: the Containerfile, its messages, its own tests, which
     check them, and `test/acceptance/contract_test.go`;
   - `build.yml`'s `version-arg` and `description`;
   - this README and `CLAUDE.md`.
2. **The crons.** Give `renovate.yml`, `build.yml`'s daily slot and
   `stall.yml`'s check times of their own, so that none starts with another
   repository's: GitHub starts scheduled runs late and in batches, and runs
   that share a minute start together. Pick `renovate.yml`'s minute from
   the free ones in [Renovate times](#renovate-times) below, then add the
   new repository's row to that table. Keep the order: Renovate, then the
   daily slot, then the stall check. Update the comments that give the
   times in Melbourne, and the neighbours' times.
3. **The kill switch.** In `renovate.yml`, replace
   `OCI_IMAGE_TEMPLATE_AUTOMERGE`, in the job and in the comment above it,
   with the variable the app's entry in divbast/infra names, such as
   `LIBRESPEED_AUTOMERGE`. Do the same in this README and `CLAUDE.md`.
4. **The upstream pin.** Pin what the app is built from in the
   Containerfile, by version and by digest or commit, and give it a
   Renovate manager in `renovate.json` in the same change: a `customManagers`
   entry for an `ARG` no `FROM` reads, and a `packageRules` entry naming its
   labels and commit prefix. LibreSpeed's `renovate.json` and its fetch
   stage are a worked example. A .NET app's fetch stage replaces the
   backend stage's `COPY src/ ./`, as Prowlarr's does. A Python app's
   replaces the fetch stage's `COPY app/ /app/template/`, as SABnzbd's
   does. One built from an upstream that ships a `requirements.txt` names
   it in `python/sources.toml`'s `requirements`, at the commit `ARG`, and
   Renovate's post-upgrade task for the upstream runs
   `go run ./cmd/divbast-ci-checkout`, then
   `go -C .ci run ./cmd/divbast-pins -C ..`, so `pyproject.toml` and
   `uv.lock` move with each release. A
   Node app's replaces the fetch stage's `COPY app/…`, as Seerr's does.
   In `cmd/divbast-pins/main.go`, its `-package` flag's default becomes
   the upstream's `package.json` URL, its commit written as the ARG's
   `${NAME}`, so the command stays `go run ./cmd/divbast-pins`, the one
   divbast/ci's Renovate allows, and the upstream's post-upgrade task
   runs it, so pnpm moves with each release; `test/packagejson` then
   reads the upstream's files at that commit, as Seerr's `test/upstream`
   does. An app that ships the upstream's files adds the upstream's
   licence to the Containerfile's
   `org.opencontainers.image.licenses` `LABEL`, as `CLAUDE.md` requires.
   Which licence each file in the repository carries is REUSE's to say, by
   its SPDX header, not this README's.
5. **The contract.** Set what the app's confinement contract says, in
   `test/acceptance/contract_test.go` and in the Containerfile alike, then
   in the tables here and in `CLAUDE.md`, the Volume row among them: the
   `/tmp` size, the paths `HealthOnly404` asks the health port to refuse,
   PID 1's argv, the health command, `Exec`, a binary of the app's own
   that runs to exit 0, and the `HEALTHCHECK` timings. An app
   with a bootstrap keeps `PID1` as the server's argv, which the bootstrap
   execs. The template leaves the contract's optional fields unset, and an
   app may need them: `Mounts` for a volume, so an app with `/data` mounts
   one there; `Env` for the environment the app reads; `ExtraTCPPorts` for
   a listener past the two ports; `Ready` for what must be true before the
   checks run, past both ports answering; `AppProbe`, a Go main package,
   or `PHP`, an `app.php` run under the app's PHP, for probe subcommands
   of the app's own; and `Scenario` to run the contract once for each
   configuration it supports. Each is
   documented on `contract.Config`, `go -C .ci doc ./contract Config`, and
   divbast/ci's README, under "Go", says how the package reaches the suite.
6. **The app.** Replace the page with the app, keeping `:8080` an
   allowlist, and give the acceptance suite a test for each thing it
   serves. Replace the page half of the probe, and add the app's own checks
   to `/healthz`. A Go app replaces `internal/server`; a PHP app replaces
   `public/index.php` and the Caddyfile's `:8080` routes, and lists every
   PHP file the image ships in `phpstan.neon`'s `paths`; a .NET app
   deletes the demo, `src/`, which its fetch stage replaced at step 4, and
   names the app's project where the Containerfile names
   `Template/Template.csproj`, and its apphost wherever `/app/bin/Template`
   is named. A Python app deletes the demo, `app/`, which its fetch stage
   replaced at step 4, names its entry point in the `ENTRYPOINT` and
   `serverArgv`, lists in `python/sources.toml` what it installs beyond
   upstream's requirements, each with its reason, what it leaves out of
   them (`leave_out`) and what it drops because a package requires it and
   never imports it (`drop`), each with its reason, and the build backends
   no source release's `[build-system]` names, or a bound it adds, each
   with its reason, and runs `go run ./cmd/divbast-ci-checkout`, then
   `go -C .ci run ./cmd/divbast-pins -C ..`. With
   no Python of its own left, it also drops ruff and ty, the
   `python-lint` recipe and the `lint` line that runs it, `ruff.toml` and
   `ty.toml`. A Node app deletes the demo,
   `app/`, which its fetch stage replaced at step 4; names its entry
   point in `cmd/divbast-template/main.go`'s `node` and in `serverArgv`'s
   comment, the files and folders it writes in `/config` in `written`,
   how it stops in `internal/program` (its name in the log, the stop bound
   and the exit codes that mean a clean stop), and what else it reads in
   the fixed environment and the Containerfile's `ENV`; replaces the
   probe's two halves with its own;
   lists in `test/packagejson`'s `builtByApp` the packages its
   `package.json` lets build; and, for native modules, enables the
   Containerfile's three native blocks, as their comments say, naming
   the packages in `NAMES`. Its build, if it has one, goes in a stage of
   its own where the Containerfile's comment says.
7. **A PHP app's own binary.** A Go or .NET app skips this. Add the app to
   divbast/frankenphp in one pull request there:
   - `apps/<app>.env`, holding each of `PHP_EXTENSIONS`,
     `PHP_EXTENSION_LIBS`, `EXPECTED_EXTENSIONS` and
     `REQUIRED_GD_FEATURES` exactly once. The first three must not be
     empty; `REQUIRED_GD_FEATURES` is empty for an app without gd.
     `EXPECTED_EXTENSIONS` is every module the binary loads, in lower case;
   - `<app>` in both `app:` lists in `.github/workflows/build.yml`, the
     `build` job's matrix (`app: [baikal, librespeed]`) and the `publish`
     job's;
   - a `slots-<app>` job, named `slots (<app>)`, in
     `.github/workflows/stall.yml`, as `slots-baikal` is, with
     `published: ghcr.io/divbast/frankenphp:<app>`;
   - `<app>` in the list that `TestRepositoryApps`, in
     `internal/appenv/appenv_test.go`, expects:
     `[]string{"baikal", "librespeed"}`;
   - frankenphp's README: a row for `:<app>` in its table of tags, and the
     app's entry in its list of the C libraries each app builds that spc
     takes from their newest release.

   Once that merges and `ghcr.io/divbast/frankenphp:<app>` is published,
   point the Containerfile's one `COPY --from=` at it by that digest. Until
   then the app can keep building on `:baikal`: CI verifies the
   attestation of any divbast/frankenphp binary.
8. **The publish switch.** In `build.yml`'s `publish` job, set `image` to
   `ghcr.io/divbast/<app>` and remove `rehearse: true`. Do this once the app
   is ready to publish, not before: it is what lets the first image reach
   `ghcr.io/divbast/<app>` and creates the package. Until then each daily
   slot's publish job fails by design, because divbast/ci rehearses only
   in `divbast/oci-image-template`, so a repository made from the template
   that keeps `rehearse: true` goes red at its publish job. Once that is on
   `main`, publish once by the button: run `build` from `main` by hand.
   Confirm that the package is public. The run's last step pulls both tags
   as an anonymous client, and fails while the package is private; a
   package that starts private is made public in its settings, and the
   button run again. **Then** turn slots on in `stall.yml`: remove its
   `checks` line, whose default runs every check ci's `stall.yml` has
   (open, stuck, renovate, slots, lookups and flaky), and add
   `published: ghcr.io/divbast/<app>:latest` under its `with`. A
   repository that sets its own list adds `flaky` to it.
   LibreSpeed's `stall.yml` is that shape: `published` alone. In that
   order: until the image is public, slots count every slot run since the
   repository was made as a lost slot. Then rewrite what says the app
   rehearses: this README's opening, "Running", where it says there is no
   published image, and "Publishing"; `CLAUDE.md`'s opening, where it says
   the app publishes nothing to ghcr.io, and its bullet on the rehearsal;
   and the comment above `rehearse` in `build.yml`. The one above `checks`
   in `stall.yml` goes with that line.
9. **The organisation's profile.** Add the image's row to the table in
   divbast/.github's profile README.

### Renovate times

Each divbast repository schedules Renovate every 6 hours at a minute of its
own, so that GitHub's late batches do not start them together; the table
gives one of those times for each, in UTC. divbast/ci and
divbast/renovate-config come first, so that their releases land before the
others run. A new repository takes a time that is not in the table, after
the last one and before its own daily slot.

| Repository | Time (UTC) | Repository | Time (UTC) |
|---|---|---|---|
| ci | 16:05 | renovate-config | 16:12 |
| .github | 16:19 | infra | 16:26 |
| frankenphp | 16:33 | baikal | 16:40 |
| librespeed | 16:47 | oci-image-template | 16:54 |
| writefreely | 17:01 | sonarr | 17:08 |
| radarr | 17:15 | lidarr | 17:22 |
| prowlarr | 17:29 | sabnzbd | 17:36 |
| calibre | 17:43 | pisati | 17:50 |
| bazarr | 17:57 | native-tools | 18:04 |
| seerr | 18:11 | chromium | 18:18 |
| changedetection | 18:25 | postgres | 18:32 |
| invidious | 18:39 | | |

## Development

- `just setup` fetches divbast/ci into `.ci/` at the commit the workflows
  pin, then installs the pinned toolchain from `mise.toml` and PHPStan,
  for the PHP layer, from `layers/php/composer.lock`. PHP and Composer
  come from the host.
- `just scan` reads the published image with
  [skopeo](https://github.com/containers/skopeo), which must be on `PATH`;
  so must it for `just ci`. CI runners already have it.
- `just build` builds the image locally, without verifying the images it
  builds from; `just ci-tools && .ci/bin/divbast-verify-images` does, with
  cosign from `mise.toml`, and gh 2.102.0 or newer for a FrankenPHP
  binary. With `-containerfile` and a layer's Containerfile,
  `layers/dotnet/Containerfile`, `layers/python/Containerfile` or
  `layers/node/Containerfile`, and `DHI_USERNAME` and `DHI_TOKEN` set,
  it verifies that layer's.
- `just test` builds, then runs the acceptance suite against the image,
  under `ENGINE`, docker unless it says podman.
- The Go code is three modules. The root module is the app's own code
  and the layers'. Of it, the Node layer's PID 1 alone imports divbast/ci,
  its package `supervise`, from `.ci`, so that command builds only after
  `just setup`. `test`, the acceptance suite, and `layers/python/test`,
  the Python layer's import test, import divbast/ci's harness from `.ci`.
  An app made from the template has the first two, and the root module of
  any but a Node app needs nothing from divbast/ci.
- `just lint` runs every lint gate, and needs a running Docker daemon, for
  `docker build --check`, logged in to dhi.io for the .NET, Python and
  Node layers' images, which it reads and, for the .NET layer, runs; and
  the network, since `app-lint` checks the Python layer's project
  against upstream's requirements files, and `node-lint` the Node
  layer's pnpm pin against the npm registry. `python-lint` runs ruff
  and ty over the layer's demo, and the Go gates over its import test's
  module, and `node-lint` the Node layer's Go
  tests, ShellCheck and shfmt over its check scripts, hadolint and
  `docker build --check`.
- `just ci` runs every gate, the scan included. Run it before committing.

The recipes that call GitHub, pinact's and zizmor's, read a fine-grained
personal access token from `GITHUB_TOKEN`: divbast/ci's README says which,
and how to pass it.

## AI/LLM Disclosure

This project was developed with significant LLM involvement. Each git commit contains an `Assisted-by:` tag detailing the particular model/tool used.

## Licence

Copyright 2026 Aryan Ameri.

[BSD-2-Clause](LICENSES/BSD-2-Clause.txt)

This project is [REUSE](https://reuse.software/) compliant.
