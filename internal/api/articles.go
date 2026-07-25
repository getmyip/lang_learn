package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

func (s *Server) handleListArticles(w http.ResponseWriter, _ *http.Request) {
	items, err := s.DB.ListArticles()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateArticle(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title     string `json:"title"`
		SourceURL string `json:"source_url"`
		Content   string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	art, err := s.DB.CreateArticle(req.Title, req.SourceURL, req.Content)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, art)
}

func (s *Server) handleGetArticle(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	art, err := s.DB.GetArticle(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "article not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, art)
}

func (s *Server) handleUpdateArticle(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	var req struct {
		Title     string `json:"title"`
		SourceURL string `json:"source_url"`
		Content   string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	art, err := s.DB.UpdateArticle(id, req.Title, req.SourceURL, req.Content)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "article not found")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, art)
}

func (s *Server) handleDeleteArticle(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := s.DB.DeleteArticle(id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "article not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleListArticleTerms(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	terms, err := s.DB.ListArticleTerms(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, terms)
}

func (s *Server) handleRelinkArticle(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	n, err := s.DB.AutoLinkArticle(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "article not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"linked": n})
}

func (s *Server) handleListArticleSentences(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	items, err := s.DB.ListArticleSentences(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleArticleParseStart(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := s.Enrich.StartArticleParse(id); err != nil {
		msg := err.Error()
		code := http.StatusConflict
		if msg == "article not found" || msg == "no sentences to parse" {
			if msg == "article not found" {
				code = http.StatusNotFound
			} else {
				code = http.StatusBadRequest
			}
		}
		writeErr(w, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, s.Enrich.ParseStatus())
}

func (s *Server) handleArticleParseStop(w http.ResponseWriter, r *http.Request) {
	s.Enrich.StopArticleParse()
	writeJSON(w, http.StatusOK, s.Enrich.ParseStatus())
}

func (s *Server) handleArticleParseStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Enrich.ParseStatus())
}

func (s *Server) handleParseSentenceOne(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	sent, err := s.Enrich.ParseSentenceOne(r.Context(), id)
	if err != nil {
		msg := err.Error()
		code := http.StatusBadGateway
		if msg == "sentence not found" {
			code = http.StatusNotFound
		}
		writeErr(w, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, sent)
}

func (s *Server) handleExplainArticleTerm(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		writeErr(w, http.StatusBadRequest, "text is required")
		return
	}
	if len([]rune(text)) > 120 {
		writeErr(w, http.StatusBadRequest, "selection too long")
		return
	}
	term, err := s.Enrich.ExplainInArticle(r.Context(), id, text)
	if err != nil {
		msg := err.Error()
		code := http.StatusBadGateway
		if msg == "article not found" {
			code = http.StatusNotFound
		} else if msg == "empty word" {
			code = http.StatusBadRequest
		}
		writeErr(w, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, term)
}

func (s *Server) handleEnrichLexeme(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	lex, err := s.Enrich.EnrichLexeme(r.Context(), id, "")
	if err != nil {
		msg := err.Error()
		code := http.StatusBadGateway
		if errors.Is(err, sql.ErrNoRows) || msg == "word not found" {
			code = http.StatusNotFound
		}
		writeErr(w, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, lex)
}

func (s *Server) handleGetLexeme(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	lex, err := s.DB.GetLexeme(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "lexeme not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, lex)
}
