# MyGoolApk

[![Listed on Awesome NSGo](https://awesomensgo.dev/badge.svg)](https://awesomensgo.dev/apps/mygoolapk)

MyGoolApk是一款独立开发的第三方酷安客户端。页面结构和交互参考官方酷安Android版16.7.4，API参考iOS版16.7.4。

- **技术栈** 使用Go和[NSGo](https://github.com/nsgo-dev/nsgo)开发，界面以Material Design 3为基础，通过自有API库[CoolapkApi-Go](https://github.com/XiaoMengXinX/CoolapkApi-Go)连接酷安。
- **跨平台特性** 各端共用一套Go代码，使用原生控件。窄屏使用底部导航，宽屏使用侧边导航，窗口足够宽时可并排显示列表和详情。
- **平台** Android和Windows（ARM64和x64）、iOS、macOS（Apple Silicon和Intel）。

[下载最新版](https://github.com/XiaoMengXinX/MyGoolApk/releases/latest) | [问题反馈与建议](https://github.com/XiaoMengXinX/MyGoolApk/issues/new/choose) | [更新频道](https://t.me/MyGoolApk) | [反馈群组](https://t.me/fuck_coolapk_chat)

## 外观与布局

iOS 26和macOS 26及以上默认启用Liquid Glass，可在「设置 → 外观」切换。Apple平台默认使用薄荷绿强调色，浅色模式为白底，深色模式为黑底。「外观」中可分别设置强调色和背景色。Android可关闭「跟随系统主题色」后自选颜色。

桌面端可拖动分隔线调整列表与详情栏的宽度，应用会记住设置。

## 下载与安装

Android、macOS和Windows支持在应用内检查更新。请按设备架构选择Android或Windows安装包。

| 平台 | 产物 | 说明 |
| --- | --- | --- |
| Android ARM64 | `mygoolapk-<version>-android-arm64.apk` | 适用于`arm64-v8a`设备。 |
| Android AMD64 | `mygoolapk-<version>-android-x64.apk` | 适用于`x86_64`设备和模拟器。 |
| iOS | `mygoolapk-<version>-ios.ipa` | 未签名IPA，请使用设备支持的侧载工具安装，例如TrollStore、AltStore、SideStore或Sideloadly。 |
| macOS | `mygoolapk-<version>-macos-universal.dmg` | 支持Apple Silicon和Intel。使用ad-hoc签名，首次打开可能需要在系统设置中允许运行。 |
| Windows x64 | `mygoolapk-<version>-windows-x64-setup.exe` | 适用于Intel和AMD的64位Windows。 |
| Windows ARM64 | `mygoolapk-<version>-windows-arm64-setup.exe` | 适用于ARM64 Windows。 |

iOS用户可在SideStore的「浏览 → Sources → +」添加下方源地址，用来安装和更新MyGoolApk正式版。

```text
https://www.coolapk1s.com/sidestore.json
```

Android版可在系统「默认打开」设置里手动关联`coolapk.com`、`www.coolapk.com`和`m.coolapk.com`的HTTPS链接。如果域名已关联到官方酷安，先关闭官方酷安的「打开支持的链接」。

## 本地构建与测试

### 环境要求

- Go版本见[go.mod](go.mod)。
- 构建iOS和macOS版需要macOS与Xcode。
- 构建Android版需要JDK 17及以上、Gradle、Android SDK Platform 35及对应Build Tools。重编NSGo的Android runtime另需SDK Platform 36及Build Tools 36或更新版本。
- 构建Android AMD64还需要Android NDK，CI使用`27.2.12479018`。本地构建APK未指定签名密钥时使用调试签名。

### 准备依赖目录

`go.mod`通过本地`replace`引用[CoolapkApi-Go](https://github.com/XiaoMengXinX/CoolapkApi-Go)的`iOS`分支和NSGo源码，框架补丁的维护方式见[补丁说明](patches/nsgo/README.md)。NSGo使用`go.mod`记录的版本，tag直接检出，伪版本按末尾12位的提交哈希检出。克隆前请确认有权读取API库。

```sh
# 从存放项目的父目录开始
git clone --depth 1 --branch iOS https://github.com/XiaoMengXinX/CoolapkApi-Go.git CoolapkApi-Go

mkdir -p coolapk-mygo && cd coolapk-mygo
git clone https://github.com/XiaoMengXinX/MyGoolApk.git app-nsgo

# 检出go.mod指定的NSGo版本
nsgo_ver=$(awk '$1 == "github.com/nsgo-dev/nsgo" { print $2; exit }' app-nsgo/go.mod)
nsgo_ref=$nsgo_ver
if printf '%s\n' "$nsgo_ver" | grep -Eq '[.-][0-9]{14}-[0-9a-f]{12}$'; then
  nsgo_ref=${nsgo_ver##*-}
fi
git clone --filter=blob:none --no-checkout https://github.com/nsgo-dev/nsgo.git nsgo
git -C nsgo checkout --detach "$nsgo_ref"
# patches/nsgo/有补丁时依次应用
find app-nsgo/patches/nsgo -name '*.patch' | sort | while read -r patch; do
  git -C nsgo am "$PWD/$patch" || break
done
```

NSGo上游预编译的Android运行时落后于Java源码。构建Android版前，将`ANDROID_HOME`设为本机Android SDK目录，在`coolapk-mygo/`重编运行时。

```sh
sh nsgo/internal/platform/android/runtime/build.sh
```

运行时与源码一致后可去掉NSGo的本地`replace`和重编步骤。在NSGo目录用下面三条命令核对，三个哈希相同即为一致。

```sh
runtime=internal/platform/android/runtime
sh "$runtime/build.sh" --print-source-hash
cat "$runtime/source.sha256"
unzip -p "$runtime/classes.jar" META-INF/nsgo-runtime.sha256
```

### PostHog接收备用域名

备用域名通过Cloudflare Tunnel接入Caddy，Caddy再转发到`eu.i.posthog.com`。路由只接收`POST /i/v1/logs`和`POST /i/v1/analytics/events`，校验项目Bearer token，限制请求体为2 MiB，并保留Authorization和gzip请求体。服务端的运行与维护步骤见宿主机的`~/agent.md`。

把该HTTPS origin设为GitHub仓库变量`POSTHOG_INGEST_PROXY`。正式构建优先直连PostHog，在连接失败或遇到常见的拦截响应时尝试备用域名。遥测、手动上传和自动崩溃上报共用这条路径及同一组隐私开关。

### 运行测试与构建

`scripts/build-android.sh`会先编译App的Android原生组件，再打包APK。

```sh
cd app-nsgo

# 运行无头测试
go tool nsgo test ./...

# 按需选择目标平台，安装包输出到dist/releases/
sh scripts/build-android.sh
sh scripts/build.sh -target ios .
sh scripts/build.sh -target macos_universal .
sh scripts/build-release.sh windows
```

Android构建脚本接收NSGo的build选项；覆盖输出目录或签名文件时，请传绝对路径。

构建脚本会写入实际编译时间，供「设置 → 关于」显示。发行流程通过`scripts/build-release.sh`标记为Release，常规构建标记为Debug。直接运行`go tool nsgo build`时，编译时间显示为「未记录」。

正式版的发布说明来自对应的`release-notes/<tag>.md`，例如`release-notes/v0.2.0.md`。预发行版可使用同名文件，缺少文件时由GitHub生成说明。详见[Release note格式](release-notes/README.md)。

## 免责声明与许可协议

- 本项目与酷安官方无关联。
- MyGoolApk自有源码采用Apache License 2.0。[LICENSE](LICENSE)
- CoolapkApi-Go的使用与分发授权由其权利人单独授予。
- 仓库中的酷安表情图片版权归原作者或酷安官方所有，仅用于社区内容展示。
