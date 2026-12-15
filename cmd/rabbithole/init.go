package main

import (
	"cmp"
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
	"github.com/igorrius/rabbithole/internal/github"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/claude"
	"github.com/igorrius/rabbithole/internal/guide/openrouter"
)

// providers lists every supported provider.
func providers(c config.Config) []guide.Provider {
	return []guide.Provider{claude.New(c.Providers["claude"].Binary), openrouter.New()}
}

type initOptions struct {
	refresh        bool
	provider, auth string
	url            string // of the API
}

// runInit implements "rabbithole init".
func runInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	var opts initOptions
	fs.BoolVar(&opts.refresh, "refresh", false, "sign in again the same way, e.g. to renew a token")
	ids, methods := initChoices(providers(config.Config{}))
	fs.StringVar(&opts.provider, "provider", "", "AI provider: "+ids)
	fs.StringVar(&opts.auth, "auth", "", "how to sign in: "+methods)
	fs.StringVar(&opts.url, "url", "", "address of the API, for a provider that needs one")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "Usage: rabbithole init [flags]\n       rabbithole init gitlab <address>   let rabbithole read merge requests\n       rabbithole init github [address]   let rabbithole read pull requests\n\nSet up the AI guide: choose a provider and sign in. Works in any directory.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	var svc *codeHost
	address := fs.Arg(1)
	switch {
	case fs.NArg() == 2 && fs.Arg(0) == "gitlab":
		svc = gitLab()
	case fs.NArg() > 0 && fs.NArg() <= 2 && fs.Arg(0) == "github":
		svc, address = gitHub(), cmp.Or(address, github.Site)
	case fs.NArg() > 0:
		return errors.New("init takes no arguments, or: init gitlab <address>, init github [address]")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir, err := appdir.Dir()
	if err != nil {
		return err
	}
	if svc != nil {
		return initService(ctx, dir, address, newPrompt(os.Stdin, os.Stdout), svc)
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
		if opts.auth != "" || opts.url != "" {
			return errors.New("--refresh signs in the same way as before; leave out --auth and --url, or leave out --refresh")
		}
		if opts.provider == "" {
			opts.provider = c.Defaults.Provider
		}
		opts.auth, opts.url = c.Providers[opts.provider].Auth, c.Providers[opts.provider].URL
		if opts.provider == "" || opts.auth == "" {
			return errors.New("nothing to refresh yet; run `rabbithole init`")
		}
	}

	if opts.provider == "" {
		opts.provider = providerWith(opts.auth, all)
	}
	p, err := chooseProvider(ctx, ask, opts.provider, c.Defaults.Provider, all)
	if err != nil {
		return err
	}
	if opts.url != "" && p.URLExample() == "" {
		return fmt.Errorf("%s has no address to choose; leave out --url", p.Name())
	}
	step := ask.con.Start("Checking " + p.Name())
	st := p.Status(ctx, guide.Access{})
	if st.Problem == guide.ProblemNotInstalled {
		step.Fail("%s cannot be used yet", p.Name())
		return errors.New(st.Detail)
	}
	if st.Program != "" {
		step.Done("Provider: %s, through %s", p.Name(), strings.TrimSpace(st.Program+" "+st.Version))
	} else {
		step.Done("Provider: %s", p.Name())
	}
	method, err := chooseMethod(ctx, ask, opts.auth, p)
	if err != nil {
		return err
	}
	if terminalNeeded(p, method) && !ask.terminal {
		hint := ""
		for _, m := range p.AuthMethods() {
			if !m.Terminal {
				hint = ", or use --auth " + m.ID
				break
			}
		}
		return errors.New("signing in needs a terminal; run this command in one" + hint)
	}
	before := c.Providers[p.ID()]
	url, err := chooseURL(ctx, ask, opts, before.URL, p)
	if err != nil {
		return err
	}
	name := config.SecretName(p.ID(), url)
	old, err := config.LoadSecret(dir, name) // also: is the file usable? Better to know before the browser opens
	if err != nil {
		return err
	}
	secret, err := signIn(ctx, ask, p, method, url)
	if err != nil {
		return fmt.Errorf("sign in to %s: %w", p.Name(), err)
	}

	if err := config.SaveSecret(dir, name, secret); err != nil {
		return err
	}
	kept := false // another provider is in use
	if err := config.Update(dir, func(c *config.Config) {
		pc := c.Providers[p.ID()]
		pc.Auth, pc.URL = method, url
		c.Providers[p.ID()] = pc
		kept = c.Defaults.Provider != p.ID() && c.Defaults.Model != "" && c.Providers[c.Defaults.Provider].Auth != ""
		if c.Defaults.Provider != p.ID() && !kept {
			// The models were of another provider.
			c.Defaults.Provider, c.Defaults.Model, c.Defaults.FastProvider, c.Defaults.FastModel = p.ID(), "", "", ""
		}
	}); err != nil {
		return errors.Join(err, config.SaveSecret(dir, name, old)) // leave the access as it was
	}
	if secret != "" {
		ask.con.Print("✓ Saved the secret in %s, readable only by you", dir)
	}
	if before.URL != "" && before.URL != url {
		if err := config.SaveSecret(dir, config.SecretName(p.ID(), before.URL), ""); err != nil {
			ask.con.Print("warning: the key for the earlier address is still saved: %v", err)
		}
	}
	if kept {
		ask.con.Print("✓ %s is set up. The models you use now stay as they are; choose others in the settings of the guide.", p.Name())
		return nil
	}
	ask.con.Print("✓ %s is set up. Run rabbithole in a repository and choose a model there.", p.Name())
	return nil
}

