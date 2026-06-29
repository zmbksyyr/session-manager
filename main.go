package main

import (
	"fmt"

	"github.com/lxn/walk"
	decl "github.com/lxn/walk/declarative"
)

type SessionWindow struct {
	*walk.MainWindow
	tableView      *walk.TableView
	model          *SessionModel
	bakModel       *BakModel
	selectAll      *walk.CheckBox
	store          *SessionStore
	currentSrc     string
	viewMode       string // "codex", "opencode", "bak", "del"
	btnBackup      *walk.PushButton
	btnDelete      *walk.PushButton
	btnRestore     *walk.PushButton
	btnDelBak      *walk.PushButton
	btnEmptyBak    *walk.PushButton
	btnCodex       *walk.PushButton
	btnOpenCode    *walk.PushButton
	btnBak         *walk.PushButton
	btnDelManager  *walk.PushButton
}

func main() {
	mw := new(SessionWindow)
	mw.store = LoadSessions()
	mw.viewMode = "codex"
	mw.model = NewSessionModel(mw.store.Codex)

	if err := (decl.MainWindow{
		AssignTo: &mw.MainWindow,
		Title:    "会话管理器",
		MinSize:  decl.Size{850, 560},
		Size:     decl.Size{850, 560},
		Layout:   decl.VBox{MarginsZero: true},
		Children: []decl.Widget{
			decl.Composite{
				Layout: decl.HBox{Margins: decl.Margins{10, 10, 10, 5}},
				Children: []decl.Widget{
					decl.PushButton{
						AssignTo:  &mw.btnCodex,
						Text:      fmt.Sprintf("Codex (%d)", len(mw.store.Codex)),
						MinSize:   decl.Size{110, 32},
						OnClicked: func() { mw.showCodex() },
					},
					decl.PushButton{
						AssignTo:  &mw.btnOpenCode,
						Text:      fmt.Sprintf("OpenCode (%d)", len(mw.store.OpenCode)),
						MinSize:   decl.Size{110, 32},
						OnClicked: func() { mw.showOpenCode() },
					},
					decl.PushButton{
						AssignTo:  &mw.btnBak,
						Text:      "备份管理",
						MinSize:   decl.Size{90, 32},
						OnClicked: func() { mw.showBak() },
					},
					decl.PushButton{
						AssignTo:  &mw.btnDelManager,
						Text:      "删除管理",
						MinSize:   decl.Size{90, 32},
						OnClicked: func() { mw.showDelManager() },
					},
					decl.HSpacer{},
					decl.PushButton{
						Text:      "刷新",
						MinSize:   decl.Size{80, 32},
						OnClicked: func() { mw.refresh() },
					},
				},
			},
			decl.Composite{
				Layout: decl.HBox{Margins: decl.Margins{10, 5, 10, 5}},
				Children: []decl.Widget{
					decl.CheckBox{
						AssignTo: &mw.selectAll,
						Text:     "全选",
						OnCheckedChanged: func() {
							checked := mw.selectAll.Checked()
							if mw.viewMode == "bak" || mw.viewMode == "del" {
								for _, e := range mw.bakModel.Items() {
									e.Checked = checked
								}
							} else {
								for _, s := range mw.model.Items() {
									s.Checked = checked
								}
							}
							mw.tableView.Invalidate()
						},
					},
					decl.HSpacer{},
				},
			},
			decl.TableView{
				AssignTo:   &mw.tableView,
				Model:      mw.model,
				CheckBoxes: true,
				Columns: []decl.TableViewColumn{
					{Title: "序号", Width: 50},
					{Title: "会话标题", Width: 440},
					{Title: "时间", Width: 150},
				},
			},
			decl.Composite{
				Layout: decl.HBox{Margins: decl.Margins{10, 5, 10, 10}},
				Children: []decl.Widget{
					decl.PushButton{
						AssignTo:  &mw.btnBackup,
						Text:      "备份选中",
						MinSize:   decl.Size{100, 32},
						OnClicked: func() { mw.backupSelected() },
					},
					decl.PushButton{
						AssignTo:  &mw.btnDelete,
						Text:      "删除选中",
						MinSize:   decl.Size{100, 32},
						OnClicked: func() { mw.deleteSelected() },
					},
					decl.PushButton{
						AssignTo:  &mw.btnRestore,
						Text:      "恢复选中",
						MinSize:   decl.Size{100, 32},
						Visible:   false,
						OnClicked: func() { mw.restoreSelected() },
					},
					decl.PushButton{
						AssignTo:  &mw.btnDelBak,
						Text:      "删除备份",
						MinSize:   decl.Size{100, 32},
						Visible:   false,
						OnClicked: func() { mw.deleteBakSelected() },
					},
					decl.PushButton{
						AssignTo:  &mw.btnEmptyBak,
						Text:      "清空回收站",
						MinSize:   decl.Size{100, 32},
						Visible:   false,
						OnClicked: func() { mw.emptyBak() },
					},
					decl.HSpacer{},
				},
			},
		},
	}.Create()); err != nil {
		panic(err)
	}

	mw.tableView.ItemActivated().Attach(func() {
		mw.viewSelected()
	})
	mw.updateTitle()
	mw.Run()
}

