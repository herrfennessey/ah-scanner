// Package scripts holds the release script CI runs; this tests it on throwaway git repos.
package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) repo {
	r := repo{t, t.TempDir()}
	r.git("2026-01-01T00:00:00Z", "init", "-q", "-b", "main")
	r.commit("2026-01-01T00:00:00Z", "chore: start")
	r.tag("v1.2.3")
	return r
}

func (r repo) run(date, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	out, err := cmd.Output()
	return string(out), err
}

func (r repo) git(date string, args ...string) {
	r.t.Helper()
	if _, err := r.run(date, "git", args...); err != nil {
		r.t.Fatalf("git %v: %v", args, err)
	}
}

func (r repo) commit(date, msg string) { r.git(date, "commit", "-q", "--allow-empty", "-m", msg) }
func (r repo) tag(v string)            { r.git("2026-01-01T00:00:00Z", "tag", v) }

// next runs the script and returns its release, version and notes.
func (r repo) next() (release, version, notes string) {
	r.t.Helper()
	file := filepath.Join(r.t.TempDir(), "notes.md")
	out, err := r.run("2026-01-01T00:00:00Z", "bash", mustAbs(r.t, "next-version.sh"), file)
	if err != nil {
		r.t.Fatalf("next-version.sh: %v", err)
	}
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		k, v, _ := strings.Cut(l, "=")
		switch k {
		case "release":
			release = v
		case "version":
			version = v
		}
	}
	b, _ := os.ReadFile(file)
	return release, version, string(b)
}

func TestNextVersionBumps(t *testing.T) {
	for _, c := range []struct {
		name string
		msgs []string
		want string
	}{
		{"feat", []string{"feat(flips): a"}, "v1.3.0"},
		{"fix", []string{"fix: a"}, "v1.2.4"},
		{"feat outranks fix", []string{"fix: a", "feat: b", "fix: c"}, "v1.3.0"},
		{"bang", []string{"fix(config)!: a", "feat: b"}, "v2.0.0"},
		{"breaking footer", []string{"feat: a\n\nwhy\n\nBREAKING CHANGE: set x", "fix: b"}, "v2.0.0"},
		{"breaking mentioned mid-line", []string{"fix: a\n\nnot a BREAKING CHANGE: really"}, "v1.2.4"},
		{"nothing releasable", []string{"chore: a", "docs(x): b", "Merge pull request #1", "feature: c"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRepo(t)
			for _, m := range c.msgs {
				r.commit("2026-01-02T00:00:00Z", m)
			}
			got, version, _ := r.next()
			if got != c.want {
				t.Fatalf("release %q, want %q", got, c.want)
			}
			if c.want != "" && version != c.want {
				t.Fatalf("version %q, want %q", version, c.want)
			}
			if c.want == "" && !strings.HasPrefix(version, "v1.2.3-4-g") {
				t.Fatalf("version %q, want git describe output", version)
			}
		})
	}
}

// #44 was committed before #43 merged and was released, then merged after it. Its feat is older
// than the release but not in it, so it must get a release of its own.
func TestNextVersionSeesCommitsOlderThanTheLastRelease(t *testing.T) {
	r := newRepo(t)
	r.git("2026-01-02T00:00:00Z", "switch", "-q", "-c", "quick-flips")
	r.commit("2026-01-02T07:05:00Z", "feat(flips): quick flips")
	r.git("2026-01-02T00:00:00Z", "switch", "-q", "main")
	r.commit("2026-01-02T08:17:00Z", "feat(collector): alerts")
	r.tag("v1.3.0")
	r.git("2026-01-02T08:18:00Z", "merge", "-q", "--no-ff", "-m", "Merge pull request #44", "quick-flips")

	release, version, notes := r.next()
	if release != "v1.4.0" || version != "v1.4.0" {
		t.Fatalf("release %q version %q, want v1.4.0", release, version)
	}
	if !strings.Contains(notes, "* **flips:** quick flips (") || strings.Contains(notes, "alerts") {
		t.Fatalf("notes should list only the new feat:\n%s", notes)
	}
}

// Re-running an old build must not claim a version that a later commit was released as.
func TestNextVersionNeverReusesATag(t *testing.T) {
	r := newRepo(t)
	r.commit("2026-01-02T00:00:00Z", "feat: a")
	r.commit("2026-01-03T00:00:00Z", "feat: b")
	r.tag("v1.3.0")
	r.git("2026-01-03T00:00:00Z", "checkout", "-q", "HEAD~1")
	release, version, _ := r.next()
	if release != "" || !strings.HasPrefix(version, "v1.2.3-1-g") {
		t.Fatalf("release %q version %q, want no release", release, version)
	}
}

func TestNextVersionFailsWithoutTags(t *testing.T) {
	r := newRepo(t)
	r.git("2026-01-01T00:00:00Z", "tag", "-d", "v1.2.3")
	if out, err := r.run("2026-01-01T00:00:00Z", "bash", mustAbs(t, "next-version.sh")); err == nil {
		t.Fatalf("want an error, got %q", out)
	}
}

func mustAbs(t *testing.T, p string) string {
	t.Helper()
	a, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}
