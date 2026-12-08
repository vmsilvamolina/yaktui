package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	corev1 "k8s.io/api/core/v1"
)

func manyLines(n int) string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = "line"
	}
	return strings.Join(lines, "\n")
}

var (
	ctrlD = tea.KeyMsg{Type: tea.KeyCtrlD}
	ctrlU = tea.KeyMsg{Type: tea.KeyCtrlU}
)

func TestDescribeViewHalfPageScroll(t *testing.T) {
	c := newAddonTestClient(t, "default")
	m := NewModel(c, "/tmp/kubeconfig", nil)
	m.connectionState = Connected
	m.focusedPanel = ContentPanel
	m.currentView = ViewDescribe
	m.describeView = NewDescribeModel("x", nil)
	m.describeView.viewport.SetContent(manyLines(200))

	newModel, _ := m.Update(ctrlD)
	m = newModel.(Model)
	down := m.describeView.viewport.YOffset
	if down == 0 {
		t.Fatal("expected ctrl+d to scroll describe view down")
	}

	newModel, _ = m.Update(ctrlU)
	m = newModel.(Model)
	if got := m.describeView.viewport.YOffset; got >= down {
		t.Fatalf("expected ctrl+u to scroll describe view up from %d, got %d", down, got)
	}
}

func TestLogsViewHalfPageScroll(t *testing.T) {
	c := newAddonTestClient(t, "default")
	m := NewModel(c, "/tmp/kubeconfig", nil)
	m.connectionState = Connected
	m.focusedPanel = ContentPanel
	m.currentView = ViewLogs
	m.logsView = NewLogsModel(c, &corev1.Pod{})
	m.logsView.viewport.SetContent(manyLines(200))

	newModel, _ := m.Update(ctrlD)
	m = newModel.(Model)
	down := m.logsView.viewport.YOffset
	if down == 0 {
		t.Fatal("expected ctrl+d to scroll logs view down")
	}

	newModel, _ = m.Update(ctrlU)
	m = newModel.(Model)
	if got := m.logsView.viewport.YOffset; got >= down {
		t.Fatalf("expected ctrl+u to scroll logs view up from %d, got %d", down, got)
	}
}

func TestContainerLogsViewHalfPageScroll(t *testing.T) {
	c := newAddonTestClient(t, "default")
	m := NewModel(c, "/tmp/kubeconfig", nil)
	m.connectionState = Connected
	m.focusedPanel = ContentPanel
	m.currentView = ViewLogs
	m.containerLogsView = NewContainerLogsModel(nil, "id", "title")
	m.containerLogsView.viewport.SetContent(manyLines(200))

	newModel, _ := m.Update(ctrlD)
	m = newModel.(Model)
	down := m.containerLogsView.viewport.YOffset
	if down == 0 {
		t.Fatal("expected ctrl+d to scroll container logs view down")
	}

	newModel, _ = m.Update(ctrlU)
	m = newModel.(Model)
	if got := m.containerLogsView.viewport.YOffset; got >= down {
		t.Fatalf("expected ctrl+u to scroll container logs view up from %d, got %d", down, got)
	}
}

func TestLogsFollowKeepsPositionWhenScrolledUp(t *testing.T) {
	m := NewLogsModel(nil, &corev1.Pod{})
	m.Update(LogsMsg{Logs: manyLines(200)})
	if !m.viewport.AtBottom() {
		t.Fatal("expected first load to land at the bottom")
	}

	m.Update(ctrlU)
	scrolled := m.viewport.YOffset

	m.Update(LogsMsg{Logs: manyLines(210)})
	if got := m.viewport.YOffset; got != scrolled {
		t.Fatalf("expected follow poll to keep offset %d while scrolled up, got %d", scrolled, got)
	}
}

func TestLogsFollowSticksToBottomWhenAtBottom(t *testing.T) {
	m := NewLogsModel(nil, &corev1.Pod{})
	m.Update(LogsMsg{Logs: manyLines(200)})
	m.Update(LogsMsg{Logs: manyLines(210)})
	if !m.viewport.AtBottom() {
		t.Fatal("expected follow poll to stay at the bottom when already there")
	}
}

func TestContainerLogsFollowKeepsPositionWhenScrolledUp(t *testing.T) {
	m := NewContainerLogsModel(nil, "id", "title")
	m.Update(LogsMsg{Logs: manyLines(200)})
	m.Update(ctrlU)
	scrolled := m.viewport.YOffset

	m.Update(LogsMsg{Logs: manyLines(210)})
	if got := m.viewport.YOffset; got != scrolled {
		t.Fatalf("expected follow poll to keep offset %d while scrolled up, got %d", scrolled, got)
	}
}
