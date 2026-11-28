# MyGoolApk

MyGoolApk是一款独立开发的第三方酷安客户端。页面结构、交互和API以官方酷安iOS 16.7.4为基准。

- **技术栈：** 使用Go和[NSGo](https://github.com/nsgo-dev/nsgo)开发，界面采用Material Design 3，通过自有API库[CoolapkApi-Go](https://github.com/XiaoMengXinX/CoolapkApi-Go)连接酷安。
- **跨平台特性：** 各端共用一套Go代码，使用原生控件。窄屏使用底部导航，宽屏使用侧边导航，窗口足够宽时可并排显示列表和详情。
- **平台：** Android（ARM64和AMD64）、iOS、macOS（Apple Silicon和Intel）。

[下载最新版](https://github.com/XiaoMengXinX/MyGoolApk/releases/latest)

## 下载与安装

Android和macOS支持在应用内检查更新。Android请选择对应架构的APK。

| 平台 | 产物 | 说明 |
| --- | --- | --- |
| Android ARM64 | `mygoolapk-<version>-android-arm64.apk` | 适用于`arm64-v8a`设备。 |
| Android AMD64 | `mygoolapk-<version>-android-x64.apk` | 适用于`x86_64`设备和模拟器。 |
| iOS | `mygoolapk-<version>-ios.ipa` | 未签名IPA，请使用设备支持的侧载工具安装，例如TrollStore、AltStore、SideStore或Sideloadly。 |
| macOS | `mygoolapk-<version>-macos-universal.dmg` | 支持Apple Silicon和Intel。使用ad-hoc签名，首次打开可能需要在系统设置中允许运行。 |

Android版可在系统「默认打开」设置里手动关联`coolapk.com`、`www.coolapk.com`和`m.coolapk.com`的HTTPS链接。如果域名已关联到官方酷安，先关闭官方酷安的「打开支持的链接」。

## 本地构建与测试

### 环境要求

- Go版本见[go.mod](go.mod)。
- 构建iOS和macOS版需要macOS与Xcode。
- 构建Android版需要JDK 17及以上、Android SDK Platform 36和Build Tools 36及以上。
- 构建Android AMD64还需要Android NDK，CI使用`27.2.12479018`。本地构建APK未指定签名密钥时使用调试签名。

### 准备依赖目录

`go.mod`通过本地`replace`引用CoolapkApi-Go的`iOS`分支和打过补丁的NSGo `v0.4.0`。克隆前请确认有权读取API库。[CoolapkApi-Go](https://github.com/XiaoMengXinX/CoolapkApi-Go)和[NSGo补丁说明](patches/nsgo/README.md)

```sh
# 从存放项目的父目录开始
git clone --depth 1 --branch iOS https://github.com/XiaoMengXinX/CoolapkApi-Go.git CoolapkApi-Go

mkdir -p coolapk-mygo && cd coolapk-mygo
git clone https://github.com/XiaoMengXinX/MyGoolApk.git app-nsgo

# 应用NSGo补丁
git clone --depth 1 --branch v0.4.0 https://github.com/nsgo-dev/nsgo.git nsgo
git -C nsgo am "$PWD"/app-nsgo/patches/nsgo/*.patch
```

构建Android版前需要重编NSGo的Android运行时。先将`ANDROID_HOME`设为本机Android SDK目录，然后从`coolapk-mygo/`执行：

```sh
sh nsgo/internal/platform/android/runtime/build.sh
```

### 运行测试与构建

```sh
cd app-nsgo

# 运行无头测试
go tool nsgo test ./...

# 按需选择目标平台，安装包输出到dist/releases/
sh scripts/build-android.sh
sh scripts/build.sh -target ios .
sh scripts/build.sh -target macos_universal .
```

Android构建脚本接收NSGo的build选项；覆盖输出目录或签名文件时，请传绝对路径。

构建脚本会写入实际编译时间，供「设置 → 关于」显示。发行流程通过`scripts/build-release.sh`标记为Release，常规构建标记为Debug。直接运行`go tool nsgo build`时，编译时间显示为「未记录」。

Release workflow使用annotated tag的正文作为Release说明。轻量tag沿用GitHub自动生成的说明。

## 安装与使用体验统计

Android、iOS和macOS的正式统计构建默认开启「遥测数据」总开关和两项分类统计，可在「设置 → 隐私与存储」关闭。重新开启总开关时恢复此前的分类选择。首次拆分分类时，两项沿用旧的统计设置。App以数据目录下`telemetry/state.json`中的随机UUID作为安装实例的`distinct_id`。普通覆盖升级保留数据，清除App数据后下次启动生成新UUID。

- Android的App数据可随Auto Backup或设备迁移恢复，卸载重装后若恢复了该文件，会沿用原UUID。[Android Auto Backup](https://developer.android.com/identity/data/autobackup)
- iOS的Application Support随App数据保留。卸载App以释放空间（Offload App）保留数据，删除App会移除数据，备份恢复或设备迁移可能恢复原UUID。侧载工具更换Bundle ID或数据容器时，实例随新容器重新建立。[Apple App存储说明](https://support.apple.com/en-us/108429) · [Apple文件系统说明](https://developer.apple.com/documentation/foundation/using-the-file-system-effectively)
- macOS以当前系统用户的Application Support为准。替换、删除后重新安装`.app`通常沿用该目录，迁移或恢复该目录也会带回原UUID。[Apple Application Support目录](https://developer.apple.com/documentation/foundation/url/applicationsupportdirectory)

备份或迁移如果把同一份App数据复制到两台设备，两端会使用同一个实例UUID，并恢复备份时的统计开关状态。关闭统计会取消相关在途请求并清除待发事件。总开关作用于两类统计，分类开关只作用于对应类别。实例UUID始终保留，此前已被服务端接收的事件仍留在PostHog。若在首次事件送达前关闭安装与活跃统计，清掉的首次事件在再次开启后也不会重建。

### 发行配置与事件

在PostHog EU项目的Project settings中复制Project token（`phc_…`），存入GitHub仓库的Actions secret `POSTHOG_EU_PROJECT_TOKEN`。Release workflow在标签推送时为三端链接该配置，Android还要求配置正式签名。普通`nsgo build`、`nsgo dev`、测试、CI构建和手动触发的Release构建均不启用统计。Secret为空时，发行产物也不启用统计。未启用统计的构建在隐私与存储页显示灰色开关及状态说明。Project token会随正式二进制分发，使用项目的客户端写入凭据；Personal API key和其他管理凭据只用于各自的后台操作。

| 事件 | 记录时机 |
| --- | --- |
| `app_first_seen` | 实例第一次启用统计且App处于前台时记录一次；已有安装升级后也从这里开始观测。 |
| `app_opened` | 以香港时间（UTC+8）午夜为日界线，每天首次前台活跃时记录。当天重启、失焦再回到前台共用当天的记录。连续前台活跃跨日时补记新一天。App版本或build变化后同日再记一条，供版本分布使用。 |
| `app_updated` | 当前App版本与上次观测版本不同时记录，包括回退到旧版本。通过`previous_app_version`和`new_app_version`给出变化。 |
| `app_operation_result` | 使用体验统计。按流程附带`operation`、`result`，有起止时间时附带`duration_ms`。 |

公共字段为`app_version`、`app_build`、`platform`、`os_version`和`cpu_arch`。`app_build`取NSGo的build元数据，使用显式`build_number`或版本字符串。`os_version`在Android读取系统发行版本，在Apple平台使用系统主次版本，读不到时省略。请求发送至`https://eu.i.posthog.com/i/v1/analytics/events`，关闭GeoIP和person profile，仅使用随机实例UUID。

体验统计记录启动后首次加载头条至列表得到内容或最终空结果、失败的时间。登录记录当前登录页尝试的校验成功、失败、超时或退出。搜索记录用户主动提交后初始分类的内容、空结果或失败，联想、翻页和筛选没有独立事件。更新记录手动检查请求和发现新版，Android另外记录下载结果和进入安装器交接阶段。macOS的Sparkle负责显示最终结果，两端都可用`app_updated`确认新版已运行。

App直接使用Capture v1，以便将待发事件保存在磁盘并取消正在进行的请求。每批最多16条，队列最多64条。队列满时优先丢弃旧的体验事件，保留首次事件和正在重试的批次。网络请求超时为10秒，可重试的失败按指数退避并遵守`Retry-After`，每批最多12次尝试。系统报告离线时只记录，活跃且重新联网后继续发送。重试沿用事件UUID和时间，按逐事件结果处理。[Capture v1](https://posthog.com/docs/api/capture-v1) · [PostHog Go SDK](https://posthog.com/docs/libraries/go)

### PostHog Dashboard

报表使用香港时间（UTC+8）按事件的`timestamp`归日。发版后在EU项目的Activity中核对事件、`distinct_id`和属性。[MyGoolApk Dashboard](https://eu.posthog.com/project/373065/dashboard/1160809) · [PostHog Activity](https://posthog.com/docs/activity)

| 指标 | 配置 |
| --- | --- |
| 累计安装实例 | 所有日期的`app_first_seen`用`uniqExact(distinct_id)`去重，统计接入后至少成功上报过首次事件的实例。下载量、实际人数、当前装机量和历史安装量需使用各自的数据来源。 |
| 每日首次观测 | 按`distinct_id`取最早的`app_first_seen`，按香港日期分组计数。老用户首次升级上报也会进入这个指标。 |
| DAU、WAU、MAU | 只选`app_opened`，按所需日、周、月区间分别对`distinct_id`去重。滚动口径用最近1、7、30天的窗口分别去重。 |
| 留存 | 用安装实例的`distinct_id`关联首次`app_first_seen`和后续`app_opened`，按首次观测日期看第1、7和14天回访率。 |
| 活跃版本分布 | 限定活跃时间窗（例如最近7天），每个`distinct_id`选其最新一条`app_opened`的`app_version`，再按版本计数。这样实例在窗口内升级时只进入一个版本。 |
| 关键操作结果 | 按`operation`和`result`汇总`app_operation_result`，按事件UUID去重，并计算有耗时记录的P95。 |

可用PostHog SQL insight直接按`distinct_id`聚合匿名事件。活跃版本分布示例见下方。[PostHog SQL](https://posthog.com/docs/sql) · [PostHog Retention](https://posthog.com/docs/product-analytics/retention)

```sql
SELECT version, count() AS active_installations
FROM (
  SELECT distinct_id, argMax(properties.app_version, timestamp) AS version
  FROM events
  WHERE event = 'app_opened' AND timestamp >= now() - INTERVAL 7 DAY
  GROUP BY distinct_id
)
GROUP BY version
ORDER BY active_installations DESC
```

## 免责声明与许可协议

- 本项目与酷安官方无关联。
- MyGoolApk自有源码采用Apache License 2.0。[LICENSE](LICENSE)
- CoolapkApi-Go的使用与分发授权由其权利人单独授予。
- 仓库中的酷安表情图片版权归原作者或酷安官方所有，仅用于社区内容展示。
