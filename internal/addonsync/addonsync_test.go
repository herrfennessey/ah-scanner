package addonsync

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func serve(t *testing.T, body *string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != DataPath {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(*body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSyncReplacesDataOnlyWithACompleteFile(t *testing.T) {
	addons := t.TempDir()
	body := "AHC_DATA = {\nv=1,\n}\n"
	srv := serve(t, &body)
	ctx, data := context.Background(), filepath.Join(addons, DataAddon, "Data.lua")

	if _, err := Sync(ctx, HTTPFetch(srv.Client()), srv.URL, addons); err != nil {
		t.Fatalf("good file: %v", err)
	}
	if got := read(t, data); got != body {
		t.Fatalf("good file not installed: %q", got)
	}
	for name, bad := range map[string]string{"truncated": "AHC_DATA = {\nv=2,\n", "empty": ""} {
		body = bad
		if _, err := Sync(ctx, HTTPFetch(srv.Client()), srv.URL, addons); err == nil {
			t.Errorf("%s: no error", name)
		}
		if got := read(t, data); got != "AHC_DATA = {\nv=1,\n}\n" {
			t.Errorf("%s: old file not kept: %q", name, got)
		}
	}
	srv.Close()
	if _, err := Sync(ctx, HTTPFetch(http.DefaultClient), srv.URL, addons); err == nil {
		t.Error("server down: no error")
	}
	entries, _ := os.ReadDir(filepath.Join(addons, DataAddon))
	if len(entries) != 2 { // AHC_Data.toc and Data.lua
		t.Errorf("leftovers in AHC_Data: %v", entries)
	}
}

func TestSyncFollowsTheInstalledInterface(t *testing.T) {
	addons := t.TempDir()
	os.MkdirAll(filepath.Join(addons, CodeAddon), 0o755)
	os.WriteFile(filepath.Join(addons, CodeAddon, "AHC.toc"), []byte("## Interface: 99999\n## Title: AHC\n"), 0o644)
	if err := ensureDataAddon(addons); err != nil {
		t.Fatal(err)
	}
	toc := read(t, filepath.Join(addons, DataAddon, DataAddon+".toc"))
	if !strings.HasPrefix(toc, "## Interface: 99999\n") || !strings.HasSuffix(toc, "\nData.lua\n") {
		t.Errorf("toc: %q", toc)
	}
	if !strings.Contains(read(t, filepath.Join(addons, DataAddon, "Data.lua")), "AHC_DATA = nil") {
		t.Error("no stub before the first sync")
	}
}

func TestSyncNeedsTheAddOnsFolder(t *testing.T) {
	body := "AHC_DATA = {\n}\n"
	srv := serve(t, &body)
	if _, err := Sync(context.Background(), HTTPFetch(srv.Client()), srv.URL, filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("synced into a missing AddOns folder")
	}
}

func TestInstallCodeCopiesThenLinks(t *testing.T) {
	addons := t.TempDir()
	target := filepath.Join(addons, CodeAddon)
	if err := InstallCode(addons, ""); err != nil {
		t.Fatal(err)
	}
	toc := read(t, filepath.Join(target, "AHC.toc"))
	if strings.Contains(toc, "\nData.lua") || !strings.Contains(toc, "AHC_Data") {
		t.Errorf("AHC.toc should load data from AHC_Data, not its own Data.lua:\n%s", toc)
	}
	if _, err := os.Stat(filepath.Join(target, "Scan.lua")); err != nil {
		t.Error("code not copied")
	}
	if _, err := os.Stat(filepath.Join(target, "test")); err == nil {
		t.Error("tests copied")
	}

	checkout := filepath.Join(t.TempDir(), "AHC")
	os.MkdirAll(checkout, 0o755)
	os.WriteFile(filepath.Join(checkout, "AHC.toc"), []byte("## Title: AHC\n"), 0o644)
	if err := InstallCode(addons, checkout); err != nil {
		t.Fatal(err)
	}
	if want, _ := filepath.EvalSymlinks(checkout); func() bool { dest, err := os.Readlink(target); return err != nil || dest != want }() {
		t.Fatal("AddOns/AHC isn't a link to the checkout")
	}
	if err := InstallCode(addons, ""); err != nil { // and back: replaces the link, not the checkout
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(checkout, "AHC.toc")); err != nil {
		t.Error("replacing the link touched the checkout")
	}
	if err := InstallCode(addons, t.TempDir()); err == nil {
		t.Error("linked a folder without AHC.toc")
	}
}

func TestInstallCodeLeavesStrangersAlone(t *testing.T) {
	addons := t.TempDir()
	os.MkdirAll(filepath.Join(addons, CodeAddon), 0o755)
	os.WriteFile(filepath.Join(addons, CodeAddon, "mine.txt"), []byte("x"), 0o644)
	if err := InstallCode(addons, ""); err == nil {
		t.Error("replaced a folder that isn't an AHC install")
	}
	if _, err := os.Stat(filepath.Join(addons, CodeAddon, "mine.txt")); err != nil {
		t.Error("deleted a stranger's file")
	}
}

func TestPlistRunsThisBinarysSync(t *testing.T) {
	b := Plist("/Users/me/go/bin/ahc", "http://nuc:4653", "/Applications/World of Warcraft/_forever_/Interface/AddOns",
		"/Users/me/Library/Logs/ahc-addon-sync.log", 15*time.Minute)
	if err := xml.Unmarshal(b, new(struct{})); err != nil {
		t.Fatalf("not XML: %v\n%s", err, b)
	}
	s := string(b)
	for _, want := range []string{
		"<string>" + Label + "</string>",
		"<string>/Users/me/go/bin/ahc</string>\n    <string>addon</string>\n    <string>sync</string>",
		"<string>-addons</string>\n    <string>/Applications/World of Warcraft/_forever_/Interface/AddOns</string>",
		"<integer>900</integer>", "<key>RunAtLoad</key><true/>",
		"<string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin</string>", // luac from Homebrew, for the parse check
	} {
		if !strings.Contains(s, want) {
			t.Errorf("plist lacks %q:\n%s", want, s)
		}
	}
	if !strings.Contains(string(Plist("/a&b", "u", "d", "l", time.Minute)), "/a&amp;b") {
		t.Error("not escaped")
	}
}

func TestStableExeRefusesGoRun(t *testing.T) {
	if StableExe(filepath.Join(os.TempDir(), "go-build123", "b001", "exe", "ahc")) == nil {
		t.Error("accepted a go run binary")
	}
	if err := StableExe("/Users/me/go/bin/ahc"); err != nil {
		t.Error(err)
	}
}

func TestSyncWithCurl(t *testing.T) {
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("no curl")
	}
	addons := t.TempDir()
	body := "AHC_DATA = {\nv=1,\n}\n"
	srv := serve(t, &body)
	ctx := context.Background()
	if _, err := Sync(ctx, CurlFetch(curl), srv.URL, addons); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(addons, DataAddon, "Data.lua")); got != body {
		t.Fatalf("got %q", got)
	}
	if _, err := Sync(ctx, CurlFetch(curl), srv.URL+"/nope", addons); err == nil {
		t.Error("a 404 synced") // -f: an HTTP error is a curl error, not a body
	}
	body = "AHC_DATA = {\n"
	if _, err := Sync(ctx, CurlFetch(curl), srv.URL, addons); err == nil {
		t.Error("a truncated file synced")
	}
}

func TestInstallCodeWontLinkToWhatItReplaces(t *testing.T) {
	addons := t.TempDir()
	if err := InstallCode(addons, ""); err != nil { // a real AddOns/AHC folder
		t.Fatal(err)
	}
	target := filepath.Join(addons, CodeAddon)
	os.MkdirAll(filepath.Join(target, "sub"), 0o755)
	os.WriteFile(filepath.Join(target, "sub", "AHC.toc"), []byte("## Title: AHC\n"), 0o644)
	for _, src := range []string{target, filepath.Join(target, "sub")} {
		if err := InstallCode(addons, src); err == nil {
			t.Errorf("linked to %s, inside the folder it replaces", src)
		}
		if _, err := os.Stat(filepath.Join(target, "AHC.toc")); err != nil {
			t.Fatalf("-link %s deleted the installed addon", src)
		}
	}
}

func TestInstallCodeRelinksThroughAnExistingLink(t *testing.T) {
	addons, checkout := t.TempDir(), filepath.Join(t.TempDir(), "AHC")
	os.MkdirAll(checkout, 0o755)
	os.WriteFile(filepath.Join(checkout, "AHC.toc"), []byte("## Title: AHC\n"), 0o644)
	if err := InstallCode(addons, checkout); err != nil {
		t.Fatal(err)
	}
	// -link AddOns/AHC while that is a link to the checkout: link the checkout, not the link itself.
	target := filepath.Join(addons, CodeAddon)
	if err := InstallCode(addons, target); err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(checkout)
	if dest, err := os.Readlink(target); err != nil || dest != want {
		t.Errorf("link: %q %v, want %q", dest, err, want)
	}
	if _, err := os.Stat(filepath.Join(checkout, "AHC.toc")); err != nil {
		t.Error("relinking deleted the checkout")
	}
}
