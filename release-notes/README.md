# Release notes

Each stable release reads its notes from `release-notes/<tag>.md`, such as `release-notes/v0.1.9.md`. Commit the file before pushing the tag; the Release workflow stops when a stable tag has no notes. A prerelease without a file gets GitHub's generated notes and is not announced on Telegram.

Keep the next release's file current: a commit with a user-facing change updates its item in the same commit, so the notes are ready whenever the tag is pushed. A change that cannot name its own commit yet gets its link in the next commit.

The same file becomes the GitHub Release text and the Telegram announcement. Use the [v0.2.0 notes](v0.2.0.md) as the style reference.

- Cover the main features, visible improvements and important fixes. Include platform differences wherever they affect the user's experience.
- Write a flat Markdown list with the most important changes first. Combine related changes by feature or workflow. Describe what changed for the user in plain language and leave implementation details, routine polish, CI, build scripts and documentation to the linked commits.
- Write each item in Chinese as one or two complete sentences ending with `。`. New features and improvements come before fixes, and fixes start with `修复`. Put UI names in `「」` and name the platform first when a change is limited to one, as in `Android……` or `iOS上……`. Do not add spaces between Chinese and Latin letters or digits.
- After the sentences, add a space and the commits as `` [`abb0c2f`](https://github.com/XiaoMengXinX/MyGoolApk/commit/abb0c2f) ``, separated by spaces.

```markdown
- 通知和站内的评论链接会直接定位到对应评论，楼中楼回复会展开所在的评论串。 [`abb0c2f`](https://github.com/XiaoMengXinX/MyGoolApk/commit/abb0c2f)
```

The workflow appends the comparison link to the previous stable release. Telegram shows list items, links, inline code, bold text and headings; other Markdown stays as plain text.
