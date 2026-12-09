package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/vault/api"
	"vault-tui/internal/i18n"
	"vault-tui/internal/vault"
)

// Exit codes.
const (
	ExitOK    = 0
	ExitError = 1
	ExitUsage = 2
)

// Runner runs the approle subcommands. Results go to Stdout (so they can be
// piped or parsed with --json); progress and errors go to Stderr.
type Runner struct {
	Stdout, Stderr io.Writer
	// Connect builds an authenticated client; defaults to cli.Connect.
	Connect func(ctx context.Context, cfg vault.Config, w io.Writer) (*api.Client, error)
}

var appRoleUsage = i18n.N(`Usage: vault-tui approle <command> [flags]

Non-interactive AppRole setup for External Secrets Operator — the same
steps as the TUI's AppRole manager, for scripts and one-shot use.

Commands:
  setup      do everything: enable auth, policy, role, role-id, new secret-id,
             test login (and optionally save the credentials to KV)
  enable     enable the approle auth method (if missing) and tune its lease TTL
  policy     write the client policy (default ESO template or --file)
  role       create or update the role
  role-id    print the role-id
  secret-id  generate a new secret-id (optionally --test and --save-to)
  test       log in with --role-id/--secret-id, show the token, revoke it
  clients    list KV v2 engines and approle auth methods (candidate clients)

Run 'vault-tui approle <command> -h' for the flags of a command.

Examples:
  vault-tui approle setup --client acme --save-to acme/approle
  vault-tui approle secret-id --client acme --test --save-to acme/approle
  vault-tui approle policy --client acme --print > acme.hcl
  vault-tui approle setup --client acme --json --auth-method token --token "$VAULT_TOKEN"
`)

// AppRole runs `vault-tui approle <args...>` and returns the exit code.
func (r Runner) AppRole(args []string) int {
	if r.Connect == nil {
		r.Connect = Connect
	}
	args = i18n.StripLeadingLang(args)
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(r.Stderr, i18n.T(appRoleUsage))
		if len(args) == 0 {
			return ExitUsage
		}
		return ExitOK
	}

	sub, rest := args[0], args[1:]
	cmd, ok := appRoleCommands[sub]
	if !ok {
		fmt.Fprint(r.Stderr, i18n.T("vault-tui approle: unknown command %q", sub)+"\n\n"+i18n.T(appRoleUsage))
		return ExitUsage
	}

	fs := flag.NewFlagSet("vault-tui approle "+sub, flag.ContinueOnError)
	fs.SetOutput(r.Stderr)
	var cfg vault.Config
	RegisterConnFlags(fs, &cfg)
	o := &opts{}
	o.register(fs, cmd.flags)
	fs.Usage = func() {
		fmt.Fprint(r.Stderr, i18n.T("Usage: vault-tui approle %s [flags]", sub)+"\n\n"+i18n.T(cmd.help)+"\n\n"+i18n.T("Flags:")+"\n")
		PrintFlags(fs, r.Stderr)
	}
	pos, err := parseInterspersed(fs, rest)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	ApplySecretEnv(&cfg)
	if o.secretID == "" {
		o.secretID = os.Getenv("VAULT_SECRET_ID")
	}
	if len(pos) > 0 {
		fmt.Fprintln(r.Stderr, i18n.T("vault-tui approle %s: unexpected argument %q (flags go as --name value)", sub, pos[0]))
		return ExitUsage
	}
	if cmd.needsClient && strings.Trim(strings.TrimSpace(o.p.Client), "/") == "" {
		fmt.Fprintln(r.Stderr, i18n.T("vault-tui approle %s: --client is required (see 'vault-tui approle clients')", sub))
		return ExitUsage
	}
	if err := cmd.validate(o); err != nil {
		fmt.Fprintf(r.Stderr, "vault-tui approle %s: %v\n", sub, err)
		return ExitUsage
	}
	o.p = o.p.Resolved()

	ctx := context.Background()
	client, err := r.Connect(ctx, cfg, r.Stderr)
	if err != nil {
		fmt.Fprintln(r.Stderr, "vault-tui:", err)
		return ExitError
	}

	res := &result{}
	if cmd.needsClient {
		res.Client, res.AuthPath, res.Role, res.Policy = o.p.Client, o.p.AuthPath, o.p.RoleName, o.p.PolicyName
	}
	if err := cmd.run(ctx, r, client, o, res); err != nil {
		fmt.Fprintln(r.Stderr, "vault-tui:", err)
		r.print(o, res) // whatever was produced before the failure (e.g. a new secret-id) is still worth showing
		return ExitError
	}
	r.print(o, res)
	return ExitOK
}

