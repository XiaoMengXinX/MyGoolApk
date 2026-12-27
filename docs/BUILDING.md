# 构建与测试

本文面向维护者。构建需要私有仓库CoolapkApi-Go的读取权限。

## 环境要求

- Go版本见[go.mod](../go.mod)。
- 构建iOS和macOS版需要macOS与Xcode。
- 构建Android版需要JDK 17及以上、Gradle、Android SDK Platform 35及对应Build Tools。重编NSGo的Android runtime另需SDK Platform 36及Build Tools 36或更新版本。
- 构建Android AMD64还需要Android NDK，CI使用`27.2.12479018`。本地构建APK未指定签名密钥时使用调试签名。

## 准备依赖目录

`go.mod`通过本地`replace`引用[CoolapkApi-Go](https://github.com/XiaoMengXinX/CoolapkApi-Go)的`iOS`分支和NSGo源码，框架补丁的维护方式见[补丁说明](../patches/nsgo/README.md)。NSGo使用`go.mod`记录的版本，tag直接检出，伪版本按末尾12位的提交哈希检出。克隆前请确认有权读取API库。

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

## 运行测试与构建

`scripts/build-android.sh`会先编译App的Android原生组件，再打包APK。

```sh
cd app-nsgo

# 运行无头测试
go tool nsgo test ./...

# 按需选择目标平台，安装包输出到dist/releases/
sh scripts/build-android.sh
sh scripts/build.sh -target ios .
sh scripts/build.sh -target macos_universal -sign - .
sh scripts/build-release.sh windows
```

Android构建脚本接收NSGo的build选项；覆盖输出目录或签名文件时，请传绝对路径。

构建脚本会写入实际编译时间，供「设置 → 关于」显示。发行流程通过`scripts/build-release.sh`标记为Release，常规构建标记为Debug。直接运行`go tool nsgo build`时，编译时间显示为「未记录」。

正式版的发布说明来自对应的`release-notes/<tag>.md`，例如`release-notes/v0.2.0.md`。预发行版可使用同名文件，缺少文件时由GitHub生成说明。详见[Release note格式](../release-notes/README.md)。

## 遥测备用地址

GitHub仓库变量`POSTHOG_INGEST_PROXY`指定PostHog接收地址的备用HTTPS origin。正式构建优先直连PostHog，连接失败或遇到常见的拦截响应时改用备用地址。遥测、手动上传和自动崩溃上报共用这条路径及同一组隐私开关。
