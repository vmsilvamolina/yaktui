package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	dockersystem "github.com/docker/docker/api/types/system"
	"github.com/vmsilvamolina/yaktui/internal/addons"
	"github.com/vmsilvamolina/yaktui/internal/client"
	"github.com/vmsilvamolina/yaktui/internal/dockerclient"
	appsv1 "k8s.io/api/apps/v1"
)

// Panel represents which panel is focused
type Panel int

const (
	SidebarPanel Panel = iota
	ContentPanel
)

// ResourceType represents the type of Kubernetes resource
type ResourceType int

const (
	ResourcePods ResourceType = iota
	ResourceDeployments
	ResourceServices
	ResourceConfigMaps
	ResourceSecrets
	ResourceNamespaces
	ResourceNodes
	ResourceStatefulSets
	ResourceDaemonSets
	ResourceEvents
	ResourceContainers
	ResourceImages
	ResourceVolumes
	ResourceNetworks
)

func (r ResourceType) String() string {
	return [...]string{
		"Pods",
		"Deployments",
		"Services",
		"ConfigMaps",
		"Secrets",
		"Namespaces",
		"Nodes",
		"StatefulSets",
		"DaemonSets",
		"Events",
		"Containers",
		"Images",
		"Volumes",
		"Networks",
	}[r]
}

// k8sResourceTypes lists the sidebar resources shown in Kubernetes mode.
var k8sResourceTypes = []ResourceType{
	ResourcePods,
	ResourceDeployments,
	ResourceStatefulSets,
	ResourceDaemonSets,
	ResourceServices,
	ResourceConfigMaps,
	ResourceSecrets,
	ResourceNamespaces,
	ResourceNodes,
	ResourceEvents,
}

// dockerResourceTypes lists the sidebar resources shown in Docker mode.
var dockerResourceTypes = []ResourceType{
	ResourceContainers,
	ResourceImages,
	ResourceVolumes,
	ResourceNetworks,
}

// Backend represents which system the TUI is currently browsing
type Backend int

const (
	BackendKubernetes Backend = iota
	BackendDocker
)

// resourceAddonBase is the first ResourceType id assigned to addon resources
// (see internal/addons), keeping them out of the fixed built-in enum range
// above so new addons never require changes to this file.
const resourceAddonBase ResourceType = 1000

// View represents the current view state
type View int

const (
	ViewList View = iota
	ViewRelations
	ViewLogs
	ViewDescribe
)

// ConnectionState represents the connection status
type ConnectionState int

const (
	Connecting ConnectionState = iota
	Connected
	ConnectionFailed
)

// Model is the main application model
type Model struct {
	client *client.Client
	keys   KeyMap
	width  int
	height int
	ready  bool

	// Connection state
	connectionState ConnectionState
	connectionError error
	kubeconfig      string
	clusterInfo     client.ClusterInfo

	// Panels
	focusedPanel Panel

	// Sidebar state
	sidebarItems    []ResourceType
	sidebarSelected int

	// Content state
	currentResource ResourceType
	currentView     View

	// Global namespace filter
	showAllNamespaces bool

	// Resource views
	podsView         *PodsModel
	deploymentsView  *DeploymentsModel
	servicesView     *ServicesModel
	configmapsView   *ConfigMapsModel
	secretsView      *SecretsModel
	namespacesView   *NamespacesModel
	nodesView        *NodesModel
	statefulSetsView *StatefulSetsModel
	daemonSetsView   *DaemonSetsModel

	eventsView *EventsModel

	// Addon views (CRD resources, see internal/addons)
	addonModels []*AddonModel
	addonByType map[ResourceType]*AddonModel
	addonByName map[string]ResourceType

	// Docker backend
	backend        Backend
	dockerClient   *dockerclient.Client // nil until first switch to Docker mode
	dockerInfo     dockersystem.Info
	containersView *ContainersModel
	imagesView     *ImagesModel
	volumesView    *VolumesModel
	networksView   *NetworksModel

	// Special views
	relationsView     *RelationsModel
	logsView          *LogsModel
	containerLogsView *ContainerLogsModel
	describeView      *DescribeModel

	// Delete confirmation
	confirmDelete          bool
	confirmDeleteTarget    string
	confirmDeleteNamespace string // pods only: namespace of confirmDeleteTarget
	confirmDeleteKind      string // "pod" | "container"
	confirmDeleteLabel     string // display text, e.g. "ns/pod" or container name (target may be an ID)

	// Search/filter
	filterMode  bool
	filterQuery string

	// Command palette
	commandMode    bool
	commandInput   string
	commandMatches []commandMatch

	// Context switch
	contextMode     bool
	contexts        []string
	contextCurrent  string
	contextSelected int

	// Help overlay
	showHelp bool

	// Status
	statusMessage string
	err           error
	// listErrors holds the last fetch error per list, shown while that list
	// has never loaded. Cleared on manual refresh and context switch.
	listErrors map[ResourceType]error
}

type commandMatch struct {
	label    string
	resource ResourceType
}

var paletteAliases = []struct {
	alias    string
	resource ResourceType
}{
	{"pod", ResourcePods},
	{"pods", ResourcePods},
	{"deploy", ResourceDeployments},
	{"deployment", ResourceDeployments},
	{"deployments", ResourceDeployments},
	{"svc", ResourceServices},
	{"service", ResourceServices},
	{"services", ResourceServices},
	{"cm", ResourceConfigMaps},
	{"configmap", ResourceConfigMaps},
	{"configmaps", ResourceConfigMaps},
	{"secret", ResourceSecrets},
	{"secrets", ResourceSecrets},
	{"ns", ResourceNamespaces},
	{"namespace", ResourceNamespaces},
	{"namespaces", ResourceNamespaces},
	{"node", ResourceNodes},
	{"nodes", ResourceNodes},
	{"sts", ResourceStatefulSets},
	{"statefulset", ResourceStatefulSets},
	{"statefulsets", ResourceStatefulSets},
	{"ds", ResourceDaemonSets},
	{"daemonset", ResourceDaemonSets},
	{"daemonsets", ResourceDaemonSets},
	{"event", ResourceEvents},
	{"events", ResourceEvents},
}

// addonAlias pairs a match-trigger alias with the commandMatch to emit when
// that alias matches — used for addon resources, whose displayed label
// (Definition.DisplayName) may differ from every alias that triggers it.
type addonAlias struct {
	alias string
	match commandMatch
}

func matchPalette(input string, extra []addonAlias) []commandMatch {
	if input == "" {
		return nil
	}
	lower := strings.ToLower(input)
	seen := map[ResourceType]bool{}
	var matches []commandMatch
	for _, a := range paletteAliases {
		if strings.HasPrefix(a.alias, lower) && !seen[a.resource] {
			seen[a.resource] = true
			matches = append(matches, commandMatch{label: a.resource.String(), resource: a.resource})
		}
	}
	for _, e := range extra {
		if strings.HasPrefix(strings.ToLower(e.alias), lower) && !seen[e.match.resource] {
			seen[e.match.resource] = true
			matches = append(matches, e.match)
		}
	}
	return matches
}

// NewModel creates a new application model. activeAddons are the addon
// definitions (see internal/addons) already filtered down to the ones that
// should be shown, e.g. via addons.ActivateDefinitions.
func NewModel(c *client.Client, kubeconfig string, activeAddons []addons.Definition) Model {
	sidebarItems := append([]ResourceType{}, k8sResourceTypes...)
	addonModels := make([]*AddonModel, 0, len(activeAddons))
	addonByType := make(map[ResourceType]*AddonModel, len(activeAddons))
	addonByName := make(map[string]ResourceType, len(activeAddons))

	for i, def := range activeAddons {
		rt := resourceAddonBase + ResourceType(i)
		am := NewAddonModel(def, c)
		addonModels = append(addonModels, am)
		addonByType[rt] = am
		addonByName[def.Name] = rt
		sidebarItems = append(sidebarItems, rt)
	}

	return Model{
		listErrors:       map[ResourceType]error{},
		client:           c,
		keys:             DefaultKeyMap,
		kubeconfig:       kubeconfig,
		connectionState:  Connecting,
		focusedPanel:     ContentPanel,
		sidebarItems:     sidebarItems,
		sidebarSelected:  0,
		currentResource:  ResourcePods,
		currentView:      ViewList,
		podsView:         NewPodsModel(c),
		deploymentsView:  NewDeploymentsModel(c),
		servicesView:     NewServicesModel(c),
		configmapsView:   NewConfigMapsModel(c),
		secretsView:      NewSecretsModel(c),
		namespacesView:   NewNamespacesModel(c),
		nodesView:        NewNodesModel(c),
		statefulSetsView: NewStatefulSetsModel(c),
		daemonSetsView:   NewDaemonSetsModel(c),
		eventsView:       NewEventsModel(c),
		addonModels:      addonModels,
		addonByType:      addonByType,
		addonByName:      addonByName,
	}
}

// resourceLabel returns the display name for r, whether it's a built-in
// ResourceType or an addon ResourceType (>= resourceAddonBase).
func (m Model) resourceLabel(r ResourceType) string {
	if r < resourceAddonBase {
		return r.String()
	}
	if am, ok := m.addonByType[r]; ok {
		return am.def.DisplayName
	}
	return "Unknown"
}

// addonPaletteMatches builds command-palette aliases for active addons, to
// be merged with the static paletteAliases-derived matches.
func (m Model) addonPaletteMatches() []addonAlias {
	var extra []addonAlias
	for rt, am := range m.addonByType {
		match := commandMatch{label: am.def.DisplayName, resource: rt}
		extra = append(extra, addonAlias{alias: am.def.DisplayName, match: match})
		for _, alias := range am.def.Aliases {
			extra = append(extra, addonAlias{alias: alias, match: match})
		}
	}
	return extra
}

// Init implements tea.Model
func (m Model) Init() tea.Cmd {
	// First check connection, then load resources
	return tea.Batch(
		m.checkConnection,
		tea.EnterAltScreen,
	)
}

func tickCmd() tea.Cmd {
	return tea.Tick(30*time.Second, func(t time.Time) tea.Msg {
		return TickMsg{}
	})
}

