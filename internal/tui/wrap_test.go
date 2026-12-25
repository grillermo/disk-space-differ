package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/grillermo/disk-space-differ/internal/model"
	"github.com/grillermo/disk-space-differ/internal/report"
)

func assertFits(t *testing.T, out string, width, height int) {
	t.Helper()
	for i, line := range strings.Split(out, "\n") {
		if w := lipgloss.Width(line); w > width {
			t.Errorf("line %d is %d columns wide, want <= %d: %q", i+1, w, width, line)
		}
	}
	if height > 0 {
		if h := lipgloss.Height(out); h > height {
			t.Errorf("view is %d lines tall, want <= %d\n%s", h, height, out)
		}
	}
}

func manyRowsResult(n int) *report.Result {
	now := time.Now()
	curDirs := []model.DirStat{{Path: "/tmp/sandbox", Usage: int64(n) * 10 << 20, SelfUsage: 1024}}
	prevDirs := []model.DirStat{{Path: "/tmp/sandbox", Usage: int64(n) * 5 << 20, SelfUsage: 1024}}
	var rows []model.GrowthRow
	for i := range n {
		p := fmt.Sprintf("/tmp/sandbox/folder-%02d", i)
		cur := int64(n-i) * 10 << 20
		prev := int64(n-i) * 5 << 20
		curDirs = append(curDirs, model.DirStat{Path: p, Usage: cur, SelfUsage: cur})
		prevDirs = append(prevDirs, model.DirStat{Path: p, Usage: prev, SelfUsage: prev})
		rows = append(rows, model.GrowthRow{
			Path: p, Kind: model.Changed, Delta: cur - prev, SubtreeDelta: cur - prev,
			Usage: cur, PrevUsage: prev,
		})
	}
	return &report.Result{
		Root:  "/tmp/sandbox",
		Scans: report.MinScans,
		Current: &model.Snapshot{
			Root: "/tmp/sandbox", StartedAt: now, Duration: 250 * time.Millisecond,
			TotalUsage: int64(n) * 10 << 20, ItemCount: 12345, Dirs: curDirs,
		},
		Previous: &model.Snapshot{
			Root: "/tmp/sandbox", StartedAt: now.Add(-48 * time.Hour),
			TotalUsage: int64(n) * 5 << 20, Dirs: prevDirs,
		},
		Rows: rows,
	}
}

func TestTableViewWrapsHintsAndChromeWithinNarrowTerminal(t *testing.T) {
	m := testModel(t, []*report.Result{manyRowsResult(20)})
	m.width, m.height = 40, 24

	out := m.View()
	t.Log("\n" + out)
	assertFits(t, out, 40, 24)

	for _, hint := range []string{
		"growth", "scans 2", "↑↓ move", "→ inside folder", "← back",
		"+/- scans", "enter inspect", "/ filter", "tab view",
		"space path", "s scan folder", "d delete", "o open",
		"r rescan all", "q quit",
	} {
		if !strings.Contains(out, hint) {
			t.Errorf("narrow table view lost hint %q", hint)
		}
	}

	// A long status message must wrap inside the footer without overflowing
	// either width or height.
	m.status = "opened /Users/example/Library/Developer/Xcode/DerivedData/LongProjectName"
	m.clampScroll()
	out = m.View()
	assertFits(t, out, 40, 24)
	if !strings.Contains(out, "LongProjectName") {
		t.Error("wrapped status line dropped the tail of the status message")
	}

	// Filter-editing mode wraps its own hints and long queries too.
	m.status = ""
	typeText(m, "/some very long filter query that does not fit on one narrow line")
	out = m.View()
	assertFits(t, out, 40, 24)
	for _, hint := range []string{
		"filter", "↑↓ move", "esc clear filter",
		"ctrl+w delete word", "tab back to list", "enter inspect",
	} {
		if !strings.Contains(out, hint) {
			t.Errorf("narrow filter view lost hint %q", hint)
		}
	}
}

