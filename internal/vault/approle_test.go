package vault

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/vault/api"
)

func TestAppRoleParamsResolvedDefaults(t *testing.T) {
	p := AppRoleParams{Client: " /vaultwarden/ "}.Resolved()
	want := AppRoleParams{
		Client: "vaultwarden", AuthPath: "vaultwarden", RoleName: "eso-vaultwarden",
		PolicyName: "vaultwarden", KVMount: "vaultwarden", TTL: "2160h", MountTTL: "2184h",
	}
	if p != want {
		t.Fatalf("Resolved() = %+v, want %+v", p, want)
	}

	p = AppRoleParams{Client: "acme", AuthPath: "approle-acme/", RoleName: "custom", TTL: "720h"}.Resolved()
	if p.AuthPath != "approle-acme" || p.RoleName != "custom" || p.TTL != "720h" || p.PolicyName != "acme" {
		t.Fatalf("explicit values must win over defaults, got %+v", p)
	}
}

func TestDefaultAppRolePolicyUsesParams(t *testing.T) {
	hcl := DefaultAppRolePolicy(AppRoleParams{Client: "acme", AuthPath: "acme-auth", RoleName: "eso-acme", KVMount: "acme-kv"}.Resolved())
	for _, want := range []string{
		`path "auth/acme-auth/login"`,
		`path "acme-kv/data/*"`,
		`path "auth/acme-auth/role/eso-acme/secret-id"`,
		`path "auth/acme-auth/role/eso-acme/secret-id-accessor/*"`,
		`path "auth/acme-auth/secret-id-accessor/destroy"`,
		`path "gitlab/roles/argocd-acme"`,
		`path "gitlab/token/argocd-acme"`,
	} {
		if !strings.Contains(hcl, want) {
			t.Errorf("policy missing %s\n%s", want, hcl)
		}
	}
	if strings.Contains(hcl, "{") && strings.Contains(hcl, "{auth}") {
		t.Errorf("unreplaced placeholder in policy:\n%s", hcl)
	}
}

// TestAppRoleEndToEnd runs the whole flow against a real Vault. It only runs
// when VAULT_TUI_IT_ADDR and VAULT_TUI_IT_TOKEN point at a disposable
// server, e.g. `vault server -dev -dev-root-token-id=root`.
func TestAppRoleEndToEnd(t *testing.T) {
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
	ctx := context.Background()

	p := AppRoleParams{Client: "ittest"}.Resolved()
	if err := client.Sys().MountWithContext(ctx, p.KVMount, &api.MountInput{Type: "kv", Options: map[string]string{"version": "2"}}); err != nil && !strings.Contains(err.Error(), "path is already in use") {
		t.Fatal(err)
	}

	created, err := EnableAppRoleAuth(ctx, client, p.AuthPath, p.MountTTL)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := EnableAppRoleAuth(ctx, client, p.AuthPath, p.MountTTL); err != nil || (created && again) {
		t.Fatalf("second enable should be a no-op: created=%v err=%v", again, err)
	}
	if paths, err := ListAppRoleMounts(ctx, client); err != nil || !contains(paths, p.AuthPath) {
		t.Fatalf("ListAppRoleMounts = %v, %v; want it to include %q", paths, err, p.AuthPath)
	}
	if _, err := EnableAppRoleAuth(ctx, client, "token", "1h"); err == nil {
		t.Fatalf("enabling over a non-approle auth mount must fail")
	}

	if rules, err := ReadPolicy(ctx, client, "does-not-exist-xyz"); err != nil || rules != "" {
		t.Fatalf("missing policy: rules=%q err=%v", rules, err)
	}
	if err := WritePolicy(ctx, client, p.PolicyName, DefaultAppRolePolicy(p)); err != nil {
		t.Fatal(err)
	}
	if err := WriteAppRole(ctx, client, p); err != nil {
		t.Fatal(err)
	}

	roleID, err := ReadRoleID(ctx, client, p)
	if err != nil || roleID == "" {
		t.Fatalf("role-id: %q %v", roleID, err)
	}
	sid, err := GenerateSecretID(ctx, client, p)
	if err != nil {
		t.Fatal(err)
	}
	if sid.TTL != 2160*3600 {
		t.Errorf("secret_id_ttl = %d, want %d", sid.TTL, 2160*3600)
	}

	res, err := TestAppRoleLogin(ctx, client, p.AuthPath, roleID, sid.SecretID)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Revoked {
		t.Errorf("test token not revoked: %v", res.RevokeErr)
	}
	found := false
	for _, pol := range res.Policies {
		found = found || pol == p.PolicyName
	}
	if !found {
		t.Errorf("login policies = %v, want to include %q", res.Policies, p.PolicyName)
	}
	if _, err := client.Auth().Token().LookupAccessorWithContext(ctx, res.Accessor); err == nil {
		t.Errorf("test token accessor %s still valid after revoke", res.Accessor)
	}
	if client.Token() != token {
		t.Errorf("caller's token was changed by TestAppRoleLogin")
	}
	if _, err := TestAppRoleLogin(ctx, client, p.AuthPath, roleID, "wrong-secret"); err == nil {
		t.Errorf("login with a wrong secret-id must fail")
	}

	// Saving keeps unrelated keys.
	if _, err := WriteSecret(ctx, client, p.KVMount, "sistemas/approle", map[string]interface{}{"other": "keep"}); err != nil {
		t.Fatal(err)
	}
	if err := SaveAppRoleCredentials(ctx, client, p.KVMount, "sistemas/approle", roleID, sid.SecretID); err != nil {
		t.Fatal(err)
	}
	s, err := ReadSecret(ctx, client, p.KVMount, "sistemas/approle", 0)
	if err != nil {
		t.Fatal(err)
	}
	if s.Data[AppRoleKVKeyRoleID] != roleID || s.Data[AppRoleKVKeySecretID] != sid.SecretID || s.Data["other"] != "keep" {
		t.Errorf("saved data = %v", s.Data)
	}
	if err := SaveAppRoleCredentials(ctx, client, p.KVMount, "brand/new/path", roleID, sid.SecretID); err != nil {
		t.Errorf("saving to a new path: %v", err)
	}
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
