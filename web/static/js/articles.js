(() => {
  const state = {
    articles: [],
    currentId: Number(sessionStorage.getItem("cij_article_id") || 0),
    terms: [],
    sentences: [],
    editingId: 0,
    explaining: false,
    parseTimer: null,
  };

  const $ = (id) => document.getElementById(id);
  const els = {
    viewWords: $("viewWords"),
    viewArticles: $("viewArticles"),
    articleList: $("articleList"),
    articleForm: $("articleForm"),
    articleFormTitle: $("articleFormTitle"),
    articleTitle: $("articleTitle"),
    articleSource: $("articleSource"),
    articleContent: $("articleContent"),
    articleReader: $("articleReader"),
    articleEmpty: $("articleEmpty"),
    readerTitle: $("readerTitle"),
    readerSource: $("readerSource"),
    readerContent: $("readerContent"),
    termList: $("termList"),
    termDetail: $("termDetail"),
    termCount: $("termCount"),
    sentenceList: $("sentenceList"),
    parseStatus: $("parseStatus"),
    selToolbar: $("selToolbar"),
    btnExplainSel: $("btnExplainSel"),
    btnParseStart: $("btnParseStart"),
    btnParseStop: $("btnParseStop"),
    toast: $("toast"),
  };

  async function api(path, options = {}) {
    const res = await fetch(path, {
      headers: { "Content-Type": "application/json", ...(options.headers || {}) },
      ...options,
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.error || res.statusText);
    return data;
  }

  function toast(msg) {
    els.toast.textContent = msg;
    els.toast.hidden = false;
    clearTimeout(toast._t);
    toast._t = setTimeout(() => { els.toast.hidden = true; }, 2200);
  }

  function escapeHtml(s) {
    return String(s)
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;");
  }

  function setView(view) {
    const isArticles = view === "articles";
    els.viewWords.classList.toggle("hidden", isArticles);
    els.viewArticles.classList.toggle("hidden", !isArticles);
    document.querySelectorAll(".view-tab").forEach((tab) => {
      tab.classList.toggle("active", tab.dataset.view === view);
    });
    $("btnPanel").classList.toggle("hidden", isArticles);
    sessionStorage.setItem("cij_view", view);
    if (isArticles) {
      hideSelToolbar();
      refreshArticles().catch((e) => toast(e.message));
    }
  }

  function showForm(article) {
    els.articleEmpty.classList.add("hidden");
    els.articleReader.classList.add("hidden");
    els.articleForm.classList.remove("hidden");
    state.editingId = article ? article.id : 0;
    els.articleFormTitle.textContent = article ? "编辑文章" : "新建文章";
    els.articleTitle.value = article ? article.title : "";
    els.articleSource.value = article ? article.source_url : "";
    els.articleContent.value = article ? article.content : "";
  }

  function showEmpty() {
    els.articleForm.classList.add("hidden");
    els.articleReader.classList.add("hidden");
    els.articleEmpty.classList.remove("hidden");
    state.currentId = 0;
    sessionStorage.removeItem("cij_article_id");
  }

  async function refreshArticles() {
    state.articles = await api("/api/articles");
    renderList();
    if (state.currentId) {
      const exists = state.articles.some((a) => a.id === state.currentId);
      if (exists) {
        await openArticle(state.currentId);
        return;
      }
    }
    if (state.articles.length) {
      await openArticle(state.articles[0].id);
    } else {
      showEmpty();
    }
  }

  function renderList() {
    els.articleList.innerHTML = "";
    if (!state.articles.length) {
      els.articleList.innerHTML = `<button class="book-item" disabled>暂无文章</button>`;
      return;
    }
    for (const a of state.articles) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "book-item" + (a.id === state.currentId ? " active" : "");
      btn.innerHTML = `<strong>${escapeHtml(a.title)}</strong><small>${a.term_count || 0} 个关联词</small>`;
      btn.addEventListener("click", () => openArticle(a.id).catch((e) => toast(e.message)));
      els.articleList.appendChild(btn);
    }
  }

  async function openArticle(id) {
    const art = await api(`/api/articles/${id}`);
    state.currentId = art.id;
    sessionStorage.setItem("cij_article_id", String(art.id));
    els.articleForm.classList.add("hidden");
    els.articleEmpty.classList.add("hidden");
    els.articleReader.classList.remove("hidden");
    els.readerTitle.textContent = art.title;
    if (art.source_url) {
      els.readerSource.hidden = false;
      els.readerSource.href = art.source_url;
      els.readerSource.textContent = art.source_url;
    } else {
      els.readerSource.hidden = true;
    }
    state.terms = await api(`/api/articles/${id}/terms`);
    state.sentences = await api(`/api/articles/${id}/sentences`);
    renderReader(art.content);
    renderTerms();
    renderSentences();
    renderList();
    pollParseStatus().catch(() => {});
  }

  function renderReader(content) {
    const html = highlightContent(content, state.terms);
    els.readerContent.innerHTML = html || `<p class="muted">（无正文）</p>`;
    els.readerContent.querySelectorAll("mark.term-mark").forEach((mark) => {
      mark.addEventListener("click", (e) => {
        e.preventDefault();
        const lid = Number(mark.dataset.lexemeId);
        selectTerm(lid);
      });
    });
  }

  function highlightContent(content, terms) {
    if (!content) return "";
    const sorted = [...terms].sort((a, b) => (b.word || "").length - (a.word || "").length);
    const ranges = [];
    const lower = content.toLowerCase();

    for (const t of sorted) {
      const needle = (t.surface || t.word || "").trim();
      if (!needle) continue;
      const nLower = needle.toLowerCase();
      let from = 0;
      while (from < lower.length) {
        const idx = lower.indexOf(nLower, from);
        if (idx < 0) break;
        const end = idx + needle.length;
        if (isBoundary(content, idx, end) && !overlaps(ranges, idx, end)) {
          ranges.push({ start: idx, end, id: t.id, enriched: t.enriched });
        }
        from = idx + 1;
      }
    }
    ranges.sort((a, b) => a.start - b.start);

    let out = "";
    let cursor = 0;
    for (const r of ranges) {
      out += escapeHtml(content.slice(cursor, r.start));
      const cls = r.enriched ? "term-mark enriched" : "term-mark";
      out += `<mark class="${cls}" data-lexeme-id="${r.id}">${escapeHtml(content.slice(r.start, r.end))}</mark>`;
      cursor = r.end;
    }
    out += escapeHtml(content.slice(cursor));
    return out.replaceAll("\n", "<br>");
  }

  function isBoundary(text, start, end) {
    const before = start === 0 ? "" : text[start - 1];
    const after = end >= text.length ? "" : text[end];
    const wordish = /[A-Za-z0-9_'’\-]/;
    const okBefore = !before || !wordish.test(before);
    const okAfter = !after || !wordish.test(after);
    return okBefore && okAfter;
  }

  function overlaps(ranges, start, end) {
    return ranges.some((r) => !(end <= r.start || start >= r.end));
  }

  function renderTerms() {
    els.termCount.textContent = String(state.terms.length);
    els.termList.innerHTML = "";
    if (!state.terms.length) {
      els.termList.innerHTML = `<div class="muted">暂无关联词，可在正文中选词解释</div>`;
      els.termDetail.classList.add("hidden");
      return;
    }
    for (const t of state.terms) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "term-item" + (t.enriched ? " is-enriched" : "");
      btn.innerHTML = `<strong>${escapeHtml(t.surface || t.word)}</strong><small>${t.enriched ? (t.definition || "已富化") : "未富化"}</small>`;
      btn.addEventListener("click", () => selectTerm(t.id));
      els.termList.appendChild(btn);
    }
  }

  function selectTerm(lexemeId) {
    const t = state.terms.find((x) => x.id === lexemeId);
    if (!t) return;
    showTermDetail(t);
    els.readerContent.querySelectorAll("mark.term-mark").forEach((m) => {
      m.classList.toggle("active", Number(m.dataset.lexemeId) === lexemeId);
    });
  }

  function showTermDetail(t) {
    els.termDetail.classList.remove("hidden");
    const examples = (t.examples || []).map((x) => `<li>${escapeHtml(x)}</li>`).join("");
    const syn = (t.synonyms || []).join(", ");
    const ant = (t.antonyms || []).join(", ");
    els.termDetail.innerHTML = `
      <div class="term-detail-card">
        <h4>${escapeHtml(t.word)}</h4>
        <p class="phonetic">${escapeHtml(t.phonetic || "")}</p>
        <p class="pos">${escapeHtml(t.pos || "")}</p>
        <p>${escapeHtml(t.definition || t.translation || "暂无释义")}</p>
        ${examples ? `<h5>例句</h5><ul>${examples}</ul>` : ""}
        ${syn ? `<p><strong>近义</strong> ${escapeHtml(syn)}</p>` : ""}
        ${ant ? `<p><strong>反义</strong> ${escapeHtml(ant)}</p>` : ""}
        ${t.root ? `<p><strong>词根</strong> ${escapeHtml(t.root)}</p>` : ""}
        <button id="btnReenrichTerm" class="ghost-btn" type="button">${t.enriched ? "重新获取详情" : "获取详情"}</button>
      </div>
    `;
    $("btnReenrichTerm").addEventListener("click", () => reenrichTerm(t.id).catch((e) => toast(e.message)));
  }

  async function reenrichTerm(lexemeId) {
    toast("正在请求 Ollama…");
    const updated = await api(`/api/lexemes/${lexemeId}/enrich`, { method: "POST", body: "{}" });
    const idx = state.terms.findIndex((t) => t.id === lexemeId);
    if (idx >= 0) {
      state.terms[idx] = { ...state.terms[idx], ...updated, surface: state.terms[idx].surface };
    }
    const art = state.articles.find((a) => a.id === state.currentId);
    if (art) renderReader((await api(`/api/articles/${state.currentId}`)).content);
    renderTerms();
    selectTerm(lexemeId);
    toast(`已更新「${updated.word}」`);
  }

  function hideSelToolbar() {
    els.selToolbar.classList.add("hidden");
  }

  function selectedTextInReader() {
    const sel = window.getSelection();
    if (!sel || sel.isCollapsed || !sel.rangeCount) return "";
    const range = sel.getRangeAt(0);
    if (!els.readerContent.contains(range.commonAncestorContainer)) return "";
    return sel.toString().replace(/\s+/g, " ").trim();
  }

  function placeSelToolbar() {
    const text = selectedTextInReader();
    if (!text || text.length > 120) {
      hideSelToolbar();
      return;
    }
    const sel = window.getSelection();
    const rect = sel.getRangeAt(0).getBoundingClientRect();
    els.selToolbar.classList.remove("hidden");
    const top = window.scrollY + rect.top - 48;
    const left = window.scrollX + rect.left + rect.width / 2;
    els.selToolbar.style.top = `${Math.max(8, top)}px`;
    els.selToolbar.style.left = `${Math.max(8, left)}px`;
  }

  async function explainSelection() {
    if (state.explaining || !state.currentId) return;
    const text = selectedTextInReader();
    if (!text) return toast("请先选中单词或短语");
    state.explaining = true;
    els.btnExplainSel.disabled = true;
    els.btnExplainSel.textContent = "解释中…";
    try {
      const term = await api(`/api/articles/${state.currentId}/explain`, {
        method: "POST",
        body: JSON.stringify({ text }),
      });
      toast(`已解释「${term.word}」`);
      await openArticle(state.currentId);
      selectTerm(term.id);
      hideSelToolbar();
      window.getSelection()?.removeAllRanges();
    } finally {
      state.explaining = false;
      els.btnExplainSel.disabled = false;
      els.btnExplainSel.textContent = "解释选中";
    }
  }

  function formatParse(st) {
    return [
      `状态: ${st.message || (st.running ? "running" : "idle")}`,
      `进度: ${st.done || 0}/${st.total || 0} · 失败 ${st.failed || 0}`,
      st.current_text ? `当前: #${st.current_seq} ${st.current_text}` : "",
      st.last_error ? `错误: ${st.last_error}` : "",
    ].filter(Boolean).join("\n");
  }

  async function pollParseStatus() {
    if (!state.currentId) return;
    const st = await api(`/api/articles/${state.currentId}/parse/status`);
    // status endpoint is global; only refresh UI when same article or idle
    if (st.article_id && st.article_id !== state.currentId && st.running) {
      els.parseStatus.textContent = `另一篇文章正在解析中 (#${st.article_id})`;
      return;
    }
    if (!st.article_id && !st.running && !state.sentences.length) {
      els.parseStatus.textContent = "未开始逐句解析";
    } else {
      els.parseStatus.textContent = formatParse(st);
    }
    if (st.running && st.article_id === state.currentId) {
      if (!state.parseTimer) {
        state.parseTimer = setInterval(() => {
          pollParseStatus().catch(() => {});
        }, 1500);
      }
      // refresh list while running
      state.sentences = await api(`/api/articles/${state.currentId}/sentences`);
      renderSentences();
    } else if (state.parseTimer) {
      clearInterval(state.parseTimer);
      state.parseTimer = null;
      if (state.currentId) {
        state.sentences = await api(`/api/articles/${state.currentId}/sentences`);
        state.terms = await api(`/api/articles/${state.currentId}/terms`);
        renderSentences();
        renderTerms();
        const art = await api(`/api/articles/${state.currentId}`);
        renderReader(art.content);
      }
    }
  }

  function renderSentences() {
    if (!els.sentenceList) return;
    els.sentenceList.innerHTML = "";
    if (!state.sentences.length) {
      els.sentenceList.innerHTML = `<div class="muted">点击「逐句解析」开始（含标题）</div>`;
      return;
    }
    for (const s of state.sentences) {
      const card = document.createElement("article");
      card.className = `sentence-card is-${s.status || "pending"}`;
      const kindLabel = s.kind === "title" ? "标题" : `第 ${s.seq} 句`;
      const grammar = (s.grammar || []).map((g) => `
        <li>
          <strong>${escapeHtml(g.point || "语法")}</strong> — ${escapeHtml(g.explain || "")}
          ${(g.analogy || []).map((a) => `<span class="analogy">${escapeHtml(a)}</span>`).join("")}
        </li>
      `).join("");
      const words = (s.words || []).map((w) => `
        <li>
          <strong>${escapeHtml(w.term || "")}</strong> — ${escapeHtml(w.explain || "")}
          ${(w.analogy || []).map((a) => `<span class="analogy">${escapeHtml(a)}</span>`).join("")}
        </li>
      `).join("");
      card.innerHTML = `
        <div class="sent-meta">
          <span><span class="sent-kind">${kindLabel}</span> · ${escapeHtml(s.status || "pending")}</span>
          <button class="ghost-btn btn-reparse" type="button" data-id="${s.id}">重新解析</button>
        </div>
        <p class="sent-text">${escapeHtml(s.text)}</p>
        ${s.translation ? `<p class="sent-trans">${escapeHtml(s.translation)}</p>` : ""}
        ${s.summary ? `<p class="sent-summary">${escapeHtml(s.summary)}</p>` : ""}
        ${grammar ? `<div class="sent-block"><h5>重要语法 · 举一反三</h5><ul>${grammar}</ul></div>` : ""}
        ${words ? `<div class="sent-block"><h5>重点单词 · 举一反三</h5><ul>${words}</ul></div>` : ""}
        ${s.notes ? `<div class="sent-block"><h5>提示</h5><p>${escapeHtml(s.notes)}</p></div>` : ""}
        ${s.error ? `<p class="sent-error">${escapeHtml(s.error)}</p>` : ""}
      `;
      card.querySelector(".btn-reparse").addEventListener("click", () => {
        reparseSentence(s.id).catch((e) => toast(e.message));
      });
      els.sentenceList.appendChild(card);
    }
  }

  async function reparseSentence(id) {
    toast("正在重新解析该句…");
    const updated = await api(`/api/sentences/${id}/parse`, { method: "POST", body: "{}" });
    const idx = state.sentences.findIndex((x) => x.id === id);
    if (idx >= 0) state.sentences[idx] = updated;
    renderSentences();
    state.terms = await api(`/api/articles/${state.currentId}/terms`);
    renderTerms();
    const art = await api(`/api/articles/${state.currentId}`);
    renderReader(art.content);
    toast("该句已更新");
  }

  function bind() {
    document.querySelectorAll(".view-tab").forEach((tab) => {
      tab.addEventListener("click", () => setView(tab.dataset.view));
    });

    $("btnNewArticle").addEventListener("click", () => showForm(null));
    $("btnEmptyNew").addEventListener("click", () => showForm(null));
    $("btnCancelArticle").addEventListener("click", () => {
      if (state.currentId) openArticle(state.currentId).catch((e) => toast(e.message));
      else showEmpty();
    });

    els.articleForm.addEventListener("submit", async (e) => {
      e.preventDefault();
      const payload = {
        title: els.articleTitle.value.trim(),
        source_url: els.articleSource.value.trim(),
        content: els.articleContent.value,
      };
      try {
        const art = state.editingId
          ? await api(`/api/articles/${state.editingId}`, { method: "PUT", body: JSON.stringify(payload) })
          : await api("/api/articles", { method: "POST", body: JSON.stringify(payload) });
        toast(`已保存，关联 ${art.term_count || 0} 个词`);
        state.currentId = art.id;
        await refreshArticles();
      } catch (err) {
        toast(err.message);
      }
    });

    $("btnEditArticle").addEventListener("click", async () => {
      if (!state.currentId) return;
      const art = await api(`/api/articles/${state.currentId}`);
      showForm(art);
    });

    $("btnRelinkArticle").addEventListener("click", async () => {
      if (!state.currentId) return;
      try {
        const res = await api(`/api/articles/${state.currentId}/relink`, { method: "POST", body: "{}" });
        toast(`已重新关联 ${res.linked} 个词`);
        await openArticle(state.currentId);
      } catch (e) {
        toast(e.message);
      }
    });

    els.btnParseStart.addEventListener("click", async () => {
      if (!state.currentId) return;
      try {
        await api(`/api/articles/${state.currentId}/parse/start`, { method: "POST", body: "{}" });
        toast("已开始逐句解析（含标题）");
        await pollParseStatus();
      } catch (e) {
        toast(e.message);
      }
    });
    els.btnParseStop.addEventListener("click", async () => {
      await api(`/api/articles/${state.currentId}/parse/stop`, { method: "POST", body: "{}" });
      toast("已请求停止解析");
      await pollParseStatus();
    });

    $("btnDeleteArticle").addEventListener("click", async () => {
      if (!state.currentId) return;
      if (!confirm("确定删除这篇文章？")) return;
      await api(`/api/articles/${state.currentId}`, { method: "DELETE" });
      state.currentId = 0;
      toast("已删除");
      await refreshArticles();
    });

    document.addEventListener("selectionchange", () => {
      if (els.viewArticles.classList.contains("hidden")) return;
      placeSelToolbar();
    });
    els.btnExplainSel.addEventListener("click", () => explainSelection().catch((e) => toast(e.message)));
    document.addEventListener("mousedown", (e) => {
      if (!els.selToolbar.contains(e.target) && !els.readerContent.contains(e.target)) {
        hideSelToolbar();
      }
    });
  }

  // Expose for words view keyboard guard
  window.__cijView = () => (els.viewArticles.classList.contains("hidden") ? "words" : "articles");

  bind();
  const initial = sessionStorage.getItem("cij_view") || "words";
  if (initial === "articles") setView("articles");
})();
