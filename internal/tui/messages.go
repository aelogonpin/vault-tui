package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/hashicorp/vault/api"
	vaultpkg "vault-tui/internal/vault"
)

const opTimeout = 30 * time.Second

func withTimeout() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), opTimeout)
}

type mountsLoadedMsg struct {
	mounts []vaultpkg.Mount
	err    error
}

type entriesLoadedMsg struct {
	entries []vaultpkg.Entry
	err     error
}

type secretLoadedMsg struct {
	secret   *api.KVSecret
	versions []api.KVVersionMetadata
	err      error
}

type secretWrittenMsg struct {
	path string
	err  error
}

type secretDeletedMsg struct {
	path string
	err  error
}

type renamedMsg struct {
	kind string // "secret" or "folder"
	err  error
}

type folderCreatedMsg struct {
	path string
	err  error
}

// pendingOp is an armed copy/move waiting for a destination to be picked
// by browsing (possibly into a different mount entirely).
type pendingOp struct {
	kind     string // "copy" or "move"
	srcMount string
	srcPath  string
	isFolder bool // srcPath is a folder (recursive) rather than a single secret
}

type pasteCheckMsg struct {
	op       pendingOp
	dstMount string
	dstPath  string
	exists   bool
	err      error
}

type pasteDoneMsg struct {
	op       pendingOp
	dstMount string
	dstPath  string
	err      error
}

func loadMountsCmd(client *api.Client) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		mounts, err := vaultpkg.ListKVMounts(ctx, client)
		return mountsLoadedMsg{mounts: mounts, err: err}
	}
}

func loadEntriesCmd(client *api.Client, mount, path string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		entries, err := vaultpkg.ListPath(ctx, client, mount, path)
		return entriesLoadedMsg{entries: entries, err: err}
	}
}

func loadSecretCmd(client *api.Client, mount, path string, version int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		secret, err := vaultpkg.ReadSecret(ctx, client, mount, path, version)
		if err != nil {
			return secretLoadedMsg{err: err}
		}
		versions, err := vaultpkg.ListVersions(ctx, client, mount, path)
		return secretLoadedMsg{secret: secret, versions: versions, err: err}
	}
}

func writeSecretCmd(client *api.Client, mount, path string, data map[string]interface{}) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		_, err := vaultpkg.WriteSecret(ctx, client, mount, path, data)
		return secretWrittenMsg{path: path, err: err}
	}
}

func deleteSecretCmd(client *api.Client, mount, path string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := vaultpkg.DeleteLatestVersion(ctx, client, mount, path)
		return secretDeletedMsg{path: path, err: err}
	}
}

func destroySecretCmd(client *api.Client, mount, path string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := vaultpkg.DeleteMetadata(ctx, client, mount, path)
		return secretDeletedMsg{path: path, err: err}
	}
}

func renameSecretCmd(client *api.Client, mount, oldPath, newPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := vaultpkg.RenameSecret(ctx, client, mount, oldPath, newPath)
		return renamedMsg{kind: "secret", err: err}
	}
}

func createFolderCmd(client *api.Client, mount, path string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := vaultpkg.CreateFolder(ctx, client, mount, path)
		return folderCreatedMsg{path: path, err: err}
	}
}

func pasteCheckCmd(client *api.Client, op pendingOp, dstMount, dstPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		var exists bool
		var err error
		if op.isFolder {
			exists, err = vaultpkg.FolderHasContent(ctx, client, dstMount, dstPath)
		} else {
			exists, err = vaultpkg.SecretExists(ctx, client, dstMount, dstPath)
		}
		return pasteCheckMsg{op: op, dstMount: dstMount, dstPath: dstPath, exists: exists, err: err}
	}
}

