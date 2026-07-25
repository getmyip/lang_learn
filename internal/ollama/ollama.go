package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type Client struct {
	BaseURL string
	Model   string
	HTTP    *http.Client
}

type WordInfo struct {
	Phonetic  string   `json:"phonetic"`
	POS       string   `json:"pos"`
	Definition string  `json:"definition"`
	Examples  []string `json:"examples"`
	Antonyms []string `json:"antonyms"`
	Synonyms  []string `json:"synonyms"`
	Root      string   `json:"root"`
}

func New(baseURL, model string) *Client {
	if baseURL == "" {
		baseURL = "http://127.0.0.1:11434"
	}
	if model == "" {
		model = "qwen2.5:7b"
	}
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Model:   model,
		HTTP:    &http.Client{Timeout: 180 * time.Second},
	}
}

func (c *Client) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/tags", nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ollama status %d", resp.StatusCode)
	}
	return nil
}

type SentenceAnalysis struct {
	Translation string `json:"translation"`
	Summary     string `json:"summary"`
	Grammar     []struct {
		Point   string   `json:"point"`
		Explain string   `json:"explain"`
		Analogy []string `json:"analogy"`
	} `json:"grammar"`
	Words []struct {
		Term    string   `json:"term"`
		Explain string   `json:"explain"`
		Analogy []string `json:"analogy"`
	} `json:"words"`
	Notes string `json:"notes"`
}

func (c *Client) EnrichWord(ctx context.Context, word string) (*WordInfo, error) {
	prompt := fmt.Sprintf(`你是英语词典助手。请为单词/短语「%s」生成学习信息，严格只输出一个 JSON 对象，不要 markdown，不要解释。
字段要求：
- phonetic: 国际音标字符串，如 /ˈæp.əl/
- pos: 词性，多个用分号分隔，如 n.; v.
- definition: 简明中文释义
- examples: 2到3个举一反三的英文例句数组，每句后附中文翻译，格式 "English. / 中文。"
- antonyms: 反义词数组，没有则 []
- synonyms: 近义词数组，没有则 []
- root: 词根/词源简述，没有则空字符串

JSON 模板：
{"phonetic":"","pos":"","definition":"","examples":[],"antonyms":[],"synonyms":[],"root":""}`, word)

	content, err := c.chatJSON(ctx, prompt)
	if err != nil {
		return nil, err
	}
	return parseWordInfo(content)
}

func (c *Client) AnalyzeSentence(ctx context.Context, kind, sentence string) (*SentenceAnalysis, error) {
	label := "句子"
	if kind == "title" {
		label = "标题"
	}
	prompt := fmt.Sprintf(`你是英语阅读老师。请逐句解析下面这个英文%s，严格只输出一个 JSON 对象，不要 markdown。
%s：
「%s」

字段要求：
- translation: 准确中文翻译
- summary: 一句中文概括句意/标题含义
- grammar: 重要语法点数组（0-4个）。每项含 point(语法点名)、explain(结合本句的中文讲解)、analogy(2个举一反三英文例句，附中文，格式 "English. / 中文。")
- words: 重要单词/短语数组（0-5个，优先本句难点词）。每项含 term、explain(中文释义与用法)、analogy(2个举一反三英文例句，附中文)
- notes: 其他学习提示，没有则空字符串

JSON 模板：
{"translation":"","summary":"","grammar":[],"words":[],"notes":""}`, label, label, sentence)

	content, err := c.chatJSON(ctx, prompt)
	if err != nil {
		return nil, err
	}
	return parseSentenceAnalysis(content)
}

func (c *Client) chatJSON(ctx context.Context, prompt string) (string, error) {
	payload := map[string]any{
		"model":  c.Model,
		"stream": false,
		"format": "json",
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"options": map[string]any{
			"temperature": 0.2,
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ollama %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}

	var chatResp struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		Response string `json:"response"`
	}
	if err := json.Unmarshal(raw, &chatResp); err != nil {
		return "", err
	}
	content := chatResp.Message.Content
	if content == "" {
		content = chatResp.Response
	}
	return content, nil
}

func parseSentenceAnalysis(content string) (*SentenceAnalysis, error) {
	content = stripCodeFence(strings.TrimSpace(content))
	var info SentenceAnalysis
	if err := json.Unmarshal([]byte(content), &info); err != nil {
		re := regexp.MustCompile(`\{[\s\S]*\}`)
		m := re.FindString(content)
		if m == "" {
			return nil, fmt.Errorf("invalid sentence json: %w", err)
		}
		if err2 := json.Unmarshal([]byte(m), &info); err2 != nil {
			return nil, fmt.Errorf("invalid sentence json: %w", err2)
		}
	}
	info.Translation = strings.TrimSpace(info.Translation)
	info.Summary = strings.TrimSpace(info.Summary)
	info.Notes = strings.TrimSpace(info.Notes)
	for i := range info.Grammar {
		info.Grammar[i].Point = strings.TrimSpace(info.Grammar[i].Point)
		info.Grammar[i].Explain = strings.TrimSpace(info.Grammar[i].Explain)
		info.Grammar[i].Analogy = cleanList(info.Grammar[i].Analogy)
	}
	for i := range info.Words {
		info.Words[i].Term = strings.TrimSpace(info.Words[i].Term)
		info.Words[i].Explain = strings.TrimSpace(info.Words[i].Explain)
		info.Words[i].Analogy = cleanList(info.Words[i].Analogy)
	}
	return &info, nil
}

func parseWordInfo(content string) (*WordInfo, error) {
	content = strings.TrimSpace(content)
	content = stripCodeFence(content)

	var info WordInfo
	if err := json.Unmarshal([]byte(content), &info); err != nil {
		// try extract first JSON object
		re := regexp.MustCompile(`\{[\s\S]*\}`)
		m := re.FindString(content)
		if m == "" {
			return nil, fmt.Errorf("invalid ollama json: %w", err)
		}
		if err2 := json.Unmarshal([]byte(m), &info); err2 != nil {
			return nil, fmt.Errorf("invalid ollama json: %w", err2)
		}
	}
	info.Examples = cleanList(info.Examples)
	info.Antonyms = cleanList(info.Antonyms)
	info.Synonyms = cleanList(info.Synonyms)
	info.Phonetic = strings.TrimSpace(info.Phonetic)
	info.POS = strings.TrimSpace(info.POS)
	info.Definition = strings.TrimSpace(info.Definition)
	info.Root = strings.TrimSpace(info.Root)
	return &info, nil
}

func stripCodeFence(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		s = strings.TrimPrefix(s, "```json")
		s = strings.TrimPrefix(s, "```JSON")
		s = strings.TrimPrefix(s, "```")
		s = strings.TrimSuffix(s, "```")
		s = strings.TrimSpace(s)
	}
	return s
}

func cleanList(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
