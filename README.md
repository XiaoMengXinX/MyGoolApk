<p align="center">
<picture>
<source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/banner-dark.webp">
<img src="docs/screenshots/banner.webp" alt="MyGoolApk">
</picture>
</p>

<p align="center"><b>原生界面的第三方酷安客户端</b></p>

<p align="center">
<a href="https://github.com/XiaoMengXinX/MyGoolApk/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/XiaoMengXinX/MyGoolApk?style=flat-square&color=159A6C&label=Release&logo=github&logoColor=white"></a>
<a href="https://github.com/XiaoMengXinX/MyGoolApk/releases"><img alt="Downloads" src="https://img.shields.io/github/downloads/XiaoMengXinX/MyGoolApk/total?style=flat-square&color=159A6C&label=Downloads"></a>
<a href="https://t.me/MyGoolApk"><img alt="Telegram" src="https://img.shields.io/badge/Telegram-MyGoolApk-159A6C?style=flat-square&logo=telegram&logoColor=white"></a>
<a href="LICENSE"><img alt="License Apache-2.0" src="https://img.shields.io/badge/License-Apache--2.0-159A6C?style=flat-square"></a>
</p>

<p align="center">
<a href="https://awesomensgo.dev/apps/mygoolapk"><img alt="Listed on Awesome NSGo" src="https://awesomensgo.dev/badge.svg"></a>
</p>

<p align="center">
<a href="https://github.com/XiaoMengXinX/MyGoolApk/releases/latest">下载</a> ｜ <a href="https://github.com/XiaoMengXinX/MyGoolApk/issues/new/choose">问题反馈</a> ｜ <a href="https://t.me/MyGoolApk">更新频道</a> ｜ <a href="https://t.me/fuck_coolapk_chat">反馈群组</a>
</p>

## 浏览与发现

首页、数码和发现显示官方酷安的频道和内容，首页频道可以排序和隐藏。数码页可以查榜单、找机型，机型页提供评分、参数、点评和讨论。应用只做社区功能，不含应用市场。

<p align="center">
<picture>
<source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/browse-dark.webp">
<img src="docs/screenshots/browse.webp" alt="iOS版的首页、数码和机型评分">
</picture>
</p>

<p align="center"><sub>iOS：首页、数码、机型评分</sub></p>

## 阅读、AI总结与看图

较长的帖子会显示AI总结。登录后优先使用酷安官方AI助手，其他情况由`coolapk1s`生成，也可以接入自己的OpenAI兼容服务。Markdown正文用原生控件排版，支持表格和代码块。

评论区支持楼中楼、酷安表情和多种排序，从通知点进来会直接定位到那条评论。酷图按瀑布流排列，看图支持双指缩放、实况照片和保存原图，Android 14及以上、iOS和macOS可以显示HDR。

<p align="center">
<picture>
<source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/reading-dark.webp">
<img src="docs/screenshots/reading.webp" alt="Android版带AI总结的图文、评论区和酷图">
</picture>
</p>

<p align="center"><sub>Android：图文与AI总结、评论区、酷图</sub></p>

## 平板与桌面

窗口足够宽时，列表和帖子并排显示，分隔线可以拖动。打开「多列布局」后，信息流改为瀑布流，最多四列。桌面端支持键盘快捷键、右键菜单和触控板翻页。

<p align="center">
<picture>
<source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/wide-dark.webp">
<img src="docs/screenshots/wide.webp" alt="iPad上并排显示首页和帖子">
</picture>
</p>

<p align="center"><sub>iPad：左侧列表，右侧帖子</sub></p>

<p align="center">
<picture>
<source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/desktop-dark.webp">
<img src="docs/screenshots/desktop.webp" alt="macOS版的四列瀑布流首页">
</picture>
</p>

<p align="center"><sub>macOS：多列瀑布流</sub></p>

## 更多功能

- **外观**：可设置深色模式、主题色和字号。iOS 26和macOS 26及以上支持Liquid Glass，Android支持悬浮底栏，Android 12及以上还支持系统动态取色和毛玻璃。
- **互动**：发动态、图文和评论，参与投票和问答，收发私信，查看通知，草稿自动保存。
- **账号**：支持多账号切换。未登录也能浏览，并在本机关注和收藏。
- **屏蔽**：按关键词、用户和话题屏蔽内容，规则可存在本机或酷安账号。
- **备份**：导出和恢复本地数据、设置和草稿，也可以导入c001apk的备份。

## 下载安装

前往[Releases](https://github.com/XiaoMengXinX/MyGoolApk/releases/latest)，按设备选择安装包。

| 平台 | 系统要求 | 安装包 |
| --- | --- | --- |
| Android | Android 9及以上 | 手机选以`android-arm64.apk`结尾的文件，x86_64设备和模拟器选`android-x64.apk` |
| iOS | iOS 15及以上 | `ios.ipa`，未签名，需要侧载 |
| macOS | macOS 13及以上 | `macos-universal.dmg` |
| Windows | 64位系统 | 多数电脑选`windows-x64-setup.exe`，ARM设备选`windows-arm64-setup.exe` |

- **更新**：Android、macOS和Windows可以在「设置 → 关于」检查更新。
- **iOS**：可以用SideStore、AltStore、TrollStore或Sideloadly安装。使用SideStore时，在「浏览 → Sources → +」添加下面的源，之后可直接安装和更新。

  ```text
  https://www.coolapk1s.com/sidestore.json
  ```

- **macOS**：首次打开如被系统拦截，在「系统设置 → 隐私与安全性」中允许运行。
- **用Android版打开酷安链接**：先在系统设置里关闭官方酷安的「打开支持的链接」，再到MyGoolApk的「默认打开」中添加酷安域名。

## 问题反馈

遇到问题请提交[Issue](https://github.com/XiaoMengXinX/MyGoolApk/issues/new/choose)，并附上「设置 → 诊断与反馈」生成的回执码。提交前请看[反馈说明](.github/CONTRIBUTING.md)。

正式版会发送匿名使用统计，并在崩溃后上传崩溃日志，两者都可以在「设置 → 隐私」关闭。关闭「遥测数据」后，诊断日志只能导出为文件，不能上传生成回执码。

## 说明与许可

- 本项目与酷安官方无关联，酷安的名称、商标和服务内容归其权利人所有。仓库中的酷安表情图片版权归原作者或酷安官方所有，仅用于展示社区内容。
- 界面使用[NSGo](https://github.com/nsgo-dev/nsgo)开发，自有源码采用[Apache License 2.0](LICENSE)。
- 所依赖的API库CoolapkApi-Go为闭源仓库，其使用与分发须经权利人单独授权，因此目前无法自行从源码构建。维护者请看[构建文档](docs/BUILDING.md)。
