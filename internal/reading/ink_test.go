package reading

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"desk/internal/domain"
)

func TestChapterSamples(t *testing.T) {
	if exec.Command(pdfPython(), "-c", "import pymupdf").Run() != nil {
		t.Skip("requires PyMuPDF (set DESK_PDF_PYTHON)")
	}
	// The next chapter starts halfway down the page; both pages also have a running header.
	const fixture = `import pymupdf, sys
pdf = pymupdf.open()
for n in (1, 2, 3):
    page = pdf.new_page()
    page.insert_text((72, 30), 'Running header', fontsize=9)
    page.insert_text((72, 130), 'End of the preceding chapter.', fontsize=11)
    page.insert_text((72, 320), f'Chapter {n} Title', fontsize=20)
    page.insert_text((72, 400), f'The text of chapter {n} goes here.', fontsize=11)
pdf.save(sys.argv[1])`
	doc := Document{path: filepath.Join(t.TempDir(), "book.pdf")}
	if out, err := exec.Command(pdfPython(), "-c", fixture, doc.path).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %s: %v", out, err)
	}
	lines, err := doc.ChapterSamples(t.Context(), 1, ChapterRange{First: 2, Last: 2})
	if err != nil || len(lines) != 3 {
		t.Fatalf("got %d lines: %v", len(lines), err)
	}
	for i, line := range lines {
		if line.Chapter != 2 || line.ID != i+1 || line.LineEnd <= 0 {
			t.Fatalf("invalid source: %+v", line)
		}
	}
	if lines[0].Text != "Chapter 2 Title" || lines[1].Page != 2 || lines[2].Page != 3 || lines[2].Text != "End of the preceding chapter." {
		t.Fatal("evidence crossed chapter boundaries")
	}
	if _, err = doc.ChapterSamples(t.Context(), 1, ChapterRange{First: 2, Last: 4}); err == nil {
		t.Fatal("accepted a missing chapter")
	}
	for _, scope := range []ChapterRange{{First: 2, Last: 2}, {}} {
		hits, err := doc.ReadScope(t.Context(), 2, scope, "TEXT of chapter")
		if err != nil || len(hits) != 1 || hits[0].Page != 2 || hits[0].Chapter != 2 || strings.Contains(hits[0].Context, "preceding") {
			t.Fatalf("search escaped scope: %+v %v", hits, err)
		}
	}
	if _, err := doc.ReadScope(t.Context(), 2, ChapterRange{First: 1, Last: 1}, "chapter 3"); err == nil {
		t.Fatal("search escaped requested chapter")
	}
}

func TestSectionLines(t *testing.T) {
	if exec.Command(pdfPython(), "-c", "import pymupdf").Run() != nil {
		t.Skip("requires PyMuPDF")
	}
	const fixture = `import pymupdf, sys
pdf = pymupdf.open()
for rows in [[('Contents', 22), ('3.2 Target', 10), ('3.3 Next', 10)],
             [('Chapter 3 Title', 20), ('3.1 Previous', 15), ('Previous text', 11), ('3.2 Target', 15), ('First line', 11)],
             [('Running example in the middle of the section', 11), ('Another original sentence from the middle.', 11)],
             [('Last line', 11), ('3.3 Next', 15), ('Outside the requested section', 11)],
             [('Last line of chapter three', 11), ('Chapter 4 Title', 20), ('Do not send this chapter.', 11)]]:
    page = pdf.new_page()
    for i, (title, size) in enumerate(rows):
        page.insert_text((72, 100 + 55 * i), title, fontsize=size)
pdf.save(sys.argv[1])`
	doc := Document{path: filepath.Join(t.TempDir(), "section.pdf")}
	if out, err := exec.Command(pdfPython(), "-c", fixture, doc.path).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %s: %v", out, err)
	}
	index, err := doc.Outline(t.Context())
	if err != nil || len(index) != 5 || index[2].Text != "3.2 Target" || index[2].Page != 2 || index[2].Top <= index[1].Top {
		t.Fatalf("outline: %+v %v", index, err)
	}
	cache := doc.path + ".desk-index-v1.json"
	if info, err := os.Stat(cache); err != nil || info.Mode().Perm()&077 != 0 {
		t.Fatal("cache missing or not private", err)
	}
	if err := os.WriteFile(cache, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	verified, err := doc.HeadingLines(t.Context(), 1, ChapterRange{First: 3, Last: 3})
	if err != nil || len(verified) != 4 || verified[2].Page != 2 || verified[2].Section != 2 || len(verified[2].Boxes) == 0 {
		t.Fatal("missing verified section heading after cache rebuild", err)
	}
	hits, err := doc.SearchBook(t.Context(), 1, "section Another")
	if err != nil || len(hits) != 1 || hits[0].Page != 3 || hits[0].Chapter != 3 || !strings.Contains(hits[0].Context, "Another original") {
		t.Fatal("cross-line search", err)
	}
	if _, err := doc.SearchBook(t.Context(), 1, " "); err == nil {
		t.Fatal("blank query exposed book")
	}
	samples, err := doc.ChapterSamples(t.Context(), 1, ChapterRange{First: 3, Last: 3})
	if err != nil || len(samples) < 4 || samples[3].Text != "3.2 Target" || samples[3].Section != 2 || samples[2].Section != 0 {
		t.Fatalf("missing navigable heading: %v", err)
	}
	rows, err := doc.SectionLines(t.Context(), 1, 3, 2)
	if err != nil || len(rows) != 5 || rows[0].Text != "3.2 Target" || rows[4].Text != "Last line" {
		t.Fatalf("expected exactly the requested section, got %d rows: %v", len(rows), err)
	}
	for i, p := range []int{2, 2, 3, 3, 4} {
		if _, ok := rows[i].Locate(rows[i].Text); !ok || rows[i].ID != i+1 || rows[i].Page != p || rows[i].LineEnd <= 0 {
			t.Fatalf("lost page or glyphs for row %d", i)
		}
	}
	last, err := doc.SectionLines(t.Context(), 2, 3, 3)
	if err != nil || len(last) != 3 || last[2].Text != "Last line of chapter three" {
		t.Fatalf("wrong chapter boundary: %v", err)
	}
	if _, err := doc.SectionLines(t.Context(), 3, 3, 7); err == nil {
		t.Fatal("missing section fell back to open page")
	}
}

