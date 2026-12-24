package main

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	diffContext  = 3
	diffMaxCells = 4_000_000 // cap on len(old)*len(new) lines for the LCS table
)

type diffOp struct {
	kind byte // ' ', '-', '+'
	line string
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

var listMarker = regexp.MustCompile(`^(\s*)[-*+]\s+`)

// diffKey is the form lines are compared in: ClickUp stores "- item" as "*   item", so list
// markers, the spacing after them and trailing spaces are ignored.
func diffKey(line string) string {
	return strings.TrimRight(listMarker.ReplaceAllString(line, "$1- "), " \t")
}

func diffKeys(lines []string) []string {
	keys := make([]string, len(lines))
	for i, l := range lines {
		keys[i] = diffKey(l)
	}
	return keys
}

// lineDiff returns the edit script from a to b using a longest-common-subsequence table.
// Lines are compared by diffKey; unchanged lines are shown as they are now (from a).
// ok is false when the inputs are too large to diff.
func lineDiff(a, b []string) (ops []diffOp, ok bool) {
	ka, kb := diffKeys(a), diffKeys(b)
	// Trim the common prefix and suffix first; most edits touch a small part of a page.
	pre := 0
	for pre < len(a) && pre < len(b) && ka[pre] == kb[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && ka[len(a)-1-suf] == kb[len(b)-1-suf] {
		suf++
	}
	ma, mb := a[pre:len(a)-suf], b[pre:len(b)-suf]
	kma, kmb := ka[pre:len(a)-suf], kb[pre:len(b)-suf]
	if len(ma)*len(mb) > diffMaxCells {
		return nil, false
	}

	for _, l := range a[:pre] {
		ops = append(ops, diffOp{' ', l})
	}
	n, m := len(ma), len(mb)
	lcs := make([][]int32, n+1)
	for i := range lcs {
		lcs[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if kma[i] == kmb[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case kma[i] == kmb[j]:
			ops = append(ops, diffOp{' ', ma[i]})
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			ops = append(ops, diffOp{'-', ma[i]})
			i++
		default:
			ops = append(ops, diffOp{'+', mb[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, diffOp{'-', ma[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffOp{'+', mb[j]})
	}
	for _, l := range a[len(a)-suf:] {
		ops = append(ops, diffOp{' ', l})
	}
	return ops, true
}

// unifiedDiff renders the change from oldText to newText as unified-diff hunks.
func unifiedDiff(oldText, newText string) string {
	a, b := splitLines(oldText), splitLines(newText)
	ops, ok := lineDiff(a, b)
	if !ok {
		return fmt.Sprintf("(page too large to diff: %d lines now, %d lines after the edit; the whole content will be replaced)", len(a), len(b))
	}

	changed := false
	for _, op := range ops {
		if op.kind != ' ' {
			changed = true
			break
		}
	}
	if !changed {
		return "(no content change)"
	}

	var sb strings.Builder
	sb.WriteString("--- current\n+++ after edit\n")
	// Walk the ops, emitting hunks of changes with diffContext lines around them.
	for start := 0; start < len(ops); {
		for start < len(ops) && ops[start].kind == ' ' {
			start++
		}
		if start >= len(ops) {
			break
		}
		from := max(0, start-diffContext)
		end := start
		for end < len(ops) {
			if ops[end].kind != ' ' {
				end++
				continue
			}
			run := end
			for run < len(ops) && ops[run].kind == ' ' {
				run++
			}
			if run == len(ops) || run-end > 2*diffContext {
				break
			}
			end = run
		}
		to := min(len(ops), end+diffContext)

		oldLine, newLine := 1, 1
		for _, op := range ops[:from] {
			if op.kind != '+' {
				oldLine++
			}
			if op.kind != '-' {
				newLine++
			}
		}
		oldCount, newCount := 0, 0
		for _, op := range ops[from:to] {
			if op.kind != '+' {
				oldCount++
			}
			if op.kind != '-' {
				newCount++
			}
		}
		fmt.Fprintf(&sb, "@@ -%d,%d +%d,%d @@\n", oldLine, oldCount, newLine, newCount)
		for _, op := range ops[from:to] {
			sb.WriteByte(op.kind)
			sb.WriteString(op.line)
			sb.WriteByte('\n')
		}
		start = to
	}
	return sb.String()
}
