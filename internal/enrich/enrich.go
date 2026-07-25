package enrich

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"

	"lang_learn/internal/db"
	"lang_learn/internal/ollama"
)

type Status struct {
	Running     bool   `json:"running"`
	BookID      int64  `json:"book_id"`
	CurrentID   int64  `json:"current_id"`
	CurrentWord string `json:"current_word"`
	Done        int    `json:"done"`
	Failed      int    `json:"failed"`
	TotalRemain int    `json:"total_remain"`
	LastError   string `json:"last_error"`
	Message     string `json:"message"`
	StartedAt   string `json:"started_at,omitempty"`
}

type Service struct {
	DB     *db.DB
	Ollama *ollama.Client

	mu     sync.Mutex
	cancel context.CancelFunc
	status Status

	parseMu     sync.Mutex
	parseCancel context.CancelFunc
	parseStatus ParseStatus
}

func New(database *db.DB, client *ollama.Client) *Service {
	return &Service{DB: database, Ollama: client}
}

func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Service) Start(bookID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.Running {
		return errors.New("enrichment already running")
	}
	if err := s.DB.EnsureBookExists(bookID); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.status = Status{
		Running:   true,
		BookID:    bookID,
		Message:   "starting",
		StartedAt: time.Now().UTC().Format(time.RFC3339),
	}
	go s.loop(ctx, bookID)
	return nil
}

func (s *Service) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// EnrichOne fetches Ollama details for one book entry and overwrites shared lexeme data,
// whether or not it was already enriched.
func (s *Service) EnrichOne(ctx context.Context, entryID int64) (*db.Word, error) {
	word, err := s.DB.GetWord(entryID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("word not found")
		}
		return nil, err
	}
	if _, err := s.EnrichLexeme(ctx, word.LexemeID, word.Word); err != nil {
		return nil, err
	}
	return s.DB.GetWord(entryID)
}

// EnrichLexeme overwrites shared lexeme enrichment via Ollama.
func (s *Service) EnrichLexeme(ctx context.Context, lexemeID int64, surface string) (*db.LexemeDetail, error) {
	if err := s.Ollama.Ping(ctx); err != nil {
		return nil, err
	}
	text := strings.TrimSpace(surface)
	if text == "" {
		lex, err := s.DB.GetLexeme(lexemeID)
		if err != nil {
			return nil, err
		}
		text = lex.Word
	}
	info, err := s.Ollama.EnrichWord(ctx, text)
	if err != nil {
		return nil, err
	}
	if err := s.DB.SaveEnrichmentByLexemeID(lexemeID, info.Phonetic, info.POS, info.Definition, info.Root, info.Examples, info.Antonyms, info.Synonyms); err != nil {
		return nil, err
	}
	return s.DB.GetLexeme(lexemeID)
}

// ExplainInArticle ensures a lexeme for the selected text, links it to the article,
// runs Ollama enrichment (always overwrite), and returns the lexeme detail.
func (s *Service) ExplainInArticle(ctx context.Context, articleID int64, text string) (*db.ArticleTerm, error) {
	if _, err := s.DB.GetArticle(articleID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("article not found")
		}
		return nil, err
	}
	lexemeID, word, err := s.DB.EnsureLexeme(text)
	if err != nil {
		return nil, err
	}
	if err := s.DB.LinkArticleLexeme(articleID, lexemeID, text); err != nil {
		return nil, err
	}
	lex, err := s.EnrichLexeme(ctx, lexemeID, word)
	if err != nil {
		return nil, err
	}
	return &db.ArticleTerm{LexemeDetail: *lex, Surface: strings.TrimSpace(text)}, nil
}

func (s *Service) set(update func(*Status)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	update(&s.status)
}

func (s *Service) loop(ctx context.Context, bookID int64) {
	defer func() {
		s.mu.Lock()
		s.status.Running = false
		if s.status.Message == "starting" || s.status.Message == "running" {
			s.status.Message = "stopped"
		}
		s.cancel = nil
		s.mu.Unlock()
	}()

	if err := s.Ollama.Ping(ctx); err != nil {
		s.set(func(st *Status) {
			st.LastError = err.Error()
			st.Message = "ollama unavailable"
		})
		return
	}

	s.set(func(st *Status) { st.Message = "running" })

	var afterID int64
	for {
		if ctx.Err() != nil {
			s.set(func(st *Status) { st.Message = "stopped" })
			return
		}

		stats, err := s.DB.Stats(bookID)
		if err == nil {
			remain := stats.Total - stats.Enriched
			s.set(func(st *Status) { st.TotalRemain = remain })
		}

		word, err := s.DB.NextUnenriched(bookID, afterID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				s.set(func(st *Status) {
					st.Message = "completed"
					st.CurrentWord = ""
					st.CurrentID = 0
					st.TotalRemain = 0
				})
				return
			}
			s.set(func(st *Status) {
				st.LastError = err.Error()
				st.Message = "error"
			})
			return
		}

		s.set(func(st *Status) {
			st.CurrentID = word.ID
			st.CurrentWord = word.Word
			st.Message = "fetching"
		})

		info, err := s.Ollama.EnrichWord(ctx, word.Word)
		if ctx.Err() != nil {
			s.set(func(st *Status) { st.Message = "stopped" })
			return
		}
		if err != nil {
			afterID = word.ID
			s.set(func(st *Status) {
				st.Failed++
				st.LastError = word.Word + ": " + err.Error()
				st.Message = "running"
			})
			continue
		}

		if err := s.DB.SaveEnrichment(word.ID, info.Phonetic, info.POS, info.Definition, info.Root, info.Examples, info.Antonyms, info.Synonyms); err != nil {
			afterID = word.ID
			s.set(func(st *Status) {
				st.Failed++
				st.LastError = err.Error()
				st.Message = "running"
			})
			continue
		}

		afterID = word.ID
		s.set(func(st *Status) {
			st.Done++
			st.Message = "running"
			st.LastError = ""
		})
	}
}
