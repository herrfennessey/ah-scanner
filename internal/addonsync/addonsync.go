// Package addonsync installs the in-game addon and keeps its data current, the way TSM's and
// WeakAuras' desktop apps do: addons can't use the network, so a program outside the game writes
// the NUC's data as Lua into a separate data addon (AHC_Data), which the game loads at the next
// /reload or login. The code addon (AHC) is never written to by a sync.
package addonsync

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/herrfennessey/ah-scanner/addon"
)

const (
	// CodeAddon and DataAddon are the two folders under AddOns.
	CodeAddon = "AHC"
	DataAddon = "AHC_Data"
	// Label names the macOS LaunchAgent that runs the sync.
	Label = "com.ahc.addon-sync"
	// DataPath is where the NUC serves the data.
	DataPath = "/api/addon/data.lua"
)

// DefaultAddOnsDir is WoW Forever's AddOns folder on macOS, or "" elsewhere.
func DefaultAddOnsDir(goos string) string {
	if goos == "darwin" {
		return "/Applications/World of Warcraft/_forever_/Interface/AddOns"
	}
	return ""
}

// Fetch downloads url's body.
type Fetch func(ctx context.Context, url string) ([]byte, error)

// HTTPFetch downloads with Go's own HTTP client.
func HTTPFetch(client *http.Client) Fetch {
	return func(ctx context.Context, url string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, errors.New(resp.Status)
		}
		return io.ReadAll(io.LimitReader(resp.Body, maxData))
	}
}

// CurlFetch downloads with a curl binary. On macOS that's /usr/bin/curl: from a LaunchAgent,
// macOS's Local Network privacy blocks an unsigned Go binary from the NUC ("no route to host")
// unless it holds the Local Network privilege, which follows the code signature and so can't stay
// with a binary that changes every build (Apple TN3179); Apple's own curl isn't blocked.
func CurlFetch(curl string) Fetch {
	return func(ctx context.Context, url string) ([]byte, error) {
		var out, errb bytes.Buffer
		c := exec.CommandContext(ctx, curl, "-fsS", "--max-time", "30", "--max-filesize", strconv.Itoa(maxData), url)
		c.Stdout, c.Stderr = &out, &errb
		if err := c.Run(); err != nil {
			return nil, fmt.Errorf("curl: %w: %s", err, strings.TrimSpace(errb.String()))
		}
		return out.Bytes(), nil
	}
}

const maxData = 64 << 20

// Sync downloads the NUC's data into AddOns/AHC_Data/Data.lua, replacing the old file only with a
// complete one (a half-written file would break the addon at the next /reload), and keeps the
// data addon's .toc current. It returns the size written.
func Sync(ctx context.Context, fetch Fetch, baseURL, addonsDir string) (int, error) {
	if err := ensureDataAddon(addonsDir); err != nil {
		return 0, err
	}
	url := strings.TrimRight(baseURL, "/") + DataPath
	body, err := fetch(ctx, url)
	if err != nil {
		return 0, fmt.Errorf("download from %s: %w; kept the old data", url, err)
	}
	if err := checkData(body); err != nil {
		return 0, fmt.Errorf("file from %s: %w; kept the old data", url, err)
	}
	dir := filepath.Join(addonsDir, DataAddon)
	tmp, err := os.CreateTemp(dir, ".Data.lua.*")
	if err != nil {
		return 0, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return 0, err
	}
	if err := tmp.Close(); err != nil {
		return 0, err
	}
	if err := luacCheck(tmp.Name()); err != nil {
		return 0, fmt.Errorf("file from %s doesn't parse: %w; kept the old data", url, err)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return 0, err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, "Data.lua")); err != nil {
		return 0, err
	}
	return len(body), nil
}

// checkData catches truncated and empty downloads: the file is one table, AHC_DATA = { ... }.
func checkData(b []byte) error {
	var first, last string
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if first == "" {
			first = line
		}
		last = line
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if first != "AHC_DATA = {" || last != "}" {
		return errors.New("incomplete")
	}
	return nil
}