// signIn gets access to p and returns the secret to keep, if there is one.
func signIn(ctx context.Context, ask *prompt, p guide.Provider, method, url string) (string, error) {
	lio := guide.LoginIO{In: ask.in, Out: ask.out, OpenURL: openBrowser, ReadSecret: func(text string) (string, error) { return ask.readSecret(ctx, text) }}
	done := func() { ask.con.Print("✓ Signed in to %s", p.Name()) }
	failed := func() {}
	if terminalNeeded(p, method) {
		ask.con.Print("Signing in to %s", p.Name()) // no moving line: the login writes here too
	} else {
		step := ask.con.Start("Signing in to " + p.Name())
		done = func() { step.Done("Signed in to %s", p.Name()) }
		failed = func() { step.Fail("Could not sign in to %s", p.Name()) }
	}
	secret, err := p.Login(ctx, guide.Access{Method: method, URL: url}, lio)
	if err == nil && ctx.Err() != nil {
		err = guide.ErrCancelled
	}
	if err != nil {
		failed()
		return "", err
	}
	done()
	return secret, nil
}

func terminalNeeded(p guide.Provider, method string) bool {
	return slices.ContainsFunc(p.AuthMethods(), func(m guide.AuthMethod) bool { return m.ID == method && m.Terminal })
}

// initChoices are the values of --provider and --auth, for the help.
func initChoices(all []guide.Provider) (providers, methods string) {
	var ids, each []string
	for _, p := range all {
		var m []string
		for _, a := range p.AuthMethods() {
			m = append(m, a.ID)
		}
		ids = append(ids, p.ID())
		each = append(each, "for "+p.ID()+": "+strings.Join(m, " or "))
	}
	if len(each) == 1 {
		_, methods, _ = strings.Cut(each[0], ": ")
		return ids[0], methods
	}
	return strings.Join(ids, " or "), strings.Join(each, "; ")
}

// chooseURL returns the address to use, or "" if p does not need one.
func chooseURL(ctx context.Context, ask *prompt, opts initOptions, saved string, p guide.Provider) (string, error) {
	if p.URLExample() == "" {
		return "", nil
	}
	if opts.url != "" {
		return guide.ParseURL(opts.url)
	}
	if !ask.terminal {
		return "", errors.New("entering an address needs a terminal; pass --url instead")
	}
	text := fmt.Sprintf("Address of the API, such as %s: ", p.URLExample())
	if saved != "" {
		text = fmt.Sprintf("Address of the API [%s]: ", saved)
	}
	for {
		typed, err := ask.line(ctx, text)
		if err != nil {
			return "", err
		}
		if typed == "" {
			typed = saved
		}
		if typed == "" {
			return "", guide.ErrCancelled
		}
		url, err := guide.ParseURL(typed)
		if err == nil {
			return url, nil
		}
		ask.con.Print("%v", err)
	}
}

// providerWith returns the only provider with this way to sign in, or "".
func providerWith(method string, all []guide.Provider) string {
	found := ""
	for _, p := range all {
		if slices.ContainsFunc(p.AuthMethods(), func(m guide.AuthMethod) bool { return m.ID == method }) {
			if found != "" {
				return ""
			}
			found = p.ID()
		}
	}
	return found
}

// chooseProvider offers the one in use first, so that Enter changes nothing.
func chooseProvider(ctx context.Context, ask *prompt, id, inUse string, all []guide.Provider) (guide.Provider, error) {
	if i := slices.IndexFunc(all, func(p guide.Provider) bool { return p.ID() == inUse }); i > 0 {
		all = slices.Concat(all[i:i+1], all[:i], all[i+1:])
	}
	ids, names := []string{}, []string{}
	for _, p := range all {
		name := p.Name()
		if p.ID() == inUse {
			name += " (in use)"
		}
		ids, names = append(ids, p.ID()), append(names, name)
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