// --- flags -------------------------------------------------------------------

type flagSet uint

const (
	fPolicyFile flagSet = 1 << iota
	fOverwritePolicy
	fPrint
	fSkipEnable
	fNoTest
	fTest
	fSaveTo
	fCreds
)

type opts struct {
	p               vault.AppRoleParams
	jsonOut         bool
	policyFile      string
	overwritePolicy bool
	print           bool
	skipEnable      bool
	noTest          bool
	test            bool
	saveTo          string
	roleID          string
	secretID        string
}

func (o *opts) register(fs *flag.FlagSet, which flagSet) {
	fs.StringVar(&o.p.Client, "client", "", i18n.T("client name; the other names default from it"))
	fs.StringVar(&o.p.AuthPath, "auth-path", "", i18n.T("approle auth mount path (default <client>)"))
	fs.StringVar(&o.p.RoleName, "role", "", i18n.T("role name (default eso-<client>)"))
	fs.StringVar(&o.p.PolicyName, "policy", "", i18n.T("policy name (default <client>)"))
	fs.StringVar(&o.p.KVMount, "kv-mount", "", i18n.T("client's KV v2 engine, used in the policy template (default <client>)"))
	fs.StringVar(&o.p.TTL, "ttl", "", i18n.T("token_ttl, token_max_ttl and secret_id_ttl of the role (default 2160h)"))
	fs.StringVar(&o.p.MountTTL, "mount-ttl", "", i18n.T("default/max lease TTL of the auth mount (default 2184h)"))
	fs.BoolVar(&o.jsonOut, "json", false, i18n.T("print the result as JSON"))

	if which&fPolicyFile != 0 {
		fs.StringVar(&o.policyFile, "policy-file", "", i18n.T("HCL file to use as the policy instead of the default ESO template"))
	}
	if which&fOverwritePolicy != 0 {
		fs.BoolVar(&o.overwritePolicy, "overwrite-policy", false, i18n.T("replace the policy if it already exists (otherwise an existing policy is kept)"))
	}
	if which&fPrint != 0 {
		fs.BoolVar(&o.print, "print", false, i18n.T("only print the policy that would be written; don't touch Vault"))
	}
	if which&fSkipEnable != 0 {
		fs.BoolVar(&o.skipEnable, "skip-enable", false, i18n.T("don't enable/tune the auth method (it already exists and you lack sys/auth permissions)"))
	}
	if which&fNoTest != 0 {
		fs.BoolVar(&o.noTest, "no-test", false, i18n.T("skip the test login"))
	}
	if which&fTest != 0 {
		fs.BoolVar(&o.test, "test", false, i18n.T("test-login with the new secret-id (the test token is revoked)"))
	}
	if which&fSaveTo != 0 {
		fs.StringVar(&o.saveTo, "save-to", "", i18n.T("save role-id/secret-id to this KV v2 secret, <mount>/<path> (e.g. acme/approle); nothing is saved without it"))
	}
	if which&fCreds != 0 {
		fs.StringVar(&o.roleID, "role-id", "", i18n.T("role-id to test (default: read from the role)"))
		fs.StringVar(&o.secretID, "secret-id", "", i18n.T("secret-id to test (env VAULT_SECRET_ID — preferred, flags show up in ps)"))
	}
}

// --- commands ----------------------------------------------------------------

type command struct {
	help        string
	flags       flagSet
	needsClient bool
	validate    func(*opts) error
	run         func(context.Context, Runner, *api.Client, *opts, *result) error
}

func noValidate(*opts) error { return nil }

var appRoleCommands map[string]command

