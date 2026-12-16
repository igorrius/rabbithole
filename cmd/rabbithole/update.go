package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/igorrius/rabbithole/internal/console"
	"github.com/igorrius/rabbithole/internal/selfupdate"
)

// releases is where new versions come from; tests build a program with another address.
var releases = selfupdate.DefaultBaseURL

func newUpdater() *selfupdate.Updater {
	return &selfupdate.Updater{
		BaseURL: releases,
		Client:  &http.Client{Timeout: 5 * time.Minute},
		GOOS:    runtime.GOOS,
		GOARCH:  runtime.GOARCH,
	}
}

// executable is the file this program was started from.
func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate binary: %w", err)
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", fmt.Errorf("locate binary: %w", err)
	}
	return exe, nil
}

// runUpdate implements "rabbithole update [--check]".
func runUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	check := fs.Bool("check", false, "only report whether a newer release exists")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "Usage: rabbithole update [--check]\n\nReplace this binary with the latest release.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return errors.New("update takes no arguments")
	}
	if version == "dev" {
		return errors.New("this binary was built from source; update it with git pull && make build, or install a release")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	u := newUpdater()
	con := console.ForFile(os.Stdout)
	step := con.Start("Looking for a newer version")
	latest, err := u.Latest(ctx)
	if err != nil {
		step.Fail("Could not look for a newer version")
		return err
	}
	newer, err := selfupdate.Newer(latest, version)
	if err != nil {
		step.Fail("Could not compare versions")
		return err
	}
	if !newer {
		step.Done("rabbithole %s is up to date", version)
		return nil
	}
	step.Done("rabbithole %s is available (installed: %s)", latest, version)
	if *check {
		con.Print("Run: rabbithole update")
		return nil
	}
	exe, err := executable()
	if err != nil {
		return err
	}
	if err := install(ctx, con, u, latest, exe); err != nil {
		return err
	}
	con.Print("rabbithole updated: %s → %s", version, latest)
	con.Print("What's new: %s/tag/%s", u.BaseURL, latest)
	return nil
}

// install shows every stage of the update as its own line.
func install(ctx context.Context, con *console.Console, u *selfupdate.Updater, tag, exe string) error {
	step := con.Start("Downloading " + tag)
	current := selfupdate.Downloading
	var size int64
	finish := func() {
		switch current {
		case selfupdate.Downloading:
			step.Done("Downloaded %s (%s)", tag, console.Size(size))
		case selfupdate.Verifying:
			step.Done("The checksum matches")
		case selfupdate.Installing:
			step.Done("Installed to %s", exe)
		}
	}
	u.Report = func(stage selfupdate.Stage, done, total int64) {
		if stage != current {
			finish()
			current = stage
			step = con.Start(map[selfupdate.Stage]string{selfupdate.Verifying: "Verifying the checksum", selfupdate.Installing: "Installing"}[stage])
			return
		}
		switch size = done; {
		case total > 0:
			step.Progress("%d%% of %s", done*100/total, console.Size(total))
		case done > 0:
			step.Progress("%s", console.Size(done))
		}
	}
	if err := u.Install(ctx, tag, exe); err != nil {
		step.Fail("The update failed, %s is still installed", version)
		return err
	}
	finish()
	return nil
}
