package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var delKey = tea.KeyMsg{Type: tea.KeyDelete}

func newDeleteTestModel(t *testing.T) Model {
	t.Helper()
	c := newAddonTestClient(t, "default")
	m := NewModel(c, "/tmp/kubeconfig", nil)
	m.connectionState = Connected
	m.focusedPanel = ContentPanel
	m.currentView = ViewList
	m.currentResource = ResourcePods
	m.showAllNamespaces = true
	m.podsView.SetShowAllNamespaces(true)
	m.podsView.Update(PodsMsg{Pods: []corev1.Pod{
		{ObjectMeta: metav1.ObjectMeta{Name: "redis-0", Namespace: "staging"}},
	}})
	return m
}

func TestDeletePodConfirmCapturesNamespace(t *testing.T) {
	m := newDeleteTestModel(t)

	newModel, _ := m.Update(delKey)
	m = newModel.(Model)

	if !m.confirmDelete {
		t.Fatal("expected delete confirmation to open")
	}
	if m.confirmDeleteKind != "pod" || m.confirmDeleteNamespace != "staging" || m.confirmDeleteTarget != "redis-0" {
		t.Fatalf("unexpected confirm target: kind=%q ns=%q name=%q",
			m.confirmDeleteKind, m.confirmDeleteNamespace, m.confirmDeleteTarget)
	}
	if !strings.Contains(m.renderStatusBar(), "staging/redis-0") {
		t.Fatal("expected confirmation bar to show namespace/name")
	}
}

func TestDeletePodConfirmIgnoresStaleContainerKind(t *testing.T) {
	m := newDeleteTestModel(t)
	// Leftover state from a Docker-mode container removal.
	m.confirmDeleteKind = "container"
	m.confirmDeleteLabel = "old-container"

	newModel, _ := m.Update(delKey)
	m = newModel.(Model)

	if m.confirmDeleteKind != "pod" {
		t.Fatalf("expected kind reset to pod, got %q", m.confirmDeleteKind)
	}
}

func TestDeleteConfirmResetsStateAfterAnswer(t *testing.T) {
	for _, answer := range []string{"y", "n"} {
		m := newDeleteTestModel(t)
		newModel, _ := m.Update(delKey)
		m = newModel.(Model)

		newModel, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(answer)})
		m = newModel.(Model)

		if m.confirmDelete || m.confirmDeleteKind != "" || m.confirmDeleteTarget != "" ||
			m.confirmDeleteNamespace != "" || m.confirmDeleteLabel != "" {
			t.Fatalf("answer %q: expected confirm state cleared, got kind=%q target=%q ns=%q label=%q",
				answer, m.confirmDeleteKind, m.confirmDeleteTarget, m.confirmDeleteNamespace, m.confirmDeleteLabel)
		}
		if answer == "y" && cmd == nil {
			t.Fatal("expected a delete command after confirming")
		}
	}
}
