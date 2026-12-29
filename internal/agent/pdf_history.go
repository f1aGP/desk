package agent

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"desk/internal/domain"
	"desk/internal/memory"
	"desk/internal/reading"
)

type PDFTurn struct {
	MessageID int64  `json:"message_id"`
	Question  string `json:"question"`
	Answer    string `json:"answer"`
	reading.PDFTurnLinks
}

func (r *Runtime) PDFHistory(ctx context.Context, doc *reading.Document) ([]PDFTurn, error) {
	messages, _, err := r.memory.History(ctx, doc.ConversationKey(), 1<<63-1, 8)
	if err != nil {
		return nil, err
	}
	return pdfTurns(messages)
}

func pdfTurns(messages []memory.Message) ([]PDFTurn, error) {
	turns := []PDFTurn{}
	for i := 1; i < len(messages); i++ {
		q, a := messages[i-1], messages[i]
		if q.Role != "user" || a.Role != "assistant" {
			continue
		}
		question := q.Text
		if strings.HasPrefix(question, "PDF 第 ") {
			if _, body, ok := strings.Cut(question, " 页："); ok {
				question = body
			}
		}
		turn := PDFTurn{MessageID: a.ID, Question: question, Answer: a.Text}
		if len(a.Details) > 0 {
			if err := json.Unmarshal(a.Details, &turn.PDFTurnLinks); err != nil {
				return nil, err
			}
		}
		turns = append(turns, turn)
	}
	return turns, nil
}

// A bookmarked reply may have moved outside the four-turn history window.
func (r *Runtime) BookAnswer(ctx context.Context, doc *reading.Document, id int64) (PDFTurn, []byte, error) {
	messages, _, err := r.memory.History(ctx, doc.ConversationKey(), id+1, 2)
	if err != nil {
		return PDFTurn{}, nil, err
	}
	turns, err := pdfTurns(messages)
	if err != nil {
		return PDFTurn{}, nil, err
	}
	if len(turns) != 1 || turns[0].MessageID != id || len(messages[1].Details) == 0 {
		return PDFTurn{}, nil, domain.ErrMissing
	}
	return turns[0], messages[1].Details, nil
}

type SourceChoice struct {
	MessageID int64 `json:"message_id"`
	Indices   []int `json:"indices"`
}

// CircleSources is a local user action. It doesn't call the model or alter the
// original reply. The user chooses only ordinals, not text or coordinates.
func (r *Runtime) CircleSources(ctx context.Context, doc *reading.Document, in SourceChoice) ([]*reading.InkBatch, error) {
	if in.MessageID < 1 || len(in.Indices) < 1 || len(in.Indices) > 6 {
		return nil, domain.InvalidInput("请选择同一条回复的 1–6 处原文。")
	}
	key := doc.ConversationKey()
	if _, busy := r.active.LoadOrStore(key, true); busy {
		return nil, ErrBusy
	}
	defer r.active.Delete(key)
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	data, err := r.memory.ReplyDetails(ctx, key, in.MessageID)
	if errors.Is(err, domain.ErrMissing) {
		return nil, domain.InvalidInput("这条回复不在当前教材中，请刷新后重试。")
	}
	if err != nil {
		return nil, err
	}
	var links reading.PDFTurnLinks
	if err = json.Unmarshal(data, &links); err != nil {
		return nil, err
	}
	var refs []reading.Reference
	sort.Ints(in.Indices)
	for i, n := range in.Indices {
		if n < 1 || n > len(links.Sources) || links.Sources[n-1].Index != n || i > 0 && n == in.Indices[i-1] {
			return nil, domain.InvalidInput("引用编号无效或重复。")
		}
		refs = append(refs, links.Sources[n-1])
	}
	lines, err := doc.Recheck(ctx, refs, false)
	if err != nil {
		return nil, err
	}
	existing, err := doc.Ink(ctx)
	if err != nil {
		return nil, err
	}
	type location struct {
		page int
		rect [4]float64
	}
	seen := map[location]bool{}
	for _, b := range existing {
		for _, m := range b.Marks {
			seen[location{b.Page, m.Rect}] = true
		}
	}
	var batches []*reading.InkBatch
	byPage := map[int]*reading.InkBatch{}
	for i, l := range lines {
		ref := refs[i]
		pos := location{ref.Page, ref.Rect}
		if seen[pos] {
			return nil, domain.InvalidInput("选择中有已标记或重复的原句，请取消该项再试。")
		}
		seen[pos] = true
		if byPage[l.Page] == nil {
			byPage[l.Page] = &reading.InkBatch{Page: l.Page}
			batches = append(batches, byPage[l.Page])
		}
		b := byPage[l.Page]
		b.Marks = append(b.Marks, reading.InkMark{Page: l.Page, Chapter: l.Chapter, Quote: l.Text, Rect: ref.Rect, LineEnd: l.LineEnd, Kind: "circle", Color: "red"})
	}
	if err := doc.SaveInk(ctx, batches...); err != nil {
		return nil, err
	}
	return batches, nil
}
