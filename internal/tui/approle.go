package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"vault-tui/internal/i18n"
	vaultpkg "vault-tui/internal/vault"
)

// The AppRole manager is a single screen with a parameter form on top and
// a list of actions below. The actions follow the natural setup order
// (enable auth → policy → role → role-id → secret-id → test → save),
// so going top to bottom works as a wizard, but each one also runs on its
// own — e.g. just "generate new secret-id" when a client's one expired.

const (
	fieldClient = iota
	fieldAuthPath
	fieldRole
	fieldPolicy
	fieldKVMount
	fieldTTL
	fieldMountTTL
	numAppRoleFields
)

var appRoleFieldLabels = [numAppRoleFields]string{
	i18n.N("Client"),
	i18n.N("Auth path"),
	i18n.N("Role"),
	i18n.N("Policy"),
	i18n.N("KV mount"),
	i18n.N("Role TTL"),
	i18n.N("Mount TTL"),
}

const (
	actionEnableAuth = iota
	actionPolicy
	actionRole
	actionRoleID
	actionSecretID
	actionTestLogin
	actionSaveKV
	numAppRoleActions
)

var appRoleActionLabels = [numAppRoleActions]string{
	i18n.N("Enable AppRole auth + tune TTL"),
	i18n.N("Create / edit policy"),
	i18n.N("Create / update role"),
	i18n.N("Show role-id"),
	i18n.N("Generate new secret-id"),
	i18n.N("Test login (then revoke the test token)"),
	i18n.N("Save role-id + secret-id to KV…"),
}

type approleModel struct {
	inputs [numAppRoleFields]textinput.Model
	focus  int // 0..numAppRoleFields-1 = a field, then the actions

	// Results of the last actions, all for resultFor (auth path + role).
	resultFor vaultpkg.AppRoleParams
	roleID    string
	secretID  *vaultpkg.SecretID
	login     *vaultpkg.LoginResult
	reveal    bool

	// policy editor
	policyName  string
	policyNew   bool // true = started from the default template
	policyInput textarea.Model

	// save-to-KV prompt
	saveInput textinput.Model

	// client picker (ctrl+p)
	picker list.Model
}

func newApproleModel() approleModel {
	var a approleModel
	for i := range a.inputs {
		ti := textinput.New()
		ti.CharLimit = 256
		ti.Prompt = ""
		a.inputs[i] = ti
	}
	a.inputs[fieldClient].Placeholder = i18n.T("client name, e.g. acme")
	a.inputs[fieldClient].Focus()
	a.refreshPlaceholders()

	a.policyInput = textarea.New()
	a.policyInput.ShowLineNumbers = true
	a.policyInput.CharLimit = 0

	a.saveInput = textinput.New()
	a.saveInput.CharLimit = 512

	delegate := list.NewDefaultDelegate()
	delegate.ShowDescription = false
	delegate.SetSpacing(0)
	a.picker = list.New(nil, delegate, 0, 0)
	a.picker.Title = i18n.T("Clients (KV engines / approle auth)")
	a.picker.FilterInput.Prompt = i18n.T("Filter: ")
	a.picker.SetShowStatusBar(false)
	a.picker.SetShowHelp(false)
	a.picker.Filter = substringFilter
	return a
}

func (a approleModel) params() vaultpkg.AppRoleParams {
	v := func(i int) string { return a.inputs[i].Value() }
	return vaultpkg.AppRoleParams{
		Client:     v(fieldClient),
		AuthPath:   v(fieldAuthPath),
		RoleName:   v(fieldRole),
		PolicyName: v(fieldPolicy),
		KVMount:    v(fieldKVMount),
		TTL:        v(fieldTTL),
		MountTTL:   v(fieldMountTTL),
	}.Resolved()
}

// refreshPlaceholders shows each field's derived default as its
// placeholder, so leaving a field empty visibly means "use this".
func (a *approleModel) refreshPlaceholders() {
	p := a.params()
	a.inputs[fieldAuthPath].Placeholder = p.AuthPath
	a.inputs[fieldRole].Placeholder = p.RoleName
	a.inputs[fieldPolicy].Placeholder = p.PolicyName
	a.inputs[fieldKVMount].Placeholder = p.KVMount
	a.inputs[fieldTTL].Placeholder = p.TTL
	a.inputs[fieldMountTTL].Placeholder = p.MountTTL
	if p.Client == "" {
		for i := fieldAuthPath; i <= fieldKVMount; i++ {
			a.inputs[i].Placeholder = i18n.T("(from client)")
		}
	}
}

