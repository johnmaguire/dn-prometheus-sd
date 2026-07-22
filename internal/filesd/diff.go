package filesd

import "strings"

// Diff returns a minimal unified-style line diff of old against new, without
// hunk headers or context trimming (file_sd files are small). Returns "" when
// the inputs are identical.
func Diff(oldData, newData []byte) string {
	if string(oldData) == string(newData) {
		return ""
	}
	oldLines := splitLines(oldData)
	newLines := splitLines(newData)

	// Longest common subsequence over lines.
	m, n := len(oldLines), len(newLines)
	lcs := make([][]int, m+1)
	for i := range lcs {
		lcs[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}

	var b strings.Builder
	i, j := 0, 0
	for i < m || j < n {
		switch {
		case i < m && j < n && oldLines[i] == newLines[j]:
			b.WriteString("  " + oldLines[i] + "\n")
			i++
			j++
		case i < m && (j == n || lcs[i+1][j] >= lcs[i][j+1]):
			b.WriteString("- " + oldLines[i] + "\n")
			i++
		default:
			b.WriteString("+ " + newLines[j] + "\n")
			j++
		}
	}
	return b.String()
}

func splitLines(data []byte) []string {
	s := strings.TrimSuffix(string(data), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}
