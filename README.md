# 词境 · Go 网页背单词

从 [maimemo-export](https://github.com/busiyiworld/maimemo-export) 拉取词库，本地 SQLite 存储，支持掌握标记、搜索筛选，以及 Ollama 循环富化单词信息。

## 功能

- 从 GitHub `exported/word` + `exported/translation` 导入词库
- 标记已掌握 / 未掌握（跨词库共享）
- Ollama 富化详情跨词库共享（同一单词只富化一次）
- 筛选：全部、未掌握、已掌握
- 搜索单词与释义
- 键盘：`←` / `→` 上一个、下一个；`空格` 显示/隐藏详情；`M` 切换掌握
- 一键循环请求 Ollama：音标、词性、解释、例句、反义词、近义词、词根；可随时终止
- 文章：标题 / 来源链接 / 正文；正文选词解释（可重复覆盖）；自动关联词库中已有单词短语
- 文章逐句解析（含标题）：翻译、重要语法与单词、举一反三例句；可随时停止，单句可重新解析覆盖

## 配置

编辑根目录 `config.json`：

```json
{
  "host": "127.0.0.1",
  "port": 8080,
  "db": "data/words.db",
  "ollama": {
    "base_url": "http://127.0.0.1:11434",
    "model": "qwen2.5:7b"
  }
}
```

也可指定配置文件路径：`go run . -c /path/to/config.json`

## 运行

```bash
# 可选：先启动 Ollama 并拉取模型
# ollama serve
# ollama pull qwen2.5:7b

go run .
```

打开 http://127.0.0.1:8080