func (mw *SessionWindow) showView(src string) {
	mw.viewMode = src
	mw.selectAll.SetChecked(false)
	mw.btnBackup.SetVisible(src == "codex" || src == "opencode")
	mw.btnDelete.SetVisible(src == "codex" || src == "opencode")
	mw.btnRestore.SetVisible(src == "bak" || src == "del")
	mw.btnDelBak.SetVisible(src == "bak" || src == "del")
	mw.btnEmptyBak.SetVisible(src == "del")
}

func (mw *SessionWindow) showCodex() {
	mw.currentSrc = "codex"
	mw.model = NewSessionModel(mw.store.Codex)
	mw.tableView.SetModel(mw.model)
	mw.showView("codex")
	mw.updateTitle()
}

func (mw *SessionWindow) showOpenCode() {
	mw.currentSrc = "opencode"
	mw.model = NewSessionModel(mw.store.OpenCode)
	mw.tableView.SetModel(mw.model)
	mw.showView("opencode")
	mw.updateTitle()
}

func (mw *SessionWindow) showBak() {
	entries := LoadBackupEntries()
	mw.bakModel = NewBakModel(entries)
	mw.tableView.SetModel(mw.bakModel)
	mw.showView("bak")
	mw.SetTitle(fmt.Sprintf("会话管理器 - 备份管理 (%d)", len(entries)))
}

func (mw *SessionWindow) showDelManager() {
	entries := LoadDeletedEntries()
	mw.bakModel = NewBakModel(entries)
	mw.tableView.SetModel(mw.bakModel)
	mw.showView("del")
	mw.SetTitle(fmt.Sprintf("会话管理器 - 删除管理 (%d)", len(entries)))
}

func (mw *SessionWindow) updateTitle() {
	mw.SetTitle(fmt.Sprintf("会话管理器 - Codex(%d) & OpenCode(%d)",
		len(mw.store.Codex), len(mw.store.OpenCode)))
}

func (mw *SessionWindow) refresh() {
	mw.store = LoadSessions()
	mw.btnCodex.SetText(fmt.Sprintf("Codex (%d)", len(mw.store.Codex)))
	mw.btnOpenCode.SetText(fmt.Sprintf("OpenCode (%d)", len(mw.store.OpenCode)))
	entries := LoadDeletedEntries()
	mw.btnDelManager.SetText(fmt.Sprintf("删除管理 (%d)", len(entries)))

	switch mw.viewMode {
	case "codex":
		mw.showCodex()
	case "opencode":
		mw.showOpenCode()
	case "bak":
		mw.showBak()
	case "del":
		mw.showDelManager()
	}
}

