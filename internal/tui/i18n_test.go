package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"vault-tui/internal/i18n"
	vaultpkg "vault-tui/internal/vault"
)

// TestSpanishUI renders the main screens with the Spanish catalog active.
func TestSpanishUI(t *testing.T) {
	i18n.Set(i18n.Spanish)
	defer i18n.Set(i18n.English)

	m := New(nil, vaultpkg.Config{})
	tm, _ := tea.Model(m).Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m = tm.(Model)

	view := m.View()
	for _, want := range []string{"Motores de secretos (KV)", "q salir", "a gestor de AppRole"} {
		if !strings.Contains(view, want) {
			t.Errorf("mounts screen: missing %q in\n%s", want, view)
		}
	}

	tm, _ = tea.Model(m).Update(key("a"))
	view = tm.(Model).View()
	for _, want := range []string{"Gestor de AppRole", "Cliente", "Ruta auth", "Generar secret-id nuevo", "ctrl+p elegir"} {
		if !strings.Contains(view, want) {
			t.Errorf("AppRole screen: missing %q in\n%s", want, view)
		}
	}

	// Labels of different widths stay aligned: the values (here the
	// placeholders) of the shortest and longest labels start in the same
	// column.
	col := map[string]int{}
	for _, line := range strings.Split(view, "\n") {
		for _, ph := range []string{"nombre del cliente", "2184h"} {
			if i := strings.Index(line, ph); i >= 0 {
				col[ph] = len([]rune(line[:i]))
			}
		}
	}
	if len(col) != 2 || col["nombre del cliente"] != col["2184h"] {
		t.Errorf("AppRole form values not aligned: %v\n%s", col, view)
	}

	tm, _ = tea.Model(tm.(Model)).Update(key("esc"))
	if got := tm.(Model).screen; got != screenMounts {
		t.Fatalf("esc should go back to mounts, got %v", got)
	}
}
