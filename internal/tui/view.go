package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/grillermo/disk-space-differ/internal/humanize"
	"github.com/grillermo/disk-space-differ/internal/level"
	"github.com/grillermo/disk-space-differ/internal/model"
	"github.com/grillermo/disk-space-differ/internal/report"
)

// Fixed column widths. The path column absorbs whatever space is left, since
// it is the column that benefits most from extra room.
const (
	// Sized to the widest real value each column renders (e.g. "+1023 PiB",
	// "gone", "100%"), plus a one-character margin — not to a round number.
	colDelta = 10
	colTag   = 4
	colSize  = 9
	gutter   = 2

	// The inspect listing trades the rank and trend columns for a proportion
	// bar, which is what answers "which of these is the problem" at a glance.
	colBar   = 6
	colShare = 4
)

// View renders the current screen.
func (m *Model) View() string {
	switch m.state {
	case stateScanning:
		return m.viewScanning()
	case stateError:
		return m.viewError()
	case stateConfirmDelete:
		return m.viewConfirm()
	case stateNeedScan:
		return m.viewNeedScan()
	case stateInspect:
		return m.viewInspect()
	default:
		return m.viewTable()
	}
}

func (m *Model) viewScanning() string {
	// A targeted scan is on one folder that is not among the configured roots, so
	// it names itself and has no "1 of n" to count through.
	root, counted := m.subtree, false
	if root == "" {
		counted = len(m.roots) > 1
		if m.scanningRoot < len(m.roots) {
			root = m.roots[m.scanningRoot]
		}
	}

	var b strings.Builder
	countStr := ""
	if counted {
		countStr = subtleTxt.Render(fmt.Sprintf("  (%d/%d)", m.scanningRoot+1, len(m.roots)))
	}
	pretty := prettyPath(root)
	head := "  " + m.spinner.View() + titleStyle.Render(" scanning ") + accentTxt.Render(pretty) + countStr
	if m.width > 0 && lipgloss.Width(head) > m.width {
		b.WriteString("\n  " + m.spinner.View() + titleStyle.Render(" scanning") + countStr)
		b.WriteString("\n     " + accentTxt.Render(humanize.Truncate(pretty, max(1, m.width-6))))
	} else {
		b.WriteString("\n" + head)
	}

	stats := []string{
		subtleTxt.Render(withThousands(m.progress.ItemCount) + " items"),
		subtleTxt.Render(humanize.Bytes(m.progress.TotalUsage)),
	}
	statW := 0
	if m.width > 0 {
		statW = max(1, m.width-6)
	}
	b.WriteString("\n")
	for _, line := range wrapHints(stats, subtleTxt.Render(" · "), statW) {
		b.WriteString("\n     " + line)
	}
	if m.progress.CurrentItem != "" {
		itemW := 20
		if m.width > 0 {
			itemW = max(1, m.width-8)
		}
		b.WriteString("\n     ")
		b.WriteString(subtleTxt.Render(humanize.Truncate(m.progress.CurrentItem, itemW)))
	}
	b.WriteString("\n\n  ")
	b.WriteString(helpBar.Render("q cancel"))
	b.WriteString("\n")
	return b.String()
}

func (m *Model) viewError() string {
	errW := 0
	if m.width > 0 {
		errW = max(1, m.width-3)
	}
	var errLines []string
	for _, line := range wrapText(m.err.Error(), errW) {
		errLines = append(errLines, "  "+subtleTxt.Render(line))
	}
	return "\n  " + dangerTxt.Render("scan failed") + "\n\n" +
		strings.Join(errLines, "\n") + "\n\n  " + helpBar.Render("q quit") + "\n"
}

