# StayUp

用 Go + [Wails v3](https://v3.wails.io) + Svelte 5 构建的桌面防休眠小工具：一键让电脑保持清醒。

## 功能

- 一键开始 / 停止防休眠会话
- 时长预设：15 分钟、30 分钟、1 小时、2 小时或无限期
- 跟随 Codex 任务：监听 `~/.codex/sessions` 下的 rollout 日志，Codex 执行任务时自动防休眠，任务结束后自动释放（30 秒宽限），下一个任务再次自动接管；单次任务最长持有 8 小时
- macOS 菜单栏常驻控制：直接在菜单栏选择时长、停止会话或切换屏幕常亮
- 菜单栏实时显示剩余时间；关闭主窗口后窗口隐藏、并从 Dock 消失，应用继续在菜单栏运行，可从菜单重新打开或退出
- 可选“保持屏幕常亮”（阻止屏幕变暗 / 锁定）
- 实时倒计时与进度环，到时自动结束并释放防休眠锁
- 中英文界面：默认跟随系统语言，可在标题栏切换，选择会被记住
- 退出应用时自动释放防休眠状态，不会把电脑“卡”在唤醒状态

> “跟随 Codex”依赖 Codex 写入 rollout 日志的 `task_started` / `task_complete` 事件。
> 这是 Codex 的内部格式，可能随版本变化；解析失败时会退化为不持有休眠锁，而不是一直唤醒。

## 技术栈

- 后端：Go 1.26+，Wails v3
- 前端：Svelte 5（TypeScript）+ Vite
- 跨平台休眠控制：
  - macOS：`caffeinate -i [-d] -w <pid>`
  - Windows：`SetThreadExecutionState`（锁定 OS 线程持续持有）
  - Linux：`systemd-inhibit --what=idle:sleep`

## 开发

前置要求：Go 1.26+、Node.js 20+、[Wails v3 CLI](https://v3.wails.io/getting-started/installation/)。

```bash
# 安装前端依赖
cd frontend && npm install && cd ..

# 开发模式（前后端热重载，Vite 端口 9245）
wails3 dev

# 生产构建 -> bin/stayup
wails3 build

# 打包 macOS .app -> bin/stayup.app
wails3 package
```

## 测试

```bash
go test ./...                 # 后端测试（会真实启动平台防休眠进程）
cd frontend && npm run check  # svelte-check 类型检查
```

## 目录结构

```
main.go               Wails 应用入口与窗口配置
keepawake.go          会话状态、定时器、事件（暴露给前端）
menubar.go            菜单栏图标、原生菜单与实时倒计时
internal/power/       各平台防休眠实现
internal/codexwatch/  监听 Codex rollout 日志，判断任务是否在运行
frontend/src/App.svelte   界面
frontend/src/i18n.ts      中英文文案
frontend/public/style.css 样式
```

## 平台支持

| 平台    | 防系统休眠 | 防屏幕休眠 |
| ------- | ---------- | ---------- |
| macOS   | ✅         | ✅         |
| Windows | ✅         | ✅         |
| Linux   | ✅         | 由桌面环境管理 |
