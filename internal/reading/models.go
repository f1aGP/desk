// Package reading manages the course catalog, reading progress and textbooks.
package reading

type Subject struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type ChapterContext struct {
	SubjectID    string `json:"subject_id"`
	SubjectTitle string `json:"subject_title"`
	ChapterID    int64  `json:"chapter_id"`
	Chapter      int    `json:"chapter"`
	ChapterTitle string `json:"chapter_title"`
}

// ReadingProgress records a chapter, not a physical PDF page.
type ReadingProgress struct {
	SubjectID     string `json:"subject_id"`
	ChapterID     int64  `json:"chapter_id"`
	ChapterNumber int    `json:"chapter_number"`
	LastOpenedAt  string `json:"last_opened_at"`
}

type Material struct {
	ID        int64  `json:"id"`
	SubjectID string `json:"subject_id"`
	Filename  string `json:"filename"`
	MediaType string `json:"media_type"`
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt string `json:"created_at"`

	storageKey string
}

type ImportResult struct {
	Material
	ParseStatus string `json:"parse_status"`
}

type Passage struct {
	MaterialID int64      `json:"material_id"`
	Page       int        `json:"page"`
	AnchorID   int        `json:"anchor_id"`
	Blocks     []PDFBlock `json:"blocks"`
}

type PDFAnchor struct {
	ID   int        `json:"id"`
	Rect [4]float64 `json:"rect"`
}

type PDFBlock struct {
	PDFAnchor
	Text        string      `json:"text"`
	ReadingRect *[4]float64 `json:"reading_rect,omitempty"`
}

type ReadingPosition struct {
	MaterialID   int64  `json:"material_id"`
	Locator      int    `json:"locator"`
	SourceAnchor string `json:"source_anchor"`
	UpdatedAt    string `json:"updated_at"`
}
