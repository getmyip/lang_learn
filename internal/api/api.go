package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/gorilla/mux"

	"lang_learn/internal/db"
	"lang_learn/internal/enrich"
	"lang_learn/internal/github"
	"lang_learn/internal/ollama"
)

type Server struct {
	DB          *db.DB
	GitHub      *github.Client
	Enrich      *enrich.Service
	Ollama      *ollama.Client
	remoteCache []github.RemoteBook
}

func New(database *db.DB, gh *github.Client, en *enrich.Service, ol *ollama.Client) *Server {
	return &Server{DB: database, GitHub: gh, Enrich: en, Ollama: ol}
}

func (s *Server) Routes(r *mux.Router) {
	api := r.PathPrefix("/api").Subrouter()
	api.HandleFunc("/health", s.handleHealth).Methods(http.MethodGet)
	api.HandleFunc("/preferences", s.handleGetPreferences).Methods(http.MethodGet)
	api.HandleFunc("/preferences", s.handleSavePreferences).Methods(http.MethodPut, http.MethodPost)
	api.HandleFunc("/remote-books", s.handleRemoteBooks).Methods(http.MethodGet)
	api.HandleFunc("/books", s.handleLocalBooks).Methods(http.MethodGet)
	api.HandleFunc("/books/import", s.handleImportBook).Methods(http.MethodPost)
	api.HandleFunc("/books/{id}/stats", s.handleStats).Methods(http.MethodGet)
	api.HandleFunc("/books/{id}/words", s.handleListWords).Methods(http.MethodGet)
	api.HandleFunc("/words/{id}", s.handleGetWord).Methods(http.MethodGet)
	api.HandleFunc("/words/{id}/mastered", s.handleSetMastered).Methods(http.MethodPost)
	api.HandleFunc("/words/{id}/enrich", s.handleEnrichOne).Methods(http.MethodPost)
	api.HandleFunc("/enrich/start", s.handleEnrichStart).Methods(http.MethodPost)
	api.HandleFunc("/enrich/stop", s.handleEnrichStop).Methods(http.MethodPost)
	api.HandleFunc("/enrich/status", s.handleEnrichStatus).Methods(http.MethodGet)
	api.HandleFunc("/ollama/status", s.handleOllamaStatus).Methods(http.MethodGet)

	api.HandleFunc("/articles", s.handleListArticles).Methods(http.MethodGet)
	api.HandleFunc("/articles", s.handleCreateArticle).Methods(http.MethodPost)
	api.HandleFunc("/articles/{id}", s.handleGetArticle).Methods(http.MethodGet)
	api.HandleFunc("/articles/{id}", s.handleUpdateArticle).Methods(http.MethodPut)
	api.HandleFunc("/articles/{id}", s.handleDeleteArticle).Methods(http.MethodDelete)
	api.HandleFunc("/articles/{id}/terms", s.handleListArticleTerms).Methods(http.MethodGet)
	api.HandleFunc("/articles/{id}/relink", s.handleRelinkArticle).Methods(http.MethodPost)
	api.HandleFunc("/articles/{id}/explain", s.handleExplainArticleTerm).Methods(http.MethodPost)
	api.HandleFunc("/articles/{id}/sentences", s.handleListArticleSentences).Methods(http.MethodGet)
	api.HandleFunc("/articles/{id}/parse/start", s.handleArticleParseStart).Methods(http.MethodPost)
	api.HandleFunc("/articles/{id}/parse/stop", s.handleArticleParseStop).Methods(http.MethodPost)
	api.HandleFunc("/articles/{id}/parse/status", s.handleArticleParseStatus).Methods(http.MethodGet)
	api.HandleFunc("/sentences/{id}/parse", s.handleParseSentenceOne).Methods(http.MethodPost)
	api.HandleFunc("/lexemes/{id}", s.handleGetLexeme).Methods(http.MethodGet)
	api.HandleFunc("/lexemes/{id}/enrich", s.handleEnrichLexeme).Methods(http.MethodPost)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleGetPreferences(w http.ResponseWriter, _ *http.Request) {
	prefs, err := s.DB.GetPreferences()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, prefs)
}