func (a *approleModel) setFocus(i int) {
	total := numAppRoleFields + numAppRoleActions
	i = ((i % total) + total) % total
	a.focus = i
	for j := range a.inputs {
		if j == i {
			a.inputs[j].Focus()
		} else {
			a.inputs[j].Blur()
		}
	}
}

func (a approleModel) onField() bool { return a.focus < numAppRoleFields }

// sameRole reports whether p points at the role the stored results belong to.
func (a approleModel) sameRole(p vaultpkg.AppRoleParams) bool {
	return a.resultFor.AuthPath == p.AuthPath && a.resultFor.RoleName == p.RoleName
}

// adoptResultsFor drops stored results that belong to a different role.
func (a *approleModel) adoptResultsFor(p vaultpkg.AppRoleParams) {
	if !a.sameRole(p) {
		a.roleID, a.secretID, a.login, a.reveal = "", nil, nil, false
	}
	a.resultFor = p
}

// openAppRole switches to the AppRole manager, pre-filling the client from
// the selected mount when the form is still empty.
func (m Model) openAppRole() Model {
	if m.approle.inputs[fieldClient].Value() == "" {
		if item, ok := m.mountList.SelectedItem().(mountItem); ok {
			m.approle.inputs[fieldClient].SetValue(strings.Trim(item.mount.Path, "/"))
			m.approle.inputs[fieldClient].CursorEnd()
			m.approle.refreshPlaceholders()
		}
	}
	m.approle.setFocus(fieldClient)
	m.screen = screenAppRole
	m.err = nil
	m.status = ""
	return m
}

func (m Model) updateAppRole(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	a := &m.approle
	switch msg.String() {
	case "esc":
		m.screen = screenMounts
		m.err = nil
		m.status = ""
		return m, nil
	case "ctrl+p":
		return m.openClientPicker()
	case "tab", "down":
		a.setFocus(a.focus + 1)
		return m, nil
	case "shift+tab", "up":
		a.setFocus(a.focus - 1)
		return m, nil
	case "enter":
		if a.onField() {
			a.setFocus(a.focus + 1)
			return m, nil
		}
		return m.runAppRoleAction(a.focus - numAppRoleFields)
	}

	if !a.onField() {
		switch s := msg.String(); s {
		case "m":
			a.reveal = !a.reveal
			return m, nil
		case "q":
			m.quitting = true
			return m, tea.Quit
		default:
			if len(s) == 1 && s[0] >= '1' && s[0] < '1'+numAppRoleActions {
				i := int(s[0] - '1')
				a.setFocus(numAppRoleFields + i)
				return m.runAppRoleAction(i)
			}
		}
		return m, nil
	}

	var cmd tea.Cmd
	a.inputs[a.focus], cmd = a.inputs[a.focus].Update(msg)
	a.refreshPlaceholders()
	return m, cmd
}

