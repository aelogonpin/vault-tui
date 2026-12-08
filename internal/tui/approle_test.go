package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	vaultpkg "vault-tui/internal/vault"
)

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "ctrl+s":
		return tea.KeyMsg{Type: tea.KeyCtrlS}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func approleScreen(t *testing.T) Model {
	t.Helper()
	m := New(nil, vaultpkg.Config{})
	tm, _ := tea.Model(m).Update(key("a"))
	got := tm.(Model)
	if got.screen != screenAppRole {
		t.Fatalf("'a' on mounts should open the AppRole manager, got screen %v", got.screen)
	}
	return got
}

func TestAppRoleFieldsAcceptShortcutLetters(t *testing.T) {
	m := approleScreen(t)
	// 'q', 'm' and digits are shortcuts on the action rows; inside a field
	// they must just be typed.
	tm := typeString(t, tea.Model(m), "qm1acme")
	got := tm.(Model)
	if got.quitting {
		t.Fatal("typing 'q' in the client field must not quit")
	}
	if v := got.approle.inputs[fieldClient].Value(); v != "qm1acme" {
		t.Fatalf("client field = %q", v)
	}
	if got.approle.inputs[fieldRole].Placeholder != "eso-qm1acme" {
		t.Fatalf("role placeholder should follow the client, got %q", got.approle.inputs[fieldRole].Placeholder)
	}
}

func TestAppRoleActionsNeedClient(t *testing.T) {
	m := approleScreen(t)
	m.approle.setFocus(numAppRoleFields + actionRole)
	tm, cmd := tea.Model(m).Update(key("enter"))
	got := tm.(Model)
	if cmd != nil || got.screen != screenAppRole || !strings.Contains(got.status, "client") {
		t.Fatalf("action without a client should warn, got screen=%v status=%q", got.screen, got.status)
	}
	if got.approle.focus != fieldClient {
		t.Fatalf("focus should jump to the client field")
	}
}

func TestAppRoleSecretIDGoesThroughConfirm(t *testing.T) {
	m := approleScreen(t)
	tm := typeString(t, tea.Model(m), "acme")
	m = tm.(Model)
	m.approle.setFocus(numAppRoleFields) // first action row
	tm, _ = tea.Model(m).Update(key("5"))
	got := tm.(Model)
	if got.screen != screenConfirm || got.confirmAction == nil || got.confirmBack != screenAppRole {
		t.Fatalf("'5' should ask to confirm a new secret-id, got screen=%v", got.screen)
	}
	if !strings.Contains(got.confirmMessage, "auth/acme/role/eso-acme") {
		t.Fatalf("confirm message should name the role: %q", got.confirmMessage)
	}
}

func TestAppRoleTestAndSaveRequireSecretID(t *testing.T) {
	m := approleScreen(t)
	m = typeString(t, tea.Model(m), "acme").(Model)
	m.approle.setFocus(numAppRoleFields)
	for _, k := range []string{"6", "7"} {
		tm, cmd := tea.Model(m).Update(key(k))
		got := tm.(Model)
		if cmd != nil || got.screen != screenAppRole || !strings.Contains(got.status, "secret-id") {
			t.Fatalf("action %s without a secret-id should warn, got screen=%v status=%q", k, got.screen, got.status)
		}
	}
}

func TestAppRoleSaveFlow(t *testing.T) {
	m := approleScreen(t)
	m = typeString(t, tea.Model(m), "acme").(Model)
	m.mounts = []vaultpkg.Mount{{Path: "acme/", Version: "2"}}
	p := m.approle.params()

	tm, _ := tea.Model(m).Update(secretIDMsg{p: p, secretID: &vaultpkg.SecretID{SecretID: "s3cr3t", Accessor: "acc"}, roleID: "rid"})
	m = tm.(Model)
	if strings.Contains(m.View(), "s3cr3t") {
		t.Fatal("secret_id must be masked until 'm'")
	}
	m.approle.setFocus(numAppRoleFields)
	m = mustUpdate(m, key("m"))
	if !strings.Contains(m.View(), "s3cr3t") {
		t.Fatal("'m' should reveal the secret_id")
	}

	m = mustUpdate(m, key("7"))
	if m.screen != screenAppRoleSave {
		t.Fatalf("expected save prompt, got %v", m.screen)
	}
	if v := m.approle.saveInput.Value(); v != "acme/sistemas/approle" {
		t.Fatalf("suggested path = %q", v)
	}
	m = mustUpdate(m, key("enter"))
	if m.screen != screenConfirm || !strings.Contains(m.confirmMessage, "acme/sistemas/approle") {
		t.Fatalf("expected confirm for acme/sistemas/approle, got screen=%v msg=%q", m.screen, m.confirmMessage)
	}
	m = mustUpdate(m, key("esc"))
	if m.screen != screenAppRole {
		t.Fatalf("cancelling the confirm should go back to the manager, got %v", m.screen)
	}
}

func TestAppRoleResultsResetOnRoleChange(t *testing.T) {
	m := approleScreen(t)
	m = typeString(t, tea.Model(m), "acme").(Model)
	p := m.approle.params()
	m = mustUpdate(m, secretIDMsg{p: p, secretID: &vaultpkg.SecretID{SecretID: "x"}, roleID: "rid"})

	other := p
	other.RoleName = "eso-other"
	m = mustUpdate(m, roleIDMsg{p: other, roleID: "rid2"})
	if m.approle.secretID != nil || m.approle.roleID != "rid2" {
		t.Fatalf("a result for another role must drop the old secret-id, got %+v", m.approle)
	}
}

