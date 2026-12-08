package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/vault/api"
	"vault-tui/internal/vault"
)

func TestParseInterspersed(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	j := fs.Bool("json", false, "")
	f := fs.String("field", "", "")
	pos, err := parseInterspersed(fs, []string{"a/b", "--json", "c=1", "--field", "x", "--", "--not-a-flag"})
	if err != nil {
		t.Fatal(err)
	}
	if !*j || *f != "x" {
		t.Fatalf("flags not parsed: json=%v field=%q", *j, *f)
	}
	if want := []string{"a/b", "c=1", "--not-a-flag"}; !reflect.DeepEqual(pos, want) {
		t.Fatalf("positionals = %q, want %q", pos, want)
	}
}

func TestParsePairs(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "pass.txt")
	if err := os.WriteFile(file, []byte("s3cr=t\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := parsePairs([]string{"user=app", "port=5432", "on=true", `pin="0042"`, "url=a=b", "pass=@" + file, "empty="})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{"user": "app", "port": float64(5432), "on": true, "pin": "0042", "url": "a=b", "pass": "s3cr=t", "empty": ""}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
	for _, bad := range []string{"novalue", "=x", "k=@" + filepath.Join(dir, "missing")} {
		if _, err := parsePairs([]string{bad}); err == nil {
			t.Errorf("parsePairs(%q) should fail", bad)
		}
	}
}

// noConnect fails the test if a command reaches the network: usage errors
// must be caught before connecting.
func noConnect(t *testing.T) func(context.Context, vault.Config, io.Writer) (*api.Client, error) {
	return func(context.Context, vault.Config, io.Writer) (*api.Client, error) {
		t.Fatal("should not connect")
		return nil, nil
	}
}

func TestUsageErrorsDontConnect(t *testing.T) {
	cases := []struct {
		group string
		args  []string
		code  int
		msg   string
	}{
		{"kv", nil, ExitUsage, "Commands:"},
		{"kv", []string{"nope"}, ExitUsage, "unknown command"},
		{"kv", []string{"get"}, ExitUsage, "Usage: vault-tui kv get"},
		{"kv", []string{"put", "a/b"}, ExitUsage, "Usage: vault-tui kv put"},
		{"kv", []string{"destroy", "a/b"}, ExitUsage, "--yes"},
		{"kv", []string{"get", "-h"}, ExitOK, "-field"},
		{"approle", nil, ExitUsage, "Commands:"},
		{"approle", []string{"setup"}, ExitUsage, "--client is required"},
		{"approle", []string{"setup", "--client", "a", "extra"}, ExitUsage, "unexpected argument"},
		{"approle", []string{"test", "--client", "a"}, ExitUsage, "--secret-id"},
		{"approle", []string{"--help"}, ExitOK, "Commands:"},
	}
	for _, c := range cases {
		var out, errb bytes.Buffer
		r := Runner{Stdout: &out, Stderr: &errb, Connect: noConnect(t)}
		var code int
		if c.group == "kv" {
			code = r.KV(c.args)
		} else {
			code = r.AppRole(c.args)
		}
		if code != c.code || !strings.Contains(errb.String(), c.msg) {
			t.Errorf("%s %q: code=%d stderr=%q; want code %d containing %q", c.group, c.args, code, errb.String(), c.code, c.msg)
		}
	}
}

func TestPolicyPrintNeedsNoWrite(t *testing.T) {
	var out, errb bytes.Buffer
	r := Runner{Stdout: &out, Stderr: &errb, Connect: func(context.Context, vault.Config, io.Writer) (*api.Client, error) {
		return nil, nil // --print must not use the client
	}}
	if code := r.AppRole([]string{"policy", "--client", "acme", "--print"}); code != ExitOK {
		t.Fatalf("code=%d stderr=%s", code, errb.String())
	}
	if !strings.Contains(out.String(), `path "auth/acme/role/eso-acme/secret-id"`) {
		t.Fatalf("template not printed:\n%s", out.String())
	}
}

// --- end to end ----------------------------------------------------------------

// TestCLIEndToEnd drives every kv and approle command against a disposable
// Vault (VAULT_TUI_IT_ADDR/VAULT_TUI_IT_TOKEN, e.g. a `vault server -dev`).
func TestCLIEndToEnd(t *testing.T) {
	addr, token := os.Getenv("VAULT_TUI_IT_ADDR"), os.Getenv("VAULT_TUI_IT_TOKEN")
	if addr == "" || token == "" {
		t.Skip("set VAULT_TUI_IT_ADDR and VAULT_TUI_IT_TOKEN to run against a dev Vault")
	}
	cfg := api.DefaultConfig()
	cfg.Address = addr
	client, err := api.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	client.SetToken(token)
	// Start from a clean slate so the test can be re-run on the same server.
	_ = client.Sys().DisableAuth("clia")
	_ = client.Sys().DeletePolicy("clia")
	for _, m := range []string{"clia", "clib"} {
		_ = client.Sys().Unmount(m)
		if err := client.Sys().Mount(m, &api.MountInput{Type: "kv", Options: map[string]string{"version": "2"}}); err != nil {
			t.Fatal(err)
		}
	}

	run := func(group string, args ...string) (string, string, int) {
		t.Helper()
		var out, errb bytes.Buffer
		r := Runner{Stdout: &out, Stderr: &errb, Connect: func(context.Context, vault.Config, io.Writer) (*api.Client, error) {
			return client, nil
		}}
		var code int
		if group == "kv" {
			code = r.KV(args)
		} else {
			code = r.AppRole(args)
		}
		return out.String(), errb.String(), code
	}
	ok := func(group string, args ...string) string {
		t.Helper()
		out, errs, code := run(group, args...)
		if code != ExitOK {
			t.Fatalf("%s %q: exit %d\n%s", group, args, code, errs)
		}
		return out
	}
	fails := func(want string, group string, args ...string) {
		t.Helper()
		_, errs, code := run(group, args...)
		if code == ExitOK || !strings.Contains(errs, want) {
			t.Fatalf("%s %q: want failure containing %q, got exit %d: %s", group, args, want, code, errs)
		}
	}

	// --- kv
	if out := ok("kv", "mounts"); !strings.Contains(out, "clia/") {
		t.Fatalf("mounts: %s", out)
	}
	ok("kv", "put", "clia/app/db", "user=app", "port=5432", `pin="007"`)
	if out := ok("kv", "get", "clia/app/db", "--field", "pin"); out != "007\n" {
		t.Fatalf("get --field pin = %q", out)
	}
	var got struct {
		Version int                    `json:"version"`
		Data    map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal([]byte(ok("kv", "get", "--json", "clia/app/db")), &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != 1 || got.Data["port"] != float64(5432) {
		t.Fatalf("get --json = %+v", got)
	}
	ok("kv", "put", "clia/app/db", "pass=x", "--merge")
	if out := ok("kv", "get", "clia/app/db"); !strings.Contains(out, "user") || !strings.Contains(out, "pass") {
		t.Fatalf("--merge lost keys: %s", out)
	}
	if out := ok("kv", "versions", "clia/app/db"); !strings.HasPrefix(out, "v2") {
		t.Fatalf("versions newest first: %s", out)
	}
	if out := ok("kv", "ls", "clia"); out != "app/\n" {
		t.Fatalf("ls clia = %q", out)
	}
	fails("is a secret, not a folder", "kv", "ls", "clia/app/db")
	ok("kv", "mkdir", "clia/empty")
	if out := ok("kv", "ls", "clia/empty/"); out != vault.KeepFileName+"\n" {
		t.Fatalf("mkdir: %q", out)
	}

	ok("kv", "rename", "clia/app/db", "database")
	fails("not found", "kv", "get", "clia/app/db")
	ok("kv", "put", "clia/app/other", "a=1")
	fails("already has", "kv", "rename", "clia/app/database", "other")
	fails("give only the new last segment", "kv", "rename", "clia/app/database", "x/y")
	fails("trailing /", "kv", "cp", "clia/app", "clib")

	ok("kv", "cp", "clia/app/", "clib")
	if out := ok("kv", "ls", "clib/app/"); out != "database\nother\n" {
		t.Fatalf("cp folder across mounts: %q", out)
	}
	fails("already has", "kv", "cp", "clia/app/", "clib")
	ok("kv", "cp", "clia/app/", "clib", "--force")
	fails("into itself", "kv", "mv", "clia/app/", "clia/app/sub")
	ok("kv", "mv", "clia/app/", "clib/moved")
	fails("folder not found", "kv", "ls", "clia/app/")
	fails("not found", "kv", "get", "clia/app/database")
	if out := ok("kv", "ls", "clib/moved/app/"); out != "database\nother\n" {
		t.Fatalf("mv folder: %q", out)
	}
	ok("kv", "rename", "clib/moved/", "renamed")
	if out := ok("kv", "ls", "clib/renamed/app/"); out != "database\nother\n" {
		t.Fatalf("rename folder: %q", out)
	}

	ok("kv", "delete", "clib/app/other")
	fails("version 2 is deleted", "kv", "get", "clib/app/other")
	if out := ok("kv", "get", "clib/app/other", "--version", "1", "--field", "a"); out != "1\n" {
		t.Fatalf("get --version 1 after delete = %q", out)
	}
	ok("kv", "destroy", "clib/app/other", "--yes") // soft-deleted secrets can still be destroyed
	fails("not found", "kv", "versions", "clib/app/other")
	fails("isn't supported", "kv", "delete", "clib/app/")
	fails("not under any KV engine", "kv", "get", "nope/x")

	// --- approle
	var setup result
	if err := json.Unmarshal([]byte(ok("approle", "setup", "--client", "clia", "--save-to", "clia/sistemas/approle", "--json")), &setup); err != nil {
		t.Fatal(err)
	}
	if setup.RoleID == "" || setup.SecretID == "" || setup.Login == nil || !setup.Login.Revoked || setup.SavedTo != "clia/sistemas/approle" {
		t.Fatalf("setup result: %+v", setup)
	}
	if out := ok("kv", "get", "clia/sistemas/approle", "--field", vault.AppRoleKVKeySecretID); out != setup.SecretID+"\n" {
		t.Fatalf("saved secret-id = %q", out)
	}

	// Re-running setup keeps a customised policy unless asked to overwrite.
	if err := client.Sys().PutPolicy("clia", `path "clia/data/*" { capabilities = ["read"] }`); err != nil {
		t.Fatal(err)
	}
	_, errs, _ := run("approle", "setup", "--client", "clia", "--no-test")
	if !strings.Contains(errs, "already exists, kept") {
		t.Fatalf("existing policy should be kept: %s", errs)
	}
	if p, _ := client.Sys().GetPolicy("clia"); !strings.Contains(p, `["read"]`) {
		t.Fatalf("policy was overwritten without --overwrite-policy")
	}
	ok("approle", "policy", "--client", "clia", "--overwrite-policy")
	if p, _ := client.Sys().GetPolicy("clia"); !strings.Contains(p, "secret-id") {
		t.Fatalf("--overwrite-policy didn't replace the policy")
	}

	out := ok("approle", "secret-id", "--client", "clia", "--test")
	if !strings.Contains(out, "secret_id:") || !strings.Contains(out, "login:") {
		t.Fatalf("secret-id --test output:\n%s", out)
	}
	if id := ok("approle", "role-id", "--client", "clia"); !strings.Contains(id, setup.RoleID) {
		t.Fatalf("role-id = %q", id)
	}
	t.Setenv("VAULT_SECRET_ID", setup.SecretID)
	if out := ok("approle", "test", "--client", "clia"); !strings.Contains(out, "login:") || strings.Contains(out, setup.SecretID) {
		t.Fatalf("test should log in and not echo the secret-id:\n%s", out)
	}
	t.Setenv("VAULT_SECRET_ID", "wrong")
	fails("test login", "approle", "test", "--client", "clia")
	if out := ok("approle", "clients"); !strings.Contains(out, "clia") || !strings.Contains(out, "kv,approle") {
		t.Fatalf("clients:\n%s", out)
	}
	if client.Token() != token {
		t.Fatal("caller token changed")
	}
}