// checkConnection verifies the connection to the cluster
func (m Model) checkConnection() tea.Msg {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := m.client.CheckConnection(ctx); err != nil {
		return ConnectionResultMsg{Connected: false, Err: err}
	}
	return ConnectionResultMsg{Connected: true}
}

func (m Model) fetchServerVersion() tea.Msg {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	version, err := m.client.FetchServerVersion(ctx)
	if err != nil {
		return ClusterInfoMsg{}
	}
	return ClusterInfoMsg{Version: version}
}

// loadAllResources loads all resources after successful connection
func (m Model) loadAllResources() tea.Cmd {
	cmds := []tea.Cmd{
		m.podsView.Init(),
		m.podsView.InitAllNamespaces(),
		m.deploymentsView.Init(),
		m.deploymentsView.InitAllNamespaces(),
		m.servicesView.Init(),
		m.servicesView.InitAllNamespaces(),
		m.configmapsView.Init(),
		m.configmapsView.InitAllNamespaces(),
		m.secretsView.Init(),
		m.secretsView.InitAllNamespaces(),
		m.namespacesView.Init(),
		m.nodesView.Init(),
		m.statefulSetsView.Init(),
		m.statefulSetsView.InitAllNamespaces(),
		m.daemonSetsView.Init(),
		m.daemonSetsView.InitAllNamespaces(),
		m.eventsView.Init(),
		m.eventsView.InitAllNamespaces(),
	}
	for _, am := range m.addonModels {
		cmds = append(cmds, am.Init(), am.InitAllNamespaces())
	}
	return tea.Batch(cmds...)
}

// ConnectionResultMsg is sent when connection check completes
type ConnectionResultMsg struct {
	Connected bool
	Err       error
}

