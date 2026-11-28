package automation

import (
	"fmt"
	"strings"
)

type diffOpKind int

const (
	diffOpEqual diffOpKind = iota
	diffOpDelete
	diffOpInsert
)

type diffOp struct {
	kind diffOpKind
	line string
}

// buildUnifiedDiff computes a deterministic standard unified diff (with 3 lines of context)
// between before and after documents. Returns an empty string when both documents are equal.
func buildUnifiedDiff(fromLabel, toLabel, before, after string) string {
	normBefore := normalizeLineEndings(before)
	normAfter := normalizeLineEndings(after)
	if normBefore == normAfter {
		return ""
	}

	a := splitDiffLines(normBefore)
	b := splitDiffLines(normAfter)
	ops := computeLineDiffOps(a, b)

	const contextLines = 3

	// Identify changed op indices.
	changedIndices := make([]int, 0)
	for i, op := range ops {
		if op.kind != diffOpEqual {
			changedIndices = append(changedIndices, i)
		}
	}
	if len(changedIndices) == 0 {
		return ""
	}

	// Group changed ranges into hunks with surrounding context.
	type hunkRange struct{ start, end int }
	hunks := make([]hunkRange, 0)
	for _, idx := range changedIndices {
		start := max(0, idx-contextLines)
		end := min(len(ops), idx+contextLines+1)
		if len(hunks) > 0 && start <= hunks[len(hunks)-1].end {
			hunks[len(hunks)-1].end = end
		} else {
			hunks = append(hunks, hunkRange{start: start, end: end})
		}
	}

	// Precompute 1-based line numbers at each op index.
	oldLineAt := make([]int, len(ops)+1)
	newLineAt := make([]int, len(ops)+1)
	oldCur, newCur := 1, 1
	for i, op := range ops {
		oldLineAt[i] = oldCur
		newLineAt[i] = newCur
		switch op.kind {
		case diffOpEqual:
			oldCur++
			newCur++
		case diffOpDelete:
			oldCur++
		case diffOpInsert:
			newCur++
		}
	}
	oldLineAt[len(ops)] = oldCur
	newLineAt[len(ops)] = newCur

	var sb strings.Builder
	sb.WriteString("--- ")
	sb.WriteString(fromLabel)
	sb.WriteString("\n+++ ")
	sb.WriteString(toLabel)
	sb.WriteString("\n")

	for _, h := range hunks {
		oldStart := oldLineAt[h.start]
		newStart := newLineAt[h.start]
		oldCount := 0
		newCount := 0
		for i := h.start; i < h.end; i++ {
			switch ops[i].kind {
			case diffOpEqual:
				oldCount++
				newCount++
			case diffOpDelete:
				oldCount++
			case diffOpInsert:
				newCount++
			}
		}
		if oldCount == 0 {
			oldStart = max(0, oldStart-1)
		}
		if newCount == 0 {
			newStart = max(0, newStart-1)
		}

		fmt.Fprintf(&sb, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for i := h.start; i < h.end; i++ {
			switch ops[i].kind {
			case diffOpEqual:
				sb.WriteByte(' ')
			case diffOpDelete:
				sb.WriteByte('-')
			case diffOpInsert:
				sb.WriteByte('+')
			}
			sb.WriteString(ops[i].line)
			sb.WriteByte('\n')
		}
	}

	return sb.String()
}

func splitDiffLines(doc string) []string {
	if doc == "" {
		return nil
	}
	trimmed := strings.TrimSuffix(doc, "\n")
	if trimmed == "" {
		return []string{""}
	}
	return strings.Split(trimmed, "\n")
}

func computeLineDiffOps(a, b []string) []diffOp {
	// Trim common prefix and suffix to keep DP matrix tiny on typical edits.
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}

	midA := a[prefix : len(a)-suffix]
	midB := b[prefix : len(b)-suffix]

	ops := make([]diffOp, 0, len(a)+len(b))
	for i := 0; i < prefix; i++ {
		ops = append(ops, diffOp{kind: diffOpEqual, line: a[i]})
	}

	m, n := len(midA), len(midB)
	switch {
	case m == 0:
		for _, line := range midB {
			ops = append(ops, diffOp{kind: diffOpInsert, line: line})
		}
	case n == 0:
		for _, line := range midA {
			ops = append(ops, diffOp{kind: diffOpDelete, line: line})
		}
	default:
		// Standard LCS dynamic programming table for deterministic minimal line diffs.
		dp := make([][]int, m+1)
		for i := range dp {
			dp[i] = make([]int, n+1)
		}
		for i := m - 1; i >= 0; i-- {
			for j := n - 1; j >= 0; j-- {
				switch {
				case midA[i] == midB[j]:
					dp[i][j] = dp[i+1][j+1] + 1
				case dp[i+1][j] >= dp[i][j+1]:
					dp[i][j] = dp[i+1][j]
				default:
					dp[i][j] = dp[i][j+1]
				}
			}
		}

		i, j := 0, 0
		for i < m || j < n {
			switch {
			case i < m && j < n && midA[i] == midB[j]:
				ops = append(ops, diffOp{kind: diffOpEqual, line: midA[i]})
				i++
				j++
			case i < m && (j == n || dp[i+1][j] >= dp[i][j+1]):
				ops = append(ops, diffOp{kind: diffOpDelete, line: midA[i]})
				i++
			default:
				ops = append(ops, diffOp{kind: diffOpInsert, line: midB[j]})
				j++
			}
		}
	}

	for i := len(a) - suffix; i < len(a); i++ {
		ops = append(ops, diffOp{kind: diffOpEqual, line: a[i]})
	}
	return ops
}