func init() {
	appRoleCommands = map[string]command{
		"setup": {
			help:        i18n.N("Enable the auth method, write the policy (kept if it already exists unless --overwrite-policy),\ncreate/update the role, read the role-id, generate a new secret-id and test the login.\nThe credentials are only saved to KV with --save-to."),
			flags:       fPolicyFile | fOverwritePolicy | fSkipEnable | fNoTest | fSaveTo,
			needsClient: true,
			validate:    noValidate,
			run:         runSetup,
		},
		"enable": {
			help:        i18n.N("Enable the approle auth method at --auth-path if it isn't there yet, and tune its lease TTL."),
			needsClient: true, validate: noValidate,
			run: func(ctx context.Context, r Runner, c *api.Client, o *opts, _ *result) error {
				return r.enable(ctx, c, o)
			},
		},
		"policy": {
			help:        i18n.N("Write the client policy: the default ESO template, or --policy-file.\nAn existing policy is only replaced with --overwrite-policy. --print shows it without writing."),
			flags:       fPolicyFile | fOverwritePolicy | fPrint,
			needsClient: true, validate: noValidate,
			run: func(ctx context.Context, r Runner, c *api.Client, o *opts, _ *result) error {
				return r.policy(ctx, c, o)
			},
		},
		"role": {
			help:        i18n.N("Create or update the role, bound to the policy, with unlimited secret-id uses."),
			needsClient: true, validate: noValidate,
			run: func(ctx context.Context, r Runner, c *api.Client, o *opts, _ *result) error {
				if err := vault.WriteAppRole(ctx, c, o.p); err != nil {
					return err
				}
				r.step(i18n.T("role auth/%s/role/%s saved (policies=%s, ttl=%s)", o.p.AuthPath, o.p.RoleName, o.p.PolicyName, o.p.TTL))
				return nil
			},
		},
		"role-id": {
			help:        i18n.N("Print the role-id of the role."),
			needsClient: true, validate: noValidate,
			run: func(ctx context.Context, r Runner, c *api.Client, o *opts, res *result) error {
				id, err := vault.ReadRoleID(ctx, c, o.p)
				res.RoleID = id
				return err
			},
		},
		"secret-id": {
			help:        i18n.N("Generate a new secret-id (previous ones stay valid until they expire).\nAlso prints the role-id. Use --test to check it and --save-to to store both in KV."),
			flags:       fTest | fSaveTo,
			needsClient: true, validate: noValidate,
			run: func(ctx context.Context, r Runner, c *api.Client, o *opts, res *result) error {
				if err := r.newSecretID(ctx, c, o, res); err != nil {
					return err
				}
				if o.test {
					if err := r.testLogin(ctx, c, o, res); err != nil {
						return err
					}
				}
				return r.save(ctx, c, o, res)
			},
		},
		"test": {
			help:        i18n.N("Log in with an existing role-id/secret-id, show the token's policies and TTL, then revoke the test token."),
			flags:       fCreds,
			needsClient: true,
			validate: func(o *opts) error {
				if o.secretID == "" {
					return errors.New(i18n.T("--secret-id (or VAULT_SECRET_ID) is required"))
				}
				return nil
			},
			run: func(ctx context.Context, r Runner, c *api.Client, o *opts, res *result) error {
				res.RoleID = o.roleID
				if res.RoleID == "" {
					id, err := vault.ReadRoleID(ctx, c, o.p)
					if err != nil {
						return err
					}
					res.RoleID = id
				}
				res.SecretID = "" // never echo back a secret the caller already has
				return r.testLoginWith(ctx, c, o, res, res.RoleID, o.secretID)
			},
		},
		"clients": {
			help:     i18n.N("List KV v2 engines and approle auth methods, merged by name."),
			validate: noValidate,
			run:      runClients,
		},
	}
}

func runSetup(ctx context.Context, r Runner, c *api.Client, o *opts, res *result) error {
	if !o.skipEnable {
		if err := r.enable(ctx, c, o); err != nil {
			return err
		}
	}
	if err := r.policy(ctx, c, o); err != nil {
		return err
	}
	if err := vault.WriteAppRole(ctx, c, o.p); err != nil {
		return err
	}
	r.step(i18n.T("role auth/%s/role/%s saved (policies=%s, ttl=%s)", o.p.AuthPath, o.p.RoleName, o.p.PolicyName, o.p.TTL))
	if err := r.newSecretID(ctx, c, o, res); err != nil {
		return err
	}
	if !o.noTest {
		if err := r.testLogin(ctx, c, o, res); err != nil {
			return err
		}
	}
	return r.save(ctx, c, o, res)
}