// viewNeedScan explains why a run without -scan has nothing to show and offers the only
// two ways forward: scan now, or leave the database untouched and quit.
func (m *Model) viewNeedScan() string {
	inner := m.confirmInnerWidth()

	var lines []string
	for _, l := range wrapText("Nothing to compare yet", inner) {
		lines = append(lines, warnTxt.Render(l))
	}
	lines = append(lines, "")

	const (
		explain1 = "Comparing needs two recorded scans: one to be the baseline,"
		explain2 = "one to measure against it. Without -scan only what is stored is read."
	)
	if inner == 0 || inner >= len(explain2) {
		lines = append(lines, subtleTxt.Render(explain1), subtleTxt.Render(explain2))
	} else {
		for _, l := range wrapText(explain1+" "+explain2, inner) {
			lines = append(lines, subtleTxt.Render(l))
		}
	}
	lines = append(lines, "")

	for _, r := range m.needScan {
		pretty := prettyPath(r.root)
		note := fmt.Sprintf("%d of 2 scans recorded", r.stored)
		combined := accentTxt.Render(pretty) + subtleTxt.Render("  "+note)
		if inner == 0 || lipgloss.Width(combined) <= inner {
			lines = append(lines, combined)
			continue
		}
		for _, l := range wrapText(pretty, inner) {
			lines = append(lines, accentTxt.Render(l))
		}
		for _, l := range wrapText(note, inner) {
			lines = append(lines, subtleTxt.Render(l))
		}
	}
	lines = append(lines, "")

	opts := []string{
		accentTxt.Render("s") + subtleTxt.Render(" scan now"),
		accentTxt.Render("q") + subtleTxt.Render(" quit"),
	}
	lines = append(lines, renderIndentedOptions(opts, inner)...)

	box := confirmBox.Render(strings.Join(lines, "\n"))
	if m.width > 0 && m.height > 0 {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
	}
	return "\n" + box + "\n"
}

func (m *Model) viewConfirm() string {
	target := m.deleteTarget
	inner := m.confirmInnerWidth()

	var lines []string
	for _, l := range wrapText("Permanently delete this directory?", inner) {
		lines = append(lines, dangerTxt.Render(l))
	}
	lines = append(lines, "")
	for _, l := range wrapText(prettyPath(target.Path), inner) {
		lines = append(lines, accentTxt.Render(l))
	}
	warnParts := []string{
		subtleTxt.Render(humanize.Bytes(target.Usage) + " will be freed"),
		subtleTxt.Render("this cannot be undone"),
	}
	lines = append(lines, wrapHints(warnParts, subtleTxt.Render(" · "), inner)...)
	lines = append(lines, "")

	opts := []string{
		dangerTxt.Render("y") + subtleTxt.Render(" delete"),
		dangerTxt.Render("Y") + subtleTxt.Render(" delete and rescan"),
		accentTxt.Render("any other key") + subtleTxt.Render(" cancel"),
	}
	lines = append(lines, renderIndentedOptions(opts, inner)...)

	box := confirmBox.Render(strings.Join(lines, "\n"))
	if m.width > 0 && m.height > 0 {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
	}
	return "\n" + box + "\n"
}

// confirmInnerWidth is the usable width inside confirmBox's border and padding,
// or 0 when the terminal width is unknown.
func (m *Model) confirmInnerWidth() int {
	if m.width == 0 {
		return 0
	}
	return max(1, m.width-confirmBox.GetHorizontalFrameSize())
}

// renderIndentedOptions lays out a modal's key options with a two-space indent,
// breaking between options rather than splitting a key from its label.
func renderIndentedOptions(opts []string, inner int) []string {
	optW := 0
	if inner > 0 {
		optW = max(1, inner-2)
	}
	wrapped := wrapHints(opts, "    ", optW)
	for i, line := range wrapped {
		wrapped[i] = "  " + line
	}
	return wrapped
}

func (m *Model) viewTable() string {
	var b strings.Builder

	header := m.renderHeader()
	summaries := m.renderSummaries()
	query := m.renderQueryLine()
	pathWidth := m.pathWidth()
	headings := m.renderColumnHeadings(pathWidth)
	footer := m.renderFooter(m.renderHelp())

	b.WriteString(header)
	b.WriteString(summaries)
	b.WriteString(query)
	b.WriteString(headings)

	if len(m.rows) == 0 {
		b.WriteString(m.renderEmpty(m.emptyTable()))
	} else {
		visible := m.visibleForChrome(header, summaries, query, headings, footer)
		end := min(m.table.offset+visible, len(m.rows))
		for i := m.table.offset; i < end; i++ {
			b.WriteString(m.renderRow(i, pathWidth))
		}
	}

	b.WriteString(footer)
	return b.String()
}