// Update implements tea.Model
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		// Confirmation modal intercepts all keys
		if m.confirmDelete {
			switch msg.String() {
			case "y", "Y":
				kind, target, ns, label := m.confirmDeleteKind, m.confirmDeleteTarget, m.confirmDeleteNamespace, m.confirmDeleteLabel
				m.clearDeleteConfirm()
				if kind == "container" {
					return m, m.removeContainer(target, label)
				}
				return m, m.deletePod(ns, target)
			case "n", "N", "esc":
				m.clearDeleteConfirm()
			}
			return m, nil
		}

		// Filter mode intercepts input
		if m.filterMode {
			switch msg.String() {
			case "esc":
				m.filterMode = false
				m.filterQuery = ""
				m.setFilterOnCurrentView()
			case "enter":
				m.filterMode = false
			case "backspace", "ctrl+h":
				if len(m.filterQuery) > 0 {
					runes := []rune(m.filterQuery)
					m.filterQuery = string(runes[:len(runes)-1])
					m.setFilterOnCurrentView()
				}
			default:
				if key.Matches(msg, m.keys.Up) || key.Matches(msg, m.keys.Down) {
					return m.updateCurrentView(msg)
				}
				if len(msg.Runes) > 0 {
					m.filterQuery += string(msg.Runes)
					m.setFilterOnCurrentView()
				}
			}
			return m, nil
		}

		// Help overlay — ? toggles, esc closes, ctrl+c still quits
		if key.Matches(msg, m.keys.Help) {
			m.showHelp = !m.showHelp
			return m, nil
		}
		if m.showHelp {
			if key.Matches(msg, m.keys.Back) {
				m.showHelp = false
			} else if key.Matches(msg, m.keys.Quit) {
				return m, tea.Quit
			}
			return m, nil
		}

		// Command palette intercepts input
		if m.commandMode {
			switch msg.String() {
			case "esc":
				m.commandMode = false
				m.commandInput = ""
				m.commandMatches = nil
			case "enter":
				if len(m.commandMatches) > 0 {
					resource := m.commandMatches[0].resource
					m.commandMode = false
					m.commandInput = ""
					m.commandMatches = nil
					return m.navigateToResource(resource)
				}
				m.commandMode = false
				m.commandInput = ""
				m.commandMatches = nil
			case "backspace", "ctrl+h":
				if len(m.commandInput) > 0 {
					runes := []rune(m.commandInput)
					m.commandInput = string(runes[:len(runes)-1])
					m.commandMatches = matchPalette(m.commandInput, m.addonPaletteMatches())
				}
			default:
				if len(msg.Runes) > 0 {
					m.commandInput += string(msg.Runes)
					m.commandMatches = matchPalette(m.commandInput, m.addonPaletteMatches())
				}
			}
			return m, nil
		}

		// Context switch modal intercepts navigation
		if m.contextMode {
			switch {
			case key.Matches(msg, m.keys.Quit):
				return m, tea.Quit
			case key.Matches(msg, m.keys.Back):
				m.contextMode = false
				m.contexts = nil
			case key.Matches(msg, m.keys.Up):
				if m.contextSelected > 0 {
					m.contextSelected--
				}
			case key.Matches(msg, m.keys.Down):
				if m.contextSelected < len(m.contexts)-1 {
					m.contextSelected++
				}
			case key.Matches(msg, m.keys.Enter):
				if m.contextSelected < len(m.contexts) {
					chosen := m.contexts[m.contextSelected]
					return m, m.switchContext(chosen)
				}
			}
			return m, nil
		}

		// Global keys
		if key.Matches(msg, m.keys.Quit) {
			return m, tea.Quit
		}

		// Retry connection on 'r' when connection failed
		if m.connectionState == ConnectionFailed && msg.String() == "r" {
			m.connectionState = Connecting
			m.connectionError = nil
			return m, m.checkConnection
		}

		// Don't process other keys if not connected
		if m.connectionState != Connected {
			return m, nil
		}

		// Toggle between Kubernetes and Docker mode
		if key.Matches(msg, m.keys.BackendSwitch) && m.currentView == ViewList {
			return m, m.toggleBackend
		}

		// Global toggle for all namespaces
		if key.Matches(msg, m.keys.AllNS) && m.currentView == ViewList && m.backend == BackendKubernetes {
			m.showAllNamespaces = !m.showAllNamespaces
			// Propagate to all views - they will use cache if available
			m.podsView.SetShowAllNamespaces(m.showAllNamespaces)
			m.deploymentsView.SetShowAllNamespaces(m.showAllNamespaces)
			m.servicesView.SetShowAllNamespaces(m.showAllNamespaces)
			m.configmapsView.SetShowAllNamespaces(m.showAllNamespaces)
			m.secretsView.SetShowAllNamespaces(m.showAllNamespaces)
			m.statefulSetsView.SetShowAllNamespaces(m.showAllNamespaces)
			m.daemonSetsView.SetShowAllNamespaces(m.showAllNamespaces)
			m.eventsView.SetShowAllNamespaces(m.showAllNamespaces)
			for _, am := range m.addonModels {
				am.SetShowAllNamespaces(m.showAllNamespaces)
			}
			// No need to fetch again - SetShowAllNamespaces uses cached data
			return m, nil
		}

		// Context switch
		if key.Matches(msg, m.keys.ContextSwitch) && m.currentView == ViewList && m.backend == BackendKubernetes {
			return m, m.fetchContexts
		}

		// Manual refresh of the active resource view (the auto-tick is 30s)
		if key.Matches(msg, m.keys.Refresh) && m.currentView == ViewList {
			delete(m.listErrors, m.currentResource)
			newModel, cmd := m.refreshCurrentView()
			m = newModel.(Model)
			m.statusMessage = "refreshing " + m.resourceLabel(m.currentResource)
			return m, tea.Batch(cmd, clearStatusCmd())
		}

		// Handle based on current view
		if m.currentView == ViewLogs && m.containerLogsView != nil {
			if key.Matches(msg, m.keys.Back) {
				m.containerLogsView.Cancel()
				m.currentView = ViewList
				m.containerLogsView = nil
				return m, nil
			}
			newLogsView, cmd := m.containerLogsView.Update(msg)
			m.containerLogsView = newLogsView.(*ContainerLogsModel)
			return m, cmd
		}

		if m.currentView == ViewLogs && m.logsView != nil {
			if key.Matches(msg, m.keys.Back) {
				m.logsView.Cancel()
				m.currentView = ViewList
				m.logsView = nil
				return m, nil
			}
			newLogsView, cmd := m.logsView.Update(msg)
			m.logsView = newLogsView.(*LogsModel)
			return m, cmd
		}

		if m.currentView == ViewDescribe && m.describeView != nil {
			if key.Matches(msg, m.keys.Back) {
				m.currentView = ViewList
				m.describeView = nil
				return m, nil
			}
			newView, cmd := m.describeView.Update(msg)
			m.describeView = newView.(*DescribeModel)
			return m, cmd
		}

		if m.currentView == ViewRelations && m.relationsView != nil {
			if key.Matches(msg, m.keys.Back) {
				m.currentView = ViewList
				m.relationsView = nil
				return m, nil
			}
			// Handle logs from relations view
			if key.Matches(msg, m.keys.Logs) || key.Matches(msg, m.keys.Enter) {
				if pod := m.relationsView.GetSelectedPod(); pod != nil {
					m.logsView = NewLogsModel(m.client, pod)
					m.logsView.SetSize(m.width-27, m.height-7)
					m.currentView = ViewLogs
					return m, m.logsView.Init()
				}
			}
			newRelView, cmd := m.relationsView.Update(msg)
			m.relationsView = newRelView.(*RelationsModel)
			return m, cmd
		}

		// Panel switching
		if key.Matches(msg, m.keys.Tab) {
			if m.focusedPanel == SidebarPanel {
				m.focusedPanel = ContentPanel
			} else {
				m.focusedPanel = SidebarPanel
			}
			return m, nil
		}

		if m.focusedPanel == SidebarPanel {
			return m.updateSidebar(msg)
		}

		return m.updateContent(msg)

	case ConnectionResultMsg:
		if msg.Connected {
			m.connectionState = Connected
			m.clusterInfo = m.client.GetClusterInfo()
			return m, tea.Batch(m.loadAllResources(), tickCmd(), m.fetchServerVersion)
		} else {
			m.connectionState = ConnectionFailed
			m.connectionError = msg.Err
			return m, nil
		}

	case ClusterInfoMsg:
		m.clusterInfo.Version = msg.Version
		return m, nil

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.ready = true

		// Update all view sizes (account for sidebar + borders + horizontal margins)
		contentWidth := m.width - 27
		contentHeight := m.height - 7

		if m.podsView != nil {
			m.podsView.SetSize(contentWidth, contentHeight)
		}
		if m.deploymentsView != nil {
			m.deploymentsView.SetSize(contentWidth, contentHeight)
		}
		if m.servicesView != nil {
			m.servicesView.SetSize(contentWidth, contentHeight)
		}
		if m.configmapsView != nil {
			m.configmapsView.SetSize(contentWidth, contentHeight)
		}
		if m.secretsView != nil {
			m.secretsView.SetSize(contentWidth, contentHeight)
		}
		if m.namespacesView != nil {
			m.namespacesView.SetSize(contentWidth, contentHeight)
		}
		if m.nodesView != nil {
			m.nodesView.SetSize(contentWidth, contentHeight)
		}
		if m.statefulSetsView != nil {
			m.statefulSetsView.SetSize(contentWidth, contentHeight)
		}
		if m.daemonSetsView != nil {
			m.daemonSetsView.SetSize(contentWidth, contentHeight)
		}
		if m.eventsView != nil {
			m.eventsView.SetSize(contentWidth, contentHeight)
		}
		for _, am := range m.addonModels {
			am.SetSize(contentWidth, contentHeight)
		}
		if m.containersView != nil {
			m.containersView.SetSize(contentWidth, contentHeight)
		}
		if m.imagesView != nil {
			m.imagesView.SetSize(contentWidth, contentHeight)
		}
		if m.volumesView != nil {
			m.volumesView.SetSize(contentWidth, contentHeight)
		}
		if m.networksView != nil {
			m.networksView.SetSize(contentWidth, contentHeight)
		}
		if m.relationsView != nil {
			m.relationsView.SetSize(contentWidth, contentHeight)
		}
		if m.logsView != nil {
			m.logsView.SetSize(contentWidth, contentHeight)
		}
		if m.containerLogsView != nil {
			m.containerLogsView.SetSize(contentWidth, contentHeight)
		}
		if m.describeView != nil {
			m.describeView.SetSize(contentWidth, contentHeight)
		}

		return m, nil

	case RelationsMsg:
		// Forward to relations view
		if m.relationsView != nil {
			newView, cmd := m.relationsView.Update(msg)
			m.relationsView = newView.(*RelationsModel)
			return m, cmd
		}
		return m, nil

	case LogsMsg, LogsTickMsg, LogsErrorMsg:
		// Forward to whichever logs view is active
		if m.containerLogsView != nil {
			newView, cmd := m.containerLogsView.Update(msg)
			m.containerLogsView = newView.(*ContainerLogsModel)
			return m, cmd
		}
		if m.logsView != nil {
			newView, cmd := m.logsView.Update(msg)
			m.logsView = newView.(*LogsModel)
			return m, cmd
		}
		return m, nil

	case TickMsg:
		newModel, cmd := m.refreshCurrentView()
		if m.backend == BackendDocker {
			return newModel, tea.Batch(cmd, tickCmd(), m.fetchDockerInfo)
		}
		return newModel, tea.Batch(cmd, tickCmd())

	case DockerInfoMsg:
		if msg.Err == nil {
			m.dockerInfo = msg.Info
		}
		return m, nil

	case BackendSwitchedMsg:
		return m.handleBackendSwitched(msg)

	case RemoveContainerResultMsg:
		if msg.Err != nil {
			m.statusMessage = "error removing " + msg.Name + ": " + msg.Err.Error()
			return m, clearStatusCmd()
		}
		m.statusMessage = "removed container: " + msg.Name
		return m, tea.Batch(m.containersView.Refresh(), clearStatusCmd())

	case ContainerActionResultMsg:
		if msg.Err != nil {
			m.statusMessage = msg.Action + " " + msg.Name + ": " + msg.Err.Error()
			return m, clearStatusCmd()
		}
		m.statusMessage = msg.Action + "ed container: " + msg.Name
		return m, tea.Batch(m.containersView.Refresh(), clearStatusCmd())

	case ClearStatusMsg:
		m.statusMessage = ""
		return m, nil

	case ErrorMsg:
		m.err = msg.Err
		m.statusMessage = "Error: " + msg.Err.Error()
		if msg.Scoped {
			r := msg.Resource
			if msg.Addon != "" {
				rt, ok := m.addonByName[msg.Addon]
				if !ok {
					return m, clearStatusCmd()
				}
				r = rt
			}
			m.listErrors[r] = msg.Err
		}
		return m, clearStatusCmd()

	case ExecFinishedMsg:
		if msg.Err != nil {
			m.statusMessage = "exec: " + msg.Err.Error()
		} else {
			m.statusMessage = "exec session ended"
		}
		return m, clearStatusCmd()

	case DeletePodResultMsg:
		if msg.Err != nil {
			m.statusMessage = "error deleting " + msg.Name + ": " + msg.Err.Error()
			return m, clearStatusCmd()
		}
		m.statusMessage = "deleted pod: " + msg.Name
		return m, tea.Batch(m.podsView.Refresh(), clearStatusCmd())

	case ScaleDeploymentResultMsg:
		if msg.Err != nil {
			m.statusMessage = "error scaling " + msg.Name + ": " + msg.Err.Error()
			return m, clearStatusCmd()
		}
		m.statusMessage = fmt.Sprintf("scaled %s to %d replicas", msg.Name, msg.Replicas)
		return m, tea.Batch(m.deploymentsView.Refresh(), clearStatusCmd())

	case ContextsMsg:
		if msg.Err != nil {
			m.statusMessage = "error listing contexts: " + msg.Err.Error()
			return m, clearStatusCmd()
		}
		m.contexts = msg.Contexts
		m.contextCurrent = m.clusterInfo.Context
		m.contextSelected = 0
		for i, ctx := range msg.Contexts {
			if ctx == m.contextCurrent {
				m.contextSelected = i
				break
			}
		}
		m.contextMode = true
		return m, nil

	case ContextSwitchedMsg:
		if msg.Err != nil {
			m.contextMode = false
			m.statusMessage = "context switch failed: " + msg.Err.Error()
			return m, clearStatusCmd()
		}
		m.client = msg.NewClient
		m.clusterInfo = msg.NewClient.GetClusterInfo()
		m.listErrors = map[ResourceType]error{}
		m.contextMode = false
		m.contexts = nil
		m.showAllNamespaces = false
		m.podsView = NewPodsModel(m.client)
		m.deploymentsView = NewDeploymentsModel(m.client)
		m.servicesView = NewServicesModel(m.client)
		m.configmapsView = NewConfigMapsModel(m.client)
		m.secretsView = NewSecretsModel(m.client)
		m.namespacesView = NewNamespacesModel(m.client)
		m.nodesView = NewNodesModel(m.client)
		m.statefulSetsView = NewStatefulSetsModel(m.client)
		m.daemonSetsView = NewDaemonSetsModel(m.client)
		m.eventsView = NewEventsModel(m.client)
		for i, am := range m.addonModels {
			fresh := NewAddonModel(am.def, m.client)
			m.addonModels[i] = fresh
			m.addonByType[m.addonByName[am.def.Name]] = fresh
		}
		contentWidth := m.width - 27
		contentHeight := m.height - 7
		m.podsView.SetSize(contentWidth, contentHeight)
		m.deploymentsView.SetSize(contentWidth, contentHeight)
		m.servicesView.SetSize(contentWidth, contentHeight)
		m.configmapsView.SetSize(contentWidth, contentHeight)
		m.secretsView.SetSize(contentWidth, contentHeight)
		m.namespacesView.SetSize(contentWidth, contentHeight)
		m.nodesView.SetSize(contentWidth, contentHeight)
		m.statefulSetsView.SetSize(contentWidth, contentHeight)
		m.daemonSetsView.SetSize(contentWidth, contentHeight)
		m.eventsView.SetSize(contentWidth, contentHeight)
		for _, am := range m.addonModels {
			am.SetSize(contentWidth, contentHeight)
		}
		m.statusMessage = "switched to context: " + m.clusterInfo.Context
		return m, tea.Batch(m.loadAllResources(), m.fetchServerVersion, clearStatusCmd())
	}

	// Handle resource-specific messages
	switch msg.(type) {
	case PodsMsg, PodsAllNSMsg:
		if m.podsView != nil {
			newView, cmd := m.podsView.Update(msg)
			m.podsView = newView.(*PodsModel)
			return m, cmd
		}
	case DeploymentsMsg, DeploymentsAllNSMsg:
		if m.deploymentsView != nil {
			newView, cmd := m.deploymentsView.Update(msg)
			m.deploymentsView = newView.(*DeploymentsModel)
			return m, cmd
		}
	case ServicesMsg, ServicesAllNSMsg:
		if m.servicesView != nil {
			newView, cmd := m.servicesView.Update(msg)
			m.servicesView = newView.(*ServicesModel)
			return m, cmd
		}
	case ConfigMapsMsg, ConfigMapsAllNSMsg:
		if m.configmapsView != nil {
			newView, cmd := m.configmapsView.Update(msg)
			m.configmapsView = newView.(*ConfigMapsModel)
			return m, cmd
		}
	case SecretsMsg, SecretsAllNSMsg:
		if m.secretsView != nil {
			newView, cmd := m.secretsView.Update(msg)
			m.secretsView = newView.(*SecretsModel)
			return m, cmd
		}
	case NamespacesMsg:
		if m.namespacesView != nil {
			newView, cmd := m.namespacesView.Update(msg)
			m.namespacesView = newView.(*NamespacesModel)
			return m, cmd
		}
	case NodesMsg:
		if m.nodesView != nil {
			newView, cmd := m.nodesView.Update(msg)
			m.nodesView = newView.(*NodesModel)
			return m, cmd
		}
	case StatefulSetsMsg, StatefulSetsAllNSMsg:
		if m.statefulSetsView != nil {
			newView, cmd := m.statefulSetsView.Update(msg)
			m.statefulSetsView = newView.(*StatefulSetsModel)
			return m, cmd
		}
	case DaemonSetsMsg, DaemonSetsAllNSMsg:
		if m.daemonSetsView != nil {
			newView, cmd := m.daemonSetsView.Update(msg)
			m.daemonSetsView = newView.(*DaemonSetsModel)
			return m, cmd
		}
	case EventsMsg, EventsAllNSMsg:
		if m.eventsView != nil {
			newView, cmd := m.eventsView.Update(msg)
			m.eventsView = newView.(*EventsModel)
			return m, cmd
		}
	case AddonMsg, AddonAllNSMsg:
		name := addonMsgName(msg)
		if rt, ok := m.addonByName[name]; ok {
			if am, ok := m.addonByType[rt]; ok {
				newView, cmd := am.Update(msg)
				m.addonByType[rt] = newView.(*AddonModel)
				return m, cmd
			}
		}
	}

	// Update current resource view
	return m.updateCurrentView(msg)
}

