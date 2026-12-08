package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"vault-tui/internal/i18n"
)

func (m Model) selectedEntry() (entryItem, bool) {
	item, ok := m.entryList.SelectedItem().(entryItem)
	return item, ok
}

// destinationInsideSource reports whether dstPath is the same path as the
// armed picker's source, or — for a folder op — a subfolder underneath it.
// Pasting a folder into its own subtree would have the delete-the-copy
// self-destruction bug that TestArmMoveThenPasteAtSourceIsRefused guards
// against for single secrets, just one level removed: MoveFolder deletes
// every source secret only after all copies succeed, so a copy landing
// inside the very subtree about to be deleted would vanish along with it.
func destinationInsideSource(picker *pendingOp, dstPath string) bool {
	src := strings.Trim(picker.srcPath, "/")
	dst := strings.Trim(dstPath, "/")
	if dst == src {
		return true
	}
	return picker.isFolder && strings.HasPrefix(dst, src+"/")
}

func (m Model) updateBrowse(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// While the filter input has focus, every keystroke belongs to it —
	// don't let list shortcuts below (q, n, e, r, d, D, h...) hijack it.
	if m.entryList.SettingFilter() {
		var cmd tea.Cmd
		m.entryList, cmd = m.entryList.Update(msg)
		return m, cmd
	}

	// A copy/move is armed: 'esc' cancels the whole operation, while plain
	// navigation (backspace/h to go up, entering folders/mounts) keeps its
	// usual meaning — you're still moving around to find the destination.
	// 'p' pastes into whatever folder we're currently looking at.
	if m.picker != nil {
		switch msg.String() {
		case "esc":
			m.picker = nil
			m.status = statusWarnStyle.Render(i18n.T("Cancelled."))
			return m, nil
		case "p":
			dstPath := joinPath(m.currentPath, lastSegment(m.picker.srcPath))
			if m.currentMount == m.picker.srcMount && destinationInsideSource(m.picker, dstPath) {
				msg := i18n.T("That's the source — navigate to a different destination first.")
				if m.picker.isFolder {
					msg = i18n.T("Can't paste a folder into itself or one of its own subfolders — navigate to a different destination first.")
				}
				m.status = statusWarnStyle.Render(msg)
				return m, nil
			}
			op := *m.picker
			m.err = nil
			return m, pasteCheckCmd(m.client, op, m.currentMount, dstPath)
		}
	}

	switch msg.String() {
	case "q":
		m.quitting = true
		return m, tea.Quit

	case "enter":
		if entry, ok := m.selectedEntry(); ok {
			full := joinPath(m.currentPath, entry.entry.Name)
			if entry.entry.IsFolder {
				m.currentPath = full
				m.err = nil
				m.loadingEntries = true
				return m, loadEntriesCmd(m.client, m.currentMount, m.currentPath)
			}
			m.secretPath = full
			m.err = nil
			m.status = ""
			m.showVersions = false
			m.viewingVersion = 0
			m.screen = screenSecret
			m.loadingSecret = true
			return m, loadSecretCmd(m.client, m.currentMount, full, 0)
		}

	case "backspace", "esc", "h":
		if m.currentPath == "" {
			m.screen = screenMounts
			m.err = nil
			return m, nil
		}
		m.currentPath = parentPath(m.currentPath)
		m.loadingEntries = true
		return m, loadEntriesCmd(m.client, m.currentMount, m.currentPath)

	case "n":
		m.newNameInput.SetValue("")
		m.newNameInput.Focus()
		m.newNameIsFolder = false
		m.prevScreen = screenBrowse
		m.screen = screenNewName
		m.err = nil
		return m, nil

	case "N":
		m.newNameInput.SetValue("")
		m.newNameInput.Focus()
		m.newNameIsFolder = true
		m.prevScreen = screenBrowse
		m.screen = screenNewName
		m.err = nil
		return m, nil

	case "e":
		if entry, ok := m.selectedEntry(); ok && !entry.entry.IsFolder {
			full := joinPath(m.currentPath, entry.entry.Name)
			m.secretPath = full
			m.pendingEditAfterLoad = true
			m.screen = screenSecret
			m.loadingSecret = true
			m.err = nil
			return m, loadSecretCmd(m.client, m.currentMount, full, 0)
		}

	case "r":
		if entry, ok := m.selectedEntry(); ok {
			m.renameOldPath = joinPath(m.currentPath, entry.entry.Name)
			m.renameParent = m.currentPath
			m.renameIsFolder = entry.entry.IsFolder
			m.renameInput.SetValue(entry.entry.Name)
			m.renameInput.CursorEnd()
			m.renameInput.Focus()
			m.prevScreen = screenBrowse
			m.screen = screenRename
			m.err = nil
			return m, nil
		}

	case "c":
		if entry, ok := m.selectedEntry(); ok {
			full := joinPath(m.currentPath, entry.entry.Name)
			m.picker = &pendingOp{kind: "copy", srcMount: m.currentMount, srcPath: full, isFolder: entry.entry.IsFolder}
			m.err = nil
			m.status = statusWarnStyle.Render(armedStatus(*m.picker))
			return m, nil
		}

	case "x":
		if entry, ok := m.selectedEntry(); ok {
			full := joinPath(m.currentPath, entry.entry.Name)
			m.picker = &pendingOp{kind: "move", srcMount: m.currentMount, srcPath: full, isFolder: entry.entry.IsFolder}
			m.err = nil
			m.status = statusWarnStyle.Render(armedStatus(*m.picker))
			return m, nil
		}

	case "d":
		if entry, ok := m.selectedEntry(); ok && !entry.entry.IsFolder {
			full := joinPath(m.currentPath, entry.entry.Name)
			m.confirmMessage = softDeleteMessage(full)
			m.confirmDanger = false
			m.confirmAction = deleteSecretCmd(m.client, m.currentMount, full)
			m.confirmBack = screenBrowse
			m.prevScreen = screenBrowse
			m.screen = screenConfirm
			m.err = nil
			return m, nil
		}

	case "D":
		if entry, ok := m.selectedEntry(); ok && !entry.entry.IsFolder {
			full := joinPath(m.currentPath, entry.entry.Name)
			m.confirmMessage = destroyMessage(full)
			m.confirmDanger = true
			m.confirmAction = destroySecretCmd(m.client, m.currentMount, full)
			m.confirmBack = screenBrowse
			m.prevScreen = screenBrowse
			m.screen = screenConfirm
			m.err = nil
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.entryList, cmd = m.entryList.Update(msg)
	return m, cmd
}

func (m Model) viewBrowse() string {
	title := titleStyle.Render(" vault-tui ") + "  " + m.breadcrumb()
	body := m.entryList.View()
	if m.loadingEntries {
		body = i18n.T("Loading...")
	} else if len(m.entries) == 0 {
		body = helpStyle.Render(i18n.T("(empty — press n for a new secret, N for a new folder)"))
	}
	return lipgloss.JoinVertical(lipgloss.Left, title, body, m.browseHelp())
}

// browseHelp builds the shortcut line for whatever is actually valid on
// the currently selected entry: folders can't be edited/deleted directly
// here (only renamed, or opened and dealt with secret by secret), so those
// shortcuts only show up once a secret is selected.
func (m Model) browseHelp() string {
	if m.picker != nil {
		if m.picker.kind == "move" {
			return helpStyle.Render(i18n.T("enter/backspace/h navigate • p paste here • esc cancel move"))
		}
		return helpStyle.Render(i18n.T("enter/backspace/h navigate • p paste here • esc cancel copy"))
	}

	parts := []string{i18n.T("enter open"), i18n.T("n new secret"), i18n.T("N new folder")}
	if entry, ok := m.selectedEntry(); ok {
		if !entry.entry.IsFolder {
			parts = append(parts, i18n.T("e edit"))
		}
		parts = append(parts, i18n.T("c copy"), i18n.T("x move"), i18n.T("r rename"))
		if !entry.entry.IsFolder {
			parts = append(parts, i18n.T("d delete"), i18n.T("D destroy"))
		}
	}
	parts = append(parts, i18n.T("esc back"), i18n.T("q quit"))
	return helpStyle.Render(strings.Join(parts, " • "))
}

// armedStatus is the status line shown while a copy/move waits for its
// destination.
func armedStatus(op pendingOp) string {
	switch {
	case op.kind == "move" && op.isFolder:
		return i18n.T("Moving folder \"%s\" (and everything inside it) — browse to a destination folder (any mount you can reach), then p to paste, esc to cancel.", op.srcPath)
	case op.kind == "move":
		return i18n.T("Moving \"%s\" — browse to a destination folder (any mount you can reach), then p to paste, esc to cancel.", op.srcPath)
	case op.isFolder:
		return i18n.T("Copying folder \"%s\" (and everything inside it) — browse to a destination folder (any mount you can reach), then p to paste, esc to cancel.", op.srcPath)
	default:
		return i18n.T("Copying \"%s\" — browse to a destination folder (any mount you can reach), then p to paste, esc to cancel.", op.srcPath)
	}
}

func softDeleteMessage(path string) string {
	return i18n.T("Soft-delete latest version of \"%s\"?\n(Recoverable — undelete via the Vault CLI/API until it's destroyed.)", path)
}

func destroyMessage(path string) string {
	return i18n.T("PERMANENTLY destroy \"%s\" and ALL of its version history?\nThis cannot be undone.", path)
}
