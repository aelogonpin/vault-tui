package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"runtime/debug"

	tea "github.com/charmbracelet/bubbletea"

	"vault-tui/internal/cli"
	"vault-tui/internal/i18n"
	"vault-tui/internal/tui"
	"vault-tui/internal/vault"
)

// Set at release time by GoReleaser (-ldflags -X); see .config/goreleaser.yaml.
var (
	version = "dev"
	commit  = ""
)

const (
	author  = "Eloy González De Eiris Pineda"
	repoURL = "https://github.com/aelogonpin/vault-tui"
)

// versionString reports the release version, falling back to the module
// version `go install` records, then to "dev" for local builds.
func versionString() string {
	v := version
	if v == "dev" {
		if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			v = bi.Main.Version
		}
	}
	if commit != "" {
		v += " (" + commit + ")"
	}
	return v
}

func main() {
	// Pick the language before anything builds help text or messages.
	i18n.Set(i18n.Detect(i18n.LangFromArgs(os.Args[1:])))

	if args := i18n.StripLeadingLang(os.Args[1:]); len(args) > 0 {
		r := cli.Runner{Stdout: os.Stdout, Stderr: os.Stderr}
		switch args[0] {
		case "approle":
			os.Exit(r.AppRole(args[1:]))
		case "kv":
			os.Exit(r.KV(args[1:]))
		}
	}

	var cfg vault.Config
	cli.RegisterConnFlags(flag.CommandLine, &cfg)
	debugLog := flag.String("debug-log", os.Getenv("VAULT_TUI_DEBUG_LOG"), i18n.T("write debug logs to this file (env VAULT_TUI_DEBUG_LOG); the TUI occupies the terminal so this is the only way to see log output while it runs"))
	showVersion := flag.Bool("version", false, i18n.T("print version and author, then exit"))
	flag.Usage = func() {
		fmt.Fprint(os.Stderr, i18n.T(`Usage:
  vault-tui [flags]                 interactive TUI
  vault-tui kv <command> ...        secret operations without the TUI (vault-tui kv -h)
  vault-tui approle <command> ...   AppRole/ESO setup without the TUI (vault-tui approle -h)

Flags:
`))
		cli.PrintFlags(flag.CommandLine, os.Stderr)
	}
	flag.Parse()
	cli.ApplySecretEnv(&cfg)

	if *showVersion {
		fmt.Printf("vault-tui %s\n%s\n%s\n", versionString(), i18n.T("by %s", author), repoURL)
		return
	}
	tui.SetAbout(fmt.Sprintf("vault-tui %s · %s · %s", versionString(), i18n.T("by %s", author), repoURL))

	if err := run(cfg, *debugLog); err != nil {
		fmt.Fprintln(os.Stderr, "vault-tui:", err)
		os.Exit(1)
	}
}

func run(cfg vault.Config, debugLog string) error {
	if debugLog != "" {
		f, err := tea.LogToFile(debugLog, "vault-tui")
		if err != nil {
			return fmt.Errorf(i18n.T("opening debug log: %w"), err)
		}
		defer f.Close()
		log.Printf("--- vault-tui starting, addr=%s ---", cfg.Addr)
	} else {
		// The TUI occupies the whole terminal; without an explicit
		// --debug-log target, any stray log output would corrupt the
		// display. Discard it instead of falling back to the log
		// package's default (stderr).
		log.SetOutput(io.Discard)
	}

	client, err := vault.NewClient(cfg)
	if err != nil {
		return err
	}

	ctx := context.Background()
	fmt.Println(i18n.T("Authenticating against %s", client.Address()))
	if err := vault.EnsureAuthenticated(ctx, client, cfg); err != nil {
		return err
	}
	fmt.Println(i18n.T("Authenticated. Launching..."))

	p := tea.NewProgram(tui.New(client, cfg), tea.WithAltScreen())
	_, err = p.Run()
	return err
}
