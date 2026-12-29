package main

import "sort"

// sortQualities orders names like 1080p60, 720p, 480p, audio_only, worst.
func sortQualities(q []string) {
	num := func(s string) int {
		n := 0
		for _, r := range s {
			if r < '0' || r > '9' {
				break
			}
			n = n*10 + int(r-'0')
		}
		return n
	}
	sort.SliceStable(q, func(i, j int) bool {
		a, b := num(q[i]), num(q[j])
		if a != b {
			return a > b
		}
		return q[i] < q[j]
	})
}
