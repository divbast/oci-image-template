// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package pins

import (
	"errors"
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"
)

// SourcesPath is where the app's Python requirements come from, by its
// path in the repository.
const SourcesPath = "python/sources.toml"

// Sources is python/sources.toml: what the image's Python packages are
// resolved from.
type Sources struct {
	// Requirements are the URLs of upstream's own requirements files, each
	// https, at a full commit, with the Containerfile's ARGs as ${NAME}.
	Requirements []string `toml:"requirements"`
	// Extra are the requirements the app adds to upstream's, each with the
	// reason it is there.
	Extra []Extra `toml:"extra"`
	// Build are the build backends the source releases need, which never
	// ship: the dependency group build.
	Build []string `toml:"build"`
}

// Extra is one requirement the app adds, and why.
type Extra struct {
	Requirement string `toml:"requirement"`
	Reason      string `toml:"reason"`
}

// ParseSources reads python/sources.toml. A key it does not know, a
// missing list, or an extra with no reason is an error, since a typo would
// otherwise drop a requirement without a word.
func ParseSources(data []byte) (Sources, error) {
	var s Sources
	md, err := toml.Decode(string(data), &s)
	if err != nil {
		return Sources{}, fmt.Errorf("%s: %w", SourcesPath, err)
	}
	var errs []error
	if keys := md.Undecoded(); len(keys) > 0 {
		names := make([]string, 0, len(keys))
		for _, k := range keys {
			names = append(names, k.String())
		}
		errs = append(errs, fmt.Errorf("%s: unknown key(s) %s: it holds requirements, extra and build alone", SourcesPath, strings.Join(names, ", ")))
	}
	for _, key := range []string{"requirements", "extra", "build"} {
		if !md.IsDefined(key) {
			errs = append(errs, fmt.Errorf("%s: no %s: write %s = [] when there is none", SourcesPath, key, key))
		}
	}
	for i, e := range s.Extra {
		if strings.TrimSpace(e.Requirement) == "" || strings.TrimSpace(e.Reason) == "" {
			errs = append(errs, fmt.Errorf("%s: extra %d needs both a requirement and the reason it is there", SourcesPath, i+1))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return Sources{}, err
	}
	return s, nil
}
