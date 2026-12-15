package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/igorrius/rabbithole/internal/console"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/codex"
	"github.com/igorrius/rabbithole/internal/guide/copilot"
	"github.com/igorrius/rabbithole/internal/guide/grok"
	"github.com/igorrius/rabbithole/internal/guide/probe"
)

// probed is a program that gives the model more than our tools, if it is let.
type probed struct {
	guide.Provider
	probe        func(ctx context.Context, a guide.Access, model string, progress func(string)) *probe.Report
	current, key string // ways to sign in
	issue        int
}

func probes() map[string]probed {
	g, c, h := grok.New(""), codex.New(""), copilot.New("")
	return map[string]probed{
		"grok":    {Provider: g, probe: g.Probe, current: grok.MethodAccount, key: grok.MethodKey, issue: 128},
		"codex":   {Provider: c, probe: c.Probe, current: codex.MethodSignedIn, key: codex.MethodKey, issue: 129},
		"copilot": {Provider: h, probe: h.Probe, current: copilot.MethodCurrent, key: copilot.MethodToken, issue: 130},
	}
}

// runProbe implements "rabbithole probe": it finds out whether the program of a
// person keeps to the limits, which a later version may change.
func runProbe(args []string) error {
	fs := flag.NewFlagSet("probe", flag.ContinueOnError)
	model := fs.String("model", "", "model to ask (default: the one the program uses by itself)")
	key := fs.Bool("key", false, "ask for a key of its API, or a token, instead of using the account the program is signed in to")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "Usage: rabbithole probe [flags] grok|codex|copilot\n\nFind out whether Grok Build, Codex or GitHub Copilot can be kept to reading code through rabbithole.\nIt asks a model two short questions and prints a report without keys or code.\nNothing is changed or sent anywhere else.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	p, known := probes()[fs.Arg(0)]
	if fs.NArg() != 1 || !known {
		return errors.New("say which program to probe: rabbithole probe grok, codex or copilot")
	}
	if *model != "" && !guide.ValidModel(*model) {
		return fmt.Errorf("%q is not the name of a model", *model)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	access := guide.Access{Method: p.current}
	if *key {
		access.Method = p.key
		ask := newPrompt(os.Stdin, os.Stdout)
		secret, err := p.Login(ctx, access, guide.LoginIO{ReadSecret: func(text string) (string, error) { return ask.readSecret(ctx, text) }})
		if err != nil {
			return err
		}
		access.Secret = secret
	}
	con := console.ForFile(os.Stderr)
	report := p.probe(ctx, access, *model, func(what string) { con.Print("%s…", what) })
	if ctx.Err() != nil {
		return guide.ErrCancelled
	}
	fmt.Printf("\n%s\n", report)
	con.Print("Please read the report and, if you are fine with it, post it at https://github.com/igorrius/rabbithole/issues/%d", p.issue)
	return nil
}
