package memory

import "testing"

func TestRelevance(t *testing.T) {
	for _, p := range []struct {
		query, cue string
		want       bool
	}{
		{"互斥锁为什么能保护共享数据？", "进程与线程共享数据的条件", true},
		{"为什么要分页？", "为什么阻塞进程要等事件？", false},
		{"How does the Scheduler work?", "scheduler and ready queue", true},
		{"How does the cache work?", "How does the CPU run?", false},
		{"为什么不是直接调度？", "调度", true},
	} {
		if got := Relevance(Terms(p.query), p.cue) > 0; got != p.want {
			t.Error(p)
		}
	}
}
