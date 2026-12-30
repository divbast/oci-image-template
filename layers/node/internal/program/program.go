// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Package program is how PID 1 runs the app's Node, unchanged, with
// divbast/ci's supervise.
//
// An app need handle no signal itself, though the demo does. Node's
// default handler for SIGTERM and SIGINT exits at once, with 128 plus the
// signal's number, but not as PID 1, where the kernel drops a signal no
// handler takes: so Node runs as PID 1's child, and a stop is passed on
// to it, to Node alone. An app whose Node starts processes of its own
// stops them itself, on that SIGTERM.
package program

import (
	"context"
	"os"
	"syscall"
	"time"

	"github.com/divbast/ci/supervise"
)

// StopBound is how long Node has to end after the SIGTERM before PID 1
// kills it: under the engine's default stop timeout of 10 s. The demo
// stops taking connections on SIGTERM and exits 0 once the ones it is
// answering are done; an app with no handler of its own, as Seerr, exits
// at once, on Node's default one. Over Seerr's acceptance suite's 20 stops
// a run, on arm64, PID 1 exited at most 0.4 s after the stop under Docker,
// and 0.9 s under rootless Podman, with the suite's other containers busy
// beside it. 5 s leaves room for a host five times slower than that, or
// an app's own shutdown, and 5 s for the engine under its default.
const StopBound = 5 * time.Second

// Run runs the app's Node in dir until it ends, with supervise.Run's
// result. An app with no handler of its own ends a stop on the signal
// itself, so 143 and 130 are clean. Node also exits on its own, as when
// the app fails to start, finds its port taken, or has nothing left to do.
func Run(ctx context.Context, dir string, argv, env []string) (int, error) {
	if err := os.Chdir(dir); err != nil {
		return 1, err
	}
	return supervise.Run(ctx, &supervise.Program{
		Name:       "node",
		Argv:       argv,
		Env:        env,
		StopSignal: syscall.SIGTERM,
		StopBound:  StopBound,
		StopCodes:  []int{143, 130},
	})
}