func (m Model) updateSidebar(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Up):
		if m.sidebarSelected > 0 {
			m.sidebarSelected--
			m.currentResource = m.sidebarItems[m.sidebarSelected]
			m.focusedPanel = SidebarPanel
			m.filterMode = false
			m.filterQuery = ""
			return m, m.initCurrentView()
		}
	case key.Matches(msg, m.keys.Down):
		if m.sidebarSelected < len(m.sidebarItems)-1 {
			m.sidebarSelected++
			m.currentResource = m.sidebarItems[m.sidebarSelected]
			m.focusedPanel = SidebarPanel
			m.filterMode = false
			m.filterQuery = ""
			return m, m.initCurrentView()
		}
	case key.Matches(msg, m.keys.Enter), key.Matches(msg, m.keys.Right):
		m.currentResource = m.sidebarItems[m.sidebarSelected]
		m.focusedPanel = ContentPanel
		m.filterMode = false
		m.filterQuery = ""
		return m, m.initCurrentView()
	}
	return m, nil
}

func (m Model) updateContent(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Enter command palette mode
	if key.Matches(msg, m.keys.CommandPalette) && m.currentView == ViewList {
		m.commandMode = true
		m.commandInput = ""
		m.commandMatches = nil
		return m, nil
	}

	// Enter filter mode
	if key.Matches(msg, m.keys.Search) && m.currentView == ViewList {
		m.filterMode = true
		return m, nil
	}

	// Navigate back to sidebar (clears active filter first)
	if key.Matches(msg, m.keys.Left) || key.Matches(msg, m.keys.Back) {
		if m.filterQuery != "" {
			m.filterQuery = ""
			m.setFilterOnCurrentView()
			return m, nil
		}
		m.focusedPanel = SidebarPanel
		return m, nil
	}

	// Describe key — works for all resource types
	if key.Matches(msg, m.keys.Describe) {
		switch m.currentResource {
		case ResourcePods:
			if pod := m.podsView.GetSelectedPod(); pod != nil {
				m.describeView = NewDescribeModel(pod.Name, pod)
				m.describeView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewDescribe
			}
		case ResourceDeployments:
			if dep := m.deploymentsView.GetSelectedDeployment(); dep != nil {
				m.describeView = NewDescribeModel(dep.Name, dep)
				m.describeView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewDescribe
			}
		case ResourceServices:
			if svc := m.servicesView.GetSelectedService(); svc != nil {
				m.describeView = NewDescribeModel(svc.Name, svc)
				m.describeView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewDescribe
			}
		case ResourceConfigMaps:
			if cm := m.configmapsView.GetSelectedConfigMap(); cm != nil {
				m.describeView = NewDescribeModel(cm.Name, cm)
				m.describeView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewDescribe
			}
		case ResourceSecrets:
			if secret := m.secretsView.GetSelectedSecret(); secret != nil {
				m.describeView = NewDescribeModelForSecret(secret.Name, secret)
				m.describeView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewDescribe
			}
		case ResourceNamespaces:
			if ns := m.namespacesView.GetSelectedNamespaceObj(); ns != nil {
				m.describeView = NewDescribeModel(ns.Name, ns)
				m.describeView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewDescribe
			}
		case ResourceNodes:
			if node := m.nodesView.GetSelectedNode(); node != nil {
				m.describeView = NewDescribeModel(node.Name, node)
				m.describeView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewDescribe
			}
		case ResourceStatefulSets:
			if ss := m.statefulSetsView.GetSelectedStatefulSet(); ss != nil {
				m.describeView = NewDescribeModel(ss.Name, ss)
				m.describeView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewDescribe
			}
		case ResourceDaemonSets:
			if ds := m.daemonSetsView.GetSelectedDaemonSet(); ds != nil {
				m.describeView = NewDescribeModel(ds.Name, ds)
				m.describeView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewDescribe
			}
		case ResourceContainers:
			if c := m.containersView.GetSelectedContainer(); c != nil {
				m.describeView = NewDescribeModel(containerDisplayName(*c), c)
				m.describeView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewDescribe
			}
		case ResourceImages:
			if img := m.imagesView.GetSelectedImage(); img != nil {
				m.describeView = NewDescribeModel(img.ID, img)
				m.describeView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewDescribe
			}
		case ResourceVolumes:
			if v := m.volumesView.GetSelectedVolume(); v != nil {
				m.describeView = NewDescribeModel(v.Name, v)
				m.describeView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewDescribe
			}
		case ResourceNetworks:
			if n := m.networksView.GetSelectedNetwork(); n != nil {
				m.describeView = NewDescribeModel(n.Name, n)
				m.describeView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewDescribe
			}
		default:
			if am, ok := m.addonByType[m.currentResource]; ok {
				if item := am.GetSelected(); item != nil {
					m.describeView = NewDescribeModel(item.GetName(), item.Object)
					m.describeView.SetSize(m.width-27, m.height-7)
					m.currentView = ViewDescribe
				}
			}
		}
		return m, nil
	}

	if m.backend == BackendDocker {
		return m.updateContentDocker(msg)
	}
	return m.updateContentK8s(msg)
}

func (m Model) updateContentK8s(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Resource-specific keys
	switch m.currentResource {
	case ResourcePods:
		if key.Matches(msg, m.keys.Enter) {
			if pod := m.podsView.GetSelectedPod(); pod != nil {
				m.relationsView = NewRelationsModel(m.client, pod)
				m.relationsView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewRelations
				return m, m.relationsView.Init()
			}
		}
		if key.Matches(msg, m.keys.Logs) {
			if pod := m.podsView.GetSelectedPod(); pod != nil {
				m.logsView = NewLogsModel(m.client, pod)
				m.logsView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewLogs
				return m, m.logsView.Init()
			}
		}
		if key.Matches(msg, m.keys.Shell) {
			if pod := m.podsView.GetSelectedPod(); pod != nil {
				containerName := ""
				if len(pod.Spec.Containers) > 0 {
					containerName = pod.Spec.Containers[0].Name
				}
				execCmd := m.client.ExecCmd(pod.Name, containerName, pod.Namespace)
				return m, tea.ExecProcess(execCmd, func(err error) tea.Msg {
					return ExecFinishedMsg{Err: err}
				})
			}
		}
		if key.Matches(msg, m.keys.Delete) {
			if pod := m.podsView.GetSelectedPod(); pod != nil {
				m.confirmDelete = true
				m.confirmDeleteKind = "pod"
				m.confirmDeleteTarget = pod.Name
				m.confirmDeleteNamespace = pod.Namespace
				m.confirmDeleteLabel = pod.Namespace + "/" + pod.Name
				return m, nil
			}
		}
		newView, cmd := m.podsView.Update(msg)
		m.podsView = newView.(*PodsModel)
		return m, cmd

	case ResourceDeployments:
		if key.Matches(msg, m.keys.ScaleUp) {
			if dep := m.deploymentsView.GetSelectedDeployment(); dep != nil {
				return m, m.scaleDeployment(dep.Namespace, dep.Name, deploymentReplicas(dep)+1)
			}
		}
		if key.Matches(msg, m.keys.ScaleDown) {
			if dep := m.deploymentsView.GetSelectedDeployment(); dep != nil {
				if r := deploymentReplicas(dep) - 1; r >= 0 {
					return m, m.scaleDeployment(dep.Namespace, dep.Name, r)
				}
			}
		}
		newView, cmd := m.deploymentsView.Update(msg)
		m.deploymentsView = newView.(*DeploymentsModel)
		return m, cmd

	case ResourceServices:
		newView, cmd := m.servicesView.Update(msg)
		m.servicesView = newView.(*ServicesModel)
		return m, cmd

	case ResourceConfigMaps:
		newView, cmd := m.configmapsView.Update(msg)
		m.configmapsView = newView.(*ConfigMapsModel)
		return m, cmd

	case ResourceSecrets:
		newView, cmd := m.secretsView.Update(msg)
		m.secretsView = newView.(*SecretsModel)
		return m, cmd

	case ResourceNamespaces:
		if key.Matches(msg, m.keys.Enter) {
			if ns := m.namespacesView.GetSelectedNamespace(); ns != "" {
				m.client.SetNamespace(ns)
				m.statusMessage = "Switched to namespace: " + ns
				// Also switch to single namespace mode
				m.showAllNamespaces = false
				m.podsView.SetShowAllNamespaces(false)
				m.deploymentsView.SetShowAllNamespaces(false)
				m.servicesView.SetShowAllNamespaces(false)
				m.configmapsView.SetShowAllNamespaces(false)
				m.secretsView.SetShowAllNamespaces(false)
				m.statefulSetsView.SetShowAllNamespaces(false)
				m.daemonSetsView.SetShowAllNamespaces(false)
				// Refresh all views
				return m, tea.Batch(
					m.podsView.Init(),
					m.deploymentsView.Init(),
					m.servicesView.Init(),
					m.configmapsView.Init(),
					m.secretsView.Init(),
					m.statefulSetsView.Init(),
					m.daemonSetsView.Init(),
					m.eventsView.Init(),
					clearStatusCmd(),
				)
			}
		}
		newView, cmd := m.namespacesView.Update(msg)
		m.namespacesView = newView.(*NamespacesModel)
		return m, cmd

	case ResourceNodes:
		newView, cmd := m.nodesView.Update(msg)
		m.nodesView = newView.(*NodesModel)
		return m, cmd

	case ResourceStatefulSets:
		newView, cmd := m.statefulSetsView.Update(msg)
		m.statefulSetsView = newView.(*StatefulSetsModel)
		return m, cmd

	case ResourceDaemonSets:
		newView, cmd := m.daemonSetsView.Update(msg)
		m.daemonSetsView = newView.(*DaemonSetsModel)
		return m, cmd

	case ResourceEvents:
		newView, cmd := m.eventsView.Update(msg)
		m.eventsView = newView.(*EventsModel)
		return m, cmd

	default:
		if am, ok := m.addonByType[m.currentResource]; ok {
			newView, cmd := am.Update(msg)
			m.addonByType[m.currentResource] = newView.(*AddonModel)
			return m, cmd
		}
	}

	return m, nil
}

