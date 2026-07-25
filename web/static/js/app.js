(() => {
  const state = {
    bookId: 0,
    savedWordId: 0,
    filter: "all",
    query: "",
    words: [],
    index: 0,
    revealed: false,
    enrichTimer: null,
  };

  let persistTimer = null;
  function prefsPayload() {
    return {
      book_id: state.bookId || 0,
      word_id: state.savedWordId || 0,
      filter: state.filter || "all",
    };
  }

  function persistWordPosition(immediate) {
    const w = currentWord();
    if (w) {
      state.savedWordId = w.id;
      if (!state.bookId) state.bookId = w.book_id;
    }
    const save = () => {
      api("/api/preferences", {
        method: "PUT",
        body: JSON.stringify(prefsPayload()),
      }).catch(() => {});
    };
    clearTimeout(persistTimer);
    if (immediate) {
      save();
      return;
    }
    persistTimer = setTimeout(save, 250);
  }

  function applyFilterChips() {
    document.querySelectorAll(".chip").forEach((chip) => {
      chip.classList.toggle("active", chip.dataset.filter === state.filter);
    });
  }

  const $ = (id) => document.getElementById(id);
  const els = {
    ollamaBadge: $("ollamaBadge"),
    btnPanel: $("btnPanel"),
    btnClosePanel: $("btnClosePanel"),
    panel: $("panel"),
    searchInput: $("searchInput"),
    statsLine: $("statsLine"),
    flashcard: $("flashcard"),
    progressText: $("progressText"),
    enrichedTag: $("enrichedTag"),
    wordText: $("wordText"),
    phoneticText: $("phoneticText"),
    detailPane: $("detailPane"),
    posText: $("posText"),
    definitionText: $("definitionText"),
    translationText: $("translationText"),
    examplesBlock: $("examplesBlock"),
    synonymsBlock: $("synonymsBlock"),
    antonymsBlock: $("antonymsBlock"),
    rootBlock: $("rootBlock"),
    hintText: $("hintText"),
    btnPrev: $("btnPrev"),
    btnNext: $("btnNext"),
    btnReveal: $("btnReveal"),
    btnEnrichOne: $("btnEnrichOne"),
    btnMaster: $("btnMaster"),
    localBooks: $("localBooks"),
    remoteBooks: $("remoteBooks"),
    remoteSearch: $("remoteSearch"),
    btnEnrichStart: $("btnEnrichStart"),
    btnEnrichStop: $("btnEnrichStop"),
    enrichStatus: $("enrichStatus"),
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

  function currentWord() {
    return state.words[state.index] || null;
  }

  function renderList(items, el, onClick, activeName) {
    el.innerHTML = "";
    if (!items.length) {
      el.innerHTML = `<button class="book-item" disabled>暂无词库</button>`;
      return;
    }
    for (const item of items) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "book-item" + (activeName && item.name === activeName ? " active" : "");
      btn.innerHTML = `<strong>${escapeHtml(item.name)}</strong><small>${item.word_count != null ? item.word_count + " 词" : formatSize(item.size)}</small>`;
      btn.addEventListener("click", () => onClick(item));
      el.appendChild(btn);
    }
  }

  function escapeHtml(s) {
    return String(s)
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;");
  }

  function formatSize(n) {
    if (!n) return "远程词库";
    if (n < 1024) return n + " B";
    return (n / 1024).toFixed(1) + " KB";
  }

  function listBlock(title, items) {
    if (!items || !items.length) return "";
    return `<h4>${title}</h4><ul>${items.map((x) => `<li>${escapeHtml(x)}</li>`).join("")}</ul>`;
  }

  function renderCard() {
    const w = currentWord();
    if (!w) {
      els.wordText.textContent = state.bookId ? "没有匹配的单词" : "选择词库开始";
      els.phoneticText.textContent = "";
      els.progressText.textContent = "0 / 0";
      els.detailPane.classList.add("hidden");
      els.enrichedTag.classList.add("hidden");
      els.hintText.textContent = "打开右侧「词库 / 富化」导入词库";
      els.btnMaster.textContent = "标记已掌握";
      return;
    }

    els.progressText.textContent = `${state.index + 1} / ${state.words.length}`;
    els.wordText.textContent = w.word;
    // restart animation
    els.wordText.style.animation = "none";
    void els.wordText.offsetWidth;
    els.wordText.style.animation = "";

    els.phoneticText.textContent = state.revealed && w.phonetic ? w.phonetic : "";
    els.enrichedTag.classList.toggle("hidden", !w.enriched);
    els.posText.textContent = w.pos || "";
    els.definitionText.textContent = w.definition || "";
    els.translationText.textContent = w.translation || "";
    els.examplesBlock.innerHTML = listBlock("举一反三", w.examples);
    els.synonymsBlock.innerHTML = listBlock("近义词", w.synonyms);
    els.antonymsBlock.innerHTML = listBlock("反义词", w.antonyms);
    els.rootBlock.innerHTML = w.root ? `<h4>词根</h4><div>${escapeHtml(w.root)}</div>` : "";

    els.detailPane.classList.toggle("hidden", !state.revealed);
    els.btnReveal.textContent = state.revealed ? "隐藏详情" : "显示详情";
    els.btnMaster.textContent = w.mastered ? "取消掌握" : "标记已掌握";
    els.hintText.textContent = state.revealed
      ? "空格隐藏详情 · ← → 切换 · M 掌握 · E 获取详情"
      : "空格显示详情 · ← → 切换 · M 掌握 · E 获取详情";
    if (!state.enrichingOne) {
      els.btnEnrichOne.textContent = w.enriched ? "重新获取详情" : "获取详情";
    }
    persistWordPosition();
  }

  async function loadWords(keepWordId) {
    if (!state.bookId) {
      state.words = [];
      state.index = 0;
      renderCard();
      els.statsLine.textContent = "尚未选择词库";
      return;
    }
    const params = new URLSearchParams({
      filter: state.filter,
      q: state.query,
      limit: "2000",
    });
    const data = await api(`/api/books/${state.bookId}/words?${params}`);
    const prevId = keepWordId || (currentWord() && currentWord().id) || state.savedWordId || 0;
    state.words = data.items || [];
    if (prevId) {
      const i = state.words.findIndex((w) => w.id === prevId);
      state.index = i >= 0 ? i : 0;
    } else {
      state.index = 0;
    }
    state.revealed = false;
    renderCard();

    const stats = await api(`/api/books/${state.bookId}/stats`);
    els.statsLine.textContent = `全部 ${stats.total} · 未掌握 ${stats.unmastered} · 已掌握 ${stats.mastered} · 已富化 ${stats.enriched}`;
  }

  function move(delta) {
    if (!state.words.length) return;
    state.index = (state.index + delta + state.words.length) % state.words.length;
    state.revealed = false;
    renderCard();
  }

  function toggleReveal() {
    if (!currentWord()) return;
    state.revealed = !state.revealed;
    renderCard();
  }

  async function toggleMastered() {
    const w = currentWord();
    if (!w) return;
    const updated = await api(`/api/words/${w.id}/mastered`, {
      method: "POST",
      body: JSON.stringify({ mastered: !w.mastered }),
    });
    state.words[state.index] = updated;
    if (state.filter !== "all" && ((state.filter === "mastered" && !updated.mastered) || (state.filter === "unmastered" && updated.mastered))) {
      await loadWords();
    } else {
      renderCard();
      const stats = await api(`/api/books/${state.bookId}/stats`);
      els.statsLine.textContent = `全部 ${stats.total} · 未掌握 ${stats.unmastered} · 已掌握 ${stats.mastered} · 已富化 ${stats.enriched}`;
    }
    toast(updated.mastered ? "已标记为掌握" : "已取消掌握");
  }

  async function enrichCurrent() {
    const w = currentWord();
    if (!w) return;
    if (state.enrichingOne) return;
    state.enrichingOne = true;
    const prev = els.btnEnrichOne.textContent;
    els.btnEnrichOne.disabled = true;
    els.btnEnrichOne.textContent = "获取中…";
    toast(`正在请求 Ollama：${w.word}`);
    try {
      const updated = await api(`/api/words/${w.id}/enrich`, {
        method: "POST",
        body: "{}",
      });
      const idx = state.words.findIndex((x) => x.id === w.id);
      if (idx >= 0) state.words[idx] = updated;
      state.revealed = true;
      renderCard();
      if (state.bookId) {
        const stats = await api(`/api/books/${state.bookId}/stats`);
        els.statsLine.textContent = `全部 ${stats.total} · 未掌握 ${stats.unmastered} · 已掌握 ${stats.mastered} · 已富化 ${stats.enriched}`;
      }
      toast(`已更新「${updated.word}」详情`);
    } finally {
      state.enrichingOne = false;
      els.btnEnrichOne.disabled = false;
      els.btnEnrichOne.textContent = prev;
    }
  }

  async function refreshLocalBooks() {
    const books = await api("/api/books");
    const active = books.find((b) => b.id === state.bookId);
    renderList(books, els.localBooks, async (book) => {
      const switched = state.bookId !== book.id;
      state.bookId = book.id;
      if (switched) state.savedWordId = 0;
      await loadWords(switched ? 0 : state.savedWordId);
      persistWordPosition();
      await refreshLocalBooks();
      toast(`已切换到「${book.name}」`);
    }, active && active.name);
  }

  let remoteAll = [];
  async function refreshRemoteBooks(q = "") {
    const books = await api(`/api/remote-books?q=${encodeURIComponent(q)}`);
    remoteAll = books;
    renderList(books.slice(0, 80), els.remoteBooks, async (book) => {
      toast(`正在导入「${book.name}」…`);
      const imported = await api("/api/books/import", {
        method: "POST",
        body: JSON.stringify({ name: book.name }),
      });
      state.bookId = imported.id;
      state.savedWordId = 0;
      await refreshLocalBooks();
      await loadWords(0);
      persistWordPosition();
      toast(`导入完成：${imported.word_count} 词`);
    });
  }

  async function checkOllama() {
    try {
      const st = await api("/api/ollama/status");
      els.ollamaBadge.textContent = st.ok ? `Ollama · ${st.model}` : "Ollama · 离线";
      els.ollamaBadge.className = "badge " + (st.ok ? "ok" : "bad");
    } catch {
      els.ollamaBadge.textContent = "Ollama · 离线";
      els.ollamaBadge.className = "badge bad";
    }
  }

  function formatEnrich(st) {
    return [
      `状态: ${st.message || (st.running ? "running" : "idle")}`,
      `词库 ID: ${st.book_id || "-"}`,
      `当前: ${st.current_word || "-"} (#${st.current_id || "-"})`,
      `成功: ${st.done || 0} · 失败: ${st.failed || 0} · 剩余: ${st.total_remain ?? "-"}`,
      st.last_error ? `最近错误: ${st.last_error}` : "",
      st.started_at ? `开始: ${st.started_at}` : "",
    ].filter(Boolean).join("\n");
  }

  async function pollEnrich() {
    const st = await api("/api/enrich/status");
    els.enrichStatus.textContent = formatEnrich(st);
    if (st.running) {
      if (!state.enrichTimer) {
        state.enrichTimer = setInterval(pollEnrich, 1500);
      }
    } else if (state.enrichTimer) {
      clearInterval(state.enrichTimer);
      state.enrichTimer = null;
      if (state.bookId) await loadWords(currentWord() && currentWord().id);
    }
  }

  function bind() {
    document.querySelectorAll(".chip").forEach((chip) => {
      chip.addEventListener("click", async () => {
        document.querySelectorAll(".chip").forEach((c) => c.classList.remove("active"));
        chip.classList.add("active");
        state.filter = chip.dataset.filter;
        await loadWords();
        persistWordPosition();
      });
    });

    let searchTimer;
    els.searchInput.addEventListener("input", () => {
      clearTimeout(searchTimer);
      searchTimer = setTimeout(async () => {
        state.query = els.searchInput.value.trim();
        await loadWords();
      }, 220);
    });

    els.btnPrev.addEventListener("click", () => move(-1));
    els.btnNext.addEventListener("click", () => move(1));
    els.btnReveal.addEventListener("click", toggleReveal);
    els.btnEnrichOne.addEventListener("click", () => enrichCurrent().catch((e) => toast(e.message)));
    els.btnMaster.addEventListener("click", () => toggleMastered().catch((e) => toast(e.message)));
    els.flashcard.addEventListener("click", (e) => {
      if (e.target.closest("a,button")) return;
      toggleReveal();
    });

    els.btnPanel.addEventListener("click", () => { els.panel.hidden = false; });
    els.btnClosePanel.addEventListener("click", () => { els.panel.hidden = true; });
    els.panel.addEventListener("click", (e) => {
      if (e.target === els.panel) els.panel.hidden = true;
    });

    let remoteTimer;
    els.remoteSearch.addEventListener("input", () => {
      clearTimeout(remoteTimer);
      remoteTimer = setTimeout(() => {
        refreshRemoteBooks(els.remoteSearch.value.trim()).catch((e) => toast(e.message));
      }, 250);
    });

    els.btnEnrichStart.addEventListener("click", async () => {
      if (!state.bookId) return toast("请先选择本地词库");
      try {
        await api("/api/enrich/start", {
          method: "POST",
          body: JSON.stringify({ book_id: state.bookId }),
        });
        toast("已开始循环富化");
        await pollEnrich();
      } catch (e) {
        toast(e.message);
      }
    });
    els.btnEnrichStop.addEventListener("click", async () => {
      await api("/api/enrich/stop", { method: "POST", body: "{}" });
      toast("已请求终止");
      await pollEnrich();
    });

    window.addEventListener("keydown", (e) => {
      if (typeof window.__cijView === "function" && window.__cijView() !== "words") return;
      const tag = (e.target && e.target.tagName) || "";
      if (tag === "INPUT" || tag === "TEXTAREA" || e.target.isContentEditable) return;
      if (e.code === "ArrowLeft") {
        e.preventDefault();
        move(-1);
      } else if (e.code === "ArrowRight") {
        e.preventDefault();
        move(1);
      } else if (e.code === "Space") {
        e.preventDefault();
        toggleReveal();
      } else if (e.key === "m" || e.key === "M") {
        e.preventDefault();
        toggleMastered().catch((err) => toast(err.message));
      } else if (e.key === "e" || e.key === "E") {
        e.preventDefault();
        enrichCurrent().catch((err) => toast(err.message));
      }
    });
  }

  async function init() {
    bind();
    window.addEventListener("pagehide", () => {
      try {
        navigator.sendBeacon(
          "/api/preferences",
          new Blob([JSON.stringify(prefsPayload())], { type: "application/json" }),
        );
      } catch (_) { /* ignore */ }
    });
    try {
      const prefs = await api("/api/preferences");
      state.bookId = Number(prefs.book_id || 0);
      state.savedWordId = Number(prefs.word_id || 0);
      state.filter = prefs.filter || "all";
      applyFilterChips();
    } catch (e) {
      toast("读取进度失败：" + e.message);
    }
    await checkOllama();
    await refreshLocalBooks().catch((e) => toast(e.message));
    await loadWords(state.savedWordId || 0).catch((e) => toast(e.message));
    refreshRemoteBooks().catch(() => {
      els.remoteBooks.innerHTML = `<button class="book-item" disabled>远程词库加载失败（可稍后重试）</button>`;
    });
    pollEnrich().catch(() => {});
    setInterval(checkOllama, 15000);
  }

  init();
})();
