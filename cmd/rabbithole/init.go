package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/igorrius/rabbithole/internal/appdir"
	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/claude"
)

// providers lists every supported provider.
func providers(c config.Config) []guide.Provider {
	return []guide.Provider{claude.New(c.Providers["claude"].Binary)}
}

type initOptions struct {
	refresh        bool
	provider, auth string
}

// runInit implements "rabbithole init".
func runInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	var opts initOptions
	fs.BoolVar(&opts.refresh, "refresh", false, "sign in again the same way, e.g. to renew a token")
	fs.StringVar(&opts.provider, "provider", "", "AI provider (claude)")
	fs.StringVar(&opts.auth, "auth", "", "how to sign in: token or current")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "Usage: rabbithole init [flags]\n       rabbithole init gitlab <address>   let rabbithole read merge requests\n\nSet up the AI guide: choose a provider and sign in. Works in any directory.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	gitLab := fs.NArg() == 2 && fs.Arg(0) == "gitlab"
	if fs.NArg() > 0 && !gitLab {
		return errors.New("init takes no arguments, or: init gitlab <address>")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir, err := appdir.Dir()
	if err != nil {
		return err
	}
	if gitLab {
		return initGitLab(ctx, dir, fs.Arg(1), newPrompt(os.Stdin, os.Stdout), gitlabClient)
	}
	c, err := config.Load(dir)
	if err != nil {
		return err
	}
	return initProvider(ctx, dir, newPrompt(os.Stdin, os.Stdout), opts, providers(c))
}

// initProvider signs in and saves the result. Nothing is saved unless all of it works.
func initProvider(ctx context.Context, dir string, ask *prompt, opts initOptions, all []guide.Provider) error {
	c, err := config.Load(dir)
	if err != nil {
		return err
	}
	if opts.refresh {
		if opts.auth != "" {
			return errors.New("--refresh signs in the same way as before; leave out --auth, or leave out --refresh")
		}
		if opts.provider == "" {
			opts.provider = c.Defaults.Provider
		}
		opts.auth = c.Providers[opts.provider].Auth
		if opts.provider == "" || opts.auth == "" {
			return errors.New("nothing to refresh yet; run `rabbithole init`")
		}
	}

	p, err := chooseProvider(ctx, ask, opts.provider, all)
	if err != nil {
		return err
	}
	st := p.Status(ctx, guide.Access{})
	if st.Problem == guide.ProblemNotInstalled {
		return errors.New(st.Detail)
	}
	fmt.Fprintf(ask.out, "Provider: %s %s\n", p.Name(), st.Version)
	method, err := chooseMethod(ctx, ask, opts.auth, p)
	if err != nil {
		return err
	}
	if method != claude.MethodCurrent && !ask.terminal {
		return errors.New("signing in needs a terminal; run this command in one, or use --auth current")
	}
	old, err := config.LoadSecret(dir, p.ID()) // also: is the file usable? Better to know before the browser opens
	if err != nil {
		return err
	}
	secret, err := p.Login(ctx, method, guide.LoginIO{In: ask.in, Out: ask.out, ReadSecret: func(text string) (string, error) { return ask.secret(ctx, text) }})
	if err == nil && ctx.Err() != nil {
		err = guide.ErrCancelled
	}
	if err != nil {
		return fmt.Errorf("sign in to %s: %w", p.Name(), err)
	}

	if err := config.SaveSecret(dir, p.ID(), secret); err != nil {
		return err
	}
	if err := config.Update(dir, func(c *config.Config) {
		pc := c.Providers[p.ID()]
		pc.Auth = method
		c.Providers[p.ID()] = pc
		c.Defaults.Provider = p.ID()
	}); err != nil {
		return errors.Join(err, config.SaveSecret(dir, p.ID(), old)) // leave the access as it was
	}
	if secret != "" {
		fmt.Fprintf(ask.out, "✓ Saved the token in %s, readable only by you\n", dir)
	}
	fmt.Fprintf(ask.out, "✓ %s is set up. Run rabbithole in a repository and choose a model there.\n", p.Name())
	return nil
}

func chooseProvider(ctx context.Context, ask *prompt, id string, all []guide.Provider) (guide.Provider, error) {
	ids, names := []string{}, []string{}
	for _, p := range all {
		ids, names = append(ids, p.ID()), append(names, p.Name())
	}
	if id != "" {
		i := slices.Index(ids, id)
		if i < 0 {
			return nil, fmt.Errorf("unknown provider %q; supported: %s", id, strings.Join(ids, ", "))
		}
		return all[i], nil
	}
	if len(all) == 1 {
		return all[0], nil
	}
	if !ask.terminal {
		return nil, errors.New("choosing needs a terminal; pass --provider and --auth instead")
	}
	i, err := ask.choose(ctx, "Which AI provider should the guide use?", names)
	if err != nil {
		return nil, err
	}
	return all[i], nil
}

func chooseMethod(ctx context.Context, ask *prompt, id string, p guide.Provider) (string, error) {
	ids, texts := []string{}, []string{}
	for _, m := range p.AuthMethods() {
		ids, texts = append(ids, m.ID), append(texts, m.Description)
	}
	if id != "" {
		if !slices.Contains(ids, id) {
			return "", fmt.Errorf("unknown way to sign in %q; supported: %s", id, strings.Join(ids, ", "))
		}
		return id, nil
	}
	if !ask.terminal {
		return "", errors.New("choosing needs a terminal; pass --auth instead")
	}
	i, err := ask.choose(ctx, fmt.Sprintf("How should rabbithole sign in to %s?", p.Name()), texts)
	if err != nil {
		return "", err
	}
	return ids[i], nil
}