func (m Model) updateContentDocker(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.currentResource {
	case ResourceContainers:
		if key.Matches(msg, m.keys.Logs) {
			if c := m.containersView.GetSelectedContainer(); c != nil {
				m.containerLogsView = NewContainerLogsModel(m.dockerClient, c.ID, containerDisplayName(*c))
				m.containerLogsView.SetSize(m.width-27, m.height-7)
				m.currentView = ViewLogs
				return m, m.containerLogsView.Init()
			}
		}
		if key.Matches(msg, m.keys.Shell) {
			if c := m.containersView.GetSelectedContainer(); c != nil {
				execCmd := m.dockerClient.ExecCmd(c.ID)
				return m, tea.ExecProcess(execCmd, func(err error) tea.Msg {
					return ExecFinishedMsg{Err: err}
				})
			}
		}
		if key.Matches(msg, m.keys.Delete) {
			if c := m.containersView.GetSelectedContainer(); c != nil {
				m.confirmDelete = true
				m.confirmDeleteKind = "container"
				m.confirmDeleteTarget = c.ID
				m.confirmDeleteLabel = containerDisplayName(*c)
				return m, nil
			}
		}
		if key.Matches(msg, m.keys.Start) {
			if c := m.containersView.GetSelectedContainer(); c != nil {
				return m, m.containerAction("start", c.ID, containerDisplayName(*c))
			}
		}
		if key.Matches(msg, m.keys.Stop) {
			if c := m.containersView.GetSelectedContainer(); c != nil {
				return m, m.containerAction("stop", c.ID, containerDisplayName(*c))
			}
		}
		if key.Matches(msg, m.keys.Restart) {
			if c := m.containersView.GetSelectedContainer(); c != nil {
				return m, m.containerAction("restart", c.ID, containerDisplayName(*c))
			}
		}
		newView, cmd := m.containersView.Update(msg)
		m.containersView = newView.(*ContainersModel)
		return m, cmd

	case ResourceImages:
		newView, cmd := m.imagesView.Update(msg)
		m.imagesView = newView.(*ImagesModel)
		return m, cmd

	case ResourceVolumes:
		newView, cmd := m.volumesView.Update(msg)
		m.volumesView = newView.(*VolumesModel)
		return m, cmd

	case ResourceNetworks:
		newView, cmd := m.networksView.Update(msg)
		m.networksView = newView.(*NetworksModel)
		return m, cmd
	}

	return m, nil
}

func (m Model) updateCurrentView(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.backend == BackendDocker {
		return m.updateCurrentViewDocker(msg)
	}
	return m.updateCurrentViewK8s(msg)
}

func (m Model) updateCurrentViewK8s(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m.currentResource {
	case ResourcePods:
		newView, cmd := m.podsView.Update(msg)
		m.podsView = newView.(*PodsModel)
		return m, cmd
	case ResourceDeployments:
		newView, cmd := m.deploymentsView.Update(msg)
		m.deploymentsView = newView.(*DeploymentsModel)
		return m, cmd
	case ResourceServices:
		newView, cmd := m.servicesView.Update(msg)
		m.servicesView = newView.(*ServicesModel)
		return m, cmd
	case ResourceConfigMaps:
		newView, cmd := m.configmapsView.Update(msg)
		m.configmapsView = newView.(*ConfigMapsModel)
		return m, cmd
	case ResourceSecrets:
		newView, cmd := m.secretsView.Update(msg)
		m.secretsView = newView.(*SecretsModel)
		return m, cmd
	case ResourceNamespaces:
		newView, cmd := m.namespacesView.Update(msg)
		m.namespacesView = newView.(*NamespacesModel)
		return m, cmd
	case ResourceNodes:
		newView, cmd := m.nodesView.Update(msg)
		m.nodesView = newView.(*NodesModel)
		return m, cmd
	case ResourceStatefulSets:
		newView, cmd := m.statefulSetsView.Update(msg)
		m.statefulSetsView = newView.(*StatefulSetsModel)
		return m, cmd
	case ResourceDaemonSets:
		newView, cmd := m.daemonSetsView.Update(msg)
		m.daemonSetsView = newView.(*DaemonSetsModel)
		return m, cmd
	case ResourceEvents:
		newView, cmd := m.eventsView.Update(msg)
		m.eventsView = newView.(*EventsModel)
		return m, cmd
	default:
		if am, ok := m.addonByType[m.currentResource]; ok {
			newView, cmd := am.Update(msg)
			m.addonByType[m.currentResource] = newView.(*AddonModel)
			return m, cmd
		}
	}
	return m, nil
}

func (m Model) updateCurrentViewDocker(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m.currentResource {
	case ResourceContainers:
		newView, cmd := m.containersView.Update(msg)
		m.containersView = newView.(*ContainersModel)
		return m, cmd
	case ResourceImages:
		newView, cmd := m.imagesView.Update(msg)
		m.imagesView = newView.(*ImagesModel)
		return m, cmd
	case ResourceVolumes:
		newView, cmd := m.volumesView.Update(msg)
		m.volumesView = newView.(*VolumesModel)
		return m, cmd
	case ResourceNetworks:
		newView, cmd := m.networksView.Update(msg)
		m.networksView = newView.(*NetworksModel)
		return m, cmd
	}
	return m, nil
}

func (m Model) initCurrentView() tea.Cmd {
	if m.backend == BackendDocker {
		return m.initCurrentViewDocker()
	}
	return m.initCurrentViewK8s()
}

func (m Model) initCurrentViewK8s() tea.Cmd {
	switch m.currentResource {
	case ResourcePods:
		return m.podsView.Init()
	case ResourceDeployments:
		return m.deploymentsView.Init()
	case ResourceServices:
		return m.servicesView.Init()
	case ResourceConfigMaps:
		return m.configmapsView.Init()
	case ResourceSecrets:
		return m.secretsView.Init()
	case ResourceNamespaces:
		return m.namespacesView.Init()
	case ResourceNodes:
		return m.nodesView.Init()
	case ResourceStatefulSets:
		return m.statefulSetsView.Init()
	case ResourceDaemonSets:
		return m.daemonSetsView.Init()
	case ResourceEvents:
		return m.eventsView.Init()
	default:
		if am, ok := m.addonByType[m.currentResource]; ok {
			return am.Init()
		}
	}
	return nil
}

func (m Model) initCurrentViewDocker() tea.Cmd {
	switch m.currentResource {
	case ResourceContainers:
		return m.containersView.Init()
	case ResourceImages:
		return m.imagesView.Init()
	case ResourceVolumes:
		return m.volumesView.Init()
	case ResourceNetworks:
		return m.networksView.Init()
	}
	return nil
}

func (m *Model) setFilterOnCurrentView() {
	if m.backend == BackendDocker {
		m.setFilterOnCurrentViewDocker()
		return
	}
	m.setFilterOnCurrentViewK8s()
}

func (m *Model) setFilterOnCurrentViewK8s() {
	switch m.currentResource {
	case ResourcePods:
		m.podsView.SetFilter(m.filterQuery)
	case ResourceDeployments:
		m.deploymentsView.SetFilter(m.filterQuery)
	case ResourceServices:
		m.servicesView.SetFilter(m.filterQuery)
	case ResourceConfigMaps:
		m.configmapsView.SetFilter(m.filterQuery)
	case ResourceSecrets:
		m.secretsView.SetFilter(m.filterQuery)
	case ResourceNamespaces:
		m.namespacesView.SetFilter(m.filterQuery)
	case ResourceNodes:
		m.nodesView.SetFilter(m.filterQuery)
	case ResourceStatefulSets:
		m.statefulSetsView.SetFilter(m.filterQuery)
	case ResourceDaemonSets:
		m.daemonSetsView.SetFilter(m.filterQuery)
	case ResourceEvents:
		m.eventsView.SetFilter(m.filterQuery)
	default:
		if am, ok := m.addonByType[m.currentResource]; ok {
			am.SetFilter(m.filterQuery)
		}
	}
}

func (m *Model) setFilterOnCurrentViewDocker() {
	switch m.currentResource {
	case ResourceContainers:
		m.containersView.SetFilter(m.filterQuery)
	case ResourceImages:
		m.imagesView.SetFilter(m.filterQuery)
	case ResourceVolumes:
		m.volumesView.SetFilter(m.filterQuery)
	case ResourceNetworks:
		m.networksView.SetFilter(m.filterQuery)
	}
}

func (m Model) refreshCurrentView() (tea.Model, tea.Cmd) {
	if m.backend == BackendDocker {
		return m.refreshCurrentViewDocker()
	}
	return m.refreshCurrentViewK8s()
}

func (m Model) refreshCurrentViewK8s() (tea.Model, tea.Cmd) {
	switch m.currentResource {
	case ResourcePods:
		return m, m.podsView.Refresh()
	case ResourceDeployments:
		return m, m.deploymentsView.Refresh()
	case ResourceServices:
		return m, m.servicesView.Refresh()
	case ResourceConfigMaps:
		return m, m.configmapsView.Refresh()
	case ResourceSecrets:
		return m, m.secretsView.Refresh()
	case ResourceNamespaces:
		return m, m.namespacesView.Refresh()
	case ResourceNodes:
		return m, m.nodesView.Refresh()
	case ResourceStatefulSets:
		return m, m.statefulSetsView.Refresh()
	case ResourceDaemonSets:
		return m, m.daemonSetsView.Refresh()
	case ResourceEvents:
		return m, m.eventsView.Refresh()
	default:
		if am, ok := m.addonByType[m.currentResource]; ok {
			return m, am.Refresh()
		}
	}
	return m, nil
}

