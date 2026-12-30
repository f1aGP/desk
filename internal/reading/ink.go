package reading

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"desk/internal/domain"
)

//go:embed pdf_search.py
var searchWorker string

//go:embed ink_page.py
var inkWorker string

type InkLine struct {
	ID         int          `json:"id"`
	OriginalID int          `json:"-"` // Physical row before clipping a selection.
	Y          float64      `json:"y,omitempty"`
	Text       string       `json:"text"`
	Block      int          `json:"block,omitempty"`
	Markdown   string       `json:"markdown,omitempty"`
	Boxes      [][4]float64 `json:"boxes"`
	Page       int          `json:"page,omitempty"`
	Chapter    int          `json:"chapter,omitempty"`
	Section    int          `json:"section,omitempty"` // Body heading in a chapter sample.
	LineEnd    float64      `json:"line_end,omitempty"`
	Target     string       `json:"-"` // Preverified default quote for this turn only.
	Ordinal    int          `json:"-"`
	Note       string       `json:"-"`
	Context    string       `json:"context,omitempty"`
}

func (d *Document) InkLines(ctx context.Context, page int) ([]InkLine, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cached, ok := d.cachedPage(page); ok {
		if cached.Truncated {
			return nil, incompletePage(page)
		}
		return cached.Lines, nil
	}
	return d.extractLines(ctx, page)
}

// The tutor must not turn incomplete extraction into a normal search miss.
var ErrIncompletePage = errors.New("incomplete PDF page")

func incompletePage(page int) error {
	detail := domain.InvalidInput(fmt.Sprintf("第 %d 页文字过密或含无法识别的字符，无法完整核对。请换用文字版教材或缩小取材范围。", page))
	return errors.Join(ErrIncompletePage, detail)
}

type ChapterRange struct {
	First, Last int
	Contents    bool // Printed table of contents, not chapter body text.
}

// ChapterSamples is opt-in. Never fall back to a different scope.
func (d *Document) ChapterSamples(ctx context.Context, page int, chapters ChapterRange) ([]InkLine, error) {
	first, last := chapters.First, chapters.Last
	if first < 1 || last < first || last-first >= 5 || last > 99 {
		return nil, domain.InvalidInput("请指定连续的 1–5 章，例如「前五章」或「第 3 到 5 章」")
	}
	args := []string{strconv.Itoa(first), strconv.Itoa(last)}
	if chapters.Contents {
		args = append(args, "contents")
	}
	lines, err := d.extractLines(ctx, page, args...)
	if err != nil {
		return nil, err
	}
	found := make(map[int]bool)
	for _, line := range lines {
		if line.Page < 1 || line.Chapter < first || line.Chapter > last {
			return nil, domain.InvalidInput("章节范围不匹配")
		}
		found[line.Chapter] = true
	}
	if len(found) != last-first+1 {
		if chapters.Contents {
			return nil, domain.InvalidInput("没有在目录中定位到指定章节。请翻到目录首页，或划选要标记的标题。")
		}
		return nil, domain.InvalidInput("无法从书签或正文标题可靠定位这些章节。请翻到目标页，说「圈出本页重点」。")
	}
	return lines, nil
}

// SectionLines is the bounded body of one numbered section, not an excerpt of
// its chapter. Fail closed if either heading is missing or the slice is too big.
func (d *Document) SectionLines(ctx context.Context, page, chapter, section int) ([]InkLine, error) {
	if chapter < 1 || chapter > 99 || section < 1 || section > 99 {
		return nil, domain.InvalidInput("请指定一个编号小节，例如「3.2 节」。")
	}
	lines, err := d.extractLines(ctx, page, strconv.Itoa(chapter), strconv.Itoa(section), "section")
	if err != nil {
		return nil, err
	}
	if len(lines) > 400 {
		return nil, domain.InvalidInput("这节超过单次取材上限，无法完整读取。请缩小范围或划选原文。")
	}
	if len(lines) == 0 {
		return nil, domain.InvalidInput("无法可靠定位这节的起止标题，未改读当前页。请核对小节编号或划选原文。")
	}
	for _, l := range lines {
		if l.Page < 1 || l.Chapter != chapter {
			return nil, domain.InvalidInput("取材超出请求小节")
		}
	}
	return lines, nil
}

