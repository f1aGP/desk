package reading

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"desk/internal/domain"
)

// A card belongs to one PDF revision, not a subject, chat thread or page cursor.
type StudyCard struct {
	ID        int64        `json:"id"`
	Revision  int          `json:"revision"`
	Page      int          `json:"page"`
	Selection string       `json:"selection"`
	Question  string       `json:"question"`
	Resolved  bool         `json:"resolved"`
	Rect      [4]float64   `json:"rect"`
	Rects     [][4]float64 `json:"rects"`
	Stale     bool         `json:"stale,omitempty"`
	Version   string       `json:"version,omitempty"`
	Lesson    *StudyLesson `json:"lesson,omitempty"`
	Quiz      *StudyQuiz   `json:"quiz,omitempty"`
	More      []StudyQuiz  `json:"more,omitempty"` // Remaining questions after Quiz, in display order.
	Attempts  []StudyQuiz  `json:"attempts,omitempty"`
	Memory    string       `json:"memory,omitempty"` // Student-approved cue, never inferred from chat.
	Review    *Review      `json:"review,omitempty"` // Computed for display, not a grade.
}

type StudyLesson struct {
	AfterAttempts int         `json:"after_attempts"`
	Restatement   string      `json:"restatement,omitempty"`
	Text          string      `json:"text"`
	Sources       []Reference `json:"sources"`
	Keywords      []string    `json:"keywords,omitempty"`
	Related       []Reference `json:"related,omitempty"`
}

type StudyQuiz struct {
	Round      int          `json:"round,omitempty"` // Revision at generation. Legacy single questions have no round.
	Number     int          `json:"number,omitempty"`
	Question   string       `json:"question"`
	Choices    []string     `json:"choices"`
	Correct    int          `json:"correct,omitempty"` // 1-based; never sent while unanswered.
	Feedback   *StudyLesson `json:"feedback,omitempty"`
	Choice     int          `json:"choice,omitempty"` // 0 = explicitly unsure on a submitted attempt.
	Result     string       `json:"result,omitempty"`
	AnsweredAt int64        `json:"answered_at,omitempty"`
}

func (c StudyCard) PendingQuizzes() []StudyQuiz {
	if c.Quiz == nil {
		return nil
	}
	return append([]StudyQuiz{*c.Quiz}, c.More...)
}

func (c *StudyCard) SetPending(pending []StudyQuiz) {
	c.Quiz, c.More = nil, nil
	if len(pending) > 0 {
		c.Quiz, c.More = &pending[0], pending[1:]
	}
}

// Only expose the exercise, not its key, rationale or answer-bearing quotes.
func (c StudyCard) StudentView() StudyCard {
	c.Version = ""
	c.Review = c.ReviewPlan()
	if c.Quiz != nil {
		pending := c.PendingQuizzes()
		for i, q := range pending {
			pending[i] = StudyQuiz{Round: q.Round, Number: q.Number, Question: q.Question, Choices: q.Choices}
		}
		c.SetPending(pending)
	}
	return c
}

func (d *Document) studyVersion() (string, error) {
	info, err := os.Stat(d.path)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano()), nil
}

// A client can submit text, never a rectangle. Re-resolve the exact selection
// before jumping back, generating a lesson, or committing an answer.
func (d *Document) StudyAnchor(ctx context.Context, c *StudyCard) ([]InkLine, error) {
	version, err := d.studyVersion()
	if err != nil {
		return nil, err
	}
	const stale = domain.InvalidInput("教材或选段位置已变化，请重新划选原文。")
	if c.ID != 0 && c.Version != version {
		return nil, stale
	}
	rows, err := d.InkLines(ctx, c.Page)
	if err != nil {
		return nil, err
	}
	selected, err := SelectInkLines(rows, c.Selection)
	if err != nil {
		return nil, err
	}
	if c.ID != 0 && len(c.Rects) != len(selected) {
		return nil, stale
	}
	rects := make([][4]float64, len(selected))
	for i := range selected {
		rect, ok := selected[i].Locate(selected[i].Text)
		if !ok || c.ID != 0 && c.Rects[i] != rect {
			return nil, stale
		}
		rects[i] = rect
		selected[i].Page = c.Page
	}
	c.Rect, c.Rects, c.Version = rects[0], rects, version
	return selected, nil
}

func (d *Document) AddStudy(ctx context.Context, page int, selection, question string) (StudyCard, error) {
	c := StudyCard{Page: page, Selection: strings.TrimSpace(selection), Question: strings.TrimSpace(question), Revision: 1}
	if page < 1 || c.Question == "" || utf8.RuneCountInString(c.Question) > 400 {
		return c, domain.InvalidInput("请选择原文并写下 1–400 字的问题。")
	}
	rows, err := d.StudyAnchor(ctx, &c)
	if err != nil {
		return c, err
	}
	parts := make([]string, len(rows))
	for i, r := range rows {
		parts[i] = r.Text
	}
	c.Selection = strings.Join(parts, "\n")
	if utf8.RuneCountInString(c.Selection) > 600 {
		return c, domain.InvalidInput("选段原文超过 600 字，请缩短选段。")
	}
	data, err := json.Marshal(c)
	if err != nil {
		return c, err
	}
	err = d.store.db.QueryRowContext(ctx, `INSERT INTO pdf_study(material_id,data) VALUES(?,?) RETURNING id`, d.id, data).Scan(&c.ID)
	return c, err
}

func (d *Document) StudyCards(ctx context.Context) ([]StudyCard, error) {
	version, err := d.studyVersion()
	if err != nil {
		return nil, err
	}
	rows, err := d.store.db.QueryContext(ctx, `SELECT id,revision,data FROM pdf_study WHERE material_id=? ORDER BY id DESC`, d.id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []StudyCard{}
	for rows.Next() {
		var id int64
		var revision int
		var raw []byte
		if err := rows.Scan(&id, &revision, &raw); err != nil {
			return nil, err
		}
		var c StudyCard
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, err
		}
		c.ID, c.Revision = id, revision
		c.Stale = version != c.Version
		result = append(result, c.StudentView())
	}
	return result, rows.Err()
}

func (d *Document) Study(ctx context.Context, id int64) (StudyCard, error) {
	var c StudyCard
	var raw []byte
	var rev int
	err := d.store.db.QueryRowContext(ctx, `SELECT revision,data FROM pdf_study WHERE material_id=? AND id=?`, d.id, id).Scan(&rev, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return c, domain.ErrMissing
	}
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(raw, &c)
	c.ID, c.Revision = id, rev
	return c, err
}

const ErrStudyChanged = domain.InvalidInput("这条疑问已更新，请重新打开教材再试。")

// Don't hold the SQLite connection during a model request. A stale tab must
// not grade the next question or overwrite a newer answer.
func (d *Document) SaveStudy(ctx context.Context, c *StudyCard, remove bool) error {
	var res sql.Result
	var err error
	if remove {
		res, err = d.store.db.ExecContext(ctx, `DELETE FROM pdf_study WHERE material_id=? AND id=? AND revision=?`, d.id, c.ID, c.Revision)
	} else {
		data, e := json.Marshal(c)
		if e != nil {
			return e
		}
		res, err = d.store.db.ExecContext(ctx, `UPDATE pdf_study SET data=?,revision=revision+1 WHERE material_id=? AND id=? AND revision=?`, data, d.id, c.ID, c.Revision)
	}
	if err != nil {
		return err
	}
	if n, e := res.RowsAffected(); e != nil {
		return e
	} else if n != 1 {
		return ErrStudyChanged
	}
	c.Revision++
	return nil
}
