package repo

import "testing"

func TestRandomPortStaysClearOfOtherPrograms(t *testing.T) {
	for _, c := range []struct {
		name string
		free []int
		want map[int]bool
	}{
		{"prefers the quiet range", []int{443, 9999, 10000, 32767, 32768, 60999, 61000}, map[int]bool{10000: true, 32767: true}},
		{"takes what there is", []int{40000, 50000}, map[int]bool{40000: true, 50000: true}},
		{"nothing free", nil, map[int]bool{0: true}},
	} {
		got := map[int]bool{}
		for range 200 {
			got[RandomPort(c.free)] = true
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: %v", c.name, got)
		}
		for p := range got {
			if !c.want[p] {
				t.Errorf("%s: %d", c.name, p)
			}
		}
	}
}
