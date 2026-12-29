package ui

import "strings"

// line is one line of a diff. op is '+', '-', ' ' or '@' for a gap.
type line struct {
	op   byte
	text string
}

const around = 2 // unchanged lines shown around a change

// diffLines compares two texts line by line.
func diffLines(old, new string) []line {
	a, b := split(old), split(new)
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	end := 0
	for end < len(a)-start && end < len(b)-start && a[len(a)-1-end] == b[len(b)-1-end] {
		end++
	}
	var all []line
	add := func(op byte, lines []string) {
		for _, l := range lines {
			all = append(all, line{op, l})
		}
	}
	add(' ', a[:start])
	all = append(all, middle(a[start:len(a)-end], b[start:len(b)-end])...)
	add(' ', a[len(a)-end:])
	return trim(all)
}

// middle finds the longest common subsequence of lines.
func middle(a, b []string) []line {
	var out []line
	if len(a)*len(b) > 1_000_000 { // too slow; show it as replaced
		for _, l := range a {
			out = append(out, line{'-', l})
		}
		for _, l := range b {
			out = append(out, line{'+', l})
		}
		return out
	}
	common := make([][]int, len(a)+1)
	for i := range common {
		common[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			out = append(out, line{' ', a[i]})
			i, j = i+1, j+1
		case i < len(a) && (j == len(b) || common[i+1][j] >= common[i][j+1]):
			out = append(out, line{'-', a[i]})
			i++
		default:
			out = append(out, line{'+', b[j]})
			j++
		}
	}
	return out
}

// trim replaces unchanged lines far from any change with a gap.
func trim(all []line) []line {
	keep := make([]bool, len(all))
	for i, l := range all {
		if l.op != ' ' {
			for k := max(0, i-around); k <= min(len(all)-1, i+around); k++ {
				keep[k] = true
			}
		}
	}
	var out []line
	for i, l := range all {
		if keep[i] {
			out = append(out, l)
		} else if len(out) > 0 && out[len(out)-1].op != '@' {
			out = append(out, line{'@', ""})
		}
	}
	if n := len(out); n > 0 && out[n-1].op == '@' {
		out = out[:n-1]
	}
	return out
}

func split(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}
