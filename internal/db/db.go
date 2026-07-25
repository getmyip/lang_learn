package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type DB struct {
	*sql.DB
}

type Book struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Source     string    `json:"source"`
	WordCount  int       `json:"word_count"`
	ImportedAt time.Time `json:"imported_at"`
}

// Word is a book membership view over a shared lexeme.
// ID is the book_entries id (stable within a book list);
// LexemeID is the globally shared word identity.
type Word struct {
	ID          int64    `json:"id"`
	LexemeID    int64    `json:"lexeme_id"`
	BookID      int64    `json:"book_id"`
	Word        string   `json:"word"`
	Translation string   `json:"translation"`
	Mastered    bool     `json:"mastered"`
	Phonetic    string   `json:"phonetic"`
	POS         string   `json:"pos"`
	Definition  string   `json:"definition"`
	Examples    []string `json:"examples"`
	Antonyms   []string `json:"antonyms"`
	Synonyms    []string `json:"synonyms"`
	Root        string   `json:"root"`
	Enriched    bool     `json:"enriched"`
	EnrichedAt  *string  `json:"enriched_at,omitempty"`
}

type WordFilter struct {
	BookID int64
	Filter string // all | mastered | unmastered
	Query  string
	Offset int
	Limit  int
}

type WordStats struct {
	Total      int `json:"total"`
	Mastered   int `json:"mastered"`
	Unmastered int `json:"unmastered"`
	Enriched   int `json:"enriched"`
}

const wordSelect = `
SELECT be.id, l.id, be.book_id, l.word,
	CASE WHEN be.translation != '' THEN be.translation ELSE l.translation END,
	l.mastered, l.phonetic, l.pos, l.definition,
	l.examples, l.antonyms, l.synonyms, l.root, l.enriched, l.enriched_at
FROM book_entries be
JOIN lexemes l ON l.id = be.lexeme_id
`

func Open(path string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	d := &DB{sqlDB}
	if err := d.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return d, nil
}

func (d *DB) migrate() error {
	if _, err := d.Exec(`
CREATE TABLE IF NOT EXISTS books (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE,
	source TEXT NOT NULL DEFAULT '',
	word_count INTEGER NOT NULL DEFAULT 0,
	imported_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS schema_meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS preferences (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	book_id INTEGER NOT NULL DEFAULT 0,
	word_id INTEGER NOT NULL DEFAULT 0,
	filter TEXT NOT NULL DEFAULT 'all',
	updated_at TEXT NOT NULL DEFAULT ''
);
INSERT OR IGNORE INTO preferences(id, book_id, word_id, filter, updated_at)
VALUES(1, 0, 0, 'all', '');
`); err != nil {
		return err
	}

	ver, err := d.schemaVersion()
	if err != nil {
		return err
	}
	if ver < 2 {
		if err := d.migrateToV2(); err != nil {
			return err
		}
	}
	if err := d.ensureArticleTables(); err != nil {
		return err
	}
	return d.ensureSentenceTables()
}

