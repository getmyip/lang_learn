package github

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const (
	RepoOwner = "busiyiworld"
	RepoName  = "maimemo-export"
	WordDir   = "exported/word"
	TransDir  = "exported/translation"
	RawBase   = "https://raw.githubusercontent.com/busiyiworld/maimemo-export/main"
	APIBase   = "https://api.github.com/repos/busiyiworld/maimemo-export"
)

type Client struct {
	HTTP *http.Client
}

type RemoteBook struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Size int    `json:"size"`
}

type ImportedWord struct {
	Word        string
	Translation string
}

func New() *Client {
	return &Client{
		HTTP: &http.Client{Timeout: 60 * time.Second},
	}
}

func (c *Client) ListWordBooks() ([]RemoteBook, error) {
	// Contents API for large dirs truncates at 1000; resolve dir SHA then list via git trees.
	sha, err := c.dirSHA("exported", "word")
	if err != nil {
		return nil, err
	}
	tree, err := c.fetchTree(sha)
	if err != nil {
		return nil, err
	}

	books := make([]RemoteBook, 0, len(tree))
	for _, it := range tree {
		if it.Type != "blob" || !strings.HasSuffix(it.Path, ".txt") {
			continue
		}
		name := strings.TrimSuffix(it.Path, ".txt")
		books = append(books, RemoteBook{
			Name: name,
			Path: WordDir + "/" + it.Path,
			Size: it.Size,
		})
	}
	sort.Slice(books, func(i, j int) bool {
		return books[i].Name < books[j].Name
	})
	return books, nil
}

type treeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Size int    `json:"size"`
	SHA  string `json:"sha"`
}

func (c *Client) dirSHA(parent, name string) (string, error) {
	items, err := c.fetchContents(parent)
	if err != nil {
		return "", err
	}
	for _, it := range items {
		if it.Path == name && it.Type == "dir" {
			return it.SHA, nil
		}
	}
	return "", fmt.Errorf("directory %s/%s not found", parent, name)
}

func (c *Client) fetchContents(path string) ([]treeEntry, error) {
	req, err := http.NewRequest(http.MethodGet, APIBase+"/contents/"+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "lang-learn")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("github contents %d: %s", resp.StatusCode, string(body))
	}
	var items []struct {
		Name string `json:"name"`
		Path string `json:"path"`
		Type string `json:"type"`
		SHA  string `json:"sha"`
		Size int    `json:"size"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		return nil, err
	}
	out := make([]treeEntry, 0, len(items))
	for _, it := range items {
		out = append(out, treeEntry{Path: it.Name, Type: it.Type, Size: it.Size, SHA: it.SHA})
	}
	return out, nil
}

func (c *Client) fetchTree(sha string) ([]treeEntry, error) {
	req, err := http.NewRequest(http.MethodGet, APIBase+"/git/trees/"+sha, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "lang-learn")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("github tree %d: %s", resp.StatusCode, string(body))
	}
	var payload struct {
		Tree []treeEntry `json:"tree"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	return payload.Tree, nil
}

func (c *Client) FetchBook(name string) ([]ImportedWord, error) {
	name = strings.TrimSuffix(name, ".txt")
	wordURL := RawBase + "/" + WordDir + "/" + url.PathEscape(name+".txt")
	words, err := c.fetchWordList(wordURL)
	if err != nil {
		return nil, err
	}

	transURL := RawBase + "/" + TransDir + "/" + url.PathEscape(name+".csv")
	translations, _ := c.fetchTranslations(transURL)

	out := make([]ImportedWord, 0, len(words))
	for _, w := range words {
		out = append(out, ImportedWord{
			Word:        w,
			Translation: translations[w],
		})
	}
	return out, nil
}

func (c *Client) fetchWordList(rawURL string) ([]string, error) {
	body, err := c.get(rawURL)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(body), "\n")
	seen := make(map[string]struct{}, len(lines))
	words := make([]string, 0, len(lines))
	for _, line := range lines {
		w := strings.TrimSpace(line)
		if w == "" || strings.HasPrefix(w, "#") {
			continue
		}
		key := strings.ToLower(w)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		words = append(words, w)
	}
	return words, nil
}

func (c *Client) fetchTranslations(rawURL string) (map[string]string, error) {
	body, err := c.get(rawURL)
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(strings.NewReader(string(body)))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	out := make(map[string]string)
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(rec) < 2 {
			continue
		}
		word := strings.TrimSpace(rec[0])
		trans := strings.TrimSpace(rec[1])
		if word == "" {
			continue
		}
		out[word] = trans
	}
	return out, nil
}

func (c *Client) get(rawURL string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "lang-learn")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: %s", rawURL, resp.Status)
	}
	return io.ReadAll(resp.Body)
}