func (m Model) refreshCurrentViewDocker() (tea.Model, tea.Cmd) {
	switch m.currentResource {
	case ResourceContainers:
		return m, m.containersView.Refresh()
	case ResourceImages:
		return m, m.imagesView.Refresh()
	case ResourceVolumes:
		return m, m.volumesView.Refresh()
	case ResourceNetworks:
		return m, m.networksView.Refresh()
	}
	return m, nil
}

// View implements tea.Model
func (m Model) View() string {
	if !m.ready {
		return "Loading..."
	}

	if m.showHelp {
		return m.renderHelpOverlay()
	}

	// Header with padding
	header := lipgloss.NewStyle().
		Padding(1, 0).
		Render(m.renderHeader())

	// Show connection status if not connected
	if m.connectionState == Connecting {
		return m.renderConnectingView(header)
	}
	if m.connectionState == ConnectionFailed {
		return m.renderConnectionErrorView(header)
	}

	// Sidebar
	sidebar := m.renderSidebar()

	// Content
	content := m.renderContent()

	// Status bar
	status := m.renderStatusBar()

	// Layout with horizontal padding
	mainContent := lipgloss.JoinHorizontal(lipgloss.Top, sidebar, content)

	// Add horizontal margin to match the gap between panels
	paddedContent := lipgloss.NewStyle().
		PaddingLeft(1).
		PaddingRight(1).
		Render(mainContent)

	return lipgloss.JoinVertical(lipgloss.Left,
		header,
		paddedContent,
		status,
	)
}

func (m Model) renderHeader() string {
	logo := LogoStyle.Render("  YAKTUI")

	if m.connectionState != Connected {
		return logo + lipgloss.NewStyle().Foreground(ColorMuted).Render(" - Yet Another Kubernetes TUI")
	}

	if m.backend == BackendDocker {
		return logo + m.renderDockerHeaderInfo(logo)
	}

	sep := lipgloss.NewStyle().Foreground(ColorBorder).Render("  │  ")
	labelStyle := lipgloss.NewStyle().Foreground(ColorMuted)
	valueStyle := lipgloss.NewStyle().Foreground(ColorText).Bold(true)
	warnStyle := lipgloss.NewStyle().Foreground(ColorWarning).Bold(true)

	ctxVal := m.clusterInfo.Context
	if ctxVal == "" {
		ctxVal = "—"
	}
	clusterVal := m.clusterInfo.Cluster
	if clusterVal == "" {
		clusterVal = "—"
	}
	nsVal := m.client.Namespace()
	versionVal := m.clusterInfo.Version
	if versionVal == "" {
		versionVal = "…"
	}

	nsStyle := valueStyle
	if m.showAllNamespaces {
		nsStyle = warnStyle
		nsVal = "all"
	}

	info := labelStyle.Render("ctx ") + valueStyle.Render(ctxVal) +
		sep +
		labelStyle.Render("cluster ") + valueStyle.Render(clusterVal) +
		sep +
		labelStyle.Render("ns ") + nsStyle.Render(nsVal) +
		sep +
		labelStyle.Render("k8s ") + valueStyle.Render(versionVal)

	return logo + m.headerPadding(logo, info) + info
}

// renderDockerHeaderInfo returns the Docker-mode header padding + info
// string (the caller prepends logo, matching renderHeader's k8s path).
func (m Model) renderDockerHeaderInfo(logo string) string {
	sep := lipgloss.NewStyle().Foreground(ColorBorder).Render("  │  ")
	labelStyle := lipgloss.NewStyle().Foreground(ColorMuted)
	valueStyle := lipgloss.NewStyle().Foreground(ColorText).Bold(true)

	version := m.dockerInfo.ServerVersion
	if version == "" {
		version = "…"
	}

	info := labelStyle.Render("docker ") + valueStyle.Render(version) +
		sep +
		labelStyle.Render("running ") + valueStyle.Render(fmt.Sprintf("%d", m.dockerInfo.ContainersRunning)) +
		sep +
		labelStyle.Render("stopped ") + valueStyle.Render(fmt.Sprintf("%d", m.dockerInfo.ContainersStopped)) +
		sep +
		labelStyle.Render("images ") + valueStyle.Render(fmt.Sprintf("%d", m.dockerInfo.Images))

	return m.headerPadding(logo, info) + info
}

// headerPadding returns the spacer string that right-aligns info against logo.
func (m Model) headerPadding(logo, info string) string {
	logoWidth := lipgloss.Width(logo)
	infoWidth := lipgloss.Width(info)
	totalWidth := m.width - 2
	gap := totalWidth - logoWidth - infoWidth
	if gap < 1 {
		gap = 1
	}
	padding := ""
	for i := 0; i < gap; i++ {
		padding += " "
	}
	return padding
}

func (m Model) renderSidebar() string {
	var items string
	addonsStart := len(k8sResourceTypes)
	if m.backend == BackendDocker {
		addonsStart = -1 // no addons section in Docker mode
	}
	for i, item := range m.sidebarItems {
		if i == addonsStart {
			items += SidebarSectionStyle.Render("Addons") + "\n"
		}
		style := SidebarItemStyle
		prefix := "  "
		if i == m.sidebarSelected {
			style = SidebarSelectedStyle
			prefix = "▸ "
		}
		items += style.Render(prefix+m.resourceLabel(item)) + "\n"
	}

	sidebarHeight := m.height - 5
	if sidebarHeight < 5 {
		sidebarHeight = 5
	}

	focused := m.focusedPanel == SidebarPanel
	return RenderPanelWithTitle("Resources", items, 22, sidebarHeight, focused)
}

func (m Model) renderContent() string {
	var content string
	var title string
	var count int

	if m.contextMode {
		content = m.renderContextList()
		title = "Switch Context"
		contentWidth := m.width - 24
		if contentWidth < 20 {
			contentWidth = 20
		}
		contentHeight := m.height - 5
		if contentHeight < 5 {
			contentHeight = 5
		}
		return RenderPanelWithTitle(title, content, contentWidth, contentHeight, true)
	}

	switch m.currentView {
	case ViewDescribe:
		if m.describeView != nil {
			content = m.describeView.View()
			title = "YAML: " + m.describeView.GetTitle()
		}
	case ViewLogs:
		if m.backend == BackendDocker && m.containerLogsView != nil {
			content = m.containerLogsView.View()
			title = "Logs: " + m.containerLogsView.GetLogTitle()
		} else if m.logsView != nil {
			content = m.logsView.View()
			title = "Logs: " + m.logsView.GetLogTitle()
		}
	case ViewRelations:
		if m.relationsView != nil {
			content = m.relationsView.View()
			title = "Relations: " + m.relationsView.GetPodName()
		}
	default:
		if m.backend == BackendDocker {
			content, count = m.renderListContent()
			if m.filterQuery != "" {
				title = fmt.Sprintf("%s (%d) /%s", m.resourceLabel(m.currentResource), count, m.filterQuery)
			} else {
				title = fmt.Sprintf("%s (%d)", m.resourceLabel(m.currentResource), count)
			}
			break
		}
		content, count = m.renderListContent()
		// Build title with namespace info, count, and active filter
		nsInfo := ""
		if m.showAllNamespaces {
			nsInfo = "(all namespaces)"
		} else {
			nsInfo = "[" + m.client.Namespace() + "]"
		}
		if m.filterQuery != "" {
			title = fmt.Sprintf("%s %s (%d) /%s", m.resourceLabel(m.currentResource), nsInfo, count, m.filterQuery)
		} else {
			title = fmt.Sprintf("%s %s (%d)", m.resourceLabel(m.currentResource), nsInfo, count)
		}
	}

	// Account for sidebar (20) + borders (4) + horizontal margins (2)
	contentWidth := m.width - 24
	if contentWidth < 20 {
		contentWidth = 20
	}

	// Account for header (3 with padding) + status bar (1) + borders
	contentHeight := m.height - 5
	if contentHeight < 5 {
		contentHeight = 5
	}

	focused := m.focusedPanel == ContentPanel
	return RenderPanelWithTitle(title, content, contentWidth, contentHeight, focused)
}

// listView is the contract every resource list sub-model satisfies.
type listView interface {
	View() string
	Count() int
	IsLoading() bool
}

// currentListView returns the list sub-model for the active resource, or nil.
func (m Model) currentListView() listView {
	if m.backend == BackendDocker {
		switch m.currentResource {
		case ResourceContainers:
			return m.containersView
		case ResourceImages:
			return m.imagesView
		case ResourceVolumes:
			return m.volumesView
		case ResourceNetworks:
			return m.networksView
		}
		return nil
	}
	switch m.currentResource {
	case ResourcePods:
		return m.podsView
	case ResourceDeployments:
		return m.deploymentsView
	case ResourceServices:
		return m.servicesView
	case ResourceConfigMaps:
		return m.configmapsView
	case ResourceSecrets:
		return m.secretsView
	case ResourceNamespaces:
		return m.namespacesView
	case ResourceNodes:
		return m.nodesView
	case ResourceStatefulSets:
		return m.statefulSetsView
	case ResourceDaemonSets:
		return m.daemonSetsView
	case ResourceEvents:
		return m.eventsView
	}
	if am, ok := m.addonByType[m.currentResource]; ok {
		return am
	}
	return nil
}

// renderListContent renders the active list view, replacing an empty table
// with a hint on how to find resources.
func (m Model) renderListContent() (string, int) {
	lv := m.currentListView()
	if lv == nil {
		return "", 0
	}
	count := lv.Count()
	if lv.IsLoading() {
		// Still waiting for the first successful fetch: if it failed, say so
		// instead of showing "Loading..." forever.
		if err := m.listErrors[m.currentResource]; err != nil {
			return m.renderListError(err), 0
		}
		return lv.View(), count
	}
	if count > 0 {
		return lv.View(), count
	}
	return "\n  " + lipgloss.NewStyle().Foreground(ColorMuted).Render(m.emptyStateMessage()), 0
}

// renderListError shows why the active list could not be loaded.
func (m Model) renderListError(err error) string {
	title := lipgloss.NewStyle().Foreground(ColorError).Bold(true).
		Render("Failed to load " + m.resourceLabel(m.currentResource))
	detail := lipgloss.NewStyle().Foreground(ColorText).Render(err.Error())
	hint := lipgloss.NewStyle().Foreground(ColorMuted).Render("press 'r' to retry")
	return "\n  " + title + "\n\n  " + detail + "\n\n  " + hint
}

