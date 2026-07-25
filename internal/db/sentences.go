package db

import (
	"database/sql"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type GrammarPoint struct {
	Point   string   `json:"point"`
	Explain string   `json:"explain"`
	Analogy []string `json:"analogy"`
}

type KeyWordPoint struct {
	Term    string   `json:"term"`
	Explain string   `json:"explain"`
	Analogy []string `json:"analogy"`
}

type ArticleSentence struct {
	ID          int64          `json:"id"`
	ArticleID   int64          `json:"article_id"`
	Seq         int            `json:"seq"`
	Kind        string         `json:"kind"` // title | body
	Text        string         `json:"text"`
	Translation string         `json:"translation"`
	Summary     string         `json:"summary"`
	Grammar     []GrammarPoint `json:"grammar"`
	Words       []KeyWordPoint `json:"words"`
	Notes       string         `json:"notes"`
	Status      string         `json:"status"` // pending | done | failed
	Error       string         `json:"error,omitempty"`
	UpdatedAt   string         `json:"updated_at,omitempty"`
}

func (d *DB) ensureSentenceTables() error {
	_, err := d.Exec(`
CREATE TABLE IF NOT EXISTS article_sentences (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	article_id INTEGER NOT NULL REFERENCES articles(id) ON DELETE CASCADE,
	seq INTEGER NOT NULL,
	kind TEXT NOT NULL DEFAULT 'body',
	text TEXT NOT NULL,
	translation TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	grammar TEXT NOT NULL DEFAULT '[]',
	words TEXT NOT NULL DEFAULT '[]',
	notes TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	error TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT '',
	UNIQUE(article_id, seq)
);
CREATE INDEX IF NOT EXISTS idx_article_sentences_article ON article_sentences(article_id);
`)
	return err
}

func (d *DB) ReplaceArticleSentences(articleID int64, items []ArticleSentence) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM article_sentences WHERE article_id = ?`, articleID); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`
INSERT INTO article_sentences(article_id, seq, kind, text, status, updated_at)
VALUES(?,?,?,?, 'pending', ?)
`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	for _, it := range items {
		if strings.TrimSpace(it.Text) == "" {
			continue
		}
		if _, err := stmt.Exec(articleID, it.Seq, it.Kind, strings.TrimSpace(it.Text), now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (d *DB) ListArticleSentences(articleID int64) ([]ArticleSentence, error) {
	rows, err := d.Query(`
SELECT id, article_id, seq, kind, text, translation, summary, grammar, words, notes, status, error, updated_at
FROM article_sentences WHERE article_id = ? ORDER BY seq ASC
`, articleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ArticleSentence
	for rows.Next() {
		s, err := scanSentence(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if out == nil {
		out = []ArticleSentence{}
	}
	return out, rows.Err()
}

func (d *DB) GetArticleSentence(id int64) (*ArticleSentence, error) {
	row := d.QueryRow(`
SELECT id, article_id, seq, kind, text, translation, summary, grammar, words, notes, status, error, updated_at
FROM article_sentences WHERE id = ?`, id)
	s, err := scanSentence(row)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (d *DB) NextPendingSentence(articleID int64, afterSeq int) (*ArticleSentence, error) {
	row := d.QueryRow(`
SELECT id, article_id, seq, kind, text, translation, summary, grammar, words, notes, status, error, updated_at
FROM article_sentences
WHERE article_id = ? AND status != 'done' AND seq > ?
ORDER BY seq ASC LIMIT 1`, articleID, afterSeq)
	s, err := scanSentence(row)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (d *DB) CountSentences(articleID int64) (total, done, failed int, err error) {
	err = d.QueryRow(`
SELECT COUNT(*),
	COALESCE(SUM(CASE WHEN status='done' THEN 1 ELSE 0 END),0),
	COALESCE(SUM(CASE WHEN status='failed' THEN 1 ELSE 0 END),0)
FROM article_sentences WHERE article_id = ?
`, articleID).Scan(&total, &done, &failed)
	return
}

func (d *DB) SaveSentenceAnalysis(id int64, translation, summary, notes string, grammar []GrammarPoint, words []KeyWordPoint) error {
	if grammar == nil {
		grammar = []GrammarPoint{}
	}
	if words == nil {
		words = []KeyWordPoint{}
	}
	g, _ := json.Marshal(grammar)
	w, _ := json.Marshal(words)
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := d.Exec(`
UPDATE article_sentences SET translation=?, summary=?, notes=?, grammar=?, words=?,
	status='done', error='', updated_at=?
WHERE id=?`, translation, summary, notes, string(g), string(w), now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (d *DB) MarkSentenceFailed(id int64, msg string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.Exec(`
UPDATE article_sentences SET status='failed', error=?, updated_at=? WHERE id=?
`, truncateErr(msg, 500), now, id)
	return err
}

func (d *DB) ResetSentencePending(id int64) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.Exec(`
UPDATE article_sentences SET status='pending', error='', updated_at=? WHERE id=?
`, now, id)
	return err
}

// BuildSentencesFromArticle splits title + body into ordered sentence rows.
func BuildSentencesFromArticle(title, content string) []ArticleSentence {
	var out []ArticleSentence
	seq := 0
	if t := strings.TrimSpace(title); t != "" {
		out = append(out, ArticleSentence{Seq: seq, Kind: "title", Text: t})
		seq++
	}
	for _, s := range splitEnglishSentences(content) {
		out = append(out, ArticleSentence{Seq: seq, Kind: "body", Text: s})
		seq++
	}
	return out
}

func splitEnglishSentences(content string) []string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.TrimSpace(content)
	if content == "" {
		return nil
	}
	// Split on sentence end punctuation, keep abbreviation-ish tokens attached when possible.
	re := regexp.MustCompile(`(?s).+?(?:[.!?]+["']?|\n{2,}|$)`)
	parts := re.FindAllString(content, -1)
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		p = strings.Trim(p, "\n\t ")
		if p == "" {
			continue
		}
		// Further split long paragraphs that only used newlines.
		for _, line := range splitByNewlineSentences(p) {
			line = collapseSpaces(line)
			if line == "" || utf8.RuneCountInString(line) < 2 {
				continue
			}
			out = append(out, line)
		}
	}
	return out
}

func splitByNewlineSentences(s string) []string {
	if !strings.Contains(s, "\n") {
		return []string{s}
	}
	var out []string
	var buf []string
	flush := func() {
		if len(buf) == 0 {
			return
		}
		joined := strings.TrimSpace(strings.Join(buf, " "))
		if joined != "" {
			out = append(out, joined)
		}
		buf = nil
	}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			flush()
			continue
		}
		buf = append(buf, line)
		r, _ := utf8.DecodeLastRuneInString(line)
		if r == '.' || r == '!' || r == '?' || r == '"' || r == '\'' {
			flush()
		}
	}
	flush()
	if len(out) == 0 {
		return []string{s}
	}
	return out
}

func scanSentence(row scannable) (ArticleSentence, error) {
	var s ArticleSentence
	var grammar, words string
	err := row.Scan(
		&s.ID, &s.ArticleID, &s.Seq, &s.Kind, &s.Text, &s.Translation, &s.Summary,
		&grammar, &words, &s.Notes, &s.Status, &s.Error, &s.UpdatedAt,
	)
	if err != nil {
		return s, err
	}
	s.Grammar = decodeGrammar(grammar)
	s.Words = decodeKeyWords(words)
	return s, nil
}

func decodeGrammar(raw string) []GrammarPoint {
	var out []GrammarPoint
	if strings.TrimSpace(raw) == "" {
		return []GrammarPoint{}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []GrammarPoint{}
	}
	return out
}

func decodeKeyWords(raw string) []KeyWordPoint {
	var out []KeyWordPoint
	if strings.TrimSpace(raw) == "" {
		return []KeyWordPoint{}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []KeyWordPoint{}
	}
	return out
}

func truncateErr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