func TestInspectViewWrapsHintsAndFitsNarrowTerminal(t *testing.T) {
	m := testModel(t, []*report.Result{manyRowsResult(20)})
	m.rows = []model.GrowthRow{{Path: "/tmp/sandbox"}}
	press(m, tea.KeyEnter)
	if m.state != stateInspect {
		t.Fatal("enter did not open inspect mode")
	}
	m.width, m.height = 40, 24
	m.clampScroll()

	out := m.View()
	t.Log("\n" + out)
	assertFits(t, out, 40, 24)

	for _, hint := range []string{
		"inspect", "↑↓ move", "enter open folder", "← back",
		"/ filter", "esc leave", "space path", "o reveal", "q quit",
	} {
		if !strings.Contains(out, hint) {
			t.Errorf("narrow inspect view lost hint %q", hint)
		}
	}

	// Filter-editing mode in inspect wraps its hints within 40 columns too.
	typeText(m, "/folder")
	out = m.View()
	assertFits(t, out, 40, 24)
	for _, hint := range []string{
		"filter", "↑↓ move", "esc clear filter",
		"ctrl+w delete word", "tab back to list", "enter open folder",
	} {
		if !strings.Contains(out, hint) {
			t.Errorf("narrow inspect filter view lost hint %q", hint)
		}
	}
}

func TestConfirmAndNeedScanBoxesFitNarrowTerminal(t *testing.T) {
	m := testModel(t, []*report.Result{sampleResult()})
	m.width, m.height = 40, 24
	m.state = stateConfirmDelete
	m.deleteTarget = model.GrowthRow{
		Path:  "/Users/example/Library/Caches/com.example.very.long.bundle.name",
		Usage: 35651584,
	}

	out := m.View()
	t.Log("\n" + out)
	assertFits(t, out, 40, 24)
	for _, want := range []string{
		"y delete", "Y delete and rescan", "any other key cancel", "cannot be undone",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("narrow confirm box lost %q", want)
		}
	}

	m.state = stateNeedScan
	m.needScan = []shortRoot{{
		root:   "/Users/example/Projects/really-long-workspace-folder",
		stored: 1,
	}}

	out = m.View()
	t.Log("\n" + out)
	assertFits(t, out, 40, 24)
	for _, want := range []string{"s scan now", "q quit", "1 of 2 scans recorded"} {
		if !strings.Contains(out, want) {
			t.Errorf("narrow need-scan box lost %q", want)
		}
	}
}

func TestScanningAndErrorViewsFitNarrowTerminal(t *testing.T) {
	m := testModel(t, nil)
	m.width, m.height = 40, 24
	m.roots = []string{
		"/Users/example/Library/Application Support/SomeLongApp",
		"/Users/example/Documents",
	}
	m.state = stateScanning
	m.progress.ItemCount = 124331
	m.progress.TotalUsage = 44225085440
	m.progress.CurrentItem = "/Users/example/Library/Application Support/SomeLongApp/Cache/item.bin"

	out := m.View()
	t.Log("\n" + out)
	assertFits(t, out, 40, 24)
	for _, want := range []string{"q cancel", "124,331 items", "41.2 GiB"} {
		if !strings.Contains(out, want) {
			t.Errorf("narrow scanning view lost %q", want)
		}
	}

	m.state = stateError
	m.err = errors.New("open /Users/example/Library/Containers/com.apple.Safari/Data: operation not permitted")
	out = m.View()
	t.Log("\n" + out)
	assertFits(t, out, 40, 24)
	joined := strings.Join(strings.Fields(out), " ")
	for _, want := range []string{"scan failed", "operation not permitted", "q quit"} {
		if !strings.Contains(joined, want) {
			t.Errorf("narrow error view lost %q", want)
		}
	}
}

