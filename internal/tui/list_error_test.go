package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vmsilvamolina/yaktui/internal/addons"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var errForbidden = errors.New(`pods is forbidden: User "dev" cannot list resource "pods"`)

func newListErrorModel(t *testing.T, defs ...addons.Definition) Model {
	t.Helper()
	c := newAddonTestClient(t, "default")
	m := NewModel(c, "/tmp/kubeconfig", defs)
	m.connectionState = Connected
	m.focusedPanel = ContentPanel
	m.currentView = ViewList
	m.currentResource = ResourcePods
	return m
}

func TestListErrorReplacesLoadingForever(t *testing.T) {
	m := newListErrorModel(t)

	newModel, _ := m.Update(ErrorMsg{Err: errForbidden, Scoped: true, Resource: ResourcePods})
	m = newModel.(Model)

	content, _ := m.renderListContent()
	for _, want := range []string{"Failed to load Pods", "forbidden", "press 'r' to retry"} {
		if !strings.Contains(content, want) {
			t.Fatalf("expected %q in %q", want, content)
		}
	}
}

func TestListErrorOnlyAffectsItsResource(t *testing.T) {
	m := newListErrorModel(t)

	newModel, _ := m.Update(ErrorMsg{Err: errForbidden, Scoped: true, Resource: ResourceSecrets})
	m = newModel.(Model)

	if content, _ := m.renderListContent(); strings.Contains(content, "Failed to load") {
		t.Fatalf("pods view should not show the secrets error, got %q", content)
	}
}

func TestUnscopedErrorDoesNotMarkList(t *testing.T) {
	m := newListErrorModel(t)

	// Background all-namespaces preload failing must not break the visible list.
	newModel, _ := m.Update(ErrorMsg{Err: errForbidden})
	m = newModel.(Model)

	if content, _ := m.renderListContent(); strings.Contains(content, "Failed to load") {
		t.Fatalf("unscoped error should not replace the list, got %q", content)
	}
}

func TestListErrorClearedByManualRefresh(t *testing.T) {
	m := newListErrorModel(t)
	newModel, _ := m.Update(ErrorMsg{Err: errForbidden, Scoped: true, Resource: ResourcePods})
	m = newModel.(Model)

	newModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = newModel.(Model)

	if content, _ := m.renderListContent(); strings.Contains(content, "Failed to load") {
		t.Fatalf("expected retry to go back to loading, got %q", content)
	}
}

func TestListErrorHiddenOnceDataLoads(t *testing.T) {
	m := newListErrorModel(t)
	newModel, _ := m.Update(ErrorMsg{Err: errForbidden, Scoped: true, Resource: ResourcePods})
	m = newModel.(Model)

	m.podsView.Update(PodsMsg{Pods: []corev1.Pod{
		{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"}},
	}})

	content, count := m.renderListContent()
	if count != 1 || strings.Contains(content, "Failed to load") {
		t.Fatalf("expected loaded data to win over a stale error, got count=%d content=%q", count, content)
	}
}

func TestAddonListErrorResolvedByName(t *testing.T) {
	def := clusterScopedOnlyDef()
	m := newListErrorModel(t, def)
	m.currentResource = m.addonByName[def.Name]

	newModel, _ := m.Update(ErrorMsg{Err: errForbidden, Scoped: true, Addon: def.Name})
	m = newModel.(Model)

	content, _ := m.renderListContent()
	if !strings.Contains(content, "Failed to load "+def.DisplayName) {
		t.Fatalf("expected addon error view, got %q", content)
	}
}
