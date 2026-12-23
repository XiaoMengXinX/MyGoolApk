# MyGoolApk-MCP

这个命令复用MyGoolApk的`internal/backend/live`，通过CoolapkApi-Go以游客身份查询酷安公开内容。安装、工具列表、客户端配置和Docker部署见[发布仓库](https://github.com/XiaoMengXinX/MyGoolApk-MCP)。

## 本地构建

按[准备依赖目录](../../docs/BUILDING.md#准备依赖目录)配置工作区，在MyGoolApk仓库根目录执行以下命令。

```sh
go build -o mygoolapk-mcp ./cmd/mygoolapk-mcp
./mygoolapk-mcp -version
```

默认版本为`dev`。发布时用`-ldflags "-X main.version=<version>"`注入版本号。服务端独立于NSGo运行时，可设置`CGO_ENABLED=0`交叉编译。

使用`v0.1.0`等符合SemVer的版本号构建时，服务默认每24小时在后台检查一次GitHub Releases。加上`-no-update-check`可关闭自动检查。所有构建均可用`-check-update`或MCP工具`check_update`手动查询最新正式版。

默认使用stdio，日志写入stderr。用`-http 127.0.0.1:18765`开启Streamable HTTP，端点为`/mcp`，Bearer token取自`MYGOOLAPK_MCP_TOKEN`或数据目录里的`http-token`。用`-data`指定独立的游客数据目录。