func (mw *SessionWindow) backupSelected() {
	if mw.viewMode != "codex" && mw.viewMode != "opencode" {
		return
	}
	selected := getCheckedSessions(mw.model)
	if len(selected) == 0 {
		walk.MsgBox(mw, "提示", "请先选择要备份的会话", walk.MsgBoxIconInformation)
		return
	}
	failed := execBatch(selected, func(s *Session) error { return BackupSession(s) })
	success := len(selected) - failed
	if failed == 0 {
		walk.MsgBox(mw, "完成", fmt.Sprintf("已备份 %d 条会话到 bak", success), walk.MsgBoxIconInformation)
	} else {
		walk.MsgBox(mw, "部分失败", fmt.Sprintf("成功备份 %d 条，%d 条失败", success, failed), walk.MsgBoxIconWarning)
	}
}

func (mw *SessionWindow) deleteSelected() {
	if mw.viewMode != "codex" && mw.viewMode != "opencode" {
		return
	}
	selected := getCheckedSessions(mw.model)
	if len(selected) == 0 {
		walk.MsgBox(mw, "提示", "请先选择要删除的会话", walk.MsgBoxIconInformation)
		return
	}
	if walk.MsgBox(mw, "确认删除",
		fmt.Sprintf("确定要删除选中的 %d 条会话吗？\n(会自动移到删除管理)", len(selected)),
		walk.MsgBoxOKCancel|walk.MsgBoxIconQuestion) != walk.DlgCmdOK {
		return
	}

	failed := execBatch(selected, func(s *Session) error { return DeleteSession(s) })
	mw.model.RemoveChecked()
	if mw.currentSrc == "codex" {
		mw.store.Codex = mw.model.Items()
	} else {
		mw.store.OpenCode = mw.model.Items()
	}
	mw.refresh()

	success := len(selected) - failed
	if failed == 0 {
		walk.MsgBox(mw, "完成", fmt.Sprintf("已删除 %d 条会话(已移到删除管理)", success), walk.MsgBoxIconInformation)
	} else {
		walk.MsgBox(mw, "部分失败", fmt.Sprintf("成功删除 %d 条，%d 条失败", success, failed), walk.MsgBoxIconWarning)
	}
}

func (mw *SessionWindow) restoreSelected() {
	if mw.viewMode != "bak" && mw.viewMode != "del" {
		return
	}
	selected := getCheckedBak(mw.bakModel)
	if len(selected) == 0 {
		walk.MsgBox(mw, "提示", "请先选择要恢复的备份", walk.MsgBoxIconInformation)
		return
	}
	if walk.MsgBox(mw, "确认恢复",
		fmt.Sprintf("确定要恢复选中的 %d 条会话吗？", len(selected)),
		walk.MsgBoxOKCancel|walk.MsgBoxIconQuestion) != walk.DlgCmdOK {
		return
	}

	var keepInBak bool
	if mw.viewMode == "bak" {
		keepInBak = true
	}
	failed := execBatchBak(selected, func(e *BakEntry) error {
		if err := RestoreEntry(e); err != nil {
			return err
		}
		if !keepInBak {
			return DeleteBakEntry(e)
		}
		return nil
	})
	mw.bakModel.RemoveChecked()
	mw.refresh()

	success := len(selected) - failed
	if failed == 0 {
		walk.MsgBox(mw, "完成", fmt.Sprintf("已恢复 %d 条会话", success), walk.MsgBoxIconInformation)
	} else {
		walk.MsgBox(mw, "部分失败", fmt.Sprintf("成功恢复 %d 条，%d 条失败", success, failed), walk.MsgBoxIconWarning)
	}
}

func (mw *SessionWindow) deleteBakSelected() {
	if mw.viewMode != "bak" && mw.viewMode != "del" {
		return
	}
	selected := getCheckedBak(mw.bakModel)
	if len(selected) == 0 {
		walk.MsgBox(mw, "提示", "请先选择要删除的备份", walk.MsgBoxIconInformation)
		return
	}
	if walk.MsgBox(mw, "确认删除",
		fmt.Sprintf("确定要删除选中的 %d 条备份吗？\n(此操作不可恢复！)", len(selected)),
		walk.MsgBoxOKCancel|walk.MsgBoxIconQuestion) != walk.DlgCmdOK {
		return
	}

	failed := execBatchBak(selected, DeleteBakEntry)
	mw.bakModel.RemoveChecked()
	mw.refresh()

	success := len(selected) - failed
	if failed == 0 {
		walk.MsgBox(mw, "完成", fmt.Sprintf("已删除 %d 条备份", success), walk.MsgBoxIconInformation)
	} else {
		walk.MsgBox(mw, "部分失败", fmt.Sprintf("成功删除 %d 条，%d 条失败", success, failed), walk.MsgBoxIconWarning)
	}
}

