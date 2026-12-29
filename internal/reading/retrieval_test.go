package reading

import (
	"strings"
	"testing"
)

func TestRelatedKeepsRewritesInsideAuthorizedChapter(t *testing.T) {
	doc := makePDF(t, `
for items in [['Chapter 1 Threads','This passage provides a long body paragraph about processes.','等待事件完成。'],
              ['发生阻塞后，进程必须等待唤醒。','Chapter 2 Devices','死锁与阻塞的区别。'],
              ['这里也出现了死锁。']]:
    page=pdf.new_page()
    for i,text in enumerate(items):
        page.insert_text((72,100+i*80),text,fontname='helv' if text.isascii() else 'china-s',fontsize=20 if text.startswith('Chapter') else 11)
`)
	ctx := t.Context()
	words := []string{"程序卡住了", "阻塞", "死锁"}
	rows, err := doc.Related(ctx, 1, ChapterRange{}, false, words, nil)
	if err != nil || len(rows) != 1 || rows[0].Chapter != 1 || rows[0].Page != 2 || !strings.Contains(rows[0].Text, "唤醒") || rows[0].LineEnd <= 0 {
		t.Fatalf("chapter retrieval: %v %v", rows, err)
	}
	card := StudyCard{Page: 2, Selection: "发生阻塞后"}
	selected, err := doc.StudyAnchor(ctx, &card)
	if err != nil {
		t.Fatal(err)
	}
	rows, err = doc.Related(ctx, 2, ChapterRange{}, false, []string{"死锁", "等待事件"}, selected)
	if err != nil || len(rows) != 1 || rows[0].Page != 1 || rows[0].Chapter != 1 {
		t.Fatalf("midpage anchor crossed chapter: %v %v", rows, err)
	}
	if _, err = doc.Related(ctx, 2, ChapterRange{}, true, words, selected); err == nil {
		t.Fatal("saved question widened to book")
	}
	rows, err = doc.Related(ctx, 1, ChapterRange{}, true, words, nil)
	if err != nil || len(rows) < 2 || len(rows) > 10 {
		t.Fatalf("authorized search: %d %v", len(rows), err)
	}
	matched := false
	for _, r := range rows {
		if r.Chapter == 2 && strings.Contains(r.Text, "死锁") {
			matched = true
		}
	}
	if !matched {
		t.Fatal("authorized book search did not find chapter two")
	}
}
