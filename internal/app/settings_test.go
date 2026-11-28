package app

import (
	"testing"
	"time"
)

func TestPrivacySettingsShowDisabledStatisticsInDevelopment(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	settle(app)
	app.WaitFor("role:radio 系统", time.Second)
	app.Press("role:radio 深色")
	if !app.Find("role:radio 深色").Props.Checked {
		t.Fatal("dark appearance should be selected")
	}
	if shows(app, "role:switch 安装与活跃统计") {
		t.Fatal("statistics switch is visible on the main settings page")
	}
	app.Press("role:button 隐私与存储")
	app.WaitFor("text:当前版本未启用统计。", time.Second)
	for _, name := range []string{"遥测数据", "安装与活跃统计", "使用体验统计"} {
		props := app.Find("role:switch " + name).Props
		if !props.Disabled || props.Checked {
			t.Fatalf("%s should be off and disabled in this build", name)
		}
	}
	app.Find("role:switch 保存本机浏览历史")
	app.Find("role:button 清理图片缓存")
	app.WaitFor("text:0 B", time.Second)
	app.Press("role:button 图片缓存上限")
	if !app.WaitFor("role:radio 500 MB", time.Second).Props.Checked {
		t.Fatal("the default image cache limit should be 500 MB")
	}
	app.Press("role:radio 250 MB")
	app.WaitFor("text:250 MB", time.Second)
}

func TestAboutSettingsOpensGitHubRepository(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	settle(app)
	app.Press("role:button 关于")
	app.WaitFor("text:编译时间", time.Second)
	app.Find("text:Build")
	app.Find("text:构建类型")
	app.Press("role:button GitHub 仓库")
	if len(app.OpenedURLs) != 1 || app.OpenedURLs[0] != "https://github.com/XiaoMengXinX/MyGoolApk" {
		t.Fatalf("unexpected repository link: %v", app.OpenedURLs)
	}
}