func (mw *SessionWindow) emptyBak() {
	if mw.viewMode != "del" {
		return
	}
	entries := LoadDeletedEntries()
	if len(entries) == 0 {
		walk.MsgBox(mw, "提示", "回收站已空", walk.MsgBoxIconInformation)
		return
	}
	if walk.MsgBox(mw, "清空回收站",
		fmt.Sprintf("确定要清空回收站吗？\n(将永久删除 %d 条备份，此操作不可恢复！)", len(entries)),
		walk.MsgBoxOKCancel|walk.MsgBoxIconWarning) != walk.DlgCmdOK {
		return
	}
	success, err := EmptyDeletedEntries()
	if err != nil {
		walk.MsgBox(mw, "错误", fmt.Sprintf("清空失败: %v", err), walk.MsgBoxIconError)
		return
	}
	mw.refresh()
	walk.MsgBox(mw, "完成", fmt.Sprintf("已清空 %d 条备份", success), walk.MsgBoxIconInformation)
}

// ---------- Helpers ----------

func getCheckedSessions(m *SessionModel) []*Session {
	var sel []*Session
	for _, s := range m.Items() {
		if s.Checked {
			sel = append(sel, s)
		}
	}
	return sel
}

func getCheckedBak(m *BakModel) []*BakEntry {
	var sel []*BakEntry
	for _, e := range m.Items() {
		if e.Checked {
			sel = append(sel, e)
		}
	}
	return sel
}

func (mw *SessionWindow) viewSelected() {
	idx := mw.tableView.CurrentIndex()
	if idx < 0 {
		return
	}

	var content string
	var err error
	var title string

	switch mw.viewMode {
	case "codex", "opencode":
		items := mw.model.Items()
		if idx >= len(items) {
			return
		}
		s := items[idx]
		title = s.Title
		content, err = GetSessionContent(s)
	case "bak", "del":
		items := mw.bakModel.Items()
		if idx >= len(items) {
			return
		}
		e := items[idx]
		title = e.Title
		content, err = GetBakContent(e)
	}

	if err != nil {
		walk.MsgBox(mw, "错误", fmt.Sprintf("读取会话失败: %v", err), walk.MsgBoxIconError)
		return
	}

	var dlg *walk.Dialog
	var viewFont decl.Font = decl.Font{Family: "Microsoft YaHei UI", PointSize: 12}
	if err := (decl.Dialog{
		AssignTo: &dlg,
		Title:    fmt.Sprintf("会话内容 - %s", truncateTitle(title)),
		MinSize:  decl.Size{800, 600},
		Size:     decl.Size{800, 600},
		Layout:   decl.VBox{Margins: decl.Margins{10, 10, 10, 10}},
		Children: []decl.Widget{
			decl.TextEdit{
				Text:     content,
				ReadOnly: true,
				VScroll:  true,
				Font:     viewFont,
				MinSize:  decl.Size{760, 520},
			},
			decl.Composite{
				Layout: decl.HBox{},
				Children: []decl.Widget{
					decl.HSpacer{},
					decl.PushButton{
						Text:      "关闭",
						OnClicked: func() { dlg.Close(0) },
					},
				},
			},
		},
	}.Create(mw)); err != nil {
		walk.MsgBox(mw, "错误", fmt.Sprintf("显示对话框失败: %v", err), walk.MsgBoxIconError)
		return
	}
	dlg.Run()
}

func execBatch(sessions []*Session, fn func(*Session) error) int {
	var failed int
	for _, s := range sessions {
		if err := fn(s); err != nil {
			failed++
		}
	}
	return failed
}

func execBatchBak(entries []*BakEntry, fn func(*BakEntry) error) int {
	var failed int
	for _, e := range entries {
		if err := fn(e); err != nil {
			failed++
		}
	}
	return failed
}
