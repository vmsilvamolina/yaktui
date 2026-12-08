package tui

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func newEmptyStateModel(t *testing.T, resource ResourceType) Model {
	t.Helper()
	c := newAddonTestClient(t, "default")
	m := NewModel(c, "/tmp/kubeconfig", nil)
	m.connectionState = Connected
	m.currentView = ViewList
	m.currentResource = resource
	return m
}

func TestEmptyStateHidesWhileLoading(t *testing.T) {
	m := newEmptyStateModel(t, ResourcePods)

	content, _ := m.renderListContent()
	if strings.Contains(content, "No Pods") {
		t.Fatalf("expected loading view before first fetch, got %q", content)
	}
}

func TestEmptyStateSuggestsAllNamespaces(t *testing.T) {
	m := newEmptyStateModel(t, ResourcePods)
	m.podsView.Update(PodsMsg{Pods: nil})

	content, count := m.renderListContent()
	if count != 0 {
		t.Fatalf("expected count 0, got %d", count)
	}
	want := "No Pods found in namespace default — press 'a' for all namespaces"
	if !strings.Contains(content, want) {
		t.Fatalf("expected %q in %q", want, content)
	}
}

func TestEmptyStateAllNamespacesOmitsHint(t *testing.T) {
	m := newEmptyStateModel(t, ResourcePods)
	m.showAllNamespaces = true
	m.podsView.Update(PodsMsg{Pods: nil})

	if got := m.emptyStateMessage(); got != "No Pods found" {
		t.Fatalf("expected plain message in all-namespaces mode, got %q", got)
	}
}

func TestEmptyStateClusterScopedOmitsHint(t *testing.T) {
	m := newEmptyStateModel(t, ResourceNodes)

	if got := m.emptyStateMessage(); got != "No Nodes found" {
		t.Fatalf("expected plain message for cluster-scoped resource, got %q", got)
	}
}

func TestEmptyStateWithFilterSuggestsClearing(t *testing.T) {
	m := newEmptyStateModel(t, ResourcePods)
	m.podsView.Update(PodsMsg{Pods: []corev1.Pod{
		{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"}},
	}})
	m.filterQuery = "zzz"
	m.podsView.SetFilter("zzz")

	content, _ := m.renderListContent()
	want := "No Pods match /zzz — press esc to clear the filter"
	if !strings.Contains(content, want) {
		t.Fatalf("expected %q in %q", want, content)
	}
}

func TestEmptyStateNotShownWithResults(t *testing.T) {
	m := newEmptyStateModel(t, ResourcePods)
	m.podsView.Update(PodsMsg{Pods: []corev1.Pod{
		{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"}},
	}})

	content, count := m.renderListContent()
	if count != 1 {
		t.Fatalf("expected count 1, got %d", count)
	}
	if strings.Contains(content, "No Pods") {
		t.Fatalf("did not expect empty state with results, got %q", content)
	}
}