func (s *Server) handleSavePreferences(w http.ResponseWriter, r *http.Request) {
	var req db.Preferences
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	switch req.Filter {
	case "", "all", "mastered", "unmastered":
		if req.Filter == "" {
			req.Filter = "all"
		}
	default:
		writeErr(w, http.StatusBadRequest, "invalid filter")
		return
	}
	if err := s.DB.SavePreferences(req); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	prefs, err := s.DB.GetPreferences()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, prefs)
}

func (s *Server) handleRemoteBooks(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if s.remoteCache == nil || r.URL.Query().Get("refresh") == "1" {
		books, err := s.GitHub.ListWordBooks()
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		s.remoteCache = books
	}
	books := s.remoteCache
	if q != "" {
		lq := strings.ToLower(q)
		filtered := make([]github.RemoteBook, 0)
		for _, b := range books {
			if strings.Contains(strings.ToLower(b.Name), lq) {
				filtered = append(filtered, b)
			}
		}
		books = filtered
	}
	writeJSON(w, http.StatusOK, books)
}

func (s *Server) handleLocalBooks(w http.ResponseWriter, _ *http.Request) {
	books, err := s.DB.ListBooks()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, books)
}

func (s *Server) handleImportBook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	name := strings.TrimSpace(req.Name)
	items, err := s.GitHub.FetchBook(name)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	bookID, err := s.DB.UpsertBook(name, "github:"+github.RepoOwner+"/"+github.RepoName)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Upsert only: keep mastered / enriched progress on re-import.
	words := make([]db.Word, 0, len(items))
	for _, it := range items {
		words = append(words, db.Word{Word: it.Word, Translation: it.Translation})
	}
	if err := s.DB.InsertWords(bookID, words); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	book, err := s.DB.GetBook(bookID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, book)
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	stats, err := s.DB.Stats(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleListWords(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	q := r.URL.Query()
	filter := q.Get("filter")
	if filter == "" {
		filter = "all"
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 200
	}
	if limit > 2000 {
		limit = 2000
	}
	words, total, err := s.DB.ListWords(db.WordFilter{
		BookID: id,
		Filter: filter,
		Query:  q.Get("q"),
		Offset: offset,
		Limit:  limit,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total": total,
		"items": words,
	})
}

func (s *Server) handleGetWord(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	word, err := s.DB.GetWord(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "word not found")
		return
	}
	writeJSON(w, http.StatusOK, word)
}

func (s *Server) handleSetMastered(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	var req struct {
		Mastered bool `json:"mastered"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	if err := s.DB.SetMastered(id, req.Mastered); err != nil {
		writeErr(w, http.StatusNotFound, "word not found")
		return
	}
	word, err := s.DB.GetWord(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, word)
}

func (s *Server) handleEnrichOne(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	word, err := s.Enrich.EnrichOne(r.Context(), id)
	if err != nil {
		msg := err.Error()
		code := http.StatusBadGateway
		if msg == "word not found" {
			code = http.StatusNotFound
		}
		writeErr(w, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, word)
}

func (s *Server) handleEnrichStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BookID int64 `json:"book_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.BookID == 0 {
		writeErr(w, http.StatusBadRequest, "book_id is required")
		return
	}
	if err := s.Enrich.Start(req.BookID); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.Enrich.Status())
}

func (s *Server) handleEnrichStop(w http.ResponseWriter, _ *http.Request) {
	s.Enrich.Stop()
	writeJSON(w, http.StatusOK, s.Enrich.Status())
}

func (s *Server) handleEnrichStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.Enrich.Status())
}

func (s *Server) handleOllamaStatus(w http.ResponseWriter, r *http.Request) {
	err := s.Ollama.Ping(r.Context())
	ok := err == nil
	msg := "ok"
	if err != nil {
		msg = err.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      ok,
		"message": msg,
		"base":    s.Ollama.BaseURL,
		"model":   s.Ollama.Model,
	})
}

func pathID(r *http.Request, key string) (int64, error) {
	return strconv.ParseInt(mux.Vars(r)[key], 10, 64)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
