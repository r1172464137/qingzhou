package repo

import "math/rand/v2"

// RandomPort picks one of the free ports of a server, 0 if there is none. It
// prefers 10000 to 32767: known programs listen below, and above, up to 60999,
// Linux takes the ports of outgoing connections, which would be in the way.
func RandomPort(free []int) int {
	quiet := make([]int, 0, len(free))
	for _, p := range free {
		if p >= 10000 && p < 32768 {
			quiet = append(quiet, p)
		}
	}
	if len(quiet) > 0 {
		free = quiet
	}
	if len(free) == 0 {
		return 0
	}
	return free[rand.IntN(len(free))]
}
