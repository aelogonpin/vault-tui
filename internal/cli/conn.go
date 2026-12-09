// Package cli implements the non-interactive subcommands (vault-tui approle
// ...), sharing the connection/auth flags with the TUI.
package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/hashicorp/vault/api"
	"vault-tui/internal/i18n"
	"vault-tui/internal/vault"
)

// RegisterConnFlags adds the Vault connection and login flags (with their
// VAULT_* environment fallbacks) to fs.
func RegisterConnFlags(fs *flag.FlagSet, cfg *vault.Config) {
	fs.StringVar(&cfg.Addr, "addr", os.Getenv("VAULT_ADDR"), i18n.T("Vault server address (env VAULT_ADDR)"))
	fs.StringVar(&cfg.Namespace, "namespace", os.Getenv("VAULT_NAMESPACE"), i18n.T("Vault namespace, Enterprise only (env VAULT_NAMESPACE)"))
	fs.StringVar(&cfg.AuthMethod, "auth-method", envOr("VAULT_AUTH_METHOD", "oidc"), i18n.T("auth method: oidc, token, userpass, or ldap (env VAULT_AUTH_METHOD)"))
	fs.StringVar(&cfg.OIDCMount, "oidc-mount", envOr("VAULT_OIDC_MOUNT", "oidc"), i18n.T("auth mount path for the OIDC method (env VAULT_OIDC_MOUNT)"))
	fs.StringVar(&cfg.OIDCRole, "oidc-role", os.Getenv("VAULT_OIDC_ROLE"), i18n.T("OIDC role to request at login (env VAULT_OIDC_ROLE)"))
	fs.IntVar(&cfg.OIDCPort, "oidc-port", envIntOr("VAULT_OIDC_PORT", 0), i18n.T("local OIDC callback port; 0 = try 8250-8259 like vault login -method=oidc (env VAULT_OIDC_PORT)"))
	fs.StringVar(&cfg.Token, "token", "", i18n.T("Vault token to use; required when --auth-method=token (env VAULT_TOKEN)"))
	fs.StringVar(&cfg.Username, "username", os.Getenv("VAULT_USERNAME"), i18n.T("username for userpass/ldap login; prompted if empty (env VAULT_USERNAME)"))
	fs.StringVar(&cfg.Password, "password", "", i18n.T("password for userpass/ldap login; prompted (hidden) if empty — prefer the prompt over this flag on shared machines (env VAULT_PASSWORD)"))
	fs.StringVar(&cfg.UserpassMount, "userpass-mount", envOr("VAULT_USERPASS_MOUNT", "userpass"), i18n.T("auth mount path for the userpass method (env VAULT_USERPASS_MOUNT)"))
	fs.StringVar(&cfg.LDAPMount, "ldap-mount", envOr("VAULT_LDAP_MOUNT", "ldap"), i18n.T("auth mount path for the LDAP method (env VAULT_LDAP_MOUNT)"))
	// The language is applied before flags are parsed (see i18n.LangFromArgs
	// in main) so this help text is already translated; registering it here
	// only makes the flag accepted everywhere.
	fs.String("lang", "", i18n.T("interface language: en or es (env VAULT_TUI_LANG; default: from LANG)"))
}

// ApplySecretEnv fills the token and password from VAULT_TOKEN and
// VAULT_PASSWORD when the flags weren't given. They're applied after
// parsing rather than as flag defaults so -h never prints them.
func ApplySecretEnv(cfg *vault.Config) {
	if cfg.Token == "" {
		cfg.Token = os.Getenv("VAULT_TOKEN")
	}
	if cfg.Password == "" {
		cfg.Password = os.Getenv("VAULT_PASSWORD")
	}
}

// Connect builds a client from cfg and logs in (cached token first, then
// cfg.AuthMethod), reporting progress on w.
func Connect(ctx context.Context, cfg vault.Config, w io.Writer) (*api.Client, error) {
	client, err := vault.NewClient(cfg)
	if err != nil {
		return nil, err
	}
	fmt.Fprintln(w, i18n.T("Authenticating against %s", client.Address()))
	if err := vault.EnsureAuthenticated(ctx, client, cfg); err != nil {
		return nil, err
	}
	return client, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envIntOr(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}
