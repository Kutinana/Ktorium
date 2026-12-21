package main

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestInterfaceAnimationUsesSpringPeriods(t *testing.T) {
	type occurrence struct{ file, scope, expression string }
	allowed := map[occurrence]string{
		{"chrome.go", "animationDelta", "50*time.Millisecond"}:                  "帧时钟的步长上限",
		{"chrome.go", "tooltipDelay", "600*time.Millisecond"}:                   "提示出现前的悬停等待",
		{"custom_fonts.go", "fontPollInterval", "time.Second"}:                  "检查已选择的字体文件和作品字体配置是否在磁盘上改变的间隔",
		{"file_ops.go", "showFileToast", "2500*time.Millisecond"}:               "文件提示的停留时长",
		{"file_preferences.go", "idleAutoSaveDelay", "2*time.Second"}:           "停止输入后自动保存的等待",
		{"menu.go", "inputScroll", "60*time.Millisecond"}:                       "精确滚动事件之间暂缓回弹",
		{"paper.go", "inputScroll", "60*time.Millisecond"}:                      "精确滚动事件之间暂缓回弹",
		{"paper_pairs.go", "pairTabIdle", "500*time.Millisecond"}:               "成对符号提示出现前的等待",
		{"preview_error.go", "previewCopiedFor", "1500*time.Millisecond"}:       "已复制提示的停留时长",
		{"preview_pane.go", "input", "60*time.Millisecond"}:                     "精确滚动事件之间暂缓回弹",
		{"preview_session.go", "previewEditDelay", "250*time.Millisecond"}:      "等待输入稳定后再启动试读",
		{"project_scan.go", "projectScanInterval", "2*time.Second"}:             "后台检查项目目录和剧本索引的间隔",
		{"project_scan.go", "projectRefreshTurn", "480*time.Millisecond"}:       "手动刷新图标旋转一圈的时长",
		{"panel_scroll.go", "input", "60*time.Millisecond"}:                     "精确滚动事件之间暂缓回弹",
		{"stage_draw.go", "stageEndingFade", "1200*time.Millisecond"}:           "舞台结尾的黑场时长",
		{"stage_draw.go", "stageEndingTitleAt", "300*time.Millisecond"}:         "舞台在黑场后显示结尾字幕的等待",
		{"stage_draw.go", "stageEndingTitleIn", "600*time.Millisecond"}:         "舞台结尾字幕的淡入时长",
		{"stage_view.go", "stagePoll", "750*time.Millisecond"}:                  "舞台素材更改的轮询间隔",
		{"stage_view.go", "portraitMoveDuration", "300*time.Millisecond"}:       "剧本立绘在舞台上换位的场景时间",
		{"workspace_divider.go", "dividerFadeDuration", "120*time.Millisecond"}: "分界线悬停高光按交互规格在 120 ms 内淡入或淡出",
	}
	allowed[occurrence{"internal/history/store.go", "autoBackupInterval", "5*time.Minute"}] = "自动保存备份的最短间隔"
	allowed[occurrence{"paper_width.go", "paperWidthBudget", "2*time.Millisecond"}] = "每帧补排稿件非可见行的耗时预算"
	allowed[occurrence{"lab.go", "windowResizeQuiet", "120*time.Millisecond"}] = "窗口尺寸停止变化后恢复非可见行补排和舞台图片解码的防抖等待"
	allowed[occurrence{"settings_card.go", "settingsRevealDuration", "1200*time.Millisecond"}] = "设置目标行提示的停留时长"
	allowed[occurrence{"settings_card.go", "settingsHoverCatDelay", "220*time.Millisecond"}] = "悬停设置分类后向右展开子窗口的等待"
	allowed[occurrence{"chrome.go", "hoverOpenDelay", "260*time.Millisecond"}] = "悬停侧栏按钮后自动展开菜单或设置的等待"
	allowed[occurrence{"chrome.go", "hoverSwitchDelay", "80*time.Millisecond"}] = "竖栏弹出层之间悬停切换的防抖等待"
	allowed[occurrence{"chrome.go", "hoverCloseDelay", "280*time.Millisecond"}] = "指针移出未固定弹出层后自动收起的宽限时间"
	allowed[occurrence{"core_diagnostics.go", "coreDiagnosticDelay", "250*time.Millisecond"}] = "输入稳定后提交 Core 静态诊断"
	allowed[occurrence{"problems.go", "problemEditDelay", "600*time.Millisecond"}] = "原文检查防抖"
	allowed[occurrence{"problems.go", "problemLineDelay", "1500*time.Millisecond"}] = "当前编辑行延后报错"
	allowed[occurrence{"problems.go", "problemRevealDuration", "1200*time.Millisecond"}] = "问题定位浅底的显示时长"
	allowed[occurrence{"editor_bars.go", "actionToastHold", "5*time.Second"}] = "操作提示的停留时长"
	allowed[occurrence{"update_check.go", "updateStartupDelay", "5*time.Second"}] = "启动后发起后台更新检查的等待"
	allowed[occurrence{"update_check.go", "updateCheckInterval", "24*time.Hour"}] = "自动更新检查的最短间隔"
	allowed[occurrence{"update_check.go", "updateTimeout", "10*time.Second"}] = "更新检查网络请求的超时"
	allowed[occurrence{"internal/recovery/store.go", "recoveryInterval", "20*time.Second"}] = "未保存草稿的恢复文件写入间隔"
	allowed[occurrence{"internal/stage/asset_index.go", "assetIndexTTL", "2*time.Second"}] = "复用素材索引期间禁止重复扫描的最小间隔"
	allowed[occurrence{"internal/stagingux/panel.go", "scrollIdle", "200*time.Millisecond"}] = "演出联想滚动停顿后丢弃上一手势不足一行的余量"
	allowed[occurrence{"internal/stage/cues.go", "CueFadeIn", "150*time.Millisecond"}] = "演出规格规定的场记条入场时长"
	allowed[occurrence{"internal/stage/cues.go", "CueHold", "2200*time.Millisecond"}] = "活动场记条开始淡出前的停留时长"
	allowed[occurrence{"internal/stage/cues.go", "CueFadeOut", "300*time.Millisecond"}] = "演出规格规定的场记条退场时长"
	seen := make(map[occurrence]bool)
	visit := func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		timePackage := ""
		for _, imp := range file.Imports {
			if name, _ := strconv.Unquote(imp.Path.Value); name == "time" {
				timePackage = "time"
				if imp.Name != nil {
					timePackage = imp.Name.Name
				}
			}
		}
		if timePackage == "" || timePackage == "_" {
			return nil
		}
		check := func(scope string, expr ast.Expr) {
			var out bytes.Buffer
			if err := format.Node(&out, fset, expr); err != nil {
				t.Fatal(err)
			}
			name := strings.TrimPrefix(filepath.ToSlash(path), "../../")
			key := occurrence{name, scope, strings.Join(strings.Fields(out.String()), "")}
			if allowed[key] == "" || seen[key] {
				t.Errorf("%s 的 %s：界面动效请用 motion.Press/Control/Layout/Caret/Selection 弹簧，内容计时加进白名单并写理由",
					fset.Position(expr.Pos()), out.String())
			}
			seen[key] = true
		}
		var parents []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				parents = parents[:len(parents)-1]
				return false
			}
			defer func() { parents = append(parents, n) }()
			name := timeMember(n, timePackage)
			if name == "" {
				return true
			}
			expr := n.(ast.Expr)
			scope := ""
			var constant *ast.ValueSpec
			var conversion *ast.CallExpr
			inConst := false
			for i := len(parents) - 1; i >= 0; i-- {
				switch p := parents[i].(type) {
				case *ast.BinaryExpr:
					if expr == n {
						expr = p
					}
				case *ast.CallExpr:
					if p.Fun == n {
						conversion = p
					}
				case *ast.ValueSpec:
					constant = p
				case *ast.GenDecl:
					inConst = inConst || p.Tok == token.CONST
				case *ast.FuncDecl:
					scope = p.Name.Name
				}
			}
			if inConst && constant != nil {
				scope = constant.Names[0].Name
				if name == "Duration" && constant.Type == n {
					for _, value := range constant.Values {
						// Time unit expressions are already checked at the selector.
						if !containsTimeUnit(value, timePackage) {
							check(scope, value)
						}
					}
				} else if name == "Duration" && conversion != nil && !containsTimeUnit(conversion, timePackage) {
					check(scope, conversion)
				} else if isTimeUnit(name) {
					check(scope, expr)
				}
			} else if name == "Millisecond" {
				check(scope, expr)
			}
			return true
		})
		return nil
	}
	for _, root := range []string{".", filepath.Join("..", "..", "internal")} {
		if err := filepath.WalkDir(root, visit); err != nil {
			t.Fatal(err)
		}
	}
	for entry, reason := range allowed {
		if !seen[entry] {
			t.Errorf("未用到的计时白名单项 %s %s %s（%s）", entry.file, entry.scope, entry.expression, reason)
		}
	}
}

func timeMember(node ast.Node, pkg string) string {
	switch n := node.(type) {
	case *ast.SelectorExpr:
		if id, ok := n.X.(*ast.Ident); ok && id.Name == pkg {
			return n.Sel.Name
		}
	case *ast.Ident:
		if pkg == "." {
			return n.Name
		}
	}
	return ""
}

func isTimeUnit(name string) bool {
	switch name {
	case "Nanosecond", "Microsecond", "Millisecond", "Second", "Minute", "Hour":
		return true
	}
	return false
}

func containsTimeUnit(expr ast.Expr, pkg string) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		found = found || isTimeUnit(timeMember(n, pkg))
		return !found
	})
	return found
}