func pasteCmd(client *api.Client, op pendingOp, dstMount, dstPath string) tea.Cmd {
	return func() tea.Msg {
		timeout := opTimeout
		if op.isFolder {
			timeout = 2 * time.Minute // may touch many secrets, same budget as renameFolderCmd
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		var err error
		switch {
		case op.isFolder && op.kind == "move":
			err = vaultpkg.MoveFolder(ctx, client, op.srcMount, op.srcPath, dstMount, dstPath)
		case op.isFolder:
			err = vaultpkg.CopyFolder(ctx, client, op.srcMount, op.srcPath, dstMount, dstPath)
		case op.kind == "move":
			err = vaultpkg.MoveSecret(ctx, client, op.srcMount, op.srcPath, dstMount, dstPath)
		default:
			err = vaultpkg.CopySecret(ctx, client, op.srcMount, op.srcPath, dstMount, dstPath)
		}
		return pasteDoneMsg{op: op, dstMount: dstMount, dstPath: dstPath, err: err}
	}
}

func renameFolderCmd(client *api.Client, mount, oldPrefix, newPrefix string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		err := vaultpkg.RenameFolder(ctx, client, mount, oldPrefix, newPrefix)
		return renamedMsg{kind: "folder", err: err}
	}
}

// --- AppRole manager -------------------------------------------------------

type appRoleEnabledMsg struct {
	p       vaultpkg.AppRoleParams
	created bool
	err     error
}

type policyLoadedMsg struct {
	name  string
	rules string // "" = policy doesn't exist yet
	err   error
}

type policySavedMsg struct {
	name string
	err  error
}

type roleWrittenMsg struct {
	p   vaultpkg.AppRoleParams
	err error
}

type roleIDMsg struct {
	p      vaultpkg.AppRoleParams
	roleID string
	err    error
}

type secretIDMsg struct {
	p        vaultpkg.AppRoleParams
	secretID *vaultpkg.SecretID
	roleID   string // read alongside, so the pair is ready to test/save
	err      error
}

type loginTestMsg struct {
	p      vaultpkg.AppRoleParams
	res    *vaultpkg.LoginResult
	roleID string
	err    error
}

type appRoleSavedMsg struct {
	mount, path string
	err         error
}

func enableAppRoleCmd(client *api.Client, p vaultpkg.AppRoleParams) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		created, err := vaultpkg.EnableAppRoleAuth(ctx, client, p.AuthPath, p.MountTTL)
		return appRoleEnabledMsg{p: p, created: created, err: err}
	}
}

func loadPolicyCmd(client *api.Client, p vaultpkg.AppRoleParams) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		rules, err := vaultpkg.ReadPolicy(ctx, client, p.PolicyName)
		return policyLoadedMsg{name: p.PolicyName, rules: rules, err: err}
	}
}

func savePolicyCmd(client *api.Client, name, rules string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		return policySavedMsg{name: name, err: vaultpkg.WritePolicy(ctx, client, name, rules)}
	}
}

func writeRoleCmd(client *api.Client, p vaultpkg.AppRoleParams) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		return roleWrittenMsg{p: p, err: vaultpkg.WriteAppRole(ctx, client, p)}
	}
}

func roleIDCmd(client *api.Client, p vaultpkg.AppRoleParams) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		id, err := vaultpkg.ReadRoleID(ctx, client, p)
		return roleIDMsg{p: p, roleID: id, err: err}
	}
}

func secretIDCmd(client *api.Client, p vaultpkg.AppRoleParams) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		sid, err := vaultpkg.GenerateSecretID(ctx, client, p)
		if err != nil {
			return secretIDMsg{p: p, err: err}
		}
		// Best effort: a token allowed to mint secret-ids may still lack
		// read on role-id; the secret-id is what matters here.
		id, _ := vaultpkg.ReadRoleID(ctx, client, p)
		return secretIDMsg{p: p, secretID: sid, roleID: id}
	}
}

func testLoginCmd(client *api.Client, p vaultpkg.AppRoleParams, roleID, secretID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		if roleID == "" {
			id, err := vaultpkg.ReadRoleID(ctx, client, p)
			if err != nil {
				return loginTestMsg{p: p, err: err}
			}
			roleID = id
		}
		res, err := vaultpkg.TestAppRoleLogin(ctx, client, p.AuthPath, roleID, secretID)
		return loginTestMsg{p: p, res: res, roleID: roleID, err: err}
	}
}

func saveAppRoleKVCmd(client *api.Client, mount, path, roleID, secretID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := vaultpkg.SaveAppRoleCredentials(ctx, client, mount, path, roleID, secretID)
		return appRoleSavedMsg{mount: mount, path: path, err: err}
	}
}