// renderEmpty lays out an empty-list message, breaking at ` · ` separators on
// narrow terminals so the hint stays readable.
func (m *Model) renderEmpty(msg string) string {
	parts := strings.Split(msg, " · ")
	styled := make([]string, len(parts))
	for i, p := range parts {
		styled[i] = subtleTxt.Render(p)
	}
	maxW := 0
	if m.width > 0 {
		maxW = max(1, m.width-3)
	}
	var b strings.Builder
	b.WriteString("\n")
	for _, line := range wrapHints(styled, subtleTxt.Render(" · "), maxW) {
		b.WriteString("  " + line + "\n")
	}
	return b.String()
}

// emptyTable says why there is nothing to rank, which is a different statement
// once the table has been narrowed to a folder that simply did not move.
func (m *Model) emptyTable() string {
	if len(m.ranked) > 0 {
		return "no rows match the filter · esc to clear it"
	}
	if m.focusPath() != "" {
		return "nothing changed inside this folder · ← to go back"
	}
	return "nothing changed since the last run"
}

// viewInspect reads one directory as a tree instead of as a ranking: what it
// holds, how big each part is, and how much of the directory each part accounts
// for. It is the second deliberate exception to ranking by change rather than by
// size, and the only screen where the numbers overlap between rows and the rows
// inside them.
func (m *Model) viewInspect() string {
	var b strings.Builder

	header := m.renderHeader()
	summary := m.renderInspectSummary()
	query := m.renderQueryLine()
	layout := m.inspectLayout()
	headings := m.renderInspectHeadings(layout)
	footer := m.renderFooter(m.renderInspectHelp())

	b.WriteString(header)
	b.WriteString(summary)
	b.WriteString(query)
	b.WriteString(headings)

	if len(m.entries) == 0 {
		empty := "nothing recorded in this folder"
		if len(m.contents) > 0 {
			empty = "no rows match the filter · esc to clear it"
		}
		b.WriteString(m.renderEmpty(empty))
	} else {
		total := m.inspectUsage()
		visible := m.visibleForChrome(header, summary, query, headings, footer)
		end := min(m.browse.offset+visible, len(m.entries))
		for i := m.browse.offset; i < end; i++ {
			b.WriteString(m.renderEntry(i, layout, total))
		}
	}

	b.WriteString(footer)
	return b.String()
}

// inspectCols describes which optional columns fit alongside SIZE and HOLDS.
// On narrow terminals the fixed columns alone would exceed the width and leave
// no room for directory names, so lower-priority columns drop out in order.
type inspectCols struct {
	showChange bool
	showTag    bool
	showBar    bool
	showShare  bool
	nameWidth  int
}

func (m *Model) inspectLayout() inspectCols {
	fullFixed := colSize + colDelta + colTag + colBar + colShare + 5*(gutter/2) + 2
	if m.width == 0 {
		return inspectCols{showChange: true, showTag: true, showBar: true, showShare: true, nameWidth: 48}
	}
	if m.width-fullFixed >= 16 {
		return inspectCols{showChange: true, showTag: true, showBar: true, showShare: true, nameWidth: m.width - fullFixed}
	}
	noBarFixed := colSize + colDelta + colTag + colShare + 4*(gutter/2) + 2
	if m.width-noBarFixed >= 14 {
		return inspectCols{showChange: true, showTag: true, showShare: true, nameWidth: m.width - noBarFixed}
	}
	compactFixed := colSize + colTag + colShare + 3*(gutter/2) + 2
	if m.width-compactFixed >= 12 {
		return inspectCols{showTag: true, showShare: true, nameWidth: m.width - compactFixed}
	}
	minFixed := colSize + gutter/2 + 2
	return inspectCols{nameWidth: max(1, m.width-minFixed)}
}