// emptyStateMessage explains why the list is empty and what to try next.
func (m Model) emptyStateMessage() string {
	label := m.resourceLabel(m.currentResource)
	if m.filterQuery != "" {
		return fmt.Sprintf("No %s match /%s — press esc to clear the filter", label, m.filterQuery)
	}
	if m.backend == BackendKubernetes && !m.showAllNamespaces && m.resourceNamespaced(m.currentResource) {
		return fmt.Sprintf("No %s found in namespace %s — press 'a' for all namespaces", label, m.client.Namespace())
	}
	return fmt.Sprintf("No %s found", label)
}

// resourceNamespaced reports whether a Kubernetes resource lives in namespaces.
func (m Model) resourceNamespaced(r ResourceType) bool {
	switch r {
	case ResourceNodes, ResourceNamespaces:
		return false
	}
	if am, ok := m.addonByType[r]; ok {
		return am.Namespaced()
	}
	return true
}

func (m Model) renderConnectingView(header string) string {
	content := lipgloss.NewStyle().
		Width(m.width - 4).
		Height(m.height - 7).
		Align(lipgloss.Center).
		AlignVertical(lipgloss.Center).
		Render(
			lipgloss.NewStyle().Foreground(ColorPrimary).Render("⟳ Connecting to cluster...") + "\n\n" +
				lipgloss.NewStyle().Foreground(ColorMuted).Render("kubeconfig: "+m.kubeconfig),
		)

	return lipgloss.JoinVertical(lipgloss.Left, header, content)
}

func (m Model) renderConnectionErrorView(header string) string {
	errorStyle := lipgloss.NewStyle().Foreground(ColorError).Bold(true)
	mutedStyle := lipgloss.NewStyle().Foreground(ColorMuted)
	accentStyle := lipgloss.NewStyle().Foreground(ColorAccent)

	errorMsg := errorStyle.Render("✗ Failed to connect to cluster") + "\n\n"
	// if m.connectionError != nil {
	// 	errorMsg += mutedStyle.Render(m.connectionError.Error()) + "\n\n"
	// }
	errorMsg += accentStyle.Render("Please check:") + "\n" +
		mutedStyle.Render("  • kubeconfig file exists: "+m.kubeconfig) + "\n" +
		mutedStyle.Render("  • cluster is running and accessible") + "\n" +
		mutedStyle.Render("  • credentials are valid") + "\n\n" +
		lipgloss.NewStyle().Foreground(ColorWarning).Render("Press 'r' to retry or 'ctrl+c' to quit")

	content := lipgloss.NewStyle().
		Width(m.width - 4).
		Height(m.height - 7).
		Padding(2).
		Render(errorMsg)

	return lipgloss.JoinVertical(lipgloss.Left, header, content)
}

func (m Model) renderStatusBar() string {
	var help string
	sep := StatusSepStyle.Render("  ")

	if m.confirmDelete {
		label := "Delete pod"
		if m.confirmDeleteKind == "container" {
			label = "Remove container"
		}
		display := m.confirmDeleteLabel
		warning := lipgloss.NewStyle().Foreground(ColorError).Background(lipgloss.Color("#1a1a1a")).Bold(true).Render(label)
		name := lipgloss.NewStyle().Foreground(ColorWarning).Background(lipgloss.Color("#1a1a1a")).Bold(true).Render(display)
		confirm := StatusKeyStyle.Render("y") + StatusDescStyle.Render(" confirm")
		cancel := StatusKeyStyle.Render("n/esc") + StatusDescStyle.Render(" cancel")
		help = warning + StatusSepStyle.Render(" ") + name + StatusSepStyle.Render("?   ") + confirm + StatusSepStyle.Render("   ") + cancel
		return StatusBarStyle.Width(m.width).Render(help)
	}

	if m.commandMode {
		cursor := lipgloss.NewStyle().Foreground(ColorAccent).Background(lipgloss.Color("#1a1a1a")).Render("█")
		prompt := lipgloss.NewStyle().Foreground(ColorPrimary).Background(lipgloss.Color("#1a1a1a")).Bold(true).Render(":")
		matchStr := ""
		for _, match := range m.commandMatches {
			matchStr += sep + lipgloss.NewStyle().Foreground(ColorPrimary).Background(lipgloss.Color("#1a1a1a")).Render("["+match.label+"]")
		}
		help = prompt + StatusSepStyle.Render(" ") + StatusSepStyle.Render(m.commandInput) + cursor + matchStr + StatusSepStyle.Render("   ") +
			StatusKeyStyle.Render("enter") + StatusDescStyle.Render(" navigate") + sep +
			StatusKeyStyle.Render("esc") + StatusDescStyle.Render(" cancel")
		return StatusBarStyle.Width(m.width).Render(help)
	}

	if m.contextMode {
		help = StatusKeyStyle.Render("↑↓/jk") + StatusDescStyle.Render(" navigate") + sep +
			StatusKeyStyle.Render("enter") + StatusDescStyle.Render(" switch") + sep +
			StatusKeyStyle.Render("esc") + StatusDescStyle.Render(" cancel")
		return StatusBarStyle.Width(m.width).Render(help)
	}

	if m.filterMode {
		cursor := lipgloss.NewStyle().Foreground(ColorAccent).Background(lipgloss.Color("#1a1a1a")).Render("█")
		prompt := lipgloss.NewStyle().Foreground(ColorPrimary).Background(lipgloss.Color("#1a1a1a")).Bold(true).Render("/")
		help = prompt + StatusSepStyle.Render(" ") + StatusSepStyle.Render(m.filterQuery) + cursor + StatusSepStyle.Render("   ") +
			StatusKeyStyle.Render("↑↓/jk") + StatusDescStyle.Render(" navigate") + sep +
			StatusKeyStyle.Render("enter") + StatusDescStyle.Render(" confirm") + sep +
			StatusKeyStyle.Render("esc") + StatusDescStyle.Render(" clear")
		return StatusBarStyle.Width(m.width).Render(help)
	}

	switch m.currentView {
	case ViewDescribe:
		help = StatusKeyStyle.Render("↑↓/jk") + StatusDescStyle.Render(" scroll") + sep +
			StatusKeyStyle.Render("g/G") + StatusDescStyle.Render(" top/bottom") + sep +
			StatusKeyStyle.Render("esc") + StatusDescStyle.Render(" back") + sep +
			StatusKeyStyle.Render("q") + StatusDescStyle.Render(" quit")
	case ViewLogs:
		help = StatusKeyStyle.Render("esc") + StatusDescStyle.Render(" back") + sep +
			StatusKeyStyle.Render("q") + StatusDescStyle.Render(" quit")
	case ViewRelations:
		help = StatusKeyStyle.Render("↑↓") + StatusDescStyle.Render(" navigate") + sep +
			StatusKeyStyle.Render("enter/l") + StatusDescStyle.Render(" logs") + sep +
			StatusKeyStyle.Render("esc") + StatusDescStyle.Render(" back") + sep +
			StatusKeyStyle.Render("q") + StatusDescStyle.Render(" quit")
	default:
		switch {
		case m.backend == BackendDocker && m.currentResource == ResourceContainers:
			help = StatusKeyStyle.Render("tab") + StatusDescStyle.Render(" switch") + sep +
				StatusKeyStyle.Render("l") + StatusDescStyle.Render(" logs") + sep +
				StatusKeyStyle.Render("s") + StatusDescStyle.Render(" shell") + sep +
				StatusKeyStyle.Render("S/x/R") + StatusDescStyle.Render(" start/stop/restart") + sep +
				StatusKeyStyle.Render("del") + StatusDescStyle.Render(" remove") + sep +
				StatusKeyStyle.Render("d") + StatusDescStyle.Render(" inspect") + sep +
				StatusKeyStyle.Render("/") + StatusDescStyle.Render(" search") + sep +
				StatusKeyStyle.Render("D") + StatusDescStyle.Render(" k8s mode") + sep +
				StatusKeyStyle.Render("?") + StatusDescStyle.Render(" help") + sep +
				StatusKeyStyle.Render("q") + StatusDescStyle.Render(" quit")
		case m.backend == BackendDocker:
			help = StatusKeyStyle.Render("tab") + StatusDescStyle.Render(" switch") + sep +
				StatusKeyStyle.Render("d") + StatusDescStyle.Render(" inspect") + sep +
				StatusKeyStyle.Render("/") + StatusDescStyle.Render(" search") + sep +
				StatusKeyStyle.Render("D") + StatusDescStyle.Render(" k8s mode") + sep +
				StatusKeyStyle.Render("?") + StatusDescStyle.Render(" help") + sep +
				StatusKeyStyle.Render("q") + StatusDescStyle.Render(" quit")
		case m.currentResource == ResourcePods:
			help = StatusKeyStyle.Render("tab") + StatusDescStyle.Render(" switch") + sep +
				StatusKeyStyle.Render("enter") + StatusDescStyle.Render(" relations") + sep +
				StatusKeyStyle.Render("l") + StatusDescStyle.Render(" logs") + sep +
				StatusKeyStyle.Render("s") + StatusDescStyle.Render(" shell") + sep +
				StatusKeyStyle.Render("d") + StatusDescStyle.Render(" yaml") + sep +
				StatusKeyStyle.Render("a") + StatusDescStyle.Render(" all ns") + sep +
				StatusKeyStyle.Render("/") + StatusDescStyle.Render(" search") + sep +
				StatusKeyStyle.Render(":") + StatusDescStyle.Render(" cmd") + sep +
				StatusKeyStyle.Render("c") + StatusDescStyle.Render(" ctx") + sep +
				StatusKeyStyle.Render("?") + StatusDescStyle.Render(" help") + sep +
				StatusKeyStyle.Render("q") + StatusDescStyle.Render(" quit")
		default:
			help = StatusKeyStyle.Render("tab") + StatusDescStyle.Render(" switch") + sep +
				StatusKeyStyle.Render("d") + StatusDescStyle.Render(" yaml") + sep +
				StatusKeyStyle.Render("a") + StatusDescStyle.Render(" all ns") + sep +
				StatusKeyStyle.Render("/") + StatusDescStyle.Render(" search") + sep +
				StatusKeyStyle.Render(":") + StatusDescStyle.Render(" cmd") + sep +
				StatusKeyStyle.Render("c") + StatusDescStyle.Render(" ctx") + sep +
				StatusKeyStyle.Render("?") + StatusDescStyle.Render(" help") + sep +
				StatusKeyStyle.Render("q") + StatusDescStyle.Render(" quit")
		}
	}

	if m.statusMessage != "" {
		help = StatusSepStyle.Render(m.statusMessage) + StatusSepStyle.Render("  |  ") + help
	}

	return StatusBarStyle.Width(m.width).Render(help)
}

