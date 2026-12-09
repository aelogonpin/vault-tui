// Package tui implements the interactive Bubble Tea application: browsing
// KV v2 secret engines, viewing/editing secrets and their version history,
// and renaming or deleting secrets and folders.
package tui

import (
	"fmt"
	"log"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/hashicorp/vault/api"
	"vault-tui/internal/i18n"
	vaultpkg "vault-tui/internal/vault"
)

type screen int

const (
	screenMounts screen = iota
	screenBrowse
	screenSecret
	screenNewName
	screenEditor
	screenRename
	screenConfirm
	screenAppRole
	screenPolicy
	screenAppRoleSave
	screenClientPicker
)

// Model is the root Bubble Tea model for the application.
type Model struct {
	client *api.Client
	cfg    vaultpkg.Config

	width, height int

	screen     screen
	prevScreen screen

	err    error
	status string

	// mounts screen
	mounts    []vaultpkg.Mount
	mountList list.Model
	quitting  bool

	// browse screen
	currentMount   string
	currentPath    string
	entries        []vaultpkg.Entry
	entryList      list.Model
	loadingEntries bool
	picker         *pendingOp // armed copy/move waiting for a paste destination

	// secret view screen
	secretPath           string
	secret               *api.KVSecret
	versions             []api.KVVersionMetadata
	viewingVersion       int
	loadingSecret        bool
	showVersions         bool
	versionList          list.Model
	pendingEditAfterLoad bool
	revealSecret         bool

	// new-secret / new-folder name prompt
	newNameInput    textinput.Model
	newNameIsFolder bool

	// key/value editor
	editor editorModel

	// rename prompt
	renameInput    textinput.Model
	renameIsFolder bool
	renameOldPath  string
	renameParent   string // fixed, non-editable — renaming only changes the leaf name

	// confirm prompt
	confirmMessage string
	confirmDanger  bool
	confirmAction  tea.Cmd
	confirmBack    screen

	// AppRole manager (policy, role, role-id/secret-id, test login)
	approle approleModel
}

// New builds the root model. client must already be authenticated.
func New(client *api.Client, cfg vaultpkg.Config) Model {
	// Compact, single-line-per-item delegate: no description row, no gap
	// between rows.
	delegate := list.NewDefaultDelegate()
	delegate.ShowDescription = false
	delegate.SetSpacing(0)

	mountList := list.New(nil, delegate, 0, 0)
	mountList.Title = i18n.T("Secret engines (KV)")
	mountList.SetShowStatusBar(false)
	mountList.SetShowHelp(false)
	mountList.Filter = substringFilter

	entryList := list.New(nil, delegate, 0, 0)
	entryList.Title = i18n.T("Secrets")
	entryList.SetShowStatusBar(false)
	entryList.SetShowHelp(false)
	entryList.Filter = substringFilter

	versionList := list.New(nil, delegate, 0, 0)
	versionList.Title = i18n.T("Version history")
	versionList.SetShowStatusBar(false)
	versionList.SetShowHelp(false)
	versionList.Filter = substringFilter

	newNameInput := textinput.New()
	newNameInput.Placeholder = i18n.T("path/of/new-secret")
	newNameInput.CharLimit = 512

	renameInput := textinput.New()
	renameInput.CharLimit = 512

	filterPrompt := i18n.T("Filter: ")
	for _, l := range []*list.Model{&mountList, &entryList, &versionList} {
		l.FilterInput.Prompt = filterPrompt
		l.SetStatusBarItemName(i18n.T("item"), i18n.T("items"))
	}

	return Model{
		client:       client,
		cfg:          cfg,
		screen:       screenMounts,
		mountList:    mountList,
		entryList:    entryList,
		versionList:  versionList,
		newNameInput: newNameInput,
		renameInput:  renameInput,
		approle:      newApproleModel(),
	}
}