// renderInspectSummary names the directory being read and totals what it holds.
func (m *Model) renderInspectSummary() string {
	usage, prev := m.inspectUsage(), m.inspectPrevUsage()

	var change string
	if m.inspectBaseline() {
		change = subtleTxt.Render("     baseline")
	} else {
		change = deltaStyle(usage - prev).Render(
			lipgloss.PlaceHorizontal(colDelta, lipgloss.Right, humanize.SignedBytes(usage-prev)))
	}

	pathText := prettyPath(m.inspectPath())
	line := fmt.Sprintf("%s  %s  %s",
		change,
		lipgloss.NewStyle().Foreground(colHeadFG).Render(
			pad(pathText, max(18, m.inspectLayout().nameWidth))),
		subtleTxt.Render(fmt.Sprintf("%s here · %d items", humanize.Bytes(usage), len(m.contents))),
	)

	inner := 0
	if m.width > 0 {
		inner = max(1, m.width-3)
	}
	if inner == 0 || lipgloss.Width(line) <= inner {
		return " " + summaryBox.Render(line) + "\n"
	}

	if m.inspectBaseline() {
		change = subtleTxt.Render("baseline")
	}
	pathBudget := max(1, inner-lipgloss.Width(change)-2)
	first := change + "  " + lipgloss.NewStyle().Foreground(colHeadFG).Render(humanize.Truncate(pathText, pathBudget))
	stats := []string{
		subtleTxt.Render(humanize.Bytes(usage) + " here"),
		subtleTxt.Render(fmt.Sprintf("%d items", len(m.contents))),
	}
	boxLines := append([]string{first}, wrapHints(stats, subtleTxt.Render(" · "), inner)...)
	return indent(" ", summaryBox.Render(strings.Join(boxLines, "\n"))) + "\n"
}

func (m *Model) renderInspectHeadings(layout inspectCols) string {
	cols := []string{padLeft("SIZE", colSize)}
	if layout.showChange {
		cols = append(cols, padLeft("CHANGE", colDelta))
	}
	if layout.showTag {
		cols = append(cols, pad("", colTag))
	}
	if layout.showBar {
		cols = append(cols, pad("SHARE", colBar))
		if layout.showShare {
			cols = append(cols, pad("", colShare))
		}
	} else if layout.showShare {
		cols = append(cols, padLeft("%", colShare))
	}
	cols = append(cols, pad("HOLDS", layout.nameWidth))

	head := strings.Join(cols, strings.Repeat(" ", gutter/2))
	return " " + headerRow.Width(max(0, m.width-2)).Render(head) + "\n"
}

func (m *Model) renderEntry(i int, layout inspectCols, total int64) string {
	e := m.entries[i]

	cols := []string{subtleTxt.Render(padLeft(humanize.Bytes(e.Usage), colSize))}

	if layout.showChange {
		delta := e.Usage - e.PrevUsage
		changeText := "—"
		if delta != 0 && !m.inspectBaseline() {
			changeText = humanize.SignedBytes(delta)
		}
		cols = append(cols, deltaStyle(delta).Render(padLeft(changeText, colDelta)))
	}

	if layout.showTag {
		tag := pad("", colTag)
		switch {
		case m.deleted[e.Path] && !e.Files:
			tag = shrankTxt.Render(pad("del", colTag))
		case e.Kind == model.Added:
			tag = warnTxt.Render(pad("new", colTag))
		case e.Kind == model.Removed:
			tag = subtleTxt.Render(pad("gone", colTag))
		}
		cols = append(cols, tag)
	}

	if layout.showBar {
		cols = append(cols, subtleTxt.Render(shareBar(e.Usage, total, colBar)))
	}
	if layout.showShare {
		cols = append(cols, subtleTxt.Render(padLeft(sharePercent(e.Usage, total), colShare)))
	}

	nameStyle := lipgloss.NewStyle().Foreground(colHeadFG)
	if e.Files {
		nameStyle = subtleTxt
	} else if m.deleted[e.Path] {
		nameStyle = subtleTxt.Strikethrough(true)
	}
	cols = append(cols, nameStyle.Render(pad(m.entryName(e, layout.nameWidth), layout.nameWidth)))

	sep := strings.Repeat(" ", gutter/2)
	line := strings.Join(cols, sep)

	if i == m.browse.cursor {
		return " " + selectedRow.Width(max(0, m.width-2)).Render(line) + "\n"
	}
	return " " + line + "\n"
}

// entryName labels an entry. Directories show their own name; the file group
// says what it stands for, spelling out the folded-in small folders when there
// is room, because otherwise those bytes look unaccounted for.
func (m *Model) entryName(e level.Entry, width int) string {
	if !e.Files {
		return filepath.Base(e.Path) + "/"
	}
	return m.filesHere(width)
}

// filesHere labels a folder's own bytes: the files sitting directly in it plus
// every folder under it too small to have been recorded. The second part is
// spelled out when there is room, because otherwise those bytes look
// unaccounted for.
func (m *Model) filesHere(width int) string {
	name := "files here"
	note := fmt.Sprintf("  (and folders under %s)", humanize.Bytes(m.cfg.MinDirSize))
	if width >= len(name)+len(note) {
		return name + note
	}
	return name
}

