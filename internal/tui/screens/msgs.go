package screens

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
)

// Messages screens send to the root model.

// ShowActionPreviewMsg asks the root to show an action plan. If the plan is
// available and the user presses Enter, the root dispatches Confirm.
type ShowActionPreviewMsg struct {
	Plan    core.ActionPlan
	Confirm tea.Msg
}

// StartScanMsg asks the root to start a scan. Only sent after a preview.
type StartScanMsg struct{}

// StartCheckMsg asks the root to check for updates. Only sent after a preview.
type StartCheckMsg struct{}

// StartAnalysisMsg asks the root to analyze the saved software list. Only
// sent after a preview.
type StartAnalysisMsg struct{}

// StartTidyFindMsg asks the root to look for things to tidy. Only sent
// after a preview.
type StartTidyFindMsg struct{}

// RequestCleanupMsg asks the root to plan removing these items (with a
// fresh dependency check) plus these clean-up steps, and show the preview.
type RequestCleanupMsg struct {
	Items []core.SoftwareItem
	Tidy  []core.UpdateStep
}

// ApplyCleanupMsg asks the root to run removal and clean-up steps in the
// terminal. Only sent after the user confirms the preview with r.
type ApplyCleanupMsg struct{ Steps []core.UpdateStep }

// RequestInstallMsg asks the root to plan installing catalogue entries and
// show the preview.
type RequestInstallMsg struct{ IDs []string }

// ApplyInstallMsg asks the root to run install steps in the terminal. Only
// sent after the user confirms the preview.
type ApplyInstallMsg struct{ Steps []core.UpdateStep }

// RequestApplyMsg asks the root to plan these updates and show the preview.
type RequestApplyMsg struct{ Updates []core.Update }

// ApplyUpdatesMsg asks the root to run planned steps in the terminal. Only
// sent after the user confirms the preview that lists them.
type ApplyUpdatesMsg struct{ Steps []core.UpdateStep }

// ClearInventoryMsg asks the root to delete the saved software list. Only
// sent after a preview.
type ClearInventoryMsg struct{}

// SetModeMsg asks the root to switch mode and persist it.
type SetModeMsg struct{ Mode config.Mode }

// SetThemeMsg asks the root to switch theme and persist it.
type SetThemeMsg struct{ Theme config.Theme }

// SetShowHintsMsg asks the root to toggle the hint row and persist it.
type SetShowHintsMsg struct{ Show bool }

// SetConfirmActionsMsg asks the root to toggle action confirmation and persist it.
type SetConfirmActionsMsg struct{ Confirm bool }

// StatusMsg asks the root to show a status-bar message.
type StatusMsg struct{ Status components.Status }

// NavigateMsg asks the root to open a module, and Tab, if set, one of its
// tabs.
type NavigateMsg struct {
	Section nav.Section
	Tab     string
}

func send(msg tea.Msg) tea.Cmd {
	return func() tea.Msg { return msg }
}

// requestScan builds the scan preview request.
func requestScan(ctx Context) tea.Cmd {
	return send(ShowActionPreviewMsg{Plan: ScanPlan(ctx), Confirm: StartScanMsg{}})
}

// requestCheck builds the update-check preview request.
func requestCheck(ctx Context) tea.Cmd {
	return send(ShowActionPreviewMsg{Plan: CheckPlan(ctx), Confirm: StartCheckMsg{}})
}

// requestAnalysis builds the analysis preview request.
func requestAnalysis(ctx Context) tea.Cmd {
	return send(ShowActionPreviewMsg{Plan: AnalyzePlan(ctx), Confirm: StartAnalysisMsg{}})
}

// requestTidyFind builds the "look for things to tidy" preview request.
func requestTidyFind(ctx Context) tea.Cmd {
	return send(ShowActionPreviewMsg{Plan: TidyFindPlan(ctx), Confirm: StartTidyFindMsg{}})
}

// SetAIEnabledMsg asks the root to turn AI explanations on or off and
// persist it.
type SetAIEnabledMsg struct{ Enabled bool }

// RequestExplainMsg asks the root to preview sending Question to the AI.
// Nothing is sent until the user confirms the preview.
type RequestExplainMsg struct{ Subject, Question string }

// StartExplainMsg sends the question. Only sent after the preview.
type StartExplainMsg struct{ Subject, Question string }

// SearchMsg opens Program Remover with its search box active.
type SearchMsg struct{}

// RefreshExtensionsMsg asks the root to read the AI apps' setup again.
type RefreshExtensionsMsg struct{}

// ChangeExtensionMsg asks the root to remove an extension, or turn a plugin
// on or off. Only sent after a preview.
type ChangeExtensionMsg struct {
	Ext    core.Extension
	Remove bool
	On     bool
}

// EndProcessMsg asks the root to end a program. Only sent after a preview.
type EndProcessMsg struct{ Proc core.ProcessStats }

// StartStorageScanMsg asks the root to look through a folder.
type StartStorageScanMsg struct{ Path string }

// CancelStorageScanMsg stops a running storage scan.
type CancelStorageScanMsg struct{}

// FindDuplicatesMsg starts a duplicate search on the scan's files.
type FindDuplicatesMsg struct{ MinMB int }

// CancelDuplicatesMsg stops it; ClearDuplicatesMsg forgets the result, to
// search again.
type (
	CancelDuplicatesMsg struct{}
	ClearDuplicatesMsg  struct{}
)

// TrashFilesMsg sends files to the Recycle Bin, or deletes them for good.
// Only sent after a preview.
type TrashFilesMsg struct{ Req core.StorageTrashRequest }

// RestoreFilesMsg puts files back from the Recycle Bin. Only sent after a
// preview.
type RestoreFilesMsg struct{ Files []core.StorageFile }

// OpenTabMsg opens another tab of the module on show.
type OpenTabMsg struct{ Name string }

// RevealPathMsg asks the root to open a folder in the file manager.
type RevealPathMsg struct{ Path string }

// RefreshStartupMsg asks the root to read the startup programs again.
type RefreshStartupMsg struct{}

// ChangeStartupMsg asks the root to turn a startup program on or off. Only
// sent after a preview.
type ChangeStartupMsg struct {
	Item core.StartupItem
	On   bool
}
