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

	"github.com/igorrius/rabbithole/internal/selfupdate"
)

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
	u := &selfupdate.Updater{
		BaseURL: selfupdate.DefaultBaseURL,
		Client:  &http.Client{Timeout: 5 * time.Minute},
		GOOS:    runtime.GOOS,
		GOARCH:  runtime.GOARCH,
	}
	latest, err := u.Latest(ctx)
	if err != nil {
		return err
	}
	newer, err := selfupdate.Newer(latest, version)
	if err != nil {
		return err
	}
	if !newer {
		fmt.Printf("rabbithole %s is up to date\n", version)
		return nil
	}
	if *check {
		fmt.Printf("rabbithole %s is available (installed: %s); run: rabbithole update\n", latest, version)
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate binary: %w", err)
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return fmt.Errorf("locate binary: %w", err)
	}
	if err := u.Install(ctx, latest, exe); err != nil {
		return err
	}
	fmt.Printf("rabbithole updated: %s → %s\n", version, latest)
	return nil
}