func runClients(ctx context.Context, r Runner, c *api.Client, o *opts, res *result) error {
	mounts, err := vault.ListKVMounts(ctx, c)
	if err != nil {
		return err
	}
	approles, aerr := vault.ListAppRoleMounts(ctx, c)
	if aerr != nil {
		r.warn(i18n.T("couldn't list auth methods, approle column unavailable: %v", aerr))
	}
	kv := map[string]bool{}
	ar := map[string]bool{}
	var names []string
	add := func(n string) {
		if !kv[n] && !ar[n] {
			names = append(names, n)
		}
	}
	for _, m := range mounts {
		if m.Version == "2" {
			n := strings.Trim(m.Path, "/")
			add(n)
			kv[n] = true
		}
	}
	for _, a := range approles {
		add(a)
		ar[a] = true
	}
	sort.Strings(names)
	for _, n := range names {
		res.Clients = append(res.Clients, clientInfo{Name: n, KV: kv[n], AppRole: ar[n]})
	}
	return nil
}

// --- steps -------------------------------------------------------------------

// step reports a completed step (already translated) on stderr.
func (r Runner) step(msg string) {
	fmt.Fprintln(r.Stderr, "✓ "+msg)
}

// warn reports a non-fatal problem (already translated) on stderr.
func (r Runner) warn(msg string) {
	fmt.Fprintln(r.Stderr, "! "+msg)
}

func (r Runner) enable(ctx context.Context, c *api.Client, o *opts) error {
	created, err := vault.EnableAppRoleAuth(ctx, c, o.p.AuthPath, o.p.MountTTL)
	if err != nil {
		return err
	}
	if created {
		r.step(i18n.T("approle enabled at auth/%s (lease TTL %s)", o.p.AuthPath, o.p.MountTTL))
	} else {
		r.step(i18n.T("approle already enabled at auth/%s (lease TTL set to %s)", o.p.AuthPath, o.p.MountTTL))
	}
	return nil
}

func (r Runner) policy(ctx context.Context, c *api.Client, o *opts) error {
	rules := vault.DefaultAppRolePolicy(o.p)
	if o.policyFile != "" {
		b, err := os.ReadFile(o.policyFile)
		if err != nil {
			return fmt.Errorf(i18n.T("reading --policy-file: %w"), err)
		}
		rules = string(b)
		if strings.TrimSpace(rules) == "" {
			return fmt.Errorf(i18n.T("--policy-file %s is empty"), o.policyFile)
		}
	}
	if o.print {
		fmt.Fprint(r.Stdout, rules)
		return nil
	}
	existing, err := vault.ReadPolicy(ctx, c, o.p.PolicyName)
	if err != nil {
		return err
	}
	if existing != "" && !o.overwritePolicy {
		r.step(i18n.T("policy %s already exists, kept as is (--overwrite-policy to replace it)", o.p.PolicyName))
		return nil
	}
	if err := vault.WritePolicy(ctx, c, o.p.PolicyName, rules); err != nil {
		return err
	}
	src := i18n.T("default ESO template")
	if o.policyFile != "" {
		src = o.policyFile
	}
	if existing != "" {
		r.step(i18n.T("policy %s replaced from %s", o.p.PolicyName, src))
	} else {
		r.step(i18n.T("policy %s created from %s", o.p.PolicyName, src))
	}
	return nil
}

func (r Runner) newSecretID(ctx context.Context, c *api.Client, o *opts, res *result) error {
	id, err := vault.ReadRoleID(ctx, c, o.p)
	if err != nil {
		return err
	}
	res.RoleID = id
	sid, err := vault.GenerateSecretID(ctx, c, o.p)
	if err != nil {
		return err
	}
	res.SecretID, res.SecretIDAccessor, res.SecretIDTTL = sid.SecretID, sid.Accessor, sid.TTL
	r.step(i18n.T("new secret-id generated (ttl %s)", fmtTTL(sid.TTL)))
	return nil
}

func (r Runner) testLogin(ctx context.Context, c *api.Client, o *opts, res *result) error {
	return r.testLoginWith(ctx, c, o, res, res.RoleID, res.SecretID)
}

