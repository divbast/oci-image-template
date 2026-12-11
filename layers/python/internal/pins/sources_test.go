// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package pins

import (
	"slices"
	"strings"
	"testing"
)

func TestParseSources(t *testing.T) {
	t.Parallel()
	const text = `requirements = ["https://example.com/${APP_COMMIT}/requirements.txt"]
extra = [{ requirement = "psycopg2>=2.9.5", reason = "PostgreSQL support the image enables" }]
build = ["setuptools", "wheel"]
`
	s, err := ParseSources([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Requirements) != 1 || len(s.Extra) != 1 || s.Extra[0].Requirement != "psycopg2>=2.9.5" || !slices.Equal(s.Build, []string{"setuptools", "wheel"}) {
		t.Errorf("ParseSources() = %+v", s)
	}
	// Each mistake that would drop a requirement without a word is refused
	for name, tt := range map[string]struct{ text, want string }{
		"unknown-key":   {text + "extras = []\n", "unknown key(s) extras"},
		"unknown-field": {"requirements = []\nbuild = []\nextra = [{ requirement = \"x\", reason = \"y\", why = \"z\" }]\n", "extra.why"},
		"missing-list":  {"requirements = []\nextra = []\n", "no build"},
		"no-reason":     {"requirements = []\nbuild = []\nextra = [{ requirement = \"x\" }]\n", "reason"},
		"not-toml":      {"requirements = [\n", "sources.toml"},
	} {
		if _, err := ParseSources([]byte(tt.text)); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: ParseSources() = %v; want an error naming %q", name, err, tt.want)
		}
	}
}
