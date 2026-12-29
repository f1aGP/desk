package catalog

import "testing"

func TestCourses(t *testing.T) {
	courses := Courses()
	for id, want := range map[string]string{"os": "操作系统", "data-structures": "数据结构"} {
		if got := courses[id].Title; got != want {
			t.Errorf("Courses()[%q].Title = %q, want %q", id, got, want)
		}
	}
	if chapters := courses["os"].Chapters; len(chapters) == 0 || chapters[0] != "操作系统概述" {
		t.Errorf("unexpected OS chapters: %v", chapters)
	}
}
