# Release notes

Each stable release reads its notes from `release-notes/<tag>.md`, such as `release-notes/v0.1.9.md`. Commit the file before pushing the tag; the Release workflow stops when a stable tag has no notes. A prerelease without a file gets GitHub's generated notes and is not announced on Telegram.

The same file becomes the GitHub Release text and the Telegram announcement. Write one Markdown list item per user-facing change and link its commits, as in:

```markdown
- 通知里的评论链接会打开对应评论，楼中楼回复会展开所在的评论串。 [`abb0c2f`](https://github.com/XiaoMengXinX/MyGoolApk/commit/abb0c2f)
```

The workflow appends the comparison link to the previous stable release. Telegram shows list items, links, inline code, bold text and headings; other Markdown stays as plain text.