func TestPrintedContents(t *testing.T) {
	if exec.Command(pdfPython(), "-c", "import pymupdf").Run() != nil {
		t.Skip("requires PyMuPDF")
	}
	const fixture = `import pymupdf, sys
pdf = pymupdf.open()
for rows in [['Contents', 'Chapter 1 Preface list', 'Chapter 1 Cells', '1.1 Membrane', 'Chapter 2 Genetics', '2.1 DNA'],
             ['2.2 RNA', 'Chapter 3 Ecosystems', '3.1 Resources'], ['Chapter 1 Cells', '1.1 Membrane'],
             ['Contents', 'Chapter 1 Cells', 'Chapter 2 Genetics'], ['Chapter 1 Cells', '1.1 Membrane']]:
    page = pdf.new_page()
    for i, title in enumerate(rows):
        page.insert_text((72, 90 + 30 * i), title)
pdf.save(sys.argv[1])`
	doc := Document{path: filepath.Join(t.TempDir(), "contents.pdf")}
	if out, err := exec.Command(pdfPython(), "-c", fixture, doc.path).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %s: %v", out, err)
	}
	lines, err := doc.ChapterSamples(t.Context(), 2, ChapterRange{First: 1, Last: 2, Contents: true})
	if err != nil || len(lines) != 5 || lines[0].Text != "Chapter 1 Cells" || lines[4].Page != 2 || lines[4].Text != "2.2 RNA" {
		t.Fatalf("wrong contents: %v %v", lines, err)
	}
	for i, line := range lines {
		if _, ok := line.Locate(line.Text); !ok || line.ID != i+1 || line.LineEnd <= 0 {
			t.Fatal("lost heading geometry")
		}
	}
	lines, err = doc.ChapterSamples(t.Context(), 4, ChapterRange{First: 1, Last: 2, Contents: true})
	if err != nil || len(lines) != 2 || lines[0].Page != 4 || lines[1].Page != 4 {
		t.Fatal("title-only contents fell through to chapter body", err)
	}
}

func TestSelectInkLines(t *testing.T) {
	lines := []InkLine{{Text: "就绪"}, {Text: "甲：等 CPU"}, {Text: "调度，乙：就绪"}}
	for i := range lines {
		lines[i].ID = i + 1
		for j := range []rune(lines[i].Text) {
			lines[i].Boxes = append(lines[i].Boxes, [4]float64{float64(j) / 10, .2, float64(j+1) / 10, .3})
		}
	}
	got, err := SelectInkLines(lines, "等CPU\n调度")
	if err != nil || len(got) != 2 || got[0].ID != 1 || got[0].Text != "等 CPU" || got[1].ID != 2 || got[1].Text != "调度" {
		t.Fatalf("selected lines: %+v %v", got, err)
	}
	if r, ok := got[0].Locate("CPU"); !ok || r != [4]float64{.4, .2, .7, .3} {
		t.Fatalf("lost source geometry: %v %v", r, ok)
	}
	if _, ok := got[1].Locate("乙"); ok {
		t.Fatal("target outside selection")
	}
	for _, s := range []string{"", " \n", "就绪", "假原文", strings.Repeat("字", 601)} {
		var invalid domain.InvalidInput
		if _, err := SelectInkLines(lines, s); !errors.As(err, &invalid) {
			t.Fatalf("expected invalid selection: %v", err)
		}
	}
	lines[1].Boxes = nil
	if _, err := SelectInkLines(lines, "等"); err == nil {
		t.Fatal("accepted missing glyphs")
	}
}