// luacCheck parses the file with luac when it's installed; without it checkData has to do.
func luacCheck(path string) error {
	luac, err := exec.LookPath("luac")
	if err != nil {
		return nil
	}
	if out, err := exec.Command(luac, "-p", path).CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

var interfaceLine = regexp.MustCompile(`(?m)^## Interface:\s*(\S+)`)

// ensureDataAddon makes AddOns/AHC_Data with its .toc, on the same Interface version as the
// installed AHC (so the game doesn't mark it out of date), and a Data.lua that loads before the
// first sync.
func ensureDataAddon(addonsDir string) error {
	if fi, err := os.Stat(addonsDir); err != nil || !fi.IsDir() {
		return fmt.Errorf("no AddOns folder at %q (pass -addons)", addonsDir)
	}
	dir := filepath.Join(addonsDir, DataAddon)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	toc, err := os.ReadFile(filepath.Join(addonsDir, CodeAddon, CodeAddon+".toc"))
	if err != nil {
		toc, _ = fs.ReadFile(addon.Files, CodeAddon+"/"+CodeAddon+".toc")
	}
	iface := "16001"
	if m := interfaceLine.FindSubmatch(toc); m != nil {
		iface = string(m[1])
	}
	want := "## Interface: " + iface + "\n" +
		"## Title: AHC Data\n" +
		"## Notes: The AHC addon's data from your ah-scanner NUC, written by `ahc addon sync`\n" +
		"Data.lua\n"
	p := filepath.Join(dir, DataAddon+".toc")
	if have, err := os.ReadFile(p); err != nil || string(have) != want {
		if err := os.WriteFile(p, []byte(want), 0o644); err != nil {
			return err
		}
	}
	data := filepath.Join(dir, "Data.lua")
	if _, err := os.Stat(data); errors.Is(err, fs.ErrNotExist) {
		stub := "-- Replaced by `ahc addon sync` with the NUC's data. Until then the addon shows nothing.\nAHC_DATA = nil\n"
		return os.WriteFile(data, []byte(stub), 0o644)
	}
	return nil
}

// InstallCode puts the AHC addon at AddOns/AHC: a copy of the code in this binary, or with link
// set, a symlink to that folder (an addon/AHC checkout, for working on the addon). It replaces an
// earlier install of either kind, and nothing else.
func InstallCode(addonsDir, link string) error {
	if fi, err := os.Stat(addonsDir); err != nil || !fi.IsDir() {
		return fmt.Errorf("no AddOns folder at %q (pass -addons)", addonsDir)
	}
	target := filepath.Join(addonsDir, CodeAddon)
	if link != "" {
		abs, err := filepath.Abs(link)
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(abs, CodeAddon+".toc")); err != nil {
			return fmt.Errorf("-link %s: no %s.toc there", link, CodeAddon)
		}
		// Through any links (AddOns/AHC may already be one), so the new link never points at itself.
		if abs, err = filepath.EvalSymlinks(abs); err != nil {
			return err
		}
		// A real AddOns/AHC is deleted below: never when it holds the source.
		if fi, err := os.Lstat(target); err == nil && fi.IsDir() {
			real, err := filepath.EvalSymlinks(target)
			if err != nil {
				return err
			}
			if rel, err := filepath.Rel(real, abs); err == nil && (rel == "." || !strings.HasPrefix(rel, "..")) {
				return fmt.Errorf("-link %s is inside %s, which install replaces; link a checkout elsewhere", link, target)
			}
		}
		link = abs
	}
	if err := removeOld(target); err != nil {
		return err
	}
	if link != "" {
		return os.Symlink(link, target)
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		return err
	}
	return fs.WalkDir(addon.Files, CodeAddon, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(addon.Files, p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(target, filepath.Base(p)), b, 0o644)
	})
}

// removeOld clears an earlier AHC install: a symlink, or a folder holding AHC.toc.
func removeOld(target string) error {
	fi, err := os.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return os.Remove(target)
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s exists and isn't an addon folder; move it away first", target)
	}
	if _, err := os.Stat(filepath.Join(target, CodeAddon+".toc")); err != nil {
		return fmt.Errorf("%s exists without %s.toc; move it away first", target, CodeAddon)
	}
	return os.RemoveAll(target)
}

// Plist is the LaunchAgent that runs `exe addon sync` at login and every interval.
func Plist(exe, url, addonsDir, logPath string, interval time.Duration) []byte {
	var b strings.Builder
	esc := func(s string) string {
		var w bytes.Buffer
		for _, r := range s {
			switch r {
			case '&':
				w.WriteString("&amp;")
			case '<':
				w.WriteString("&lt;")
			case '>':
				w.WriteString("&gt;")
			default:
				w.WriteRune(r)
			}
		}
		return w.String()
	}
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- Written by ahc addon install; ahc addon uninstall removes it. -->
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key><string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin</string>
  </dict>
  <key>ProgramArguments</key>
  <array>
`, Label)
	for _, a := range []string{exe, "addon", "sync", "-url", url, "-addons", addonsDir} {
		fmt.Fprintf(&b, "    <string>%s</string>\n", esc(a))
	}
	fmt.Fprintf(&b, `  </array>
  <key>StartInterval</key><integer>%d</integer>
  <key>RunAtLoad</key><true/>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, int(interval.Seconds()), esc(logPath), esc(logPath))
	return []byte(b.String())
}

// StableExe refuses a binary that won't be there later, such as one `go run` built in a temp folder.
func StableExe(exe string) error {
	if strings.Contains(exe, "go-build") || strings.HasPrefix(exe, filepath.Clean(os.TempDir())+string(filepath.Separator)) {
		return fmt.Errorf("%s is a temporary build; install ahc first (go install ./cmd/ahc) and run that", exe)
	}
	return nil
}
