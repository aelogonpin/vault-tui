package vault

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/vault/api"
)

// Keys under which an AppRole's credentials are stored in KV, matching the
// "<client>/sistemas/approle" secret that External Secrets Operator expects.
const (
	AppRoleKVKeyRoleID   = "VAULT-ROLE-ID"
	AppRoleKVKeySecretID = "VAULT-ROLE-SECRET"
)

// AppRoleParams names everything involved in a client's AppRole setup.
// Empty fields fall back to defaults derived from Client (see Resolved).
type AppRoleParams struct {
	Client     string // client name, e.g. "vaultwarden"
	AuthPath   string // approle auth mount path; default: Client
	RoleName   string // default: "eso-" + Client
	PolicyName string // default: Client
	KVMount    string // client's KV v2 engine; default: Client
	TTL        string // token_ttl/token_max_ttl/secret_id_ttl; default: "2160h"
	MountTTL   string // auth mount default/max lease TTL; default: "2184h"
}

// Resolved returns a copy of p with every empty field filled in from its
// default and surrounding slashes/whitespace trimmed.
func (p AppRoleParams) Resolved() AppRoleParams {
	clean := func(s string) string { return strings.Trim(strings.TrimSpace(s), "/") }
	or := func(v, def string) string {
		if v = clean(v); v != "" {
			return v
		}
		return def
	}
	c := clean(p.Client)
	return AppRoleParams{
		Client:     c,
		AuthPath:   or(p.AuthPath, c),
		RoleName:   or(p.RoleName, "eso-"+c),
		PolicyName: or(p.PolicyName, c),
		KVMount:    or(p.KVMount, c),
		TTL:        or(p.TTL, "2160h"),
		MountTTL:   or(p.MountTTL, "2184h"),
	}
}

// DefaultAppRolePolicy renders the sample ESO policy for p (already
// resolved): login, read/write on the client's KV engine, self-service
// secret-id generation for its role, and the GitLab plugin token paths.
func DefaultAppRolePolicy(p AppRoleParams) string {
	r := strings.NewReplacer(
		"{auth}", p.AuthPath,
		"{role}", p.RoleName,
		"{kv}", p.KVMount,
		"{client}", p.Client,
	)
	return r.Replace(`# Login ACLs
path "auth/{auth}/login" {
  capabilities = ["create", "read", "update"]
}

# Read/write {client} secrets
path "{kv}/data/*" {
  capabilities = ["read", "create", "update", "delete", "patch"]
}

# Allow generating SecretIDs for role '{role}'
path "auth/{auth}/role/{role}/secret-id" {
  capabilities = ["read", "create", "update"]
}

path "auth/{auth}/role/{role}/secret-id-accessor/*" {
  capabilities = ["read", "list"]
}

path "auth/{auth}/secret-id-accessor/destroy" {
  capabilities = ["update"]
}

# GitLab plugin (ArgoCD repo tokens)
path "gitlab/roles/argocd-{client}" {
  capabilities = ["list", "create", "read", "update"]
}

path "gitlab/token/argocd-{client}" {
  capabilities = ["list", "create", "read", "update"]
}
`)
}

// EnableAppRoleAuth mounts the approle auth method at path (if nothing is
// mounted there yet) and tunes its default/max lease TTL to ttl. It returns
// created=false when an approle mount already existed. A non-approle mount
// at the same path is an error.
func EnableAppRoleAuth(ctx context.Context, client *api.Client, path, ttl string) (created bool, err error) {
	path = strings.Trim(path, "/")
	auths, err := client.Sys().ListAuthWithContext(ctx)
	if err != nil {
		return false, fmt.Errorf("listing auth methods: %w", err)
	}
	if existing, ok := auths[path+"/"]; ok {
		if existing.Type != "approle" {
			return false, fmt.Errorf("auth path %q is already used by a %q auth method", path, existing.Type)
		}
	} else {
		if err := client.Sys().EnableAuthWithOptionsWithContext(ctx, path, &api.EnableAuthOptions{Type: "approle"}); err != nil {
			return false, fmt.Errorf("enabling approle at %q: %w", path, err)
		}
		created = true
	}

	// Only the two TTLs: a full MountConfigInput would also reset other
	// tunables to their zero values.
	if _, err := client.Logical().WriteWithContext(ctx, "sys/mounts/auth/"+path+"/tune", map[string]interface{}{
		"default_lease_ttl": ttl,
		"max_lease_ttl":     ttl,
	}); err != nil {
		return created, fmt.Errorf("tuning auth/%s: %w", path, err)
	}
	return created, nil
}

// ReadPolicy returns the rules of an ACL policy, or "" if it doesn't exist.
func ReadPolicy(ctx context.Context, client *api.Client, name string) (string, error) {
	rules, err := client.Sys().GetPolicyWithContext(ctx, name)
	if err != nil {
		return "", fmt.Errorf("reading policy %q: %w", name, err)
	}
	return rules, nil
}

// WritePolicy creates or replaces an ACL policy.
func WritePolicy(ctx context.Context, client *api.Client, name, rules string) error {
	if err := client.Sys().PutPolicyWithContext(ctx, name, rules); err != nil {
		return fmt.Errorf("writing policy %q: %w", name, err)
	}
	return nil
}