// shareBar draws part as a proportion of total. Which child dominates a folder
// is the question inspect mode exists to answer, and a column of byte counts
// does not answer it at a glance.
func shareBar(part, total, width int64) string {
	if total <= 0 || part <= 0 {
		return strings.Repeat("░", int(width))
	}
	filled := (part*width + total/2) / total
	// Anything with bytes in it gets at least one block, so that a long tail of
	// small folders is still visibly there.
	filled = max(1, min(filled, width))
	return strings.Repeat("█", int(filled)) + strings.Repeat("░", int(width-filled))
}

func sharePercent(part, total int64) string {
	if total <= 0 {
		return "0%"
	}
	return fmt.Sprintf("%d%%", (part*100+total/2)/total)
}

func (m *Model) renderHeader() string {
	left := titleStyle.Render("disk-space-differ")

	var rightText string
	rightStyle := subtleTxt
	if len(m.results) > 0 && m.results[0].Previous != nil {
		res := m.results[0]
		// The window is named only once it is wider than the default, so the
		// common case stays uncluttered.
		span := ""
		if res.Scans > report.MinScans {
			span = fmt.Sprintf("last %d scans · ", res.Scans)
		}
		rightText = span + "comparing a scan from " + humanize.Since(res.Current.StartedAt) + " with one from " + humanize.Since(res.Previous.StartedAt)
	} else {
		rightText = "first run · baseline recorded"
		rightStyle = warnTxt
	}

	right := rightStyle.Render(rightText)
	if m.width == 0 || lipgloss.Width(left)+1+lipgloss.Width(right) <= max(0, m.width-2) {
		return "\n " + spread(left, right, max(0, m.width-2)) + "\n"
	}

	avail := max(1, m.width-2)
	var b strings.Builder
	b.WriteString("\n " + left + "\n")
	for _, line := range wrapText(rightText, avail) {
		b.WriteString(" " + rightStyle.Render(line) + "\n")
	}
	return b.String()
}

// renderSummaries shows one line per scanned root: how much it moved overall,
// how big it is now, and how long the scan took.
func (m *Model) renderSummaries() string {
	inner := 0
	if m.width > 0 {
		// One leading space plus summaryBox's horizontal padding (1 on each side).
		inner = max(1, m.width-3)
	}

	var b strings.Builder
	for _, res := range m.results {
		var change string
		if res.Baseline {
			change = subtleTxt.Render("     baseline")
		} else {
			change = deltaStyle(res.TotalDelta()).Render(
				lipgloss.PlaceHorizontal(colDelta, lipgloss.Right, humanize.SignedBytes(res.TotalDelta())))
		}

		rootText := prettyPath(res.Root)
		line := fmt.Sprintf("%s  %s  %s",
			change,
			lipgloss.NewStyle().Foreground(colHeadFG).Render(
				pad(rootText, max(18, m.pathWidth()/2))),
			subtleTxt.Render(fmt.Sprintf("%s total · %s items · scanned in %s",
				humanize.Bytes(res.Current.TotalUsage),
				withThousands(res.Current.ItemCount),
				humanize.Duration(res.Current.Duration))),
		)
		if res.Current.Unreadable > 0 {
			line += warnTxt.Render(fmt.Sprintf("  · %d unreadable", res.Current.Unreadable))
		}

		if inner == 0 || lipgloss.Width(line) <= inner {
			b.WriteString(" " + summaryBox.Render(line) + "\n")
			continue
		}

		if res.Baseline {
			change = subtleTxt.Render("baseline")
		}
		pathBudget := max(1, inner-lipgloss.Width(change)-2)
		first := change + "  " + lipgloss.NewStyle().Foreground(colHeadFG).Render(humanize.Truncate(rootText, pathBudget))
		stats := []string{
			subtleTxt.Render(humanize.Bytes(res.Current.TotalUsage) + " total"),
			subtleTxt.Render(withThousands(res.Current.ItemCount) + " items"),
			subtleTxt.Render("scanned in " + humanize.Duration(res.Current.Duration)),
		}
		if res.Current.Unreadable > 0 {
			stats = append(stats, warnTxt.Render(fmt.Sprintf("%d unreadable", res.Current.Unreadable)))
		}
		boxLines := append([]string{first}, wrapHints(stats, subtleTxt.Render(" · "), inner)...)
		b.WriteString(indent(" ", summaryBox.Render(strings.Join(boxLines, "\n"))) + "\n")
	}
	return b.String()
}