func (d *DB) schemaVersion() (int, error) {
	var v string
	err := d.QueryRow(`SELECT value FROM schema_meta WHERE key = 'version'`).Scan(&v)
	if err == sql.ErrNoRows {
		// Legacy DB has words table without lexemes.
		var n int
		_ = d.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='words'`).Scan(&n)
		if n > 0 {
			return 1, nil
		}
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var ver int
	_, _ = fmt.Sscanf(v, "%d", &ver)
	return ver, nil
}

func (d *DB) setSchemaVersion(v int) error {
	_, err := d.Exec(`
INSERT INTO schema_meta(key, value) VALUES('version', ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value
`, fmt.Sprintf("%d", v))
	return err
}

func (d *DB) migrateToV2() error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`
CREATE TABLE IF NOT EXISTS lexemes (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	word_key TEXT NOT NULL UNIQUE,
	word TEXT NOT NULL,
	translation TEXT NOT NULL DEFAULT '',
	mastered INTEGER NOT NULL DEFAULT 0,
	phonetic TEXT NOT NULL DEFAULT '',
	pos TEXT NOT NULL DEFAULT '',
	definition TEXT NOT NULL DEFAULT '',
	examples TEXT NOT NULL DEFAULT '[]',
	antonyms TEXT NOT NULL DEFAULT '[]',
	synonyms TEXT NOT NULL DEFAULT '[]',
	root TEXT NOT NULL DEFAULT '',
	enriched INTEGER NOT NULL DEFAULT 0,
	enriched_at TEXT
);
CREATE TABLE IF NOT EXISTS book_entries (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	book_id INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
	lexeme_id INTEGER NOT NULL REFERENCES lexemes(id) ON DELETE CASCADE,
	translation TEXT NOT NULL DEFAULT '',
	UNIQUE(book_id, lexeme_id)
);
CREATE INDEX IF NOT EXISTS idx_book_entries_book ON book_entries(book_id);
CREATE INDEX IF NOT EXISTS idx_lexemes_mastered ON lexemes(mastered);
CREATE INDEX IF NOT EXISTS idx_lexemes_enriched ON lexemes(enriched);
`); err != nil {
		return err
	}

	var hasOld int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='words'`).Scan(&hasOld); err != nil {
		return err
	}
	if hasOld > 0 {
		rows, err := tx.Query(`
SELECT id, book_id, word, translation, mastered, phonetic, pos, definition,
	examples, antonyms, synonyms, root, enriched, enriched_at
FROM words ORDER BY id ASC`)
		if err != nil {
			return err
		}

		type oldWord struct {
			id, bookID                      int64
			word                            string
			migratableWord
		}
		var olds []oldWord
		for rows.Next() {
			var o oldWord
			if err := rows.Scan(
				&o.id, &o.bookID, &o.word, &o.translation, &o.mastered,
				&o.phonetic, &o.pos, &o.definition, &o.examples, &o.antonyms, &o.synonyms,
				&o.root, &o.enriched, &o.enrichedAt,
			); err != nil {
				rows.Close()
				return err
			}
			olds = append(olds, o)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		for _, o := range olds {
			key := normalizeKey(o.word)
			if key == "" {
				continue
			}
			var lexemeID int64
			err := tx.QueryRow(`SELECT id FROM lexemes WHERE word_key = ?`, key).Scan(&lexemeID)
			if err == sql.ErrNoRows {
				res, err := tx.Exec(`
INSERT INTO lexemes(word_key, word, translation, mastered, phonetic, pos, definition,
	examples, antonyms, synonyms, root, enriched, enriched_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
					key, strings.TrimSpace(o.word), o.translation, o.mastered,
					o.phonetic, o.pos, o.definition, o.examples, o.antonyms, o.synonyms,
					o.root, o.enriched, nullStr(o.enrichedAt),
				)
				if err != nil {
					return err
				}
				lexemeID, err = res.LastInsertId()
				if err != nil {
					return err
				}
			} else if err != nil {
				return err
			} else if err := mergeLexeme(tx, lexemeID, o.migratableWord); err != nil {
				return err
			}

			if _, err := tx.Exec(`
INSERT INTO book_entries(book_id, lexeme_id, translation) VALUES(?,?,?)
ON CONFLICT(book_id, lexeme_id) DO UPDATE SET
	translation = CASE WHEN excluded.translation!='' THEN excluded.translation ELSE book_entries.translation END
`, o.bookID, lexemeID, o.translation); err != nil {
				return err
			}
		}

		if _, err := tx.Exec(`DROP TABLE words`); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(`
INSERT INTO schema_meta(key, value) VALUES('version', '2')
ON CONFLICT(key) DO UPDATE SET value = '2'
`); err != nil {
		return err
	}
	return tx.Commit()
}

func nullStr(ns sql.NullString) any {
	if ns.Valid {
		return ns.String
	}
	return nil
}

type migratableWord struct {
	mastered, enriched              int
	translation                     string
	phonetic, pos, definition, root string
	examples, antonyms, synonyms    string
	enrichedAt                      sql.NullString
}

func mergeLexeme(tx *sql.Tx, lexemeID int64, o migratableWord) error {
	var curMastered, curEnriched int
	var curTrans, curPhonetic, curPOS, curDef, curEx, curAn, curSy, curRoot string
	var curAt sql.NullString
	if err := tx.QueryRow(`
SELECT mastered, enriched, translation, phonetic, pos, definition, examples, antonyms, synonyms, root, enriched_at
FROM lexemes WHERE id = ?`, lexemeID).Scan(
		&curMastered, &curEnriched, &curTrans, &curPhonetic, &curPOS, &curDef, &curEx, &curAn, &curSy, &curRoot, &curAt,
	); err != nil {
		return err
	}

	mastered := curMastered
	if o.mastered == 1 {
		mastered = 1
	}
	trans := curTrans
	if trans == "" {
		trans = o.translation
	}

	phonetic, pos, definition, examples, antonyms, synonyms, root := curPhonetic, curPOS, curDef, curEx, curAn, curSy, curRoot
	enrichedAt := nullStr(curAt)
	enriched := curEnriched
	if o.enriched == 1 && curEnriched == 0 {
		phonetic, pos, definition = o.phonetic, o.pos, o.definition
		examples, antonyms, synonyms, root = o.examples, o.antonyms, o.synonyms, o.root
		enrichedAt = nullStr(o.enrichedAt)
		enriched = 1
	} else if o.enriched == 1 {
		enriched = 1
	}

	_, err := tx.Exec(`
UPDATE lexemes SET mastered=?, translation=?, phonetic=?, pos=?, definition=?,
	examples=?, antonyms=?, synonyms=?, root=?, enriched=?, enriched_at=?
WHERE id=?`,
		mastered, trans, phonetic, pos, definition, examples, antonyms, synonyms, root, enriched, enrichedAt, lexemeID,
	)
	return err
}

func normalizeKey(word string) string {
	return strings.ToLower(strings.TrimSpace(word))
}

func (d *DB) ListBooks() ([]Book, error) {
	rows, err := d.Query(`SELECT id, name, source, word_count, imported_at FROM books ORDER BY imported_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var books []Book
	for rows.Next() {
		var b Book
		var imported string
		if err := rows.Scan(&b.ID, &b.Name, &b.Source, &b.WordCount, &imported); err != nil {
			return nil, err
		}
		b.ImportedAt, _ = time.Parse(time.RFC3339, imported)
		books = append(books, b)
	}
	if books == nil {
		books = []Book{}
	}
	return books, rows.Err()
}

func (d *DB) GetBook(id int64) (*Book, error) {
	var b Book
	var imported string
	err := d.QueryRow(`SELECT id, name, source, word_count, imported_at FROM books WHERE id = ?`, id).
		Scan(&b.ID, &b.Name, &b.Source, &b.WordCount, &imported)
	if err != nil {
		return nil, err
	}
	b.ImportedAt, _ = time.Parse(time.RFC3339, imported)
	return &b, nil
}

func (d *DB) UpsertBook(name, source string) (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := d.Exec(`
INSERT INTO books(name, source, word_count, imported_at) VALUES(?,?,0,?)
ON CONFLICT(name) DO UPDATE SET source=excluded.source, imported_at=excluded.imported_at
`, name, source, now)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil || id == 0 {
		err = d.QueryRow(`SELECT id FROM books WHERE name = ?`, name).Scan(&id)
	}
	return id, err
}

func (d *DB) DeleteBookWords(bookID int64) error {
	_, err := d.Exec(`DELETE FROM book_entries WHERE book_id = ?`, bookID)
	return err
}

func (d *DB) InsertWords(bookID int64, items []Word) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	findLexeme, err := tx.Prepare(`SELECT id FROM lexemes WHERE word_key = ?`)
	if err != nil {
		return err
	}
	defer findLexeme.Close()

	insertLexeme, err := tx.Prepare(`
INSERT INTO lexemes(word_key, word, translation) VALUES(?,?,?)
`)
	if err != nil {
		return err
	}
	defer insertLexeme.Close()

	link, err := tx.Prepare(`
INSERT INTO book_entries(book_id, lexeme_id, translation) VALUES(?,?,?)
ON CONFLICT(book_id, lexeme_id) DO UPDATE SET
	translation = CASE WHEN excluded.translation!='' THEN excluded.translation ELSE book_entries.translation END
`)
	if err != nil {
		return err
	}
	defer link.Close()

	updateEmptyTrans, err := tx.Prepare(`
UPDATE lexemes SET translation = ?
WHERE id = ? AND translation = '' AND ? != ''
`)
	if err != nil {
		return err
	}
	defer updateEmptyTrans.Close()

	for _, w := range items {
		raw := strings.TrimSpace(w.Word)
		key := normalizeKey(raw)
		if key == "" {
			continue
		}
		var lexemeID int64
		err := findLexeme.QueryRow(key).Scan(&lexemeID)
		if err == sql.ErrNoRows {
			res, err := insertLexeme.Exec(key, raw, w.Translation)
			if err != nil {
				return err
			}
			lexemeID, err = res.LastInsertId()
			if err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else if w.Translation != "" {
			if _, err := updateEmptyTrans.Exec(w.Translation, lexemeID, w.Translation); err != nil {
				return err
			}
		}
		if _, err := link.Exec(bookID, lexemeID, w.Translation); err != nil {
			return err
		}
	}

	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM book_entries WHERE book_id = ?`, bookID).Scan(&count); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE books SET word_count = ? WHERE id = ?`, count, bookID); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) Stats(bookID int64) (*WordStats, error) {
	var s WordStats
	err := d.QueryRow(`
SELECT
	COUNT(*),
	COALESCE(SUM(CASE WHEN l.mastered=1 THEN 1 ELSE 0 END),0),
	COALESCE(SUM(CASE WHEN l.mastered=0 THEN 1 ELSE 0 END),0),
	COALESCE(SUM(CASE WHEN l.enriched=1 THEN 1 ELSE 0 END),0)
FROM book_entries be
JOIN lexemes l ON l.id = be.lexeme_id
WHERE be.book_id = ?
`, bookID).Scan(&s.Total, &s.Mastered, &s.Unmastered, &s.Enriched)
	return &s, err
}

func (d *DB) ListWords(f WordFilter) ([]Word, int, error) {
	where, args := buildWhere(f)
	var total int
	if err := d.QueryRow(`SELECT COUNT(*) FROM book_entries be JOIN lexemes l ON l.id = be.lexeme_id `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	args = append(args, limit, f.Offset)
	rows, err := d.Query(wordSelect+where+` ORDER BY be.id ASC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	words, err := scanWords(rows)
	return words, total, err
}

func (d *DB) GetWord(id int64) (*Word, error) {
	row := d.QueryRow(wordSelect+` WHERE be.id = ?`, id)
	w, err := scanWord(row)
	if err != nil {
		return nil, err
	}
	return &w, nil
}

func (d *DB) SetMastered(id int64, mastered bool) error {
	v := 0
	if mastered {
		v = 1
	}
	res, err := d.Exec(`
UPDATE lexemes SET mastered = ?
WHERE id = (SELECT lexeme_id FROM book_entries WHERE id = ?)
`, v, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (d *DB) NextUnenriched(bookID int64, afterID int64) (*Word, error) {
	row := d.QueryRow(wordSelect+`
WHERE be.book_id = ? AND l.enriched = 0 AND be.id > ?
ORDER BY be.id ASC LIMIT 1`, bookID, afterID)
	w, err := scanWord(row)
	if err != nil {
		return nil, err
	}
	return &w, nil
}

func (d *DB) SaveEnrichment(id int64, phonetic, pos, definition, root string, examples, antonyms, synonyms []string) error {
	ex, _ := json.Marshal(examples)
	an, _ := json.Marshal(antonyms)
	sy, _ := json.Marshal(synonyms)
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := d.Exec(`
UPDATE lexemes SET phonetic=?, pos=?, definition=?, root=?, examples=?, antonyms=?, synonyms=?,
	enriched=1, enriched_at=?
WHERE id = (SELECT lexeme_id FROM book_entries WHERE id = ?)
`, phonetic, pos, definition, root, string(ex), string(an), string(sy), now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func buildWhere(f WordFilter) (string, []any) {
	parts := []string{"be.book_id = ?"}
	args := []any{f.BookID}
	switch f.Filter {
	case "mastered":
		parts = append(parts, "l.mastered = 1")
	case "unmastered":
		parts = append(parts, "l.mastered = 0")
	}
	q := strings.TrimSpace(f.Query)
	if q != "" {
		parts = append(parts, "(l.word LIKE ? OR be.translation LIKE ? OR l.translation LIKE ? OR l.definition LIKE ?)")
		like := "%" + q + "%"
		args = append(args, like, like, like, like)
	}
	return "WHERE " + strings.Join(parts, " AND "), args
}

type scannable interface {
	Scan(dest ...any) error
}

func scanWord(row scannable) (Word, error) {
	var w Word
	var mastered, enriched int
	var examples, antonyms, synonyms string
	var enrichedAt sql.NullString
	err := row.Scan(
		&w.ID, &w.LexemeID, &w.BookID, &w.Word, &w.Translation, &mastered,
		&w.Phonetic, &w.POS, &w.Definition,
		&examples, &antonyms, &synonyms, &w.Root, &enriched, &enrichedAt,
	)
	if err != nil {
		return w, err
	}
	w.Mastered = mastered == 1
	w.Enriched = enriched == 1
	w.Examples = decodeList(examples)
	w.Antonyms = decodeList(antonyms)
	w.Synonyms = decodeList(synonyms)
	if enrichedAt.Valid {
		w.EnrichedAt = &enrichedAt.String
	}
	return w, nil
}

func scanWords(rows *sql.Rows) ([]Word, error) {
	var words []Word
	for rows.Next() {
		w, err := scanWord(rows)
		if err != nil {
			return nil, err
		}
		words = append(words, w)
	}
	if words == nil {
		words = []Word{}
	}
	return words, rows.Err()
}

func decodeList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return []string{}
	}
	if out == nil {
		return []string{}
	}
	return out
}

func (d *DB) EnsureBookExists(id int64) error {
	var n int
	err := d.QueryRow(`SELECT COUNT(*) FROM books WHERE id = ?`, id).Scan(&n)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("book not found")
	}
	return nil
}

type Preferences struct {
	BookID    int64  `json:"book_id"`
	WordID    int64  `json:"word_id"`
	Filter    string `json:"filter"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

func (d *DB) GetPreferences() (*Preferences, error) {
	var p Preferences
	err := d.QueryRow(`SELECT book_id, word_id, filter, updated_at FROM preferences WHERE id = 1`).
		Scan(&p.BookID, &p.WordID, &p.Filter, &p.UpdatedAt)
	if err == sql.ErrNoRows {
		return &Preferences{Filter: "all"}, nil
	}
	if err != nil {
		return nil, err
	}
	if p.Filter == "" {
		p.Filter = "all"
	}
	return &p, nil
}

func (d *DB) SavePreferences(p Preferences) error {
	if p.Filter == "" {
		p.Filter = "all"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.Exec(`
INSERT INTO preferences(id, book_id, word_id, filter, updated_at) VALUES(1,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
	book_id=excluded.book_id,
	word_id=excluded.word_id,
	filter=excluded.filter,
	updated_at=excluded.updated_at
`, p.BookID, p.WordID, p.Filter, now)
	return err
}
