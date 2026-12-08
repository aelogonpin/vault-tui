package tui

import (
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/hashicorp/vault/api"
	"vault-tui/internal/i18n"
	vaultpkg "vault-tui/internal/vault"
)

// The client picker (ctrl+p in the AppRole manager) lists every name that
// looks like a client: KV v2 engines (each client has its own) and approle
// auth mounts, merged by name, so you can switch client without having to
// remember how it's spelled.

type clientItem struct {
	name    string
	kv      bool
	approle bool
}

func (i clientItem) Title() string {
	var tags []string
	if i.kv {
		tags = append(tags, "kv")
	}
	if i.approle {
		tags = append(tags, "approle ✓")
	}
	return i.name + "  " + helpStyle.Render("("+strings.Join(tags, " · ")+")")
}
func (i clientItem) Description() string { return "" }
func (i clientItem) FilterValue() string { return i.name }

type clientsLoadedMsg struct {
	mounts     []vaultpkg.Mount
	approles   []string
	approleErr error // non-fatal: the token may not be allowed to list sys/auth
	err        error
}

func loadClientsCmd(client *api.Client) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		mounts, err := vaultpkg.ListKVMounts(ctx, client)
		if err != nil {
			return clientsLoadedMsg{err: err}
		}
		approles, aerr := vaultpkg.ListAppRoleMounts(ctx, client)
		return clientsLoadedMsg{mounts: mounts, approles: approles, approleErr: aerr}
	}
}

// buildClientItems merges KV v2 mounts and approle auth paths by name.
func buildClientItems(mounts []vaultpkg.Mount, approles []string) []clientItem {
	byName := map[string]*clientItem{}
	get := func(name string) *clientItem {
		if it, ok := byName[name]; ok {
			return it
		}
		it := &clientItem{name: name}
		byName[name] = it
		return it
	}
	for _, mt := range mounts {
		if mt.Version != "2" {
			continue
		}
		get(strings.Trim(mt.Path, "/")).kv = true
	}
	for _, a := range approles {
		get(strings.Trim(a, "/")).approle = true
	}
	out := make([]clientItem, 0, len(byName))
	for _, it := range byName {
		out = append(out, *it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

func (m Model) openClientPicker() (tea.Model, tea.Cmd) {
	m.status = statusWarnStyle.Render(i18n.T("Loading clients..."))
	m.err = nil
	return m, loadClientsCmd(m.client)
}

func (m Model) handleClientsLoaded(msg clientsLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.err = msg.err
		m.status = ""
		return m, nil
	}
	m.mounts = msg.mounts
	items := buildClientItems(msg.mounts, msg.approles)
	if len(items) == 0 {
		m.err = nil
		m.status = statusWarnStyle.Render(i18n.T("No KV v2 engines or approle auth methods found — type the client name instead."))
		return m, nil
	}
	listItems := make([]list.Item, len(items))
	current := m.approle.params().Client
	sel := 0
	for i, it := range items {
		listItems[i] = it
		if it.name == current {
			sel = i
		}
	}
	m.approle.picker.ResetFilter()
	m.approle.picker.SetItems(listItems)
	m.approle.picker.Select(sel)
	m.err = nil
	m.status = ""
	if msg.approleErr != nil {
		m.status = statusWarnStyle.Render(i18n.T("Couldn't list auth methods (approle marks unavailable): %s", msg.approleErr.Error()))
	}
	m.screen = screenClientPicker
	return m, nil
}

func (m Model) updateClientPicker(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := &m.approle.picker
	if p.SettingFilter() {
		var cmd tea.Cmd
		*p, cmd = p.Update(msg)
		return m, cmd
	}
	switch msg.String() {
	case "esc":
		if p.IsFiltered() {
			p.ResetFilter()
			return m, nil
		}
		m.screen = screenAppRole
		m.status = ""
		return m, nil
	case "enter":
		if it, ok := p.SelectedItem().(clientItem); ok {
			m.approle.selectClient(it.name)
			m.screen = screenAppRole
			m.err = nil
			m.status = statusOKStyle.Render(i18n.T("Client set to %s.", it.name))
		}
		return m, nil
	}
	var cmd tea.Cmd
	*p, cmd = p.Update(msg)
	return m, cmd
}

// selectClient switches the form to another client. Overrides typed for the
// previous client (auth path, role, policy, KV mount) are cleared so they
// don't leak into the new one; TTLs are kept.
func (a *approleModel) selectClient(name string) {
	a.inputs[fieldClient].SetValue(name)
	a.inputs[fieldClient].CursorEnd()
	for _, f := range []int{fieldAuthPath, fieldRole, fieldPolicy, fieldKVMount} {
		a.inputs[f].SetValue("")
	}
	a.refreshPlaceholders()
	a.setFocus(numAppRoleFields) // land on the first action
}

func (m Model) viewClientPicker() string {
	title := titleStyle.Render(" vault-tui ") + "  " + breadcrumbStyle.Render(i18n.T("AppRole manager")+" › "+i18n.T("pick client"))
	help := helpStyle.Render(i18n.T("↑/↓ navigate • enter select • / filter • esc back"))
	return lipgloss.JoinVertical(lipgloss.Left, title, m.approle.picker.View(), help)
}