func (m *Model) renderColumnHeadings(pathWidth int) string {
	metric := "GROWTH"
	if m.view == viewLargest {
		metric = "SIZE HERE"
	}

	head := strings.Join([]string{
		padLeft(metric, colDelta),
		pad("", colTag),
		pad(m.pathHeading(), pathWidth),
	}, strings.Repeat(" ", gutter/2))

	return " " + headerRow.Width(max(0, m.width-2)).Render(head) + "\n"
}

// pathHeading names what the ranking has been narrowed to, because the same
// numbers mean something different inside one folder than across every root.
func (m *Model) pathHeading() string {
	if dir := m.focusPath(); dir != "" {
		return "PATH · inside " + prettyPath(dir)
	}
	return "PATH"
}

func (m *Model) renderRow(i, pathWidth int) string {
	row := m.rows[i]
	selected := i == m.table.cursor

	delta := deltaStyle(row.Delta).Render(padLeft(deltaText(row, m.view), colDelta))

	tag := pad("", colTag)
	switch {
	case m.deleted[row.Path]:
		tag = shrankTxt.Render(pad("del", colTag))
	case row.Kind == model.Added:
		tag = warnTxt.Render(pad("new", colTag))
	case row.Kind == model.Removed:
		tag = subtleTxt.Render(pad("gone", colTag))
	}

	pathText := humanize.Truncate(prettyPath(row.Path), pathWidth)
	pathStyle := lipgloss.NewStyle().Foreground(colHeadFG)
	switch {
	case m.isFilesRow(row):
		// Rendering the folder's own path here would read as the folder listing
		// itself among its children.
		pathText = humanize.Truncate(m.filesHere(pathWidth), pathWidth)
		pathStyle = subtleTxt
	case m.deleted[row.Path]:
		pathStyle = subtleTxt.Strikethrough(true)
	}
	path := pathStyle.Render(pad(pathText, pathWidth))

	sep := strings.Repeat(" ", gutter/2)
	line := strings.Join([]string{delta, tag, path}, sep)

	if selected {
		return " " + selectedRow.Width(max(0, m.width-2)).Render(line) + "\n"
	}
	return " " + line + "\n"
}

// deltaText picks the number that matches the active view: growth views show
// the change, the size view shows the bytes held directly.
func deltaText(row model.GrowthRow, view viewMode) string {
	if view == viewLargest {
		return humanize.Bytes(row.Delta)
	}
	return humanize.SignedBytes(row.Delta)
}

func (m *Model) renderFooter(help string) string {
	if m.status == "" {
		return "\n" + help
	}
	avail := 0
	if m.width > 0 {
		avail = max(1, m.width-2)
	}
	var b strings.Builder
	b.WriteString("\n")
	for _, line := range wrapText(m.status, avail) {
		b.WriteString(" " + accentTxt.Render(line) + "\n")
	}
	b.WriteString(help)
	return b.String()
}

func (m *Model) renderHelp() string {
	var items []string
	if len(m.rows) > 0 {
		items = append(items, subtleTxt.Render(fmt.Sprintf("%d/%d", m.table.cursor+1, len(m.rows))))
	}
	if m.filter.editing {
		items = append(items, accentTxt.Render("filter"))
		for _, k := range filterKeys {
			items = append(items, subtleTxt.Render(k))
		}
		items = append(items, subtleTxt.Render("enter inspect"))
		return m.renderHelpLines(items)
	}
	items = append(items, accentTxt.Render(m.view.label()))
	for _, hint := range []string{
		fmt.Sprintf("scans %d", m.displayedScans()),
		"↑↓ move",
		"→ inside folder",
		"← back",
		"+/- scans",
		"enter inspect",
		"/ filter",
		"tab view",
		"space path",
		"s scan folder",
		"d delete",
		"o open",
		"r rescan all",
		"q quit",
	} {
		items = append(items, subtleTxt.Render(hint))
	}
	return m.renderHelpLines(items)
}

