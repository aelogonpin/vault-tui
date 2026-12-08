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
	if len(os.Args) > 1 {
		r := cli.Runner{Stdout: os.Stdout, Stderr: os.Stderr}
		switch os.Args[1] {
		case "approle":
			os.Exit(r.AppRole(os.Args[2:]))
		case "kv":
			os.Exit(r.KV(os.Args[2:]))
		}
	}

	var cfg vault.Config
	cli.RegisterConnFlags(flag.CommandLine, &cfg)
	debugLog := flag.String("debug-log", os.Getenv("VAULT_TUI_DEBUG_LOG"), "write debug logs to this file (env VAULT_TUI_DEBUG_LOG); the TUI occupies the terminal so this is the only way to see log output while it runs")
	showVersion := flag.Bool("version", false, "print version and author, then exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, `Usage:
  vault-tui [flags]                 interactive TUI
  vault-tui kv <command> ...        secret operations without the TUI (vault-tui kv -h)
  vault-tui approle <command> ...   AppRole/ESO setup without the TUI (vault-tui approle -h)

Flags:
`)
		flag.PrintDefaults()
	}
	flag.Parse()
	cli.ApplySecretEnv(&cfg)

	if *showVersion {
		fmt.Printf("vault-tui %s\nby %s\n%s\n", versionString(), author, repoURL)
		return
	}
	tui.SetAbout(fmt.Sprintf("vault-tui %s · by %s · %s", versionString(), author, repoURL))

	if err := run(cfg, *debugLog); err != nil {
		fmt.Fprintln(os.Stderr, "vault-tui:", err)
		os.Exit(1)
	}
}

func run(cfg vault.Config, debugLog string) error {
	if debugLog != "" {
		f, err := tea.LogToFile(debugLog, "vault-tui")
		if err != nil {
			return fmt.Errorf("opening debug log: %w", err)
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
	fmt.Println("Authenticating against", client.Address())
	if err := vault.EnsureAuthenticated(ctx, client, cfg); err != nil {
		return err
	}
	fmt.Println("Authenticated. Launching...")

	p := tea.NewProgram(tui.New(client, cfg), tea.WithAltScreen())
	_, err = p.Run()
	return err
}
