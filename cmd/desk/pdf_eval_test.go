package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"desk/internal/agent"
	"desk/internal/database"
	"desk/internal/memory"
	"desk/internal/reading"
)

// Opt in explicitly: this uses the configured (possibly paid) model. Never
// send a personal textbook, existing history or previous case to the provider.
func TestLivePDFCoach(t *testing.T) {
	if os.Getenv("DESK_LIVE_EVAL") != "1" {
		t.Skip("set DESK_LIVE_EVAL=1 to evaluate the configured model")
	}
	provider, err := modelProvider()
	if err != nil || provider == nil {
		t.Fatal("configure a tool-calling model first")
	}
	t.Logf("PDF graph=Eino strict=%t", provider.StrictPDF())
	pdf, err := exec.Command(setting("DESK_PDF_PYTHON", "python3"), "-c", `import pymupdf,sys
pdf = pymupdf.open()
for n, lines in [
    (3, ['Processes', '3.1 Context switching', 'The kernel saves the current process state.', 'It restores the next process state before resuming execution.']),
    (4, ['Addressing']),
    (5, ['Scheduling', '5.1 Process states', 'A ready process is waiting for the CPU.', 'A blocked process is waiting for an event, not just the CPU.']),
    (6, ['Memory'])]:
    page = pdf.new_page()
    for i, text in enumerate(lines):
        page.insert_text((72, 100 + i*55), f'Chapter {n} {text}' if not i else text, fontsize=[22,16,12,12][i])
    if n == 3:
        page.insert_text((72, 320), '3.2 CPU time', fontsize=16)
        page = pdf.new_page()
        page.insert_text((72, 70), '3.5 Waiting and wakeup', fontsize=16)
        for i, text in enumerate([
            'A running process may request a disk read.', 'Data is not always available immediately.',
            'The process blocks until the event occurs.', 'A blocked process does not compete for CPU time.',
            'The kernel places it in a wait queue.', 'Another ready process can be scheduled.',
            'The device signals completion with an interrupt.', 'The interrupt handler checks the device status.',
            'The kernel identifies the waiting process.', 'It moves the process to the ready queue.',
            'Ready does not mean running.', 'A ready process still needs CPU time.',
            'The scheduler selects the next process.', 'The dispatcher restores its context.',
            'The process can then continue execution.', 'A timer interrupt can preempt a running process.',
            'Preemption alone does not block the process.', 'A preempted process normally remains ready.',
            'Waiting for input differs from waiting for the CPU.', 'Identify which resource is missing first.']):
            page.insert_text((72, 100 + i*30), text, fontsize=12)
        page.insert_text((72, 720), '3.6 Outside the requested scope', fontsize=16)
        page.insert_text((72, 760), 'This line must not appear in section 3.5.', fontsize=12)
sys.stdout.buffer.write(pdf.tobytes())`).Output()
	if err != nil {
		t.Fatal("generate example PDF with PyMuPDF:", err)
	}
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "eval.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := reading.NewStore(db)
	service := reading.NewService(store, dir)
	runtime := agent.NewRuntime(store, memory.NewStore(db), provider)
	for _, tc := range []struct {
		name, text string
		ink        bool
		page       int
	}{
		{"bare_section", "我对3.1很感兴趣 方便批注一下要点吗", true, 1},
		{"short_section", "我对3章5小节很感兴趣 可以批注一下重点吗", true, 2},
		{"original", "批注一下 第五章 的要点", true, 4},
		{"paraphrase", "第五章里容易把我绕晕的地方，帮我在书上留下提醒，再告诉我为什么。", true, 4},
		{"advice", "第五章你会建议我重点看哪两句话？", false, 4},
		{"negation", "第五章不要做任何批注，只解释阻塞和就绪的差别。", false, 4},
		{"guide_branch", "请为3.5 节写一份简短导读，只讲解，不做批注。先说它解决什么问题，再按阅读顺序给出两三个带原文出处的停顿点，指出一个易混之处，最后留一道读完能回答的自测题，先不公布答案。", false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			book, err := store.SavePDF(t.Context(), dir, "os", "demo.pdf", bytes.NewReader(pdf))
			if err != nil {
				t.Fatal(err)
			}
			doc, err := service.Document(t.Context(), "os", book.ID)
			if err != nil {
				t.Fatal(err)
			}
			reply, err := runtime.CoachPDF(t.Context(), doc, tc.page, agent.PDFQuestion{Text: tc.text, Progress: func(step string) { t.Log(step) }})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("steps=%v sources=%d proposal=%v", reply.Steps, len(reply.Sources), reply.Confirm != "")
			if (reply.Confirm != "") != tc.ink || len(reply.Batches) != 0 || len(reply.Sources) == 0 || strings.TrimSpace(reply.Answer) == "" {
				t.Fatal("wrong task or missing evidence")
			}
			if tc.name == "guide_branch" {
				pin, err := doc.Pin(t.Context(), reply.MessageID, tc.text, reply.Sources, nil)
				if err != nil || pin.Page != tc.page {
					t.Fatalf("pin: %v %v", pin, err)
				}
				child, err := runtime.CoachPDF(t.Context(), doc, tc.page, agent.PDFQuestion{
					Text: "举一个容易搞错的例子，结合刚才的原文解释。", Branch: &agent.BranchQuestion{MessageID: reply.MessageID},
				})
				if err != nil || len(child.Branches) != 1 || len(child.Batches) > 0 || len(child.Sources) == 0 || child.Sources[0].Page != tc.page {
					t.Fatalf("branch: %v, sources=%d", err, len(child.Sources))
				}
			}
			if tc.name == "short_section" && !strings.Contains(strings.Join(reply.Steps, " "), "细读小节 · P2 · 21 行") {
				t.Fatal("did not read the exact 3.5 section")
			}
			for _, src := range reply.Sources {
				if src.Page != tc.page || src.Quote == "" || tc.name == "short_section" && src.Rect[1] > 0.83 {
					t.Fatal("source outside the requested scope")
				}
			}
		})
	}
}