func (m Model) runAppRoleAction(action int) (tea.Model, tea.Cmd) {
	a := &m.approle
	p := a.params()
	m.err = nil
	if p.Client == "" {
		m.status = statusWarnStyle.Render(i18n.T("Enter a client name first."))
		a.setFocus(fieldClient)
		return m, nil
	}

	confirm := func(msg string, danger bool, cmd tea.Cmd) (tea.Model, tea.Cmd) {
		m.confirmMessage = msg
		m.confirmDanger = danger
		m.confirmAction = cmd
		m.confirmBack = screenAppRole
		m.prevScreen = screenAppRole
		m.screen = screenConfirm
		return m, nil
	}
	working := func(s string, cmd tea.Cmd) (tea.Model, tea.Cmd) {
		m.status = statusWarnStyle.Render(s)
		return m, cmd
	}

	switch action {
	case actionEnableAuth:
		return confirm(i18n.T(
			"Enable the approle auth method at \"auth/%s\" (skipped if it already exists)\nand set its default/max lease TTL to %s?",
			p.AuthPath, p.MountTTL), false, enableAppRoleCmd(m.client, p))

	case actionPolicy:
		return working(i18n.T("Loading policy %s...", p.PolicyName), loadPolicyCmd(m.client, p))

	case actionRole:
		return confirm(i18n.T(
			"Create or update role \"auth/%s/role/%s\" with:\n  policies=%s\n  token_ttl=token_max_ttl=secret_id_ttl=%s\n  secret_id_num_uses=0 (unlimited)",
			p.AuthPath, p.RoleName, p.PolicyName, p.TTL), false, writeRoleCmd(m.client, p))

	case actionRoleID:
		return working(i18n.T("Reading role-id..."), roleIDCmd(m.client, p))

	case actionSecretID:
		return confirm(i18n.T(
			"Generate a NEW secret-id for \"auth/%s/role/%s\"?\nPrevious secret-ids stay valid until they expire. The new one can't be read back\nfrom Vault later — save it (action 7) or copy it before leaving this screen.",
			p.AuthPath, p.RoleName), false, secretIDCmd(m.client, p))

	case actionTestLogin:
		if a.secretID == nil || !a.sameRole(p) {
			m.status = statusWarnStyle.Render(i18n.T("Generate a secret-id for this role first (action 5) — existing ones can't be read back from Vault."))
			return m, nil
		}
		return working(i18n.T("Logging in with the AppRole..."), testLoginCmd(m.client, p, a.roleID, a.secretID.SecretID))

	case actionSaveKV:
		if a.secretID == nil || a.roleID == "" || !a.sameRole(p) {
			m.status = statusWarnStyle.Render(i18n.T("Get the role-id (action 4) and generate a secret-id (action 5) for this role first."))
			return m, nil
		}
		a.saveInput.SetValue(p.KVMount + "/approle")
		a.saveInput.CursorEnd()
		a.saveInput.Focus()
		m.screen = screenAppRoleSave
		return m, nil
	}
	return m, nil
}

func (m Model) viewAppRole() string {
	a := m.approle
	p := a.params()
	title := titleStyle.Render(" vault-tui ") + "  " + breadcrumbStyle.Render(i18n.T("AppRole manager"))

	labelWidth := 0
	for _, l := range appRoleFieldLabels {
		if w := lipgloss.Width(i18n.T(l)); w > labelWidth {
			labelWidth = w
		}
	}
	var form strings.Builder
	for i, in := range a.inputs {
		label := i18n.T(appRoleFieldLabels[i])
		label += strings.Repeat(" ", labelWidth-lipgloss.Width(label))
		hint := ""
		if i == fieldClient {
			hint = "  " + helpStyle.Render(i18n.T("ctrl+p pick"))
		}
		if a.focus == i {
			form.WriteString(focusedFieldStyle.Render("› "+label) + " " + in.View() + hint + "\n")
		} else {
			form.WriteString(blurredFieldStyle.Render("  "+label) + " " + in.View() + hint + "\n")
		}
	}

	var actions strings.Builder
	for i, label := range appRoleActionLabels {
		line := fmt.Sprintf("%d. %s", i+1, i18n.T(label))
		if a.focus == numAppRoleFields+i {
			actions.WriteString(focusedFieldStyle.Render("› "+line) + "\n")
		} else {
			actions.WriteString("  " + line + "\n")
		}
	}

	var res strings.Builder
	if a.resultFor.RoleName != "" && (a.roleID != "" || a.secretID != nil || a.login != nil) {
		res.WriteString(helpStyle.Render(fmt.Sprintf("auth/%s/role/%s", a.resultFor.AuthPath, a.resultFor.RoleName)) + "\n")
		if !a.sameRole(p) {
			res.WriteString(statusWarnStyle.Render(i18n.T("(results below are for a different role than the form)")) + "\n")
		}
	}
	if a.roleID != "" {
		res.WriteString(labelStyle.Render("role_id:   ") + a.roleID + "\n")
	}
	if a.secretID != nil {
		val := maskedValueMarker
		if a.reveal {
			val = a.secretID.SecretID
		}
		res.WriteString(labelStyle.Render("secret_id: ") + val + "\n")
		res.WriteString(labelStyle.Render("accessor:  ") + a.secretID.Accessor + "  " + helpStyle.Render("ttl "+fmtTTL(a.secretID.TTL)) + "\n")
		if a.reveal {
			res.WriteString(statusWarnStyle.Render(i18n.T("m to hide")) + "\n")
		} else {
			res.WriteString(helpStyle.Render(i18n.T("m to show the secret_id")) + "\n")
		}
	}
	if l := a.login; l != nil {
		res.WriteString(statusOKStyle.Render(i18n.T("✓ login OK")) + "  " +
			labelStyle.Render("policies: ") + strings.Join(l.Policies, ", ") + "  " +
			labelStyle.Render("ttl: ") + fmtTTL(l.LeaseDuration) + "\n")
		res.WriteString(labelStyle.Render(i18n.T("token accessor: ")) + l.Accessor + "  ")
		if l.Revoked {
			res.WriteString(helpStyle.Render(i18n.T("(test token revoked)")) + "\n")
		} else {
			res.WriteString(statusErrStyle.Render(i18n.T("(could NOT revoke test token: %v)", l.RevokeErr)) + "\n")
		}
	}

	body := lipgloss.JoinVertical(lipgloss.Left,
		boxStyle.Render(strings.TrimRight(form.String(), "\n")),
		boxStyle.Render(strings.TrimRight(actions.String(), "\n")),
	)
	if res.Len() > 0 {
		body = lipgloss.JoinVertical(lipgloss.Left, body, boxStyle.Render(strings.TrimRight(res.String(), "\n")))
	}

	help := i18n.T("tab/↑/↓ move • enter next field / run action • 1-7 run action • ctrl+p pick client • m show/hide secret_id • esc back")
	return lipgloss.JoinVertical(lipgloss.Left, title, body, helpStyle.Render(help))
}

