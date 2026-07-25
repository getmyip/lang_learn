package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

type Article struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	SourceURL string `json:"source_url"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	TermCount int    `json:"term_count,omitempty"`
}

type LexemeDetail struct {
	ID         int64    `json:"id"`
	Word       string   `json:"word"`
	Translation string  `json:"translation"`
	Mastered   bool     `json:"mastered"`
	Phonetic   string   `json:"phonetic"`
	POS        string   `json:"pos"`
	Definition string   `json:"definition"`
	Examples   []string `json:"examples"`
	Antonyms  []string `json:"antonyms"`
	Synonyms   []string `json:"synonyms"`
	Root       string   `json:"root"`
	Enriched   bool     `json:"enriched"`
	EnrichedAt *string  `json:"enriched_at,omitempty"`
}

type ArticleTerm struct {
	LexemeDetail
	Surface string `json:"surface"`
}

func (d *DB) ensureArticleTables() error {
	_, err := d.Exec(`
CREATE TABLE IF NOT EXISTS articles (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	title TEXT NOT NULL,
	source_url TEXT NOT NULL DEFAULT '',
	content TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS article_lexemes (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	article_id INTEGER NOT NULL REFERENCES articles(id) ON DELETE CASCADE,
	lexeme_id INTEGER NOT NULL REFERENCES lexemes(id) ON DELETE CASCADE,
	surface TEXT NOT NULL DEFAULT '',
	UNIQUE(article_id, lexeme_id)
);
CREATE INDEX IF NOT EXISTS idx_article_lexemes_article ON article_lexemes(article_id);
CREATE INDEX IF NOT EXISTS idx_article_lexemes_lexeme ON article_lexemes(lexeme_id);
`)
	return err
}

func (d *DB) ListArticles() ([]Article, error) {
	rows, err := d.Query(`
SELECT a.id, a.title, a.source_url, a.content, a.created_at, a.updated_at,
	(SELECT COUNT(*) FROM article_lexemes al WHERE al.article_id = a.id)
FROM articles a
ORDER BY a.updated_at DESC, a.id DESC
`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Article
	for rows.Next() {
		var a Article
		if err := rows.Scan(&a.ID, &a.Title, &a.SourceURL, &a.Content, &a.CreatedAt, &a.UpdatedAt, &a.TermCount); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if out == nil {
		out = []Article{}
	}
	return out, rows.Err()
}

func (d *DB) GetArticle(id int64) (*Article, error) {
	var a Article
	err := d.QueryRow(`
SELECT a.id, a.title, a.source_url, a.content, a.created_at, a.updated_at,
	(SELECT COUNT(*) FROM article_lexemes al WHERE al.article_id = a.id)
FROM articles a WHERE a.id = ?
`, id).Scan(&a.ID, &a.Title, &a.SourceURL, &a.Content, &a.CreatedAt, &a.UpdatedAt, &a.TermCount)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (d *DB) CreateArticle(title, sourceURL, content string) (*Article, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("title is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := d.Exec(`
INSERT INTO articles(title, source_url, content, created_at, updated_at)
VALUES(?,?,?,?,?)`, title, strings.TrimSpace(sourceURL), content, now, now)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	if _, err := d.AutoLinkArticle(id); err != nil {
		return nil, err
	}
	return d.GetArticle(id)
}

func (d *DB) UpdateArticle(id int64, title, sourceURL, content string) (*Article, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("title is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := d.Exec(`
UPDATE articles SET title=?, source_url=?, content=?, updated_at=? WHERE id=?
`, title, strings.TrimSpace(sourceURL), content, now, id)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, sql.ErrNoRows
	}
	if _, err := d.AutoLinkArticle(id); err != nil {
		return nil, err
	}
	return d.GetArticle(id)
}

func (d *DB) DeleteArticle(id int64) error {
	res, err := d.Exec(`DELETE FROM articles WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (d *DB) EnsureLexeme(word string) (int64, string, error) {
	raw := collapseSpaces(word)
	key := normalizeKey(raw)
	if key == "" {
		return 0, "", fmt.Errorf("empty word")
	}
	var id int64
	var stored string
	err := d.QueryRow(`SELECT id, word FROM lexemes WHERE word_key = ?`, key).Scan(&id, &stored)
	if err == nil {
		return id, stored, nil
	}
	if err != sql.ErrNoRows {
		return 0, "", err
	}
	res, err := d.Exec(`INSERT INTO lexemes(word_key, word) VALUES(?,?)`, key, raw)
	if err != nil {
		return 0, "", err
	}
	id, err = res.LastInsertId()
	return id, raw, err
}

func (d *DB) GetLexeme(id int64) (*LexemeDetail, error) {
	row := d.QueryRow(`
SELECT id, word, translation, mastered, phonetic, pos, definition,
	examples, antonyms, synonyms, root, enriched, enriched_at
FROM lexemes WHERE id = ?`, id)
	return scanLexeme(row)
}

func (d *DB) LinkArticleLexeme(articleID, lexemeID int64, surface string) error {
	surface = collapseSpaces(surface)
	_, err := d.Exec(`
INSERT INTO article_lexemes(article_id, lexeme_id, surface) VALUES(?,?,?)
ON CONFLICT(article_id, lexeme_id) DO UPDATE SET
	surface = CASE WHEN excluded.surface != '' THEN excluded.surface ELSE article_lexemes.surface END
`, articleID, lexemeID, surface)
	return err
}

func (d *DB) ListArticleTerms(articleID int64) ([]ArticleTerm, error) {
	rows, err := d.Query(`
SELECT l.id, l.word, l.translation, l.mastered, l.phonetic, l.pos, l.definition,
	l.examples, l.antonyms, l.synonyms, l.root, l.enriched, l.enriched_at,
	al.surface
FROM article_lexemes al
JOIN lexemes l ON l.id = al.lexeme_id
WHERE al.article_id = ?
ORDER BY LENGTH(l.word) DESC, l.word COLLATE NOCASE ASC
`, articleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ArticleTerm
	for rows.Next() {
		var t ArticleTerm
		var mastered, enriched int
		var examples, antonyms, synonyms string
		var enrichedAt sql.NullString
		if err := rows.Scan(
			&t.ID, &t.Word, &t.Translation, &mastered, &t.Phonetic, &t.POS, &t.Definition,
			&examples, &antonyms, &synonyms, &t.Root, &enriched, &enrichedAt, &t.Surface,
		); err != nil {
			return nil, err
		}
		t.Mastered = mastered == 1
		t.Enriched = enriched == 1
		t.Examples = decodeList(examples)
		t.Antonyms = decodeList(antonyms)
		t.Synonyms = decodeList(synonyms)
		if enrichedAt.Valid {
			t.EnrichedAt = &enrichedAt.String
		}
		if t.Surface == "" {
			t.Surface = t.Word
		}
		out = append(out, t)
	}
	if out == nil {
		out = []ArticleTerm{}
	}
	return out, rows.Err()
}

func (d *DB) SaveEnrichmentByLexemeID(lexemeID int64, phonetic, pos, definition, root string, examples, antonyms, synonyms []string) error {
	ex, _ := json.Marshal(examples)
	an, _ := json.Marshal(antonyms)
	sy, _ := json.Marshal(synonyms)
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := d.Exec(`
UPDATE lexemes SET phonetic=?, pos=?, definition=?, root=?, examples=?, antonyms=?, synonyms=?,
	enriched=1, enriched_at=?
WHERE id=?`, phonetic, pos, definition, root, string(ex), string(an), string(sy), now, lexemeID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// AutoLinkArticle links existing lexemes (words/phrases) found in the article content.
func (d *DB) AutoLinkArticle(articleID int64) (int, error) {
	art, err := d.GetArticle(articleID)
	if err != nil {
		return 0, err
	}
	contentLower := strings.ToLower(art.Content)
	if strings.TrimSpace(contentLower) == "" {
		return 0, nil
	}

	rows, err := d.Query(`SELECT id, word, word_key FROM lexemes`)
	if err != nil {
		return 0, err
	}
	type cand struct {
		id      int64
		word    string
		key     string
		keyLen  int
	}
	var cands []cand
	for rows.Next() {
		var c cand
		if err := rows.Scan(&c.id, &c.word, &c.key); err != nil {
			rows.Close()
			return 0, err
		}
		c.key = strings.TrimSpace(c.key)
		if c.key == "" {
			continue
		}
		c.keyLen = len([]rune(c.key))
		cands = append(cands, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	sort.Slice(cands, func(i, j int) bool {
		if cands[i].keyLen != cands[j].keyLen {
			return cands[i].keyLen > cands[j].keyLen
		}
		return cands[i].key < cands[j].key
	})

	// Drop stale / stopword links that should no longer be associated.
	existing, err := d.ListArticleTerms(articleID)
	if err != nil {
		return 0, err
	}
	for _, t := range existing {
		key := normalizeKey(t.Word)
		if shouldSkipAutoLink(key) || !contentContainsTerm(contentLower, key) {
			if _, err := d.Exec(`DELETE FROM article_lexemes WHERE article_id = ? AND lexeme_id = ?`, articleID, t.ID); err != nil {
				return 0, err
			}
		}
	}

	linked := 0
	for _, c := range cands {
		if shouldSkipAutoLink(c.key) {
			continue
		}
		if !contentContainsTerm(contentLower, c.key) {
			continue
		}
		if err := d.LinkArticleLexeme(articleID, c.id, c.word); err != nil {
			return linked, err
		}
		linked++
	}
	return linked, nil
}

var autoLinkStopwords = map[string]struct{}{
	"a": {}, "an": {}, "the": {}, "and": {}, "or": {}, "but": {}, "if": {}, "then": {},
	"to": {}, "of": {}, "in": {}, "on": {}, "at": {}, "by": {}, "for": {}, "from": {},
	"with": {}, "as": {}, "is": {}, "are": {}, "was": {}, "were": {}, "be": {}, "been": {},
	"being": {}, "it": {}, "its": {}, "this": {}, "that": {}, "these": {}, "those": {},
	"i": {}, "you": {}, "he": {}, "she": {}, "we": {}, "they": {}, "me": {}, "him": {},
	"her": {}, "us": {}, "them": {}, "my": {}, "your": {}, "his": {}, "our": {}, "their": {},
	"not": {}, "no": {}, "so": {}, "do": {}, "does": {}, "did": {}, "done": {}, "have": {},
	"has": {}, "had": {}, "will": {}, "would": {}, "can": {}, "could": {}, "should": {},
	"may": {}, "might": {}, "must": {}, "than": {}, "too": {}, "very": {}, "just": {},
	"about": {}, "into": {}, "over": {}, "after": {}, "before": {}, "up": {}, "down": {},
	"out": {}, "off": {}, "again": {}, "further": {}, "once": {}, "here": {}, "there": {},
	"when": {}, "where": {}, "why": {}, "how": {}, "all": {}, "any": {}, "both": {},
	"each": {}, "few": {}, "more": {}, "most": {}, "other": {}, "some": {}, "such": {},
	"only": {}, "own": {}, "same": {}, "s": {}, "t": {},
	"don": {}, "now": {}, "also": {},
}

func shouldSkipAutoLink(key string) bool {
	key = strings.TrimSpace(strings.ToLower(key))
	if key == "" {
		return true
	}
	if strings.Contains(key, " ") || strings.Contains(key, "-") {
		return false // keep phrases / hyphen compounds
	}
	if _, stop := autoLinkStopwords[key]; stop {
		return true
	}
	runes := []rune(key)
	return len(runes) < 3
}

func contentContainsTerm(contentLower, termLower string) bool {
	termLower = strings.TrimSpace(termLower)
	if termLower == "" {
		return false
	}
	// Treat hyphen as part of token so "easy" won't match inside "easy-going".
	escaped := regexp.QuoteMeta(termLower)
	escaped = strings.ReplaceAll(escaped, `\ `, `[[:space:]]+`)
	re, err := regexp.Compile(`(?i)(?:^|[^a-zA-Z0-9_'’-])` + escaped + `(?:$|[^a-zA-Z0-9_'’-])`)
	if err != nil {
		return strings.Contains(contentLower, termLower)
	}
	return re.MatchString(contentLower)
}

func collapseSpaces(s string) string {
	fields := strings.FieldsFunc(strings.TrimSpace(s), func(r rune) bool {
		return unicode.IsSpace(r)
	})
	return strings.Join(fields, " ")
}

func scanLexeme(row scannable) (*LexemeDetail, error) {
	var l LexemeDetail
	var mastered, enriched int
	var examples, antonyms, synonyms string
	var enrichedAt sql.NullString
	err := row.Scan(
		&l.ID, &l.Word, &l.Translation, &mastered, &l.Phonetic, &l.POS, &l.Definition,
		&examples, &antonyms, &synonyms, &l.Root, &enriched, &enrichedAt,
	)
	if err != nil {
		return nil, err
	}
	l.Mastered = mastered == 1
	l.Enriched = enriched == 1
	l.Examples = decodeList(examples)
	l.Antonyms = decodeList(antonyms)
	l.Synonyms = decodeList(synonyms)
	if enrichedAt.Valid {
		l.EnrichedAt = &enrichedAt.String
	}
	return &l, nil
}