// renderHelpLines wraps a list of key hints onto as many lines as the terminal
// width requires, breaking only at ` · ` separators so a key and its label
// stay together.
func (m *Model) renderHelpLines(items []string) string {
	maxW := 0
	if m.width > 0 {
		// One leading space plus helpBar's horizontal padding (1 on each side).
		maxW = max(1, m.width-3)
	}
	var b strings.Builder
	for _, line := range wrapHints(items, subtleTxt.Render(" · "), maxW) {
		b.WriteString(" " + helpBar.Render(line) + "\n")
	}
	return b.String()
}

// filterKeys are the editing keys offered while the query has the keyboard.
// The list's own letter keys are not, because they type into the query.
var filterKeys = []string{
	"↑↓ move",
	"esc clear filter",
	"ctrl+w delete word",
	"tab back to list",
}

// renderQueryLine takes the blank line under the summaries while a filter is
// being typed or is hiding rows, so the list does not lose a row to it.
func (m *Model) renderQueryLine() string {
	if !m.filter.shown() {
		return "\n"
	}
	q, pos := m.filter.query, m.filter.pos
	cells := make([]string, 0, len(q)+1)
	cursorStyle := lipgloss.NewStyle().Reverse(true)
	for i, r := range q {
		s := string(r)
		if m.filter.editing && i == pos {
			s = cursorStyle.Render(s)
		}
		cells = append(cells, s)
	}
	if m.filter.editing && pos == len(q) {
		// The cursor sits on the rune it would insert before, or past the end.
		cells = append(cells, cursorStyle.Render(" "))
	}

	avail := 0
	if m.width > 0 {
		avail = max(1, m.width-3)
	}
	if avail == 0 {
		return " " + accentTxt.Render("/ ") + strings.Join(cells, "") + "\n"
	}

	var lines []string
	var cur strings.Builder
	curW := 0
	for _, cell := range cells {
		w := lipgloss.Width(cell)
		if curW > 0 && curW+w > avail {
			lines = append(lines, cur.String())
			cur.Reset()
			curW = 0
		}
		cur.WriteString(cell)
		curW += w
	}
	if cur.Len() > 0 || len(lines) == 0 {
		lines = append(lines, cur.String())
	}

	var b strings.Builder
	for i, line := range lines {
		if i == 0 {
			b.WriteString(" " + accentTxt.Render("/ ") + line + "\n")
		} else {
			b.WriteString("   " + line + "\n")
		}
	}
	return b.String()
}

// displayedScans is how wide the window on screen actually is, which is the
// requested width only until it runs out of history to reach into.
func (m *Model) displayedScans() int {
	if len(m.results) == 0 {
		return m.scans
	}
	return m.results[0].Scans
}

func (m *Model) renderInspectHelp() string {
	var items []string
	if len(m.entries) > 0 {
		items = append(items, subtleTxt.Render(fmt.Sprintf("%d/%d", m.browse.cursor+1, len(m.entries))))
	}
	if m.filter.editing {
		items = append(items, accentTxt.Render("filter"))
		for _, k := range filterKeys {
			items = append(items, subtleTxt.Render(k))
		}
		items = append(items, subtleTxt.Render("enter open folder"))
		return m.renderHelpLines(items)
	}
	items = append(items, accentTxt.Render("inspect"))
	for _, hint := range []string{
		"↑↓ move",
		"enter open folder",
		"← back",
		"/ filter",
		"esc leave",
		"space path",
		"o reveal",
		"q quit",
	} {
		items = append(items, subtleTxt.Render(hint))
	}
	return m.renderHelpLines(items)
}

// visibleRows is how many table rows fit below the rendered chrome. Measuring
// the rendered blocks directly keeps scrolling aligned even when the header,
// summaries, status line or help hints wrap onto extra lines.
func (m *Model) visibleRows() int {
	if m.height == 0 {
		return 20
	}
	return m.visibleForChrome(
		m.renderHeader(),
		m.renderSummaries(),
		m.renderQueryLine(),
		m.renderColumnHeadings(m.pathWidth()),
		m.renderFooter(m.renderHelp()),
	)
}

// visibleEntries is how many inspect rows fit below the rendered chrome.
func (m *Model) visibleEntries() int {
	if m.height == 0 {
		return 20
	}
	return m.visibleForChrome(
		m.renderHeader(),
		m.renderInspectSummary(),
		m.renderQueryLine(),
		m.renderInspectHeadings(m.inspectLayout()),
		m.renderFooter(m.renderInspectHelp()),
	)
}