// WriteAppRole creates or updates p.RoleName under p.AuthPath, bound to
// p.PolicyName, with p.TTL for tokens and secret-ids and unlimited
// secret-id uses (same as the manual setup guide).
func WriteAppRole(ctx context.Context, client *api.Client, p AppRoleParams) error {
	_, err := client.Logical().WriteWithContext(ctx, rolePath(p), map[string]interface{}{
		"policies":           p.PolicyName,
		"token_ttl":          p.TTL,
		"token_max_ttl":      p.TTL,
		"secret_id_ttl":      p.TTL,
		"secret_id_num_uses": 0,
	})
	if err != nil {
		return fmt.Errorf("writing role %s: %w", rolePath(p), err)
	}
	return nil
}

// ReadRoleID returns the (stable) role_id of the role.
func ReadRoleID(ctx context.Context, client *api.Client, p AppRoleParams) (string, error) {
	s, err := client.Logical().ReadWithContext(ctx, rolePath(p)+"/role-id")
	if err != nil {
		return "", fmt.Errorf("reading role-id: %w", err)
	}
	if s == nil || s.Data == nil {
		return "", fmt.Errorf("role %s not found", rolePath(p))
	}
	id, _ := s.Data["role_id"].(string)
	if id == "" {
		return "", fmt.Errorf("role %s returned no role_id", rolePath(p))
	}
	return id, nil
}

// SecretID is a freshly generated AppRole secret-id.
type SecretID struct {
	SecretID string
	Accessor string
	TTL      int // seconds; 0 = never expires
}

// GenerateSecretID issues a new secret-id for the role. Previously issued
// secret-ids stay valid until they expire or are destroyed.
func GenerateSecretID(ctx context.Context, client *api.Client, p AppRoleParams) (*SecretID, error) {
	s, err := client.Logical().WriteWithContext(ctx, rolePath(p)+"/secret-id", nil)
	if err != nil {
		return nil, fmt.Errorf("generating secret-id: %w", err)
	}
	if s == nil || s.Data == nil {
		return nil, fmt.Errorf("role %s returned no secret-id", rolePath(p))
	}
	out := &SecretID{}
	out.SecretID, _ = s.Data["secret_id"].(string)
	out.Accessor, _ = s.Data["secret_id_accessor"].(string)
	out.TTL = toInt(s.Data["secret_id_ttl"])
	if out.SecretID == "" {
		return nil, fmt.Errorf("role %s returned an empty secret-id", rolePath(p))
	}
	return out, nil
}

// LoginResult describes the token an AppRole login produced. The token
// itself is deliberately not kept: TestAppRoleLogin revokes it.
type LoginResult struct {
	Accessor      string
	Policies      []string
	LeaseDuration int // seconds
	Renewable     bool
	Revoked       bool
	RevokeErr     error
}

// TestAppRoleLogin logs in with roleID/secretID on a separate, token-less
// client (so the caller's own session is untouched), reports what the
// resulting token looks like, and then revokes that token so the check
// doesn't leave a long-lived credential behind.
func TestAppRoleLogin(ctx context.Context, client *api.Client, authPath, roleID, secretID string) (*LoginResult, error) {
	lc, err := client.Clone()
	if err != nil {
		return nil, fmt.Errorf("cloning client: %w", err)
	}
	lc.ClearToken()
	if ns := client.Namespace(); ns != "" {
		lc.SetNamespace(ns)
	}

	s, err := lc.Logical().WriteWithContext(ctx, "auth/"+strings.Trim(authPath, "/")+"/login", map[string]interface{}{
		"role_id":   roleID,
		"secret_id": secretID,
	})
	if err != nil {
		return nil, fmt.Errorf("login failed: %w", err)
	}
	if s == nil || s.Auth == nil || s.Auth.ClientToken == "" {
		return nil, fmt.Errorf("login returned no token")
	}

	res := &LoginResult{
		Accessor:      s.Auth.Accessor,
		Policies:      s.Auth.Policies,
		LeaseDuration: s.Auth.LeaseDuration,
		Renewable:     s.Auth.Renewable,
	}
	lc.SetToken(s.Auth.ClientToken)
	if err := lc.Auth().Token().RevokeSelfWithContext(ctx, ""); err != nil {
		res.RevokeErr = err
	} else {
		res.Revoked = true
	}
	return res, nil
}

// SaveAppRoleCredentials writes role_id/secret_id into the KV v2 secret at
// mount/path under AppRoleKVKeyRoleID/AppRoleKVKeySecretID, keeping any
// other keys already stored there. It writes a new version.
func SaveAppRoleCredentials(ctx context.Context, client *api.Client, mount, path, roleID, secretID string) error {
	data := map[string]interface{}{}
	existing, err := ReadSecret(ctx, client, mount, path, 0)
	if err != nil && !errors.Is(err, api.ErrSecretNotFound) {
		return err
	}
	if existing != nil {
		for k, v := range existing.Data {
			data[k] = v
		}
	}
	data[AppRoleKVKeyRoleID] = roleID
	data[AppRoleKVKeySecretID] = secretID
	_, err = WriteSecret(ctx, client, mount, path, data)
	return err
}

func rolePath(p AppRoleParams) string {
	return "auth/" + p.AuthPath + "/role/" + p.RoleName
}

func toInt(v interface{}) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case interface{ Int64() (int64, error) }: // json.Number
		i, _ := n.Int64()
		return int(i)
	}
	return 0
}

// ListAppRoleMounts returns the paths (without trailing slash) of every
// approle auth method, sorted.
func ListAppRoleMounts(ctx context.Context, client *api.Client) ([]string, error) {
	auths, err := client.Sys().ListAuthWithContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing auth methods: %w", err)
	}
	var out []string
	for path, a := range auths {
		if a.Type == "approle" {
			out = append(out, strings.TrimSuffix(path, "/"))
		}
	}
	sort.Strings(out)
	return out, nil
}
