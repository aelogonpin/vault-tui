package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestLoggableKeyHidesTypedText(t *testing.T) {
	typed := loggableKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("hunter2")})
	if strings.Contains(typed, "hunter2") || typed != "<7 typed>" {
		t.Fatalf("typed text leaked into the debug log: %q", typed)
	}
	if got := loggableKey(tea.KeyMsg{Type: tea.KeyCtrlS}); got != `"ctrl+s"` {
		t.Fatalf("named keys should still be logged, got %s", got)
	}
}
