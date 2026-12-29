package reading

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"desk/internal/domain"
)

func makePDF(t *testing.T, fixture string) *Document {
	t.Helper()
	if exec.Command(pdfPython(), "-c", "import pymupdf").Run() != nil {
		t.Skip("requires PyMuPDF (set DESK_PDF_PYTHON)")
	}
	doc := &Document{path: filepath.Join(t.TempDir(), "book.pdf")}
	script := "import pymupdf,sys\npdf=pymupdf.open()\n" + fixture + "\npdf.save(sys.argv[1])"
	if out, err := exec.Command(pdfPython(), "-c", script, doc.path).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %s %v", out, err)
	}
	return doc
}

func TestPDFImportBindsMarkdownAndOriginalGeometry(t *testing.T) {
	doc := makePDF(t, `
for n in (1,2):
    page = pdf.new_page()
    page.insert_text((72,100), f'Chapter {n} Introduction', fontsize=22)
    page.insert_text((72,160), f'{n}.1 Concepts', fontsize=16)
    page.insert_text((72,210), 'An original sentence with a unique keyword.', fontsize=11)
    page.insert_text((72,250), 'Additional body text for the example document.', fontsize=11)
    if n == 2:
        page.set_rotation(90)
`)
	if exec.Command(pdfPython(), "-c", "import pymupdf4llm").Run() != nil {
		t.Skip("requires PyMuPDF4LLM")
	}
	if err := ParsePDF(t.Context(), filepath.Dir(doc.path), Material{storageKey: "book.pdf"}); err != nil {
		t.Fatal(err)
	}
	t.Run("page and outline need no Python", func(t *testing.T) {
		t.Setenv("DESK_PDF_PYTHON", filepath.Join(t.TempDir(), "missing"))
		headings, err := doc.Outline(t.Context())
		if err != nil || len(headings) != 4 || headings[1].Section != 1 {
			t.Fatalf("index: %+v %v", headings, err)
		}
		for page := 1; page <= 2; page++ {
			lines, err := doc.InkLines(t.Context(), page)
			if err != nil || len(lines) != 4 {
				t.Fatalf("page %d: got %d lines: %v", page, len(lines), err)
			}
			line := lines[2]
			if page == 1 && !strings.Contains(line.Markdown, "unique keyword") {
				t.Fatalf("missing Markdown mapping: %q", line.Markdown)
			}
			blocks, err := doc.blocks(page)
			if err != nil || line.Block < 1 || line.Block > len(blocks) || !strings.Contains(blocks[line.Block-1].Text, line.Text) {
				t.Fatal("lost sticky anchor", line.Block, err)
			}
			box, ok := line.Locate("keyword")
			r := blocks[line.Block-1].Rect
			if !ok || box[0] < r[0] || box[1] < r[1] || box[2] > r[2] || box[3] > r[3] {
				t.Fatalf("glyphs outside block on page %d: %v vs %v", page, box, r)
			}
			selected, err := SelectInkLines(lines, "keyword")
			if err != nil || selected[0].Markdown != "" || selected[0].Text != "keyword" {
				t.Fatal("selection widened", err)
			}
			refs, err := doc.Recheck(t.Context(), []Reference{{Page: page, Quote: "keyword", Rect: box}}, false)
			if err != nil || refs[0].Markdown != "" || refs[0].Text != "keyword" {
				t.Fatal("recalled quote widened", err)
			}
		}
	})
	rows, err := doc.SectionLines(t.Context(), 1, 1, 1)
	if err != nil || len(rows) != 3 || rows[1].Markdown == "" || rows[2].Page != 1 {
		t.Fatalf("section lost Markdown or crossed chapters: %d rows: %v", len(rows), err)
	}
}

func TestLegacyMarkdownCache(t *testing.T) {
	doc := makePDF(t, `
page = pdf.new_page()
for i, text in enumerate(['Original title', 'Repeated', 'Repeated', 'Local only']):
    page.insert_text((72,100+i*50),text)
`)
	root := doc.path + ".parsed"
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	const legacy = `{"pages":[{"page":1,"markdown":"## Original title\n**Repeated**\nLocal only with unrelated text\n![image](images/private.png)"}]}`
	if err := os.WriteFile(filepath.Join(root, "pages.json"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "evidence-v1", "1.json")
	for i := 0; i < 2; i++ {
		lines, err := doc.InkLines(t.Context(), 1)
		if err != nil || len(lines) != 4 || lines[0].Markdown != "## Original title" || lines[1].Markdown != "" || lines[2].Markdown != "" || lines[3].Markdown != "" {
			t.Fatal("unsafe legacy mapping or rebuild failed", err)
		}
		if i == 0 {
			if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm()&077 != 0 {
		t.Fatal("cache missing or not private", err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(doc.path, later, later); err != nil {
		t.Fatal(err)
	}
	lines, err := doc.InkLines(t.Context(), 1)
	if err != nil || len(lines) != 4 || lines[0].Markdown != "" {
		t.Fatal("used stale Markdown", err)
	}
}

func TestDensePageCannotMasqueradeAsCompleteSection(t *testing.T) {
	doc := makePDF(t, `
page = pdf.new_page(width=600,height=5000)
page.insert_text((70,350),'Chapter 1 Introduction',fontsize=22)
page.insert_text((70,400),'1.1 First',fontsize=16)
for i in range(325):
    page.insert_text((70,450+i*12),f'Example number {i}',fontsize=10)
page.insert_text((70,4500),'1.2 Next',fontsize=16)
page = pdf.new_page()
page.insert_text((72,100),'Chapter 2 Other',fontsize=22)
`)
	var invalid domain.InvalidInput
	if lines, err := doc.SectionLines(t.Context(), 1, 1, 1); !errors.As(err, &invalid) || !strings.Contains(err.Error(), "完整核对") || len(lines) != 0 {
		t.Fatalf("returned incomplete section: %d rows: %v", len(lines), err)
	}
	t.Setenv("DESK_PDF_PYTHON", "missing")
	if lines, err := doc.InkLines(t.Context(), 1); !errors.As(err, &invalid) || len(lines) != 0 {
		t.Fatalf("cached truncated prefix became evidence: %d rows: %v", len(lines), err)
	}
}