func (m Model) Init() tea.Cmd {
	return loadMountsCmd(m.client)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Ctrl+C always quits, no matter which screen or field has focus. This
	// is the one guaranteed way out; 'q' is a context-sensitive shortcut
	// that only fires on navigation screens (see handleKey), since it must
	// remain typeable inside text fields.
	if km, ok := msg.(tea.KeyMsg); ok && km.Type == tea.KeyCtrlC {
		m.quitting = true
		return m, tea.Quit
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		listW, listH := m.listSize()
		m.mountList.SetSize(listW, listH)
		m.entryList.SetSize(listW, listH)
		m.versionList.SetSize(listW, listH)
		m.sizePolicyEditor()
		m.approle.picker.SetSize(listW, listH)
		return m, nil

	case mountsLoadedMsg:
		if msg.err != nil {
			log.Printf("loadMounts failed: %v", msg.err)
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.mounts = msg.mounts
		items := make([]list.Item, len(msg.mounts))
		for i, mnt := range msg.mounts {
			items[i] = mountItem{mount: mnt}
		}
		m.mountList.SetItems(items)
		if len(msg.mounts) == 0 {
			m.status = i18n.T("No KV secret engines found on this Vault server.")
		}
		return m, nil

	case entriesLoadedMsg:
		m.loadingEntries = false
		if msg.err != nil {
			log.Printf("loadEntries(%s, %s) failed: %v", m.currentMount, m.currentPath, msg.err)
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.entries = msg.entries
		items := make([]list.Item, len(msg.entries))
		for i, e := range msg.entries {
			items[i] = entryItem{entry: e}
		}
		m.entryList.SetItems(items)
		return m, nil

	case secretLoadedMsg:
		m.loadingSecret = false
		if msg.err != nil {
			log.Printf("loadSecret(%s) failed: %v", m.secretPath, msg.err)
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.secret = msg.secret
		m.versions = msg.versions
		m.revealSecret = false // always land on a freshly loaded/switched secret masked
		items := make([]list.Item, len(msg.versions))
		for i, v := range msg.versions {
			items[i] = versionItem{v: v}
		}
		m.versionList.SetItems(items)

		if m.pendingEditAfterLoad {
			m.pendingEditAfterLoad = false
			var data map[string]interface{}
			if m.secret != nil {
				data = m.secret.Data
			}
			m.editor = newEditorModel(m.secretPath, data)
			m.prevScreen = screenSecret
			m.screen = screenEditor
		}
		return m, nil

	case secretWrittenMsg:
		if msg.err != nil {
			log.Printf("writeSecret(%s) failed: %v", msg.path, msg.err)
			m.err = msg.err
			m.status = ""
			return m, nil
		}
		m.err = nil
		m.status = statusOKStyle.Render(i18n.T("Saved %s as a new version.", msg.path))
		m.screen = screenSecret
		m.secretPath = msg.path
		m.loadingSecret = true
		return m, tea.Batch(loadSecretCmd(m.client, m.currentMount, msg.path, 0), loadEntriesCmd(m.client, m.currentMount, m.currentPath))

	case secretDeletedMsg:
		if msg.err != nil {
			log.Printf("deleteSecret(%s) failed: %v", msg.path, msg.err)
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.status = statusOKStyle.Render(i18n.T("Deleted %s.", msg.path))
		m.screen = screenBrowse
		m.loadingEntries = true
		return m, loadEntriesCmd(m.client, m.currentMount, m.currentPath)

	case renamedMsg:
		if msg.err != nil {
			log.Printf("rename (%s) failed: %v", msg.kind, msg.err)
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.status = statusOKStyle.Render(i18n.T("Renamed successfully."))
		m.screen = screenBrowse
		m.loadingEntries = true
		return m, loadEntriesCmd(m.client, m.currentMount, m.currentPath)

	case folderCreatedMsg:
		if msg.err != nil {
			log.Printf("createFolder(%s) failed: %v", msg.path, msg.err)
			m.err = msg.err
			m.status = ""
			return m, nil
		}
		m.err = nil
		m.status = statusOKStyle.Render(i18n.T("Created folder %s/.", msg.path))
		m.screen = screenBrowse
		m.loadingEntries = true
		return m, loadEntriesCmd(m.client, m.currentMount, m.currentPath)

	case pasteCheckMsg:
		if msg.err != nil {
			log.Printf("pasteCheck(%s/%s) failed: %v", msg.dstMount, msg.dstPath, msg.err)
			m.err = msg.err
			m.status = ""
			return m, nil
		}
		m.err = nil
		if msg.exists {
			dst := msg.dstMount + "/" + msg.dstPath
			switch {
			case msg.op.kind == "move" && msg.op.isFolder:
				m.confirmMessage = i18n.T("Move may overwrite secrets already inside that folder (any with matching names) at \"%s\"\n(creates a new version there — the old data isn't lost, just superseded). Continue?", dst)
			case msg.op.kind == "move":
				m.confirmMessage = i18n.T("Move may overwrite the existing secret at \"%s\"\n(creates a new version there — the old data isn't lost, just superseded). Continue?", dst)
			case msg.op.isFolder:
				m.confirmMessage = i18n.T("Copy may overwrite secrets already inside that folder (any with matching names) at \"%s\"\n(creates a new version there — the old data isn't lost, just superseded). Continue?", dst)
			default:
				m.confirmMessage = i18n.T("Copy may overwrite the existing secret at \"%s\"\n(creates a new version there — the old data isn't lost, just superseded). Continue?", dst)
			}
			m.confirmDanger = true
			m.confirmAction = pasteCmd(m.client, msg.op, msg.dstMount, msg.dstPath)
			m.confirmBack = screenBrowse
			m.prevScreen = screenBrowse
			m.screen = screenConfirm
			return m, nil
		}
		m.status = statusWarnStyle.Render(i18n.T("Pasting..."))
		return m, pasteCmd(m.client, msg.op, msg.dstMount, msg.dstPath)

	case pasteDoneMsg:
		if msg.err != nil {
			log.Printf("paste(%s -> %s/%s) failed: %v", msg.op.srcPath, msg.dstMount, msg.dstPath, msg.err)
			m.err = msg.err
			m.status = ""
			return m, nil
		}
		m.err = nil
		done := i18n.T("Copied to %s.", msg.dstMount+"/"+msg.dstPath)
		if msg.op.kind == "move" {
			done = i18n.T("Moved to %s.", msg.dstMount+"/"+msg.dstPath)
		}
		m.status = statusOKStyle.Render(done)
		m.picker = nil
		m.screen = screenBrowse
		m.loadingEntries = true
		return m, loadEntriesCmd(m.client, m.currentMount, m.currentPath)

	case appRoleEnabledMsg, policyLoadedMsg, policySavedMsg, roleWrittenMsg, roleIDMsg, secretIDMsg, loginTestMsg, appRoleSavedMsg:
		if mm, cmd, handled := m.handleAppRoleMsg(msg); handled {
			if mm.err != nil {
				log.Printf("approle: %v", mm.err)
			}
			return mm, cmd
		}

	case clientsLoadedMsg:
		return m.handleClientsLoaded(msg)

	case tea.KeyMsg:
		log.Printf("key=%s screen=%d", loggableKey(msg), m.screen)
		return m.handleKey(msg)

	case list.FilterMatchesMsg:
		log.Printf("filter matched %d item(s)", len(msg))
	}

	// Anything else (list.FilterMatchesMsg, textinput/list cursor blink
	// ticks, spinner ticks, ...) belongs to whatever sub-component is
	// currently active. Bubble Tea components drive their own animations
	// and async work — like the debounced filter match results — through
	// messages like these; if we don't route them back in, the filter
	// input keeps accepting keystrokes but the actual filtered results
	// never get applied, so the list looks like it's matching everything.
	return m.forwardToActive(msg)
}

func (m Model) forwardToActive(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch m.screen {
	case screenMounts:
		m.mountList, cmd = m.mountList.Update(msg)
	case screenBrowse:
		m.entryList, cmd = m.entryList.Update(msg)
	case screenSecret:
		if m.showVersions {
			m.versionList, cmd = m.versionList.Update(msg)
		}
	case screenNewName:
		m.newNameInput, cmd = m.newNameInput.Update(msg)
	case screenRename:
		m.renameInput, cmd = m.renameInput.Update(msg)
	case screenEditor:
		if len(m.editor.rows) > 0 {
			row := &m.editor.rows[m.editor.focusRow]
			if m.editor.focusCol == 0 {
				row.key, cmd = row.key.Update(msg)
			} else {
				row.val, cmd = row.val.Update(msg)
			}
		}
	case screenAppRole:
		if m.approle.onField() {
			f := m.approle.focus
			m.approle.inputs[f], cmd = m.approle.inputs[f].Update(msg)
		}
	case screenPolicy:
		m.approle.policyInput, cmd = m.approle.policyInput.Update(msg)
	case screenAppRoleSave:
		m.approle.saveInput, cmd = m.approle.saveInput.Update(msg)
	case screenClientPicker:
		m.approle.picker, cmd = m.approle.picker.Update(msg)
	}
	return m, cmd
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.screen {
	case screenMounts:
		return m.updateMounts(msg)
	case screenBrowse:
		return m.updateBrowse(msg)
	case screenSecret:
		return m.updateSecret(msg)
	case screenNewName:
		return m.updateNewName(msg)
	case screenEditor:
		return m.updateEditor(msg)
	case screenRename:
		return m.updateRename(msg)
	case screenConfirm:
		return m.updateConfirm(msg)
	case screenAppRole:
		return m.updateAppRole(msg)
	case screenPolicy:
		return m.updatePolicy(msg)
	case screenAppRoleSave:
		return m.updateAppRoleSave(msg)
	case screenClientPicker:
		return m.updateClientPicker(msg)
	}
	return m, nil
}

func (m Model) View() string {
	if m.quitting {
		return ""
	}

	var body string
	switch m.screen {
	case screenMounts:
		body = m.viewMounts()
	case screenBrowse:
		body = m.viewBrowse()
	case screenSecret:
		body = m.viewSecret()
	case screenNewName:
		body = m.viewNewName()
	case screenEditor:
		body = m.viewEditor()
	case screenRename:
		body = m.viewRename()
	case screenConfirm:
		body = m.viewConfirm()
	case screenAppRole:
		body = m.viewAppRole()
	case screenPolicy:
		body = m.viewPolicy()
	case screenAppRoleSave:
		body = m.viewAppRoleSave()
	case screenClientPicker:
		body = m.viewClientPicker()
	}

	var footer string
	if m.err != nil {
		footer = statusErrStyle.Render(i18n.T("Error: %s", m.err.Error()))
	} else if m.status != "" {
		footer = m.status
	}

	out := body + "\n" + footer
	if m.width > 0 {
		// Wrap lines wider than the terminal (long help bars, especially
		// in Spanish) instead of letting the terminal cut them off.
		out = lipgloss.NewStyle().Width(m.width).Render(out)
	}
	return out
}

// listSize computes the (width, height) budget available for a list.Model,
// leaving room for title/breadcrumb and the footer line.
func (m Model) listSize() (int, int) {
	w := m.width - 2
	h := m.height - 5 // title, help, about line, footer
	if w < 20 {
		w = 20
	}
	if h < 5 {
		h = 5
	}
	return w, h
}

func (m Model) breadcrumb() string {
	if m.currentMount == "" {
		return breadcrumbStyle.Render(i18n.T("mounts"))
	}
	parts := []string{m.currentMount}
	if m.currentPath != "" {
		parts = append(parts, strings.Split(m.currentPath, "/")...)
	}
	return breadcrumbStyle.Render(strings.Join(parts, " › "))
}

func joinPath(a, b string) string {
	a = strings.Trim(a, "/")
	b = strings.Trim(b, "/")
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + "/" + b
}

func parentPath(p string) string {
	p = strings.Trim(p, "/")
	idx := strings.LastIndex(p, "/")
	if idx < 0 {
		return ""
	}
	return p[:idx]
}

// loggableKey describes a key press for the debug log without its content:
// typed characters may be secret values, passwords or secret-ids, and the
// debug log is a plain file. Named keys (enter, ctrl+s, ...) are kept.
func loggableKey(msg tea.KeyMsg) string {
	if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
		return fmt.Sprintf("<%d typed>", len(msg.Runes))
	}
	return fmt.Sprintf("%q", msg.String())
}
