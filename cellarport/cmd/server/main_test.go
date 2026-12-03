package main

import "testing"

func TestVersionOf(t *testing.T) {
	env := func(vars map[string]string) func(string) string {
		return func(k string) string { return vars[k] }
	}
	render := map[string]string{"RENDER_GIT_COMMIT": "c85b91d0f3a1e2b4c5d6e7f8091a2b3c4d5e6f70"}
	for _, c := range []struct {
		built string
		vars  map[string]string
		want  string
	}{
		{"3b07b9e", render, "3b07b9e"}, // built in: it wins
		{"dev", render, "c85b91d"},     // Render, built without a version
		{"", render, "c85b91d"},
		{"dev", nil, "dev"}, // neither
		{"dev", map[string]string{"RENDER_GIT_COMMIT": "abc"}, "dev"},
	} {
		if got := versionOf(c.built, env(c.vars)); got != c.want {
			t.Errorf("versionOf(%q, %v) = %q, want %q", c.built, c.vars, got, c.want)
		}
	}
}