func TestWrapHintsMeasuresDisplayWidthIgnoringANSI(t *testing.T) {
	styled := []string{
		"\x1b[38;5;75m↑↓ move\x1b[0m",
		"\x1b[38;5;244m← back\x1b[0m",
		"\x1b[38;5;244mq quit\x1b[0m",
	}
	sep := "\x1b[38;5;244m · \x1b[0m"
	// Visual width is 7 + 3 + 6 + 3 + 6 = 25, while the raw byte length is
	// much larger because of the ANSI escape sequences.
	lines := wrapHints(styled, sep, 25)
	if len(lines) != 1 {
		t.Fatalf("wrapped into %d lines at width 25, want 1: %q", len(lines), lines)
	}
	lines = wrapHints(styled, sep, 20)
	if len(lines) != 2 {
		t.Fatalf("wrapped into %d lines at width 20, want 2: %q", len(lines), lines)
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w > 20 {
			t.Errorf("line %d has visual width %d, want <= 20", i+1, w)
		}
	}
}

func TestScrollingKeepsTheCursorVisibleWhenWrappedChromeShrinksTheViewport(t *testing.T) {
	m := testModel(t, []*report.Result{manyRowsResult(20)})
	m.width, m.height = 40, 24
	m.clampScroll()

	if vis := m.visibleRows(); vis >= len(m.rows) {
		t.Fatalf("visibleRows = %d, want < %d so scrolling is exercised", vis, len(m.rows))
	}

	for i := range len(m.rows) {
		if i > 0 {
			press(m, tea.KeyDown)
		}
		vis := m.visibleRows()
		if m.table.cursor < m.table.offset || m.table.cursor >= m.table.offset+vis {
			t.Fatalf("step %d: cursor %d outside visible [%d, %d)", i, m.table.cursor, m.table.offset, m.table.offset+vis)
		}
		out := m.View()
		assertFits(t, out, 40, 24)
		wantRow := fmt.Sprintf("folder-%02d", m.table.cursor)
		if !strings.Contains(out, wantRow) {
			t.Fatalf("step %d: selected row %q not visible in view", i, wantRow)
		}
	}

	// Showing a wrapped status line shrinks the viewport; the cursor must stay
	// in view rather than falling off the bottom.
	m.handleKey(tea.KeyMsg{Type: tea.KeySpace})
	vis := m.visibleRows()
	if m.table.cursor < m.table.offset || m.table.cursor >= m.table.offset+vis {
		t.Fatalf("after status: cursor %d outside visible [%d, %d)", m.table.cursor, m.table.offset, m.table.offset+vis)
	}
	assertFits(t, m.View(), 40, 24)

	// Same check in inspect mode.
	m = testModel(t, []*report.Result{manyRowsResult(20)})
	m.rows = []model.GrowthRow{{Path: "/tmp/sandbox"}}
	press(m, tea.KeyEnter)
	m.width, m.height = 40, 24
	m.clampScroll()

	for i := range len(m.entries) {
		if i > 0 {
			press(m, tea.KeyDown)
		}
		vis := m.visibleEntries()
		if m.browse.cursor < m.browse.offset || m.browse.cursor >= m.browse.offset+vis {
			t.Fatalf("inspect step %d: cursor %d outside visible [%d, %d)", i, m.browse.cursor, m.browse.offset, m.browse.offset+vis)
		}
		assertFits(t, m.View(), 40, 24)
	}
}

func TestZeroAndWideWidthKeepHelpAndHeaderOnASingleLine(t *testing.T) {
	for _, width := range []int{0, 220} {
		m := testModel(t, []*report.Result{sampleResult()})
		m.width, m.height = width, 30

		if got := lineCount(m.renderHelp()); got != 1 {
			t.Errorf("width %d: renderHelp took %d lines, want 1", width, got)
		}
		if got := lineCount(m.renderInspectHelp()); got != 1 {
			t.Errorf("width %d: renderInspectHelp took %d lines, want 1", width, got)
		}
		if got := lineCount(m.renderHeader()); got != 2 {
			t.Errorf("width %d: renderHeader took %d lines, want 2 (leading blank + one line)", width, got)
		}
		if got := lineCount(m.renderSummaries()); got != 1 {
			t.Errorf("width %d: renderSummaries took %d lines, want 1", width, got)
		}

		m.state = stateConfirmDelete
		m.deleteTarget = m.rows[0]
		out := m.View()
		if !strings.Contains(out, "y delete    Y delete and rescan    any other key cancel") {
			t.Errorf("width %d: confirm options wrapped unexpectedly:\n%s", width, out)
		}
	}
}
