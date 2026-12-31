<!-- SPDX-License-Identifier: BSD-2-Clause -->
<!-- SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee> -->

# oci-image-template

A minimal working divbast app: one page served by a stdlib Go server, in a
container image that runs at zero Linux capabilities, with no new
privileges, on a read-only root filesystem as a non-root user. Every new
divbast image repository is made from it, by its entry in `divbast/infra`,
and then changed as the README's "Making a new app" says, in that order:
a Go app keeps the Go core, a PHP app moves the PHP layer, `layers/php`,
into place, a .NET app the .NET layer, `layers/dotnet`, a Python app the
Python layer, `layers/python`, and a Node app the Node layer,
`layers/node`.

It publishes nothing to ghcr.io: its publish job rehearses. The divbast
organisation's settings, rulesets and Renovate wiring live in
`divbast/infra`.

What makes the image this app's lives here: the Containerfile, the app
(`cmd/template`, `internal/server`), and the acceptance tests, beside the
PHP layer: its Containerfile fragment, Caddy and PHP configuration, page,
and health probe and endpoint; beside the .NET layer: its whole
Containerfile, demo app, health probe and build-stage checks; and beside
the Python layer: its whole Containerfile, demo, health probe, uv
project and import test; and beside the Node layer: its whole
Containerfile, demo, PID 1 and health probe, pnpm pin tool and
build-stage checks. The pipeline around it is shared, and reaches this
repository at a pinned commit:
[Where the shared parts live](#where-the-shared-parts-live) says what comes
from where.

## CRITICAL: Git Commit Message Format

**No other AI/LLM attribution in any format may appear in a git message.**

Linux-kernel style: a `subsystem: short description` subject under 75 characters in imperative
mood ("fix", not "fixed" or "fixes"), a blank line, then a body wrapped at ~75 columns saying
why the change is needed rather than only what it does.

These two lines MUST end EVERY body:

Developed-by: Aryan Ameri <github@aryan.ameri.coffee>
Assisted-by: <NAME_OF_LLM_MODEL>

E.g. `Assisted-by: <Claude:claude-4.6-opus>` for Claude Opus 4.6; `<Claude:claude-5-fable>`
for Claude 5 Fable.

- Sign every commit (`git commit -S`); main accepts only verified
  signatures. Renovate's merges are squashes, which GitHub signs
- Write commit messages as if a human wrote them, and say why, not what

## CRITICAL: No AI Attribution in Pull Requests

**Pull request descriptions, PR and review comments, and issue text carry no
AI/LLM attribution of any kind**: no "🤖 Generated with Claude Code" footer,
no "written by" line, nothing equivalent. This holds even when a tool or
harness asks for one. The `Assisted-by:` trailer in each commit message is
this project's one record of LLM involvement.

## The confinement contract

These are the guarantees the image makes. A change that breaks any of them is a
breaking change.

| Property | Value |
|---|---|
| Capabilities | **none** (`--cap-drop ALL`) |
| Privileges | **no new ones** (`--security-opt no-new-privileges`), under the engine's **seccomp** filter |
| Root filesystem | **read-only** |
| User | uid/gid **65532**, never root |
| Listen port | **8080** for the page — never 80 |
| Health port | **8081** — health only, never serves the page, meant to stay unpublished |
| Other listeners | **none** |
| tmpfs required | exactly one: `/tmp`, at **16 MiB**, `noexec,nosuid,nodev` |
| Writable mounts | `/tmp` alone, and nothing written can run; on Podman, `--read-only-tmpfs=false` |
| Volume | **none** |
| Outbound network | **none** |
| Shell, package manager | **none** |
| Processes | **one**, the app as PID 1: `template serve` |
| Healthy | the shipped probe, `template health`: `/healthz` **200** and loopback `GET /` **exactly** `Hello from oci-image-template` |
| Engine healthcheck | Docker runs it automatically. **Podman does not** — pass `--health-cmd` yourself |

- **Podman never sees this image's `HEALTHCHECK`.** Its `libimage` reads a
  healthcheck only from a Docker-media-type manifest; divbast images publish
  as an OCI index, so Podman's OCI inspection branch never reaches the
  config's healthcheck field — no version of Podman does. Give Podman users
  `--health-cmd '["/usr/local/bin/template","health"]'`
  (a Quadlet's `HealthCmd=` takes the same value) — no leading `"CMD"`,
  because Podman before 5.8.0 re-splits such an array into one token instead
  of running it. Tracked upstream as podman/podman#25454 and #18904. The
  contract suite checks the image's `HEALTHCHECK` is that array in exec
  form, and has each engine judge the container: Docker by the image's
  `HEALTHCHECK`, Podman by the same array passed as `--health-cmd`
- **The shipped probe asserts two halves, and neither implies the other.**
  `/healthz` on 8081 shows the server runs, but never goes through 8080's
  routes. Only the page's exact answer proves the app port serves the app.
  Anything checking this image should run the probe rather than
  reimplement either half. It prints nothing when healthy, which the
  contract's `health-probe` check asserts; each failure is a line,
  `<check>: <reason>`: with no shell, the engine's health log is the only
  record of why
- **8080 is an allowlist.** It serves `/`, and answers 404 with an empty
  body to everything else, `/index.php` and `/healthz` included, and so
  does 8081 to all but `/healthz`. `TestServes` asks for `/index.php`,
  `/healthz` and a path nothing names, and fails on any answer but an
  empty 404; the contract's `health-port-only` check fails on `/healthz`
  answering on 8080
- **Nothing listens but 8080 and 8081.** The contract suite reads the
  kernel's socket tables and fails on any other TCP port a process in the
  container listens on, and on any unconnected UDP socket one holds, which
  anyone could send to
- **One process, always, and it stops when told.** The app is the
  ENTRYPOINT, so it is PID 1. Nothing runs before it: it has no state to
  prepare and no environment to read. The kernel drops a signal PID 1 does
  not handle, so the app handles SIGTERM and SIGINT itself, finishes what
  it is answering within 5 s and exits 0; `TestStopsPromptly` fails on a
  stop that takes longer, or any other exit. Do not add a supervisor or a
  second long-running process
- **Zero egress.** The app opens no connection out. The contract suite
  proves the image serves and is healthy on a genuinely `--internal`
  network, and cannot connect out
- **Nothing may add a shell or a package manager to the final image.** The
  base is distroless; that is the point, and the contract's `no-shell` and
  `no-package-manager` checks hold it there. What it removes is us running
  apt, not the patching itself: `static-debian13` ships CA certificates and
  time zones, and the PHP layer's `cc-debian13` libc6, libssl3t64,
  libstdc++6, libgcc-s1, libgomp1, libzstd1 and zlib1g, all executable code
  that takes CVEs. That obligation moves to the base image's own rebuilds —
  and **nothing in this repository collects them on its own.** Rebuilding
  an unchanged Containerfile does not pick them up. **Renovate is the
  update path**: it is scheduled every 6 hours, and runs after every merge
  to main and whenever CI finishes on one of its branches, from
  `.github/workflows/renovate.yml`, which calls divbast/ci's
  `renovate.yml`, as the org's `divbast-renovate` App, managed from
  `divbast/infra`. **Each green update joins main's merge queue**, which
  tests it on top of main and merges it with a squash, which GitHub signs,
  while the repository variable `OCI_IMAGE_TEMPLATE_AUTOMERGE` is
  `enabled`; any other value stops queueing from the next run. Renovate
  rebases an open update only when it conflicts with main, and a PR that
  fails in the queue is marked red until its next commit. A scheduled
  Renovate run rebuilds a failed Renovate pull request, up to 3 times in 7
  days, and then it waits for a person. A new major of
  divbast/ci, a raise of `go.mod`'s `go` line, a .NET major, a Node major
  and a pnpm major wait for approval on the Dependency Dashboard first. **A
  merge never publishes.** `build.yml`'s daily run is the publishing slot,
  through divbast/ci's `app-publish.yml`, and a manual run of `build`
  publishes at once.
  `.github/workflows/stall.yml`, through divbast/ci's `stall.yml`, fails
  each day that updates have stopped flowing: a Renovate PR stuck, or
  Renovate silent
- **The publish job rehearses.** `build.yml` calls `app-publish.yml` with
  `image: ghcr.io/divbast/oci-image-template` and `rehearse: true`. It
  decides against that image on ghcr.io, which is never published, so
  every slot and button run publishes, into a registry the job starts for
  itself: push, a staging tag, a real attestation, its verification, the
  version and `latest` tags, and the anonymous check. Nothing reaches
  ghcr.io. `stall.yml` leaves out `slots`, which count the slots that
  should have published. An app made from the template turns both around
  in the README's step 8, and in its order: `slots` go on only once the
  app's first image is public
- **Every image the Containerfile builds from is verified first.** Before
  `app-check.yml` builds anything, `divbast-verify-images` refuses any image
  not pinned as `<name>:<tag>@sha256:<digest>`, and verifies the distroless
  runtime's cosign signature by the distroless project; the `golang`
  builder is held by its digest alone. A local `just build` does not
  verify; `just ci-tools && .ci/bin/divbast-verify-images` does, with
  cosign from `mise.toml`
- **The binary must never carry a file capability.** A binary with a file
  capability cannot be exec'd at all under `--cap-drop ALL` — it dies with
  `Operation not permitted` and exit 126 — and the contract suite's
  `file-capability` check, which runs `template version`, fails on one, as
  `no-file-capability-xattr` fails on one anywhere in the image
- **The application is one root-owned file, never written.** The binary
  is `COPY`'d from the build stage, and the app writes nothing, not even to
  `/tmp`

### The PHP layer

`layers/php` is the template's PHP app, kept for a PHP app to move into
place: it is linted (PHPStan from `layers/php/composer.lock`, REUSE,
ShellCheck) but never built. `Containerfile.fragment` holds the lines that
build it, which Renovate's dockerfile manager reads by its name. That
manager reads an `ARG` only where a `FROM` uses it, so every image a
fragment pins sits where a `FROM` or a `COPY --from=` uses it: hence the
fragment's `FROM ${RUNTIME_IMAGE}`, which the Containerfile has already.
A layer added for another stack keeps to the same rule, and
`renovate.json` stays out of it. Once in place, these hold of it, as they
do of Baikal and LibreSpeed:

- **The FrankenPHP binary is divbast/frankenphp's, by digest.** The
  fragment copies it from `ghcr.io/divbast/frankenphp:baikal@sha256:…`, the
  binary built for the Baikal image: the page needs only core PHP, so any
  of divbast/frankenphp's binaries would do. `divbast-verify-images` has
  gh verify that frankenphp's own `build.yml`, on its main, attested that
  digest, and refuses the image named anywhere but that `COPY`'s
  `--from=`: never in an `ARG`, a `LABEL` or a `RUN`. Upstream's own build
  carries `cap_net_bind_service=ep`, which divbast/frankenphp refuses to
  publish
- **8080 is an allowlist in the Caddyfile.** **No `php_server`**: it hands
  every path it finds no file for to `index.php`, so `/healthz` on 8080
  would answer 200. Every route is a `handle` block, because Caddy sorts a
  bare directive after the catch-all 404, and Caddy's admin API is off
  (`admin off`)
- **`/healthz` checks `ini`** from inside the server, and the page's
  `PHP_SAPI` reads `frankenphp` only when FrankenPHP's server ran it.
  `allow_url_fopen` is off
- **The application tree stays root-owned and unwritten.** Caddy's own
  state lives in `/tmp/caddy`, through `XDG_DATA_HOME` and
  `XDG_CONFIG_HOME`. The fragment copies each file with no `--chmod`,
  because `COPY --chmod` gives a directory it creates the file's mode, and
  a directory of mode 0644 cannot be entered

### The .NET layer

`layers/dotnet` is the template's .NET app, kept for a .NET app to move
into place, and like the PHP layer it is linted but never built. Its
`Containerfile` is a whole one, which replaces the root one at step 0 and
is written for the layout that leaves. It keeps the layer rule with no
stand-in: each of its three pins sits where a `FROM` uses it. `just lint`
runs `dotnet-lint`, which checks the demo is formatted as `dotnet format`
leaves it and builds with every warning an error, in the SDK image the
backend stage pins, then hadolint and `docker build --check` over the
Containerfile. In CI, the lint job first verifies the layer's images,
through `build.yml`'s `verify-containerfiles`, so none runs unverified.
The Go gates, ShellCheck, shfmt and REUSE reach the rest through their own
globs.

- **Two build-stage checks guard a .NET major**, which would otherwise
  show only as dotnet's own error, or as an app that will not start.
  `test/global-json.sh` holds the SDK an upstream's `global.json` names to
  the image's major and minor, then lets it roll forward to any later
  feature band; `test/runtime-major.sh` holds the published app's
  runtimeconfig to the runtime image's tag. Each fails a mismatch with the
  steps to take, naming "A .NET major" below. Each is a build-stage check
  under "Code quality"'s rules, and its Go test, `test/globaljson` or
  `test/runtimemajor`, also checks the Containerfile runs it where it
  must. The two scripts and their tests are prowlarr-oci-image's too,
  byte for byte but for the SPDX line, so a change to one goes to both
- **The demo has no `global.json`**, and its target framework is whichever
  its SDK bundles. Renovate's NuGet manager would move a `global.json` on
  its own, apart from the SDK image: a second SDK pin, free to disagree
  with the first. An upstream's arrives with its source at build time,
  where Renovate never sees it

Once in place, these hold of it, and of Prowlarr too, except where a
bullet says otherwise:

- **Every stage is a Docker Hardened Image, by digest**, its signature by
  Docker verified before anything is built: the SDK, the probe's Go, and
  the runtime, `dhi.io/aspnetcore`, which has no shell or package manager.
  Renovate moves a .NET major of both in one pull request; patches and
  rebuilds move on their own, since the build passes
  `-p:TargetLatestRuntimePatch=false` to restore and publish, so the app
  asks for x.0.0 and runs on the runtime image's patch
- **The app is framework-dependent**, so a rebuild of the runtime image
  patches the .NET it runs on. It is published offline, after a restore,
  to `/app/bin`, with no target framework in any path; `/app/bin` is
  root-owned and never written. Here it is also the runtime stage's
  `WORKDIR`, and so ASP.NET Core's content root; Prowlarr's runtime stage
  sets no `WORKDIR`
- **One port, 8080, with health beside the page.** The apphost is PID 1
  and the one listener, with .NET's diagnostics socket off. An upstream
  .NET app cannot host a probe subcommand, so the probe, `divbast-template`,
  is a static Go binary of its own, on the standard library, which the
  `HEALTHCHECK` runs. The contract has no health port: `HealthPort` 0, and
  `HealthPath` the app's own health endpoint, here `/healthz`, and
  Prowlarr's `/ping`

### A .NET major

A .NET major moves by hand, about once per LTS, because neither of its two
pull requests can go green alone: upstream's retargeted release needs the
new SDK, and the SDK and runtime the Dashboard holds back cannot build or
run the app upstream had before. The build-stage checks above fail each
with a message naming this section; only an upstream with no
`global.json` that retargets first fails on dotnet's own error instead.
Each step needs the user's go-ahead:

1. The app's Renovate PR is red with one of the checks' messages, where
   `W` is the new .NET:
   `ERROR: global.json asks for the .NET W SDK; … Approve the .NET W major …`
   or `ERROR: the app targets .NET W; … Approve …`.
2. Approve the major, the "dhi .NET SDK and runtime" group, on the
   Dependency Dashboard. Renovate opens its PR, red on its own: a check
   fails it with `ERROR: … A .NET major waits until … retargets …`, which
   here is expected, and no reason to stop.
3. On a branch from main, take both Renovate commits with
   `git cherry-pick -S`, open a PR, and merge it when green.
4. Close the two Renovate PRs.

For the template alone, approving the major is the whole step: the demo's
target framework follows its SDK, and no upstream waits on it.

### The Python layer

`layers/python` is the template's Python app, kept for a Python app to
move into place, and like the others it is linted but never built. Its
`Containerfile` is a whole one, lifted from sabnzbd-oci-image's, which
replaces the root one at step 0 and is written for the layout that
leaves. Each of its images sits where a `FROM` uses it. The toolchain
stage's DHI packages are the roots of the layer's own `apt.toml`, which
divbast/ci's `divbast-apt-lock` resolves for amd64 and arm64 into
`apt.lock.json`, every dependency at its exact build and with its
`.deb`'s sha256; the stage installs exactly that list with ci's
`apt-locked`, from the named build context `divbast-ci`, which `lint`'s
`docker build --check` passes as `.ci`. After a change to `apt.toml`,
`go -C .ci run ./cmd/divbast-apt-lock -C ../layers/python`, with
`DHI_USERNAME` and `DHI_TOKEN` set, writes the lock again, and ci's
`app-lint` runs its `-check` over the layer, offline. `just lint` runs
`python-lint`: ruff format and ruff check, under every rule but the
four `ruff.toml` lifts, each with its reason, and ty, under `ty.toml`,
over the demo and the import test's script; then the Go gates and tests
over `layers/python/test`, the import test's own Go module. ci's
`app-lint` runs `.ci/bin/divbast-pins -C layers/python -check` over the
layer, which reads the upstream requirements files
`python/sources.toml` names and the source releases `uv.lock` takes, and has uv check `uv.lock` offline.
Then hadolint and `docker build --check` over the Containerfile. In CI,
the lint job first verifies the layer's images, through `build.yml`'s
`verify-containerfiles`. The root's Go gates reach the layer's probe and
`python/pip_check.py`'s test, which, like the import test's, runs python3
from `mise.toml`. Its Python packages move here by the app preset's rules
for `layers/python`: Renovate's `pep621` manager reads
`pyproject.toml` with `rangeStrategy` `in-range-only`, so it moves
`uv.lock` within the ranges and never rewrites a generated one, and its
lock file maintenance runs `uv lock --upgrade` on Mondays and Tuesdays,
taking the newest releases; `renovate.json`'s second rule has each
of those pull requests run `go run ./cmd/divbast-ci-checkout`, then
divbast/ci's `go -C .ci run ./cmd/divbast-pins -C ../layers/python`, so
the build group follows the source releases the lock moves to. Its third
rule runs the same two commands, both of which divbast/ci's Renovate
allows, on a new DHI Python, so `pyproject.toml`'s `requires-python`,
`uv.lock` and `ty.toml`'s `python-version` move with it, and `mise.toml`'s
Python, which uv needs, moves in the same "DHI images and packages" pull
request. Its fourth rule runs them on the pull request that moves
divbast/ci's pins, so the generated files follow a new divbast-pins in
that pull request, with a `go mod tidy` for each Go module ("Three Go
modules" below). A later rule's `postUpgradeTasks` replace an
earlier one's whole, and the repository's rules come after the presets', so
these are the tasks those updates run. uv in
`mise.toml` and the Containerfile's uv image share the group "uv", but
the image's bump may come alone. The org preset's managers move
`apt.toml`'s roots, its image and its index date, and `renovate.json`'s
first rule makes each such pull request run
`go run ./cmd/divbast-ci-checkout` and
`go -C .ci run ./cmd/divbast-apt-lock -C ../layers/python`, which
divbast/ci's Renovate allows too, so `apt.lock.json` moves with them.
The preset's own rule for a root `apt.toml` runs the same with `-C ..`,
and does not reach the layer. `cmd/divbast-ci-checkout/main.go` is a
byte-for-byte copy of ci's, which `go-lint` checks.

- **The demo is the standard library alone.** `app/server.py` serves the
  page on `/` and `ok` on `/healthz`, to GET or HEAD alone, whatever the
  query, and an empty 404 to everything else, on 8080 on every address,
  or every IPv4 one where the kernel has no IPv6. As PID 1 it handles
  SIGTERM itself, finishes what it is answering, and exits 0
- **The Python packages are a uv project.** `python/sources.toml` names
  upstream's own requirements files, each an https URL at a full commit
  written with the Containerfile's ARGs as `${NAME}`; `extra`, the
  requirements the app adds, each with its reason; and `build`, the build
  backends no source release names, or a bound one adds. divbast/ci's
  `divbast-pins` fetches each file, and those its `-r` lines name, with three attempts,
  each retry logged; writes `pyproject.toml`: upstream's requirements,
  normalised, then `extra`'s, as the dependencies; as the dependency
  group `build`, what each source release `uv.lock` takes (a package
  with no pure wheel) asks for in its `[build-system]` requires, read
  from the release, checked by its sha256 and never run, with markers
  judged for the image's Linux CPython, each backend's asks met together
  with `build`'s in one range, and asks no release meets together an
  error naming both; locks again until that group stays;
  `requires-python` the Containerfile's Python, and `[tool.uv]`
  `environments` CPython on Linux alone, with no `exclude-newer`, so uv
  takes the newest release; then has uv resolve it into
  `uv.lock`, in a copy, so a set uv cannot solve fails with uv's message
  and writes nothing. It sets `ty.toml`'s `python-version` too. `-check`
  holds `pyproject.toml` and `ty.toml` to the sources and to the source
  releases the committed `uv.lock` takes, then runs
  `uv lock --check --offline`. An option in a requirements file other
  than `-r`, a direct reference, or a key `sources.toml` does not know is
  an error. The demo needs no package, so each list is empty
- **Every top-level module the venv installs imports.**
  `test/acceptance/imports` lists, from each `*.dist-info/RECORD` in the
  image's venv, the top-level modules every distribution installs, and
  imports each with the venv's Python under the contract's confinement
  and no network; a failure names the module and its distribution. Here it
  is a Go module of its own, `layers/python/test/go.mod`; step 0 moves it
  beside the acceptance suite, into that suite's module, and deletes that
  file. A module that legitimately cannot
  import is for review, never an exclusion list

Once in place, these hold of it, and of SABnzbd:

- **Every stage is a Docker Hardened Image, by digest**, its signature
  verified first, and every apt package a stage installs is DHI's: the
  toolchain stage deletes Debian's sources first
- **Every file is checked against `uv.lock`'s sha256s, and builds run
  offline.** uv, by digest, exports the lock. pip fetches each file and
  checks its hash: the build backends as wheels alone, into a build venv
  that never ships; the app's packages as pure wheels, or else as source
  releases. While fetching a source release, pip reads its metadata by
  running its build backend, from the build venv with
  `--no-build-isolation`, with the network on: that is the one place a
  package's code runs online. Everything after is offline: source
  releases build with `--no-build-isolation --check-build-dependencies`
  into `/app/venv`, which holds no pip, passes `pip check`, and is
  compiled for `-OO` with bytecode that needs no timestamps
- **One port, 8080, with health beside the page.** The app is PID 1 on
  the runtime's Python. It cannot host a probe subcommand, so the probe,
  `divbast-template`, is a static Go binary of its own, which the
  `HEALTHCHECK` runs: `HealthPort` 0 and `HealthPath` `/healthz`
- **What a Bazarr- or Calibre-shaped app adds** goes where the
  Containerfile's comments say: a frontend stage on DHI's node image, as
  Lidarr's; a stage for each native tool, as SABnzbd's unrar and 7zz,
  with its `check-elf`; and the declared SBOM, named in the
  `io.github.divbast.scan.sboms` label, which divbast/ci's scan reads

### The Node layer

`layers/node` is the template's Node app, kept for a Node app to move
into place, and like the others it is linted but never built. Its
`Containerfile` is a whole one, lifted from seerr-oci-image's and
generalised, which replaces the root one at step 0 and is written for
the layout that leaves. Each of its images sits where a `FROM` uses it.
`just lint` runs `node-lint`: the layer's Go tests under the race
detector, ShellCheck and shfmt over its check scripts, hadolint and
`docker build --check` over the Containerfile, then
`go run ./layers/node/cmd/divbast-pins -C layers/node -check`, which
reads the npm registry. In CI, the lint job first verifies the layer's
images, through `build.yml`'s `verify-containerfiles`. Its pins move here
by the app preset's rules: DHI's Node runtime, its `-dev` image and the
demo's `engines.node` in one "DHI Node" pull request, a Node major only
once approved on the Dependency Dashboard; pnpm, from `packageManager`,
by a pull request that runs
`go run ./layers/node/cmd/divbast-pins -C layers/node`, which divbast/ci's
Renovate allows, a pnpm major also once approved. The native block's
toolchain packages are a commented `apt.toml` stage, which Renovate
does not read until an app writes it into its own `apt.toml`.

- **The demo is the standard library alone.** `app/server.js` serves the
  page on `/` and `ok` on `/healthz`, to GET or HEAD alone, whatever the
  query, and an empty 404 to everything else, on 8080 on every address,
  Node's default. On SIGTERM it finishes what it is answering, and
  exits 0. Its `package.json` names pnpm in `packageManager`, admits
  Node 26 in `engines.node`, and has no dependency; its
  `pnpm-workspace.yaml` lets no package build, with an empty
  `allowBuilds`, since pnpm 11 and later ignore `package.json`'s `pnpm`
  field; `pnpm-lock.yaml` is what pnpm writes for that, with the
  `packageManagerDependencies` pnpm 12 records of itself
- **`divbast-pins` pins pnpm and bounds Node**, lifted from Seerr's: it
  reads `app/package.json`, or with `-package` another path or an https
  URL that names the Containerfile's ARGs as `${NAME}`, asks the npm
  registry for the `packageManager` release of pnpm's native binary,
  `@pnpm/exe.linux-x64` and `@pnpm/exe.linux-arm64`, and writes
  `PNPM_VERSION`, `PNPM_SHA512_AMD64` and `PNPM_SHA512_ARM64`, three
  adjacent ARGs, into the Containerfile; a corepack `+sha512.` in
  `packageManager` must be the registry's for the `pnpm` package, which
  only wraps the binary; and from `engines.node` it
  writes `renovate-bounds.json`, a Renovate preset holding DHI's Node
  images to the even (LTS) majors the range admits, which an app that
  moves the layer extends, and the template's own `renovate.json` does
  not. `-check` holds both
- **`test/packagejson` holds the Containerfile to `package.json`**, as
  Seerr's `test/upstream` holds it to Seerr's: the toolchain's Node is
  one `engines.node` admits, pnpm is the one `packageManager` names, the
  packages allowed to build are exactly `builtByApp`, and no
  `.pnpmfile.cjs`, `.npmrc` key or `pnpm-workspace.yaml` key it has not
  read can make pnpm fetch, load or run code
- **Three native blocks wait, commented, for an app with native
  modules**: `apt-locked install toolchain` and the `apt.toml` stage it
  installs, the toolchain's DHI packages, with the Node headers
  package, `nodejs-<major>-dev`, held by `match_installed` to the
  release of the `-dev` image's own Node and checked to be it; a
  `native` stage that builds each module with node-gyp against those
  headers (`--nodedir=/usr`), offline, deletes its `prebuilds/` and what node-gyp leaves, and loads
  it; and `check-runtime` with the runtime's loader in a chroot. Each
  comment says how to enable it. `build/check-native.sh`,
  `check-links.sh` and `check-runtime.sh` keep their fixture tests
  either way, in `build/`, as "Code quality" below asks

Once in place, these hold of it, and of Seerr:

- **Every stage is a Docker Hardened Image, by digest**, its signature
  verified first: the Node `-dev` toolchain and runtime, the same
  release, which `build/containerfile_test.go` and a build-stage check of
  `process.versions` in a chroot of the image's tree both hold, and Go
  for PID 1
- **pnpm is the release `package.json` names, checked by its sha512**,
  never corepack's, and never another: pnpm 12 is a native binary, which
  needs no Node; the toolchain downloads both architectures' tarballs,
  since an ADD cannot map Docker's `amd64` to npm's `x64`, checks both
  with `sha512sum -c`, and unpacks only `package/pnpm` of the target's
  to `/opt/pnpm/pnpm`. It sets `pnpm_config_pm_on_fail=error`, which
  refuses another pnpm, and not pnpm 10's settings, which pnpm 12 still
  reads and which would let it run on as itself;
  `build/containerfile_test.go` checks the pinned major's settings.
  `pnpm fetch` takes each tarball by the lockfile's hash, then `pnpm
  install --offline` links it with no network, both with
  `--ignore-scripts --ignore-pnpmfile`, and `pnpm prune --prod` leaves a
  production tree. All three share `--cache-dir /pnpm/cache` beside the
  store: pnpm 11 and later check release age from the cached metadata,
  and `install --offline` fails without it
- **The tree is checked before the image takes it**: every link in
  `/app` resolves inside it (`check-links`), and its only native code is
  what the build compiled (`check-native`), which for the demo is none;
  `/app` is root's and never written
- **PID 1 is `divbast-template serve`**, a static Go binary on the
  standard library and divbast/ci's `supervise`, whose licence,
  BSD-2-Clause, the image's label names too, whatever the app's own is.
  It is lifted from Seerr's `divbast-seerr`. It refuses a `PORT` other
  than 8080, and a `/config` that is missing, has nothing
  mounted, or that it, or any of the entries the app writes there
  (`written`), cannot write, each with one line saying what to do; it
  makes and empties `/config/tmp`, which `TMPDIR` names, and runs
  `/usr/bin/node /app/server.js` as its child, in `/app`. It turns a
  SIGTERM or SIGINT into one SIGTERM to Node, exits 0 on a stop Node
  ends on, kills Node 5 s after it with 137, passes on Node's own code
  otherwise, and collects every process that ends in the container.
  The stop, the kill, the code and the collecting are `supervise`'s;
  `internal/program` gives it the app's name, stop signal, stop bound and
  the exit codes that mean a clean stop
- **One port, 8080, with health beside the page.** `divbast-template
  health` checks `/healthz` answers 200 and `/` exactly the page, and
  that 8080 is listened on every address, from the kernel's socket
  tables: `HealthPort` 0 and `HealthPath` `/healthz`. The app's state is
  a volume at `/config`, uid 65532's, which the contract's `Mounts`
  gives it

## Where the shared parts live

- **divbast/ci.** `just setup` checks it out into `.ci/`, which git and
  the build context both ignore, at the one commit every workflow calls it
  at: a release's full SHA, with its tag as the comment. Its README is the
  reference for all of it:
  - the reusable workflows: `app-check.yml` (lint; the image built for
    amd64 and arm64 once every image it builds from verifies; the acceptance
    suite on each under Docker and rootless Podman; the scan),
    `app-publish.yml` (the daily slot and the button only: push, index,
    attest, verify, then tag and check as an anonymous client pulls it;
    its `rehearse` input sends all of that to a registry inside the job),
    `renovate.yml` and `stall.yml`. `build.yml`, `renovate.yml` and
    `stall.yml` here call them, and keep their own triggers and the
    `required` job;
  - the recipes the justfile imports, `.ci/just/common.just` and
    `.ci/just/app.just`. Recipes here call them from a recipe's body, never
    as a dependency, so the justfile still parses before `.ci` exists;
  - the Go tools, which `just ci-tools` builds into `.ci/bin/`, run from
    this repository's root: `divbast-pin`, `divbast-verify-images`,
    `divbast-scan`, `divbast-testcount`, `divbast-published-revision`,
    `divbast-publish-decision`, `divbast-stall` and the rest;
  - the acceptance `harness` and the `contract` suite, which
    `test/go.mod` requires through `replace github.com/divbast/ci =>
    ../.ci`, and `layers/python/test/go.mod` through its own;
  - the package `supervise`, which the Node layer's PID 1 is built with,
    and the root `go.mod` requires through `replace github.com/divbast/ci
    => ./.ci`;
  - `go/golangci.yml`, the one golangci-lint configuration, and
    `.github/actionlint.yaml`.

  A change to ci reaches this repository only through the Renovate PR that
  moves every pin of it at once. `just setup`, and the pin check
  (`divbast-pin`) in each ci workflow that runs this repository's code,
  refuse workflows that call ci at more than one commit
- **divbast/frankenphp** builds and attests the PHP layer's binary,
  `ghcr.io/divbast/frankenphp:baikal`, with its pins and the in-build
  checks on them
- **divbast/renovate-config** holds the presets `renovate.json` extends.
  `renovate.json` adds five rules of its own. Four run the Python
  layer's apt lock command, and divbast/ci's divbast-pins on the layer's
  pep621 updates and lock file maintenance, on a new DHI Python and on a
  new divbast/ci; that last one also runs `go mod tidy` in each Go module.
  The fifth runs it in the root module after an update to the root
  `go.mod`. At step 0 an app deletes the first three and keeps the fourth,
  less what is the Python layer's; a Python app carries the second, third
  and fourth at its root with `-C ..`. A Node app alone keeps the fifth,
  and the fourth's `go mod tidy` of the root module. An app whose suite
  imports the root module has a rule for the root `go.mod` too, step 1's,
  which keeps `test/go.mod` tidy.
  Every app adds its upstream's manager and rule there
- **divbast/infra** holds the org's settings, this repository's rulesets
  and its template flag, the `divbast-renovate` App, the `renovate`
  environment and `OCI_IMAGE_TEMPLATE_AUTOMERGE`

## Key commands

- `just setup` — fetch divbast/ci into `.ci/` at the commit the workflows
  pin, then install the pinned toolchain, and PHPStan for the PHP layer. One command on a
  fresh clone, and again whenever the pin moves; `just lint` fails, naming
  it, when `.ci` is not at the pinned commit (`ci-fresh`)
- `just build` — build the image locally. It does not verify the images it
  builds from; `just ci-tools && .ci/bin/divbast-verify-images` does, with
  cosign from `mise.toml`
- `just acceptance` — `go -C test test ./acceptance/...` against the image
  `just build` wrote, under `ENGINE` (docker unless it says podman),
  through `divbast-testcount`, which fails the run unless a test passed and
  none failed or skipped. `just IMAGE=… acceptance` tests another image.
  `ENGINE=docker IMAGE=localhost/oci-image-template:dev mise exec -- go -C
  test test -run TestServes ./acceptance/` runs one test
- `just test` — build, then the acceptance suite
- `just lint` — pinact, zizmor, actionlint, ShellCheck and shfmt, the Go
  gates (the compiler, `go vet`, `go fix -diff`, `go mod tidy -diff`,
  `golangci-lint fmt --diff` and `golangci-lint run`) and `go-test`, each
  at the root and in `test/`, `reuse lint`, hadolint, `docker build --check`,
  PHPStan over the PHP layer, `dotnet-lint`, hadolint and `docker build
  --check` over the .NET layer,
  `python-lint` (ruff, ty and the import test's Go module), hadolint and
  `docker build --check` over the Python layer, `divbast-apt-lock -check`
  over its apt lock and `divbast-pins -check` over its project (in
  `app-lint`), and `node-lint` (Go
  tests, ShellCheck, shfmt, hadolint, `docker build --check` and the pnpm
  pin check) over the Node layer.
  `go-test` runs the Go tests under the race detector; the acceptance
  suite skips there, since `IMAGE` is unset
- `just archive`, `just scan` — write the image as an OCI archive, then run
  `divbast-scan` over it and the published `:latest`. Needs network access
  to ghcr.io
- `just actions-pin`, `just actions-update` — move the workflows' action pins
- `just ci` — every gate, locally. Run this before committing

## Where the toolchain comes from

- **`mise.toml` is where tool versions are written.** Go, golangci-lint,
  hadolint, ShellCheck, shfmt, ruff, ty, uv, Python, actionlint, reuse,
  just, pinact, trivy, grype, zizmor and cosign are all listed there.
  Every justfile recipe but `setup`, which installs them, runs through
  `mise exec`, so a recipe resolves those binaries and not a same-named
  one on PATH. The recipes that call GitHub, pinact's and zizmor's, take a
  fine-grained token from `GITHUB_TOKEN` and nothing else, as
  divbast/ci's README says; CI passes its own
- **Go builds with the toolchain mise installs and nothing else.**
  `GOTOOLCHAIN=local` keeps `go.mod`'s line from downloading another. And
  `GOFLAGS=-mod=readonly`, because a PHP app made from the template keeps
  Composer's `vendor/` at the module root, where Go would take it for a Go
  vendor directory once `go.mod` has a `require`, and refuse to build;
  readonly is the default outside vendor mode, and still refuses to edit
  `go.mod`
- **`just lint` needs a running Docker daemon**, for `docker build --check`,
  logged in to dhi.io for the .NET, Python and Node layers' images, which
  `--check` reads and `dotnet-lint` runs; and the network, for the Python
  layer's project check, which reads upstream's requirements files, and
  the Node layer's pnpm pin check, which reads the npm registry.
  `--check` is a buildx flag with no podman equivalent, so that gate does
  not honour `ENGINE` and does not run without dockerd
- **The .NET SDK is not in mise.** The demo is linted in the SDK image the
  .NET layer's backend stage pins, which CI verifies first: one SDK pin,
  and no second one in `mise.toml` to disagree with it. `dotnet-lint` runs
  it under Docker whatever `ENGINE` says, since the dhi.io login is Docker's
- **`just scan` needs `skopeo` on `PATH`.** It reads the published image with
  [skopeo](https://github.com/containers/skopeo), which no `mise.toml` entry
  provides, so `just ci` needs it too. CI runners already have it
- **PHP is a deliberate exception.** `php` and
  `composer` come from the host, not from mise: mise's only PHP backend
  compiles PHP from source, which is minutes added to every CI run in order to
  analyse a handful of files. PHPStan is therefore pinned by the PHP layer's
  `composer.lock`, and its `phpstan.neon` sets `phpVersion` so the
  *analysis target* is fixed no matter which PHP runs the analyser
- **So the PHP layer carries `composer.json`, `composer.lock` and a
  `vendor/`, and that deserves an explanation**, because a PHP image's whole
  claim is that no PHP toolchain reaches it. None of it does. The Containerfile
  copies named paths and never the build context, `vendor/` is gitignored, and
  `.dockerignore` excludes it, and the whole of `layers/`, so that a `COPY`
  written broadly at some later date cannot quietly change the answer. `composer.json` has no `require`
  section, no `autoload` and no package name on purpose: Composer is asked to
  install a linter here, not to make this a PHP project
- Licensing for `composer.json`, `composer.lock` and `renovate.json` lives in
  `.license` sidecars. JSON has no comment syntax, and an SPDX tag written as
  a string value carries the closing quote into the expression, which `reuse`
  rejects

## Code quality

- All linter gates are enforced as errors — fix them, don't suppress them. Any
  suppression, anywhere, needs an explicit, comment-level justification beside
  it to be accepted
- **The scan blocks only what a change would add, and is advisory while
  nothing is published.** `divbast-scan` scans the candidate and the
  published `:latest` for the same arch from one Trivy database, and fails
  only on a HIGH or CRITICAL finding, the same vulnerability in the same
  package, that the published image lacks. No release can make an
  advisory against something already shipped any worse, so blocking on one
  only holds back whatever else the release fixes. Whether anything is
  published is the registry's to say, never Trivy's: the scan reads
  `:latest` as an anonymous client, and when ghcr.io refuses, asks GitHub
  why, with the check job's token, which is what its `packages: read` is
  for. Not published yet, or a package still private: every finding is
  reported, on the summary page, as a warning annotation and on stderr,
  and none blocks. Once the image is public, only new findings block. A
  public image the registry refuses, a registry that cannot be reached, or
  GitHub not answering fails the scan rather than waving it through. A
  local `just scan` never asks GitHub, so a refusal there is advisory,
  with a warning that only CI can tell what it means
- REUSE-compliant SPDX headers on every file; licence is **BSD-2-Clause**.
  The image's licences label names only that, because the image ships
  nothing else of its own; an app that ships an upstream's files adds the
  upstream's licence to the label, and leaves which file carries which
  licence to REUSE and the files' SPDX headers
- **The acceptance suite is Go, on divbast/ci's harness.** Every
  container it starts runs under `harness.Contract("16m")`, the *exact*
  confinement the contract claims, `--security-opt no-new-privileges` and
  `--tmpfs /tmp:size=16m,noexec,nosuid,nodev` included, so a
  check can never pass under looser settings than we ship. What CI proves
  is what ships. `TestContract` runs ci's contract suite against the image;
  `TestServes` and `TestStopsPromptly` are the template's own. Each serves through
  the harness's `Serve` (or `StartServing`, for a container that must be
  started apart from its first request), which publishes on the host's
  loopback at ports the engine picks, so no two tests, or two suites on one
  host, ask for the same one. The assertions (`StatusIs`, `Answers`,
  `Refuses` and the rest) are the harness's too, shared with every divbast
  image. An app gives each thing it serves a test, one topic per file
- **Three Go modules, two in an app.** The root module is the app's own
  code, `cmd/divbast-ci-checkout` and the layers' Go code. It imports
  **one package of divbast/ci's, `supervise`**, in the Node layer's
  `internal/program` alone, and replaces divbast/ci with `./.ci`; the
  layer's Containerfile copies ci's `go.mod` and `supervise/` there, and
  nothing else of ci, so any other package of ci's fails a Node app's
  build. An app made without the Node layer drops both lines from
  `go.mod`, and its root module imports nothing of ci's.
  `cmd/divbast-ci-checkout` **never imports divbast/ci**: Renovate, whose
  clone has no `.ci`, runs it to get one. `test/go.mod` is the acceptance
  suite's, and `layers/python/test/go.mod` the Python layer's import
  test's; each replaces divbast/ci with the checkout in `.ci`. All other
  code that imports divbast/ci goes in one of those two. `renovate.json`
  lists both in `ignorePaths` (the presets' list restated), and after each
  move of ci's pin runs `go run ./cmd/divbast-ci-checkout`, then
  `go mod tidy` in the root module and in each of the two; so every app
  keeps `cmd/divbast-ci-checkout`. After an update to the root `go.mod`,
  but a major, which a person makes, it runs the checkout, then
  `go mod tidy` there. ci's `go-lint`, `go-test` and
  `acceptance` cover the root and `test/`, and `python-lint` runs the same
  gates in `layers/python/test`
- **Go is modern and idiomatic, and linted strictly**, under ci's
  `go/golangci.yml`. Bash is for what is short and will stay so: the
  justfile's recipes. A check that runs inside a Containerfile build stage
  is the exception, since a build stage has bash and no Go: it stays bash,
  under ShellCheck `enable=all`, shfmt and `set -euo pipefail`, with a Go
  test that runs it against fixtures and sees each way it can fail fail
- A test suite that has never failed proves nothing. When adding a check, prove
  it can fail before trusting it
