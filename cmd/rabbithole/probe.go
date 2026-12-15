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
	"github.com/igorrius/rabbithole/internal/guide/grok"
)

// runProbe implements "rabbithole probe": it finds out whether the Grok Build of
// a person keeps to the limits, which a later version may change.
func runProbe(args []string) error {
	fs := flag.NewFlagSet("probe", flag.ContinueOnError)
	model := fs.String("model", "", "model to ask (default: the one grok uses by itself)")
	key := fs.Bool("key", false, "ask for a key of the xAI API instead of using the account grok is signed in to")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "Usage: rabbithole probe [flags] grok\n\nFind out whether Grok Build can be kept to reading code through rabbithole.\nIt asks a model two short questions and prints a report without keys or code.\nNothing is changed or sent anywhere else.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 1 || fs.Arg(0) != "grok" {
		return errors.New("only one program can be probed: rabbithole probe grok")
	}
	if *model != "" && !guide.ValidModel(*model) {
		return fmt.Errorf("%q is not the name of a model", *model)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	p := grok.New("")
	access := guide.Access{Method: grok.MethodAccount}
	if *key {
		access.Method = grok.MethodKey
		ask := newPrompt(os.Stdin, os.Stdout)
		secret, err := p.Login(ctx, access, guide.LoginIO{ReadSecret: func(text string) (string, error) { return ask.readSecret(ctx, text) }})
		if err != nil {
			return err
		}
		access.Secret = secret
	}
	con := console.ForFile(os.Stderr)
	report := p.Probe(ctx, access, *model, func(what string) { con.Print("%s…", what) })
	if ctx.Err() != nil {
		return guide.ErrCancelled
	}
	fmt.Printf("\n%s\n", report)
	con.Print("Please read the report and, if you are fine with it, post it at https://github.com/igorrius/rabbithole/issues/128")
	return nil
}