func TestPolicyEditorStartsFromTemplate(t *testing.T) {
	m := approleScreen(t)
	m = typeString(t, tea.Model(m), "acme").(Model)
	m = mustUpdate(m, policyLoadedMsg{name: "acme", rules: ""})
	if m.screen != screenPolicy || !m.approle.policyNew {
		t.Fatalf("missing policy should open the editor on the template, screen=%v", m.screen)
	}
	if !strings.Contains(m.approle.policyInput.Value(), `path "auth/acme/role/eso-acme/secret-id"`) {
		t.Fatalf("template not rendered for acme:\n%s", m.approle.policyInput.Value())
	}
	_, cmd := tea.Model(m).Update(key("ctrl+s"))
	if cmd == nil {
		t.Fatal("ctrl+s should return the save command")
	}

	m = mustUpdate(m, policyLoadedMsg{name: "acme", rules: "path \"x\" {}"})
	if m.approle.policyNew || m.approle.policyInput.Value() != "path \"x\" {}" {
		t.Fatal("an existing policy must be loaded as-is, not replaced by the template")
	}
}

func TestSplitKVPath(t *testing.T) {
	mounts := []vaultpkg.Mount{{Path: "acme/", Version: "2"}, {Path: "acme/nested/", Version: "2"}, {Path: "old/", Version: "1"}}
	cases := []struct {
		in, mount, path string
		ok              bool
	}{
		{"acme/sistemas/approle", "acme", "sistemas/approle", true},
		{"/acme/nested/x/", "acme/nested", "x", true},
		{"old/x", "", "", false},  // KV v1
		{"acme", "", "", false},   // no path
		{"nope/x", "", "", false}, // unknown mount
	}
	for _, c := range cases {
		mt, p, ok := vaultpkg.SplitKVPath(mounts, c.in)
		if mt != c.mount || p != c.path || ok != c.ok {
			t.Errorf("SplitKVPath(%q) = %q, %q, %v", c.in, mt, p, ok)
		}
	}
}

func mustUpdate(m Model, msg tea.Msg) Model {
	tm, _ := tea.Model(m).Update(msg)
	return tm.(Model)
}

func TestBuildClientItems(t *testing.T) {
	items := buildClientItems(
		[]vaultpkg.Mount{{Path: "zeta/", Version: "2"}, {Path: "acme/", Version: "2"}, {Path: "legacy/", Version: "1"}},
		[]string{"acme", "solo-approle"},
	)
	want := []clientItem{
		{name: "acme", kv: true, approle: true},
		{name: "solo-approle", approle: true},
		{name: "zeta", kv: true},
	}
	if len(items) != len(want) {
		t.Fatalf("got %+v", items)
	}
	for i := range want {
		if items[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, items[i], want[i])
		}
	}
}

func TestClientPickerFlow(t *testing.T) {
	m := approleScreen(t)
	m = typeString(t, tea.Model(m), "old").(Model)
	m.approle.inputs[fieldAuthPath].SetValue("custom-auth")
	m.approle.inputs[fieldTTL].SetValue("720h")

	tm, cmd := tea.Model(m).Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m = tm.(Model)
	if cmd == nil {
		t.Fatal("ctrl+p should load the clients")
	}
	if m.approle.inputs[fieldClient].Value() != "old" {
		t.Fatal("ctrl+p must not be typed into the field")
	}

	m = mustUpdate(m, clientsLoadedMsg{
		mounts:   []vaultpkg.Mount{{Path: "acme/", Version: "2"}, {Path: "old/", Version: "2"}},
		approles: []string{"acme"},
	})
	if m.screen != screenClientPicker {
		t.Fatalf("expected picker screen, got %v", m.screen)
	}
	if it := m.approle.picker.SelectedItem().(clientItem); it.name != "old" {
		t.Fatalf("picker should preselect the current client, got %q", it.name)
	}

	m = mustUpdate(m, key("esc"))
	if m.screen != screenAppRole || m.approle.inputs[fieldClient].Value() != "old" {
		t.Fatal("esc should go back without changing the client")
	}

	m = mustUpdate(m, clientsLoadedMsg{mounts: []vaultpkg.Mount{{Path: "acme/", Version: "2"}, {Path: "old/", Version: "2"}}})
	m = mustUpdate(m, tea.KeyMsg{Type: tea.KeyUp})
	m = mustUpdate(m, key("enter"))
	p := m.approle.params()
	if m.screen != screenAppRole || p.Client != "acme" {
		t.Fatalf("expected client acme on the manager, got screen=%v client=%q", m.screen, p.Client)
	}
	if p.AuthPath != "acme" {
		t.Errorf("override for the old client must be cleared, auth path = %q", p.AuthPath)
	}
	if p.TTL != "720h" {
		t.Errorf("TTL should be kept, got %q", p.TTL)
	}
	if m.approle.onField() {
		t.Error("after picking, focus should land on the actions")
	}
}

func TestClientPickerEmpty(t *testing.T) {
	m := approleScreen(t)
	m = mustUpdate(m, clientsLoadedMsg{})
	if m.screen != screenAppRole || !strings.Contains(m.status, "No KV") {
		t.Fatalf("no clients should stay on the manager with a hint, got screen=%v status=%q", m.screen, m.status)
	}
}