// ReadScope covers an explicit chapter range, or just the chapter containing
// the open page. Search hits come from the chapter itself, not its samples.
func (d *Document) ReadScope(ctx context.Context, page int, scope ChapterRange, query string) ([]InkLine, error) {
	if scope.First != 0 && query == "" {
		return d.ChapterSamples(ctx, page, scope)
	}
	if scope.First < 0 || scope.Last < scope.First || scope.Last > 99 || scope.Last-scope.First >= 5 || (scope.First == 0 && scope.Last != 0) || utf8.RuneCountInString(query) > 80 || scope.Contents && query != "" {
		return nil, domain.InvalidInput("无效的教材取材范围")
	}
	mode := "chapter"
	if scope.Contents {
		mode = "contents"
	}
	lines, err := d.extractLines(ctx, page, strconv.Itoa(scope.First), strconv.Itoa(scope.Last), mode, query)
	if err != nil {
		return nil, err
	}
	for _, l := range lines {
		if l.Page < 1 || (scope.First > 0 && (l.Chapter < scope.First || l.Chapter > scope.Last)) {
			return nil, domain.InvalidInput("取材超出请求章节")
		}
	}
	if len(lines) == 0 {
		return nil, domain.InvalidInput("未找到符合条件的教材原文，请说明范围或换一个关键词。")
	}
	return lines, nil
}

func (d *Document) extractLines(ctx context.Context, page int, chapters ...string) ([]InkLine, error) {
	var lines []InkLine
	if err := d.extract(ctx, &lines, page, chapters...); err != nil {
		return nil, err
	}
	if lines == nil {
		return nil, domain.ErrMissing
	}
	return lines, nil
}

// Serialize worker access, including initial index publication for older books.
func (d *Document) extract(ctx context.Context, dst any, page int, chapters ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	select {
	case pdfParseSlot <- struct{}{}:
		defer func() { <-pdfParseSlot }()
	case <-ctx.Done():
		return ctx.Err()
	}
	args := append([]string{"-c", sharedPDF + searchWorker + "\n" + inkWorker, d.path, strconv.Itoa(page)}, chapters...)
	cmd := exec.CommandContext(ctx, pdfPython(), args...)
	if len(chapters) == 4 && chapters[2] == "ranked" {
		// Don't expose a saved question or selection in the process list.
		cmd.Stdin = strings.NewReader(chapters[3])
		cmd.Args = cmd.Args[:len(cmd.Args)-1]
	}
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	if len(out) > 0 && out[0] == '{' {
		var problem struct{ Incomplete int }
		if json.Unmarshal(out, &problem) == nil && problem.Incomplete > 0 {
			return incompletePage(problem.Incomplete)
		}
	}
	return json.Unmarshal(out, dst)
}

// SelectInkLines matches the browser's selection against the original PDF.
// PDF.js and PyMuPDF can disagree on whitespace, including soft line breaks.
// Ignore it for lookup only; return the book's own text and glyph boxes.
func SelectInkLines(lines []InkLine, selection string) ([]InkLine, error) {
	quote := strings.Join(strings.Fields(selection), "")
	if quote == "" || utf8.RuneCountInString(selection) > 600 {
		return nil, domain.InvalidInput("请选择同一页内 1–600 字的原文")
	}
	type glyph struct{ line, index int }
	var refs []glyph
	var text strings.Builder
	for i, line := range lines {
		for j, r := range []rune(line.Text) {
			if !unicode.IsSpace(r) {
				refs = append(refs, glyph{i, j})
				text.WriteRune(r)
			}
		}
	}
	before, _, found := strings.Cut(text.String(), quote)
	if !found || len(before) != strings.LastIndex(text.String(), quote) {
		return nil, domain.InvalidInput("无法唯一定位选段，请多选几个相邻的字或重新划选")
	}
	start := utf8.RuneCountInString(before)
	first, last := refs[start], refs[start+utf8.RuneCountInString(quote)-1]
	var selected []InkLine
	for i := first.line; i <= last.line; i++ {
		line := lines[i]
		runes := []rune(line.Text)
		if len(line.Boxes) != len(runes) {
			return nil, domain.InvalidInput("选段缺少字符坐标，请重新划选")
		}
		lo, hi := 0, len(runes)
		if i == first.line {
			lo = first.index
		}
		if i == last.line {
			hi = last.index + 1
		}
		selected = append(selected, InkLine{ID: len(selected) + 1, OriginalID: line.ID, Y: line.Y, Text: string(runes[lo:hi]), Boxes: line.Boxes[lo:hi]})
	}
	return selected, nil
}