// --- policy editor --------------------------------------------------------

func (m Model) openPolicyEditor(name, rules string) Model {
	a := &m.approle
	a.policyName = name
	a.policyNew = strings.TrimSpace(rules) == ""
	if a.policyNew {
		rules = vaultpkg.DefaultAppRolePolicy(a.params())
	}
	a.policyInput.SetValue(rules)
	m.sizePolicyEditor()
	a.policyInput.Focus()
	m.screen = screenPolicy
	return m
}

func (m *Model) sizePolicyEditor() {
	w, h := m.listSize()
	m.approle.policyInput.SetWidth(w - 2)
	m.approle.policyInput.SetHeight(h - 4)
}

func (m Model) updatePolicy(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	a := &m.approle
	switch msg.String() {
	case "esc":
		a.policyInput.Blur()
		m.screen = screenAppRole
		m.status = statusWarnStyle.Render(i18n.T("Policy not saved."))
		return m, nil
	case "ctrl+s":
		rules := a.policyInput.Value()
		if strings.TrimSpace(rules) == "" {
			m.status = statusWarnStyle.Render(i18n.T("Policy is empty — nothing saved."))
			return m, nil
		}
		a.policyInput.Blur()
		m.screen = screenAppRole
		m.status = statusWarnStyle.Render(i18n.T("Saving policy %s...", a.policyName))
		return m, savePolicyCmd(m.client, a.policyName, rules)
	case "ctrl+r":
		a.policyInput.SetValue(vaultpkg.DefaultAppRolePolicy(a.params()))
		m.status = statusWarnStyle.Render(i18n.T("Reset to the default template (not saved yet)."))
		return m, nil
	}
	var cmd tea.Cmd
	a.policyInput, cmd = a.policyInput.Update(msg)
	return m, cmd
}

func (m Model) viewPolicy() string {
	a := m.approle
	title := titleStyle.Render(" vault-tui ") + "  " + breadcrumbStyle.Render(i18n.T("policy")+" › "+a.policyName)
	note := helpStyle.Render(i18n.T("Existing policy loaded from Vault — saving replaces it."))
	if a.policyNew {
		note = statusWarnStyle.Render(i18n.T("Policy doesn't exist yet — starting from the default ESO template. Review the paths before saving."))
	}
	help := helpStyle.Render(i18n.T("ctrl+s save • ctrl+r reset to default template • esc cancel"))
	return lipgloss.JoinVertical(lipgloss.Left, title, note, a.policyInput.View(), help)
}

// --- save credentials to KV ------------------------------------------------

func (m Model) updateAppRoleSave(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	a := &m.approle
	switch msg.String() {
	case "esc":
		a.saveInput.Blur()
		m.screen = screenAppRole
		return m, nil
	case "enter":
		mount, path, ok := vaultpkg.SplitKVPath(m.mounts, a.saveInput.Value())
		if !ok {
			m.status = statusWarnStyle.Render(i18n.T("Enter <kv-v2-mount>/<path>, e.g. %s/approle — the mount must be an existing KV v2 engine.", a.params().KVMount))
			return m, nil
		}
		a.saveInput.Blur()
		m.status = ""
		m.err = nil
		m.confirmMessage = i18n.T(
			"Write %s and %s to \"%s/%s\"?\nStored as a new version; any other keys already in that secret are kept.",
			vaultpkg.AppRoleKVKeyRoleID, vaultpkg.AppRoleKVKeySecretID, mount, path)
		m.confirmDanger = false
		m.confirmAction = saveAppRoleKVCmd(m.client, mount, path, a.roleID, a.secretID.SecretID)
		m.confirmBack = screenAppRole
		m.prevScreen = screenAppRole
		m.screen = screenConfirm
		return m, nil
	}
	var cmd tea.Cmd
	a.saveInput, cmd = a.saveInput.Update(msg)
	return m, cmd
}

