package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vmsilvamolina/yaktui/internal/addons"
)

func TestWindowResizeAppliesToAllExistingViews(t *testing.T) {
	c := newAddonTestClient(t, "default")
	m := NewModel(c, "/tmp/kubeconfig", []addons.Definition{clusterScopedOnlyDef()})
	m.describeView = NewDescribeModel("x", nil)
	// Docker views, logs and relations are still nil: resizing must skip them.

	newModel, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = newModel.(Model)

	wantW, wantH := 120-27, 40-7
	if m.podsView.width != wantW || m.podsView.height != wantH {
		t.Fatalf("pods view: want %dx%d, got %dx%d", wantW, wantH, m.podsView.width, m.podsView.height)
	}
	if m.eventsView.width != wantW {
		t.Fatalf("events view: want width %d, got %d", wantW, m.eventsView.width)
	}
	if am := m.addonModels[0]; am.width != wantW {
		t.Fatalf("addon view: want width %d, got %d", wantW, am.width)
	}
	if m.describeView.width != wantW {
		t.Fatalf("describe view: want width %d, got %d", wantW, m.describeView.width)
	}
}