// clearDeleteConfirm closes the delete modal and resets its target so a
// later confirmation can't reuse a stale kind (e.g. "container" after
// switching back to Kubernetes mode).
func (m *Model) clearDeleteConfirm() {
	m.confirmDelete = false
	m.confirmDeleteKind = ""
	m.confirmDeleteTarget = ""
	m.confirmDeleteNamespace = ""
	m.confirmDeleteLabel = ""
}

func (m Model) deletePod(namespace, name string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := m.client.DeletePod(ctx, namespace, name)
		return DeletePodResultMsg{Name: namespace + "/" + name, Err: err}
	}
}

func (m Model) fetchContexts() tea.Msg {
	contexts, current, err := client.ListContexts(m.kubeconfig)
	return ContextsMsg{Contexts: contexts, Current: current, Err: err}
}

func (m Model) switchContext(contextName string) tea.Cmd {
	return func() tea.Msg {
		newClient, err := client.NewWithContext(m.kubeconfig, contextName, "default")
		return ContextSwitchedMsg{NewClient: newClient, Err: err}
	}
}

// toggleBackend switches between Kubernetes and Docker mode. Switching into
// Docker mode connects lazily — the Docker client is only ever constructed
// here, on first use, never at startup.
func (m Model) toggleBackend() tea.Msg {
	if m.backend == BackendDocker {
		return BackendSwitchedMsg{NewBackend: BackendKubernetes}
	}
	dc := m.dockerClient
	if dc == nil {
		var err error
		dc, err = dockerclient.New()
		if err != nil {
			return BackendSwitchedMsg{NewBackend: BackendDocker, Err: err}
		}
	}
	return BackendSwitchedMsg{NewBackend: BackendDocker, DockerClient: dc}
}

// handleBackendSwitched applies a completed backend switch to the model.
func (m Model) handleBackendSwitched(msg BackendSwitchedMsg) (tea.Model, tea.Cmd) {
	if msg.Err != nil {
		m.statusMessage = "docker: " + msg.Err.Error()
		return m, clearStatusCmd()
	}

	m.backend = msg.NewBackend
	contentWidth := m.width - 27
	contentHeight := m.height - 7

	if msg.NewBackend == BackendDocker {
		m.dockerClient = msg.DockerClient
		m.sidebarItems = append([]ResourceType{}, dockerResourceTypes...)
		m.containersView = NewContainersModel(m.dockerClient)
		m.imagesView = NewImagesModel(m.dockerClient)
		m.volumesView = NewVolumesModel(m.dockerClient)
		m.networksView = NewNetworksModel(m.dockerClient)
		m.containersView.SetSize(contentWidth, contentHeight)
		m.imagesView.SetSize(contentWidth, contentHeight)
		m.volumesView.SetSize(contentWidth, contentHeight)
		m.networksView.SetSize(contentWidth, contentHeight)
		m.sidebarSelected = 0
		m.currentResource = ResourceContainers
		m.focusedPanel = ContentPanel
		m.statusMessage = "switched to docker"
		return m, tea.Batch(
			m.containersView.Init(),
			m.imagesView.Init(),
			m.volumesView.Init(),
			m.networksView.Init(),
			m.fetchDockerInfo,
			clearStatusCmd(),
		)
	}

	// Back to Kubernetes: k8s views were never torn down, only the sidebar
	// contents changed — no reconstruction or refetch needed.
	sidebarItems := append([]ResourceType{}, k8sResourceTypes...)
	for _, am := range m.addonModels {
		sidebarItems = append(sidebarItems, m.addonByName[am.def.Name])
	}
	m.sidebarItems = sidebarItems
	m.sidebarSelected = 0
	m.currentResource = ResourcePods
	m.focusedPanel = ContentPanel
	m.statusMessage = "switched to kubernetes"
	return m, clearStatusCmd()
}

func (m Model) fetchDockerInfo() tea.Msg {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	info, err := m.dockerClient.Info(ctx)
	return DockerInfoMsg{Info: info, Err: err}
}

func (m Model) removeContainer(id, label string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := m.dockerClient.RemoveContainer(ctx, id, true)
		return RemoveContainerResultMsg{Name: label, Err: err}
	}
}

// deploymentReplicas returns a deployment's desired replica count, treating
// a nil Spec.Replicas (the API default) as 0.
func deploymentReplicas(dep *appsv1.Deployment) int32 {
	if dep.Spec.Replicas == nil {
		return 0
	}
	return *dep.Spec.Replicas
}

func (m Model) scaleDeployment(namespace, name string, replicas int32) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := m.client.ScaleDeployment(ctx, namespace, name, replicas)
		return ScaleDeploymentResultMsg{Name: name, Replicas: replicas, Err: err}
	}
}

func (m Model) containerAction(action, id, label string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var err error
		switch action {
		case "start":
			err = m.dockerClient.StartContainer(ctx, id)
		case "stop":
			err = m.dockerClient.StopContainer(ctx, id)
		case "restart":
			err = m.dockerClient.RestartContainer(ctx, id)
		}
		return ContainerActionResultMsg{Action: action, Name: label, Err: err}
	}
}

func (m Model) navigateToResource(resource ResourceType) (tea.Model, tea.Cmd) {
	for i, r := range m.sidebarItems {
		if r == resource {
			m.sidebarSelected = i
			break
		}
	}
	m.currentResource = resource
	m.currentView = ViewList
	m.focusedPanel = ContentPanel
	m.filterMode = false
	m.filterQuery = ""
	return m, m.initCurrentView()
}

func (m Model) renderContextList() string {
	var sb strings.Builder
	checkStyle := lipgloss.NewStyle().Foreground(ColorSuccess)
	for i, ctx := range m.contexts {
		style := TableRowStyle
		prefix := "  "
		if i == m.contextSelected {
			style = TableSelectedStyle
			prefix = "▸ "
		}
		marker := ""
		if ctx == m.contextCurrent {
			marker = " " + checkStyle.Render("✓")
		}
		sb.WriteString(style.Render(prefix+ctx) + marker + "\n")
	}
	return sb.String()
}

func (m Model) renderHelpOverlay() string {
	keyStyle := lipgloss.NewStyle().Foreground(ColorAccent).Bold(true)
	descStyle := lipgloss.NewStyle().Foreground(ColorText)
	sectionStyle := lipgloss.NewStyle().Foreground(ColorPrimary).Bold(true)

	type row struct{ k, d string }
	sections := []struct {
		title string
		rows  []row
	}{
		{"Navigation", []row{
			{"↑/k  ↓/j", "move up / down"},
			{"←/h  →/l", "move left / right"},
			{"tab", "switch panel"},
			{"enter", "select / confirm"},
			{"esc", "back / cancel"},
		}},
		{"Logs / YAML", []row{
			{"ctrl+d/u", "half page down / up"},
			{"g/G", "top / bottom"},
			{"f", "toggle follow (logs)"},
		}},
		{"Resource actions", []row{
			{"l", "pod/container logs"},
			{"s", "shell (pods/containers)"},
			{"d", "yaml / describe / inspect"},
			{"enter", "relations (pods)"},
			{"del", "delete pod / remove container"},
			{"S/x/R", "start/stop/restart (containers)"},
			{"+/-", "scale deployment up/down"},
		}},
		{"Global", []row{
			{"/", "filter resources"},
			{":", "command palette"},
			{"r", "refresh current view"},
			{"a", "toggle all namespaces"},
			{"c", "switch context"},
			{"D", "toggle docker/k8s mode"},
			{"?", "toggle this help"},
			{"q/ctrl+c", "quit"},
		}},
	}

	var buf strings.Builder
	buf.WriteString(LogoStyle.Render("  Key Bindings") + "\n\n")
	for _, sec := range sections {
		buf.WriteString(sectionStyle.Render(sec.title) + "\n")
		for _, r := range sec.rows {
			kw := lipgloss.NewStyle().Width(14).Render(keyStyle.Render(r.k))
			buf.WriteString("  " + kw + descStyle.Render(r.d) + "\n")
		}
		buf.WriteString("\n")
	}
	buf.WriteString(lipgloss.NewStyle().Foreground(ColorMuted).Render("press ? or esc to close"))

	box := DialogStyle.Width(44).Render(buf.String())
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

func clearStatusCmd() tea.Cmd {
	return tea.Tick(5*time.Second, func(time.Time) tea.Msg {
		return ClearStatusMsg{}
	})
}

// Message types
type TickMsg struct{}
type ClearStatusMsg struct{}

// ErrorMsg reports a failed fetch. Scoped errors name the list that failed
// (Resource, or Addon for addon lists) so its view can show the error instead
// of loading forever. Background all-namespaces preloads send unscoped
// errors: they must not mark the visible list as failed.
type ErrorMsg struct {
	Err      error
	Scoped   bool
	Resource ResourceType
	Addon    string
}
type AllNamespacesToggleMsg struct{}
type ExecFinishedMsg struct{ Err error }
type DeletePodResultMsg struct {
	Name string
	Err  error
}
type ScaleDeploymentResultMsg struct {
	Name     string
	Replicas int32
	Err      error
}
type ClusterInfoMsg struct {
	Version string
}
type ContextsMsg struct {
	Contexts []string
	Current  string
	Err      error
}
type ContextSwitchedMsg struct {
	NewClient *client.Client
	Err       error
}
type BackendSwitchedMsg struct {
	NewBackend   Backend
	DockerClient *dockerclient.Client
	Err          error
}
type DockerInfoMsg struct {
	Info dockersystem.Info
	Err  error
}
type RemoveContainerResultMsg struct {
	Name string
	Err  error
}
type ContainerActionResultMsg struct {
	Action string
	Name   string
	Err    error
}