func (m Model) viewAppRoleSave() string {
	title := titleStyle.Render(" vault-tui ") + "  " + breadcrumbStyle.Render(i18n.T("AppRole manager")+" › "+i18n.T("save to KV"))
	prompt := labelStyle.Render(i18n.T("Destination secret (<mount>/<path>) — folders that don't exist yet are created:")) + "\n" +
		m.approle.saveInput.View() + "\n" +
		helpStyle.Render(i18n.T("keys written: %s, %s", vaultpkg.AppRoleKVKeyRoleID, vaultpkg.AppRoleKVKeySecretID))
	help := helpStyle.Render(i18n.T("enter continue • esc cancel"))
	return lipgloss.JoinVertical(lipgloss.Left, title, boxStyle.Render(prompt), help)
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

// --- result handling (called from Model.Update) ----------------------------

func (m Model) handleAppRoleMsg(msg tea.Msg) (Model, tea.Cmd, bool) {
	fail := func(what string, err error) (Model, tea.Cmd, bool) {
		m.err = fmt.Errorf("%s: %w", what, err)
		m.status = ""
		return m, nil, true
	}
	ok := func(s string) {
		m.err = nil
		m.status = statusOKStyle.Render(s)
	}

	switch msg := msg.(type) {
	case appRoleEnabledMsg:
		if msg.err != nil {
			return fail(i18n.T("enable approle"), msg.err)
		}
		if msg.created {
			ok(i18n.T("Enabled approle at auth/%s and set lease TTL to %s.", msg.p.AuthPath, msg.p.MountTTL))
		} else {
			ok(i18n.T("approle already enabled at auth/%s — lease TTL set to %s.", msg.p.AuthPath, msg.p.MountTTL))
		}
	case policyLoadedMsg:
		if msg.err != nil {
			return fail(i18n.T("load policy"), msg.err)
		}
		m.status = ""
		m.err = nil
		return m.openPolicyEditor(msg.name, msg.rules), nil, true
	case policySavedMsg:
		if msg.err != nil {
			return fail(i18n.T("save policy"), msg.err)
		}
		ok(i18n.T("Saved policy %s.", msg.name))
	case roleWrittenMsg:
		if msg.err != nil {
			return fail(i18n.T("write role"), msg.err)
		}
		ok(i18n.T("Role auth/%s/role/%s saved.", msg.p.AuthPath, msg.p.RoleName))
	case roleIDMsg:
		if msg.err != nil {
			return fail("role-id", msg.err)
		}
		m.approle.adoptResultsFor(msg.p)
		m.approle.roleID = msg.roleID
		ok(i18n.T("Read role-id."))
	case secretIDMsg:
		if msg.err != nil {
			return fail("secret-id", msg.err)
		}
		m.approle.adoptResultsFor(msg.p)
		m.approle.secretID = msg.secretID
		m.approle.login = nil
		if msg.roleID != "" {
			m.approle.roleID = msg.roleID
		}
		ok(i18n.T("New secret-id generated — save it now, it can't be read back later."))
	case loginTestMsg:
		if msg.err != nil {
			m.approle.login = nil
			return fail(i18n.T("test login"), msg.err)
		}
		m.approle.login = msg.res
		if msg.roleID != "" {
			m.approle.roleID = msg.roleID
		}
		if msg.res.Revoked {
			ok(i18n.T("AppRole login works."))
		} else {
			m.err = nil
			m.status = statusWarnStyle.Render(i18n.T("AppRole login works, but the test token could not be revoked."))
		}
	case appRoleSavedMsg:
		if msg.err != nil {
			return fail(i18n.T("save to KV"), msg.err)
		}
		ok(i18n.T("Saved credentials to %s/%s.", msg.mount, msg.path))
	default:
		return m, nil, false
	}
	return m, nil, true
}