func (m *Model) visibleForChrome(blocks ...string) int {
	if m.height == 0 {
		return 20
	}
	chrome := 0
	for _, b := range blocks {
		chrome += lineCount(b)
	}
	// Reserve 1 for the trailing newline so lipgloss.Height stays within m.height.
	return max(1, m.height-chrome-1)
}

func (m *Model) pathWidth() int {
	fixed := colDelta + colTag + 2*(gutter/2) + 2
	if m.width == 0 {
		return 48
	}
	return max(1, m.width-fixed)
}

// inspectUsage totals what the inspected directory holds. It is summed from the
// entries rather than read off the directory, so the bar and the total can never
// disagree with the rows above them.
func (m *Model) inspectUsage() int64 {
	var total int64
	for _, e := range m.contents {
		total += e.Usage
	}
	return total
}

func (m *Model) inspectPrevUsage() int64 {
	var total int64
	for _, e := range m.contents {
		total += e.PrevUsage
	}
	return total
}

// inspectBaseline reports whether the inspected directory has a previous scan to
// be compared against. On a first run every entry would otherwise read as having
// grown by its whole size.
func (m *Model) inspectBaseline() bool {
	res, ok := m.resultFor(m.inspectPath())
	return !ok || res.Baseline
}

// prettyPath shortens the home directory to ~, which buys back width on the
// column that needs it most.
func prettyPath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+"/") {
		return "~" + p[len(home):]
	}
	return p
}

func withThousands(n int64) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	return strings.Join(append([]string{s}, parts...), ",")
}

func pad(s string, w int) string {
	return lipgloss.PlaceHorizontal(w, lipgloss.Left, humanize.Truncate(s, w))
}

func padLeft(s string, w int) string {
	return lipgloss.PlaceHorizontal(w, lipgloss.Right, humanize.Truncate(s, w))
}

func spread(left, right string, width int) string {
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

// wrapHints packs styled items onto lines no wider than width, breaking only at
// sep so a hint is never split mid-label. With width <= 0 everything stays on
// one line.
func wrapHints(items []string, sep string, width int) []string {
	if len(items) == 0 {
		return nil
	}
	if width <= 0 {
		return []string{strings.Join(items, sep)}
	}
	sepW := lipgloss.Width(sep)
	var lines []string
	cur := ""
	curW := 0
	for _, item := range items {
		w := lipgloss.Width(item)
		if cur == "" {
			cur = item
			curW = w
		} else if curW+sepW+w <= width {
			cur += sep + item
			curW += sepW + w
		} else {
			lines = append(lines, cur)
			cur = item
			curW = w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// wrapText wraps plain text to width, breaking on spaces first and falling back
// to rune boundaries for unbroken tokens such as long paths.
func wrapText(s string, width int) []string {
	if width <= 0 || lipgloss.Width(s) <= width {
		return []string{s}
	}
	words := strings.Fields(s)
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	cur := ""
	curW := 0
	for _, word := range words {
		w := lipgloss.Width(word)
		if w > width {
			if cur != "" {
				lines = append(lines, cur)
				cur, curW = "", 0
			}
			chunks := splitToWidth(word, width)
			lines = append(lines, chunks[:len(chunks)-1]...)
			cur = chunks[len(chunks)-1]
			curW = lipgloss.Width(cur)
			continue
		}
		if cur == "" {
			cur = word
			curW = w
		} else if curW+1+w <= width {
			cur += " " + word
			curW += 1 + w
		} else {
			lines = append(lines, cur)
			cur = word
			curW = w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

func splitToWidth(s string, width int) []string {
	var chunks []string
	var cur strings.Builder
	curW := 0
	for _, r := range s {
		rs := string(r)
		w := lipgloss.Width(rs)
		if curW > 0 && curW+w > width {
			chunks = append(chunks, cur.String())
			cur.Reset()
			curW = 0
		}
		cur.WriteString(rs)
		curW += w
	}
	if cur.Len() > 0 {
		chunks = append(chunks, cur.String())
	}
	return chunks
}

func indent(prefix, block string) string {
	lines := strings.Split(block, "\n")
	for i, line := range lines {
		lines[i] = prefix + line
	}
	return strings.Join(lines, "\n")
}

func lineCount(s string) int {
	return strings.Count(s, "\n")
}