// Locate only unambiguous, literal quotes. Byte offsets are not character indices.
func (line InkLine) Locate(quote string) ([4]float64, bool) {
	start, _, found := strings.Cut(line.Text, quote)
	if !found || quote == "" || len(start) != strings.LastIndex(line.Text, quote) || len(line.Boxes) != utf8.RuneCountInString(line.Text) {
		return [4]float64{}, false
	}
	i := utf8.RuneCountInString(start)
	r := line.Boxes[i]
	for _, box := range line.Boxes[i : i+utf8.RuneCountInString(quote)] {
		r[0], r[1] = math.Min(r[0], box[0]), math.Min(r[1], box[1])
		r[2], r[3] = math.Max(r[2], box[2]), math.Max(r[3], box[3])
	}
	return r, r[0] >= 0 && r[1] >= 0 && r[0] < r[2] && r[1] < r[3] && r[2] <= 1 && r[3] <= 1
}

type InkMark struct {
	Page    int        `json:"-"`
	Chapter int        `json:"chapter,omitempty"`
	Kind    string     `json:"kind"`
	Color   string     `json:"color"`
	Quote   string     `json:"quote"`
	Note    string     `json:"note,omitempty"`
	Rect    [4]float64 `json:"rect"`
	LineEnd float64    `json:"line_end"`
	// Reading points use the existing per-page group and undo, not pen strokes.
	Topic  string       `json:"topic,omitempty"`
	Detail string       `json:"detail,omitempty"`
	Rects  [][4]float64 `json:"rects,omitempty"`
}

// Leave room for other columns when drawing the leader from the margin.
func (m *InkMark) PlaceLeader(lines []InkLine) {
	y := (m.Rect[1] + m.Rect[3]) / 2
	for _, line := range lines {
		for _, box := range line.Boxes {
			if box[1] <= y && y <= box[3] {
				m.LineEnd = math.Max(m.LineEnd, box[2])
			}
		}
	}
}

type InkBatch struct {
	ID    int64     `json:"id"`
	Page  int       `json:"page"`
	Marks []InkMark `json:"marks"`
}

// One instruction can mark several pages. Commit them together or not at all.
func (d *Document) SaveInk(ctx context.Context, batches ...*InkBatch) error {
	tx, err := d.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := d.SaveInkTx(ctx, tx, batches...); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *Document) SaveInkTx(ctx context.Context, tx *sql.Tx, batches ...*InkBatch) error {
	var refs []Reference
	for _, batch := range batches {
		marks, err := json.Marshal(batch.Marks)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO pdf_ink(material_id,page,marks) VALUES(?,?,?) RETURNING id`,
			d.id, batch.Page, string(marks)).Scan(&batch.ID)
		if err != nil {
			return err
		}
		for _, m := range batch.Marks {
			if m.Kind != "point" {
				refs = append(refs, Reference{Page: batch.Page, Chapter: m.Chapter, Quote: m.Quote, Rect: m.Rect, Note: m.Note, batch: batch.ID})
			}
		}
	}
	if len(refs) == 0 {
		return nil // A breakdown must not replace the last set of pen references.
	}
	return d.saveReferences(ctx, tx, "annotations", refs)
}

func (d *Document) Ink(ctx context.Context) ([]InkBatch, error) {
	rows, err := d.store.db.QueryContext(ctx, `SELECT id,page,marks FROM pdf_ink WHERE material_id=? ORDER BY id`, d.id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	batches := []InkBatch{}
	for rows.Next() {
		var b InkBatch
		var data []byte
		if err := rows.Scan(&b.ID, &b.Page, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &b.Marks); err != nil {
			return nil, err
		}
		batches = append(batches, b)
	}
	return batches, rows.Err()
}

func (d *Document) DeleteInk(ctx context.Context, id int64) error {
	_, err := d.store.db.ExecContext(ctx, `DELETE FROM pdf_ink WHERE material_id=? AND id=?`, d.id, id)
	return err
}