func (r Runner) testLoginWith(ctx context.Context, c *api.Client, o *opts, res *result, roleID, secretID string) error {
	l, err := vault.TestAppRoleLogin(ctx, c, o.p.AuthPath, roleID, secretID)
	if err != nil {
		return fmt.Errorf(i18n.T("test login: %w"), err)
	}
	res.Login = &loginInfo{OK: true, Policies: l.Policies, TTL: l.LeaseDuration, Accessor: l.Accessor, Revoked: l.Revoked}
	if l.Revoked {
		r.step(i18n.T("test login OK (policies %s, ttl %s); test token revoked", strings.Join(l.Policies, ", "), fmtTTL(l.LeaseDuration)))
	} else {
		r.warn(i18n.T("test login OK, but the test token (accessor %s) could not be revoked: %v", l.Accessor, l.RevokeErr))
	}
	return nil
}

func (r Runner) save(ctx context.Context, c *api.Client, o *opts, res *result) error {
	if o.saveTo == "" {
		return nil
	}
	mounts, err := vault.ListKVMounts(ctx, c)
	if err != nil {
		return err
	}
	mount, path, ok := vault.SplitKVPath(mounts, o.saveTo)
	if !ok {
		return fmt.Errorf(i18n.T("--save-to %q: expected <kv-v2-mount>/<path> on an existing KV v2 engine"), o.saveTo)
	}
	if err := vault.SaveAppRoleCredentials(ctx, c, mount, path, res.RoleID, res.SecretID); err != nil {
		return err
	}
	res.SavedTo = mount + "/" + path
	r.step(i18n.T("credentials saved to %s (%s, %s)", res.SavedTo, vault.AppRoleKVKeyRoleID, vault.AppRoleKVKeySecretID))
	return nil
}

// --- output ------------------------------------------------------------------

type loginInfo struct {
	OK       bool     `json:"ok"`
	Policies []string `json:"policies"`
	TTL      int      `json:"ttl_seconds"`
	Accessor string   `json:"token_accessor"`
	Revoked  bool     `json:"test_token_revoked"`
}

type clientInfo struct {
	Name    string `json:"name"`
	KV      bool   `json:"kv"`
	AppRole bool   `json:"approle"`
}

type result struct {
	Client           string       `json:"client,omitempty"`
	AuthPath         string       `json:"auth_path,omitempty"`
	Role             string       `json:"role,omitempty"`
	Policy           string       `json:"policy,omitempty"`
	RoleID           string       `json:"role_id,omitempty"`
	SecretID         string       `json:"secret_id,omitempty"`
	SecretIDAccessor string       `json:"secret_id_accessor,omitempty"`
	SecretIDTTL      int          `json:"secret_id_ttl_seconds,omitempty"`
	Login            *loginInfo   `json:"login,omitempty"`
	SavedTo          string       `json:"saved_to,omitempty"`
	Clients          []clientInfo `json:"clients,omitempty"`
}

func (r Runner) print(o *opts, res *result) {
	if o.print {
		return // policy --print already wrote the HCL
	}
	if o.jsonOut {
		enc := json.NewEncoder(r.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
		return
	}
	if res.Clients != nil {
		for _, c := range res.Clients {
			var tags []string
			if c.KV {
				tags = append(tags, "kv")
			}
			if c.AppRole {
				tags = append(tags, "approle")
			}
			fmt.Fprintf(r.Stdout, "%-30s %s\n", c.Name, strings.Join(tags, ","))
		}
		return
	}
	line := func(k, v string) {
		if v != "" {
			fmt.Fprintf(r.Stdout, "%-19s %s\n", k+":", v)
		}
	}
	line("role_id", res.RoleID)
	line("secret_id", res.SecretID)
	line("secret_id_accessor", res.SecretIDAccessor)
	if res.SecretID != "" {
		line("secret_id_ttl", fmtTTL(res.SecretIDTTL))
	}
	if l := res.Login; l != nil {
		status := "OK"
		if !l.Revoked {
			status += " " + i18n.T("(test token NOT revoked)")
		}
		line("login", status)
		line("login_policies", strings.Join(l.Policies, ", "))
		line("login_ttl", fmtTTL(l.TTL))
	}
	line("saved_to", res.SavedTo)
}

func fmtTTL(seconds int) string {
	if seconds <= 0 {
		return i18n.T("no expiry")
	}
	d := time.Duration(seconds) * time.Second
	if d%(24*time.Hour) == 0 {
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	}
	return d.String()
}
