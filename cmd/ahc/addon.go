package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/addonsync"
)

const addonUsage = `ahc addon — the in-game addon, on the machine you play on (needs no config)

  ahc addon install -url http://<nuc>:4653   install AHC and AHC_Data into AddOns, sync once, and
                                             (macOS) sync every 15 minutes with a LaunchAgent
  ahc addon sync    -url http://<nuc>:4653   copy the NUC's data into AddOns/AHC_Data once
  ahc addon uninstall                        stop the scheduled sync (leaves the addon folders)

Flags: -addons DIR (default WoW Forever's AddOns on macOS), -link DIR (install: symlink AddOns/AHC
to an addon/AHC checkout instead of copying the code in this binary), -no-schedule (install).
-url defaults to $AHC_URL, then http://nuc:4653. New data shows at your next /reload or login.
`

// macCurl downloads on macOS, where Local Network privacy keeps this binary off the LAN from a
// LaunchAgent (see addonsync.CurlFetch).
const macCurl = "/usr/bin/curl"

// oldDaemon is where a pre-release build installed the sync as a LaunchDaemon.
const oldDaemon = "/Library/LaunchDaemons/" + addonsync.Label + ".plist"

func addonCmd(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "help" {
		fmt.Print(addonUsage)
		return nil
	}
	sub := args[0]
	fs := flag.NewFlagSet("addon "+sub, flag.ContinueOnError)
	defURL := os.Getenv("AHC_URL")
	if defURL == "" {
		defURL = "http://nuc:4653"
	}
	url := fs.String("url", defURL, "the ahc web server on the NUC")
	addons := fs.String("addons", addonsync.DefaultAddOnsDir(runtime.GOOS), "WoW's Interface/AddOns folder")
	link := fs.String("link", "", "install: symlink AddOns/AHC to this addon/AHC folder instead of copying")
	noSchedule := fs.Bool("no-schedule", false, "install: don't install the LaunchAgent")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *addons == "" && sub != "uninstall" {
		return errors.New("pass -addons with WoW's Interface/AddOns folder")
	}
	if *addons != "" {
		// Absolute, as the LaunchAgent saves it and runs with no working directory of ours.
		abs, err := filepath.Abs(*addons)
		if err != nil {
			return err
		}
		*addons = abs
	}
	fetch := addonsync.HTTPFetch(&http.Client{Timeout: 30 * time.Second})
	if _, err := os.Stat(macCurl); err == nil && runtime.GOOS == "darwin" {
		fetch = addonsync.CurlFetch(macCurl)
	}

	switch sub {
	case "sync":
		n, err := addonsync.Sync(ctx, fetch, *url, *addons)
		if err != nil {
			return fmt.Errorf("%s addon sync: %w", time.Now().Format(time.DateTime), err)
		}
		fmt.Printf("%s addon sync: updated %s (%d bytes); /reload in game to use it\n",
			time.Now().Format(time.DateTime), filepath.Join(*addons, addonsync.DataAddon, "Data.lua"), n)
		return nil

	case "install":
		if err := addonsync.InstallCode(*addons, *link); err != nil {
			return err
		}
		how := "copied from this build"
		if *link != "" {
			how = "linked to " + *link
		}
		fmt.Printf("installed %s (%s)\n", filepath.Join(*addons, addonsync.CodeAddon), how)
		if n, err := addonsync.Sync(ctx, fetch, *url, *addons); err != nil {
			fmt.Fprintf(os.Stderr, "warning: first sync failed: %v\n", err)
		} else {
			fmt.Printf("synced %s (%d bytes)\n", filepath.Join(*addons, addonsync.DataAddon, "Data.lua"), n)
		}
		if *noSchedule {
			fmt.Println("no schedule: run `ahc addon sync` before you play")
		} else if err := schedule(*url, *addons); err != nil {
			return err
		}
		warnOldDaemon()
		fmt.Println("restart the game client fully if AHC or AHC_Data is new to it; /reload after that")
		return nil

	case "uninstall":
		if runtime.GOOS != "darwin" {
			return errors.New("the scheduled sync is a macOS LaunchAgent; nothing to remove here")
		}
		p, err := agentPlist()
		if err != nil {
			return err
		}
		_ = launchctl(io.Discard, "bootout", agentDomain()+"/"+addonsync.Label)
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		fmt.Printf("stopped the sync and removed %s; the AHC and AHC_Data folders are still in AddOns\n", p)
		warnOldDaemon()
		return nil
	}
	return fmt.Errorf("unknown addon command %q\n\n%s", sub, addonUsage)
}

// schedule installs (or replaces) the LaunchAgent that runs this binary's `addon sync`.
func schedule(url, addons string) error {
	if runtime.GOOS != "darwin" {
		fmt.Println("no LaunchAgent off macOS: schedule `ahc addon sync` yourself (cron, Task Scheduler)")
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	if err := addonsync.StableExe(exe); err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	p, err := agentPlist()
	if err != nil {
		return err
	}
	logPath := filepath.Join(home, "Library", "Logs", "ahc-addon-sync.log")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p, addonsync.Plist(exe, url, addons, logPath, 15*time.Minute), 0o644); err != nil {
		return err
	}
	_ = launchctl(io.Discard, "bootout", agentDomain()+"/"+addonsync.Label) // an earlier install
	if err := launchctl(os.Stderr, "bootstrap", agentDomain(), p); err != nil {
		return fmt.Errorf("launchctl bootstrap %s: %w", p, err)
	}
	fmt.Printf("syncing every 15 minutes (%s), log %s\n", p, logPath)
	return nil
}

// warnOldDaemon says how to remove the LaunchDaemon a pre-release build installed, which would
// otherwise keep failing next to the agent. Removing it takes sudo, so it's left to you.
func warnOldDaemon() {
	if _, err := os.Stat(oldDaemon); err != nil {
		return
	}
	fmt.Printf("an earlier build's LaunchDaemon is still installed; remove it with:\n"+
		"  sudo launchctl bootout system/%s; sudo rm %s\n", addonsync.Label, oldDaemon)
}

func agentPlist() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", addonsync.Label+".plist"), nil
}

func agentDomain() string { return "gui/" + strconv.Itoa(os.Getuid()) }

func launchctl(stderr io.Writer, args ...string) error {
	c := exec.Command("launchctl", args...)
	c.Stdout, c.Stderr = stderr, stderr
	return c.Run()
}
