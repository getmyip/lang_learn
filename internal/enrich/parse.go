package enrich

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"lang_learn/internal/db"
)

type ParseStatus struct {
	Running      bool   `json:"running"`
	ArticleID    int64  `json:"article_id"`
	CurrentID    int64  `json:"current_id"`
	CurrentSeq   int    `json:"current_seq"`
	CurrentText  string `json:"current_text"`
	Done         int    `json:"done"`
	Failed       int    `json:"failed"`
	Total        int    `json:"total"`
	LastError    string `json:"last_error"`
	Message      string `json:"message"`
	StartedAt    string `json:"started_at,omitempty"`
}

func (s *Service) ParseStatus() ParseStatus {
	s.parseMu.Lock()
	defer s.parseMu.Unlock()
	return s.parseStatus
}

func (s *Service) StartArticleParse(articleID int64) error {
	s.parseMu.Lock()
	defer s.parseMu.Unlock()
	if s.parseStatus.Running {
		return errors.New("article parse already running")
	}
	art, err := s.DB.GetArticle(articleID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("article not found")
		}
		return err
	}
	items := db.BuildSentencesFromArticle(art.Title, art.Content)
	if len(items) == 0 {
		return errors.New("no sentences to parse")
	}
	if err := s.DB.ReplaceArticleSentences(articleID, items); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.parseCancel = cancel
	s.parseStatus = ParseStatus{
		Running:   true,
		ArticleID: articleID,
		Total:     len(items),
		Message:   "starting",
		StartedAt: time.Now().UTC().Format(time.RFC3339),
	}
	go s.parseLoop(ctx, articleID)
	return nil
}

func (s *Service) StopArticleParse() {
	s.parseMu.Lock()
	cancel := s.parseCancel
	s.parseMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Service) setParse(update func(*ParseStatus)) {
	s.parseMu.Lock()
	defer s.parseMu.Unlock()
	update(&s.parseStatus)
}

func (s *Service) parseLoop(ctx context.Context, articleID int64) {
	defer func() {
		s.parseMu.Lock()
		s.parseStatus.Running = false
		if s.parseStatus.Message == "starting" || s.parseStatus.Message == "running" || s.parseStatus.Message == "fetching" {
			s.parseStatus.Message = "stopped"
		}
		s.parseCancel = nil
		s.parseMu.Unlock()
	}()

	if err := s.Ollama.Ping(ctx); err != nil {
		s.setParse(func(st *ParseStatus) {
			st.LastError = err.Error()
			st.Message = "ollama unavailable"
		})
		return
	}
	s.setParse(func(st *ParseStatus) { st.Message = "running" })

	var afterSeq = -1
	for {
		if ctx.Err() != nil {
			s.setParse(func(st *ParseStatus) { st.Message = "stopped" })
			return
		}
		total, done, failed, _ := s.DB.CountSentences(articleID)
		s.setParse(func(st *ParseStatus) {
			st.Total = total
			st.Done = done
			st.Failed = failed
		})

		sent, err := s.DB.NextPendingSentence(articleID, afterSeq)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				s.setParse(func(st *ParseStatus) {
					st.Message = "completed"
					st.CurrentText = ""
					st.CurrentID = 0
				})
				return
			}
			s.setParse(func(st *ParseStatus) {
				st.LastError = err.Error()
				st.Message = "error"
			})
			return
		}

		s.setParse(func(st *ParseStatus) {
			st.CurrentID = sent.ID
			st.CurrentSeq = sent.Seq
			st.CurrentText = sent.Text
			st.Message = "fetching"
		})

		if err := s.analyzeAndSave(ctx, sent); err != nil {
			if ctx.Err() != nil {
				s.setParse(func(st *ParseStatus) { st.Message = "stopped" })
				return
			}
			_ = s.DB.MarkSentenceFailed(sent.ID, err.Error())
			afterSeq = sent.Seq
			s.setParse(func(st *ParseStatus) {
				st.Failed++
				st.LastError = err.Error()
				st.Message = "running"
			})
			continue
		}

		afterSeq = sent.Seq
		s.setParse(func(st *ParseStatus) {
			st.Done++
			st.LastError = ""
			st.Message = "running"
		})

		// Link important words into shared lexicon + article terms.
		s.linkSentenceWords(articleID, sent.ID)
	}
}

func (s *Service) analyzeAndSave(ctx context.Context, sent *db.ArticleSentence) error {
	info, err := s.Ollama.AnalyzeSentence(ctx, sent.Kind, sent.Text)
	if err != nil {
		return err
	}
	grammar := make([]db.GrammarPoint, 0, len(info.Grammar))
	for _, g := range info.Grammar {
		if g.Point == "" && g.Explain == "" {
			continue
		}
		grammar = append(grammar, db.GrammarPoint{Point: g.Point, Explain: g.Explain, Analogy: g.Analogy})
	}
	words := make([]db.KeyWordPoint, 0, len(info.Words))
	for _, w := range info.Words {
		if w.Term == "" {
			continue
		}
		words = append(words, db.KeyWordPoint{Term: w.Term, Explain: w.Explain, Analogy: w.Analogy})
	}
	return s.DB.SaveSentenceAnalysis(sent.ID, info.Translation, info.Summary, info.Notes, grammar, words)
}

func (s *Service) linkSentenceWords(articleID, sentenceID int64) {
	sent, err := s.DB.GetArticleSentence(sentenceID)
	if err != nil {
		return
	}
	for _, w := range sent.Words {
		lexemeID, _, err := s.DB.EnsureLexeme(w.Term)
		if err != nil {
			continue
		}
		_ = s.DB.LinkArticleLexeme(articleID, lexemeID, w.Term)
	}
}

// ParseSentenceOne re-parses a single sentence and overwrites stored analysis.
func (s *Service) ParseSentenceOne(ctx context.Context, sentenceID int64) (*db.ArticleSentence, error) {
	sent, err := s.DB.GetArticleSentence(sentenceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("sentence not found")
		}
		return nil, err
	}
	if err := s.Ollama.Ping(ctx); err != nil {
		return nil, err
	}
	_ = s.DB.ResetSentencePending(sentenceID)
	if err := s.analyzeAndSave(ctx, sent); err != nil {
		_ = s.DB.MarkSentenceFailed(sentenceID, err.Error())
		return nil, err
	}
	s.linkSentenceWords(sent.ArticleID, sentenceID)
	return s.DB.GetArticleSentence(sentenceID)
}
