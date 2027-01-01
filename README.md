# Workdeck

轻量级 Windows 系统托盘 **Jira Cloud + Tempo Cloud v4** 工时管理、任务协作与本地 **MCP 服务** 工具。

基于 **Go + Windows Edge WebView2** 构建，编译后为单个约 **9 MB** 的独立可执行文件，无需安装 Node.js 或庞大的 Electron 运行时，低内存后台常驻。

![Workdeck 本周工时概览](docs/images/02-overview.png)

## 快速开始

1. 前往本仓库 [**Releases**](../../releases) 页面下载最新版的 `Workdeck.exe`。
2. 直接双击运行（支持 Windows 10/11，自动复用系统内置 WebView2 运行时）。
3. 点击关闭按钮时窗口会自动隐藏到系统托盘；**左键** 点击托盘图标唤起主界面，**右键** 打开快捷菜单（打开主界面、快速记一笔、刷新工时、测试提醒、退出）。

> 首次启动如果 Windows SmartScreen 弹出未签名提示，点「更多信息 → 仍要运行」即可。

## 初次配置与 MCP 开关

打开 Workdeck → 点击左侧 **设置**：

![设置页面：Jira & Tempo 连接与 AI MCP](docs/images/01-settings.png)

- **① Jira 与 Tempo 连接**：
  - **Jira 站点地址**：你的 Atlassian Cloud 根域名，例如 `https://your-team.atlassian.net`（仅支持 HTTPS 根域名，不要带 `/jira` 等路径）。
  - **Jira 邮箱**：你的 Atlassian 登录邮箱。
  - **Jira API Token**：前往 Atlassian Account → *Security* → *API tokens* 创建。
  - **Tempo API Token**：前往 Tempo → *Settings* → *API Integration* 创建个人 Token。
- **② 测试连接与安全存储**：点 **测试连接** 确认识别出账号后点 **保存设置**。Token 使用 Windows **DPAPI**（`CryptProtectData`）按当前用户加密存放在 `%APPDATA%\TempoDesk\secrets.json`，不会明文落盘；修改其它设置时 Token 留空会保留原值。
- **③ 本地 MCP 服务开关**：一键启停本机 Streamable HTTP MCP 服务（默认 `http://127.0.0.1:28491/mcp`），支持复制配置与重新同步。
- **④ 实时已连接客户端**：仅在有 AI Agent 实际连入时显示绿色在线徽标（`DELETE /mcp` 立即移除，空闲超过 30 分钟自动淡出）。

## 核心功能

### 1. 本周工时概览与节假日计算

![本周工时概览标注图](docs/images/02-overview.png)

- **① 周次切换与本周进度**：快速切换上下周 / 回到本周 / 刷新，自动按 **中国法定节假日与调休（2025–2027）** 计算本周应填目标工时。
- **② 每日柱状图**：直观展示周一至周日工时与 `7.5h` 目标参考线，法定节假日（如「元旦」）自动标记并从应填天数中剔除。
- **③ 当日明细与一键补满**：展示选中日期的所有工时记录（活跃 Sprint 自动高亮）；工作日右上角提供 **不加班补满（默认 7.5h）**、**加班补满（默认 8.5h）** 和 **`+`** 快速记一笔，法定节假日与周末仅保留 **`+`** 手动录入。

### 2. 快速填报工时

![记工时弹窗标注图](docs/images/03-logwork.png)

- **① 关联任务**：支持在任务与 Epic 中搜索选择，也支持手工输入单号。
- **② 刻度吸附滑块**：`0.5h – 5h` 均匀刻度吸附，右上角支持直接输入自定义小时数。
- **③ 一键补满**：自动计算当日剩余工时，一键填入 **不加班补满** 或 **加班补满** 时长；支持 `Ctrl+↵` 快速提交。

### 3. Jira 任务与 Epic 管理

![我的任务列表标注图](docs/images/04-tasks.png)

- **① `+ 新建`**：直接打开新建 Jira 任务弹窗（旁边可切换 `任务` / `Epic` 双视图）。
- **② 搜索与独立筛选**：支持按单号/标题搜索，`任务`（`未完成` / `全部` / `置顶`）与 `Epic`（`全部` / `置顶`）各自保持独立筛选状态。
- **③ 行内操作**：活跃 Sprint 自动加底色标识；点击状态可直接流转（完成时若缺少预期工时或必填字段会自动弹窗补全并一次提交），右侧支持 **置顶**、打开 **评论 / 工时 / 附件** 弹窗与直接 **记工时**。

### 4. 新建 Jira 任务

![新建任务弹窗标注图](docs/images/05-create-issue.png)

- **① 项目、类型与预期工时**：自动记住上次选择的项目与类型，支持在创建时同步填写预期工时与必填任务属性。
- **② Epic 与智能 Sprint 推荐**：支持关联 Epic；Sprint 下拉框优先推荐你近期参与的「当前进行中 / 下一期」迭代（Create Screen 未挂对应字段时自动回退补齐）。
- **③ 描述与创建**：描述支持 Markdown 自动转 Jira ADF，默认指派给自己，支持 `Ctrl+↵` 快速提交。

### 5. 任务协作：评论、工时、附件与字段

![富文本评论弹窗标注图](docs/images/06-comments.png)

- **① 状态流转与「字段」入口**：顶部可直接切换任务状态，点 **字段** 打开统一编辑弹窗。
- **② `评论 | 工时 | 附件` 三标签切换**：弹窗顶部一键切换评论、单任务工时明细与文件附件，实时显示数量。
- **③ 所见即所得编辑器**：基于 TipTap，粘贴 Markdown 自动转换，支持粘贴/上传截图并点击放大预览，支持新增、编辑、行内删除与 **展开编辑**。

![单任务工时明细标注图](docs/images/08-issue-worklogs.png)

- **① 单任务进度与补记**：汇总当前任务累计已记工时与预期工时进度，支持直接 **`+ 记一笔`**。
- **② 完整工时明细**：按时间倒序查看该任务全部工时记录，悬停即可编辑或删除。

![统一字段与规划编辑弹窗标注图](docs/images/09-edit-fields.png)

- **① 一站式属性与规划编辑**：在 **字段** 弹窗内集中修改任务标题、Epic、Sprint、预期工时及常用 Jira 字段。
- **② 按需提交保存**：仅提交实际修改过的项，保存后列表与当前窗口状态即时同步。

![通用文件附件管理标注图](docs/images/07-attachments.png)

- **① 拖拽 / 选择上传**：支持任意类型文件（PDF、Word、日志、压缩包、图片等），单文件最大 **50 MB**。
- **② 附件列表**：图片点击直接灯箱预览，其它文件点击下载（保留中文文件名）；悬停支持下载与行内 **确认删除**。

### 6. 内置本地 MCP 服务（21 个工具）

在 **设置 → AI 与 MCP** 开启后，Workdeck 会自动检测并安全合并 Windows 与 WSL2 环境中已安装的 **4 类客户端**（不覆盖你原有的其他 MCP 配置）：

| 客户端 | Windows 配置路径 | WSL2 配置路径 |
| :--- | :--- | :--- |
| **Antigravity (`agy`)** | `~/.gemini/config/mcp_config.json` | `~/.gemini/config/mcp_config.json` |
| **Codex** | `~/.codex/config.toml` | `~/.codex/config.toml` |
| **OpenCode** | `~/.config/opencode/opencode.json(c)` | `~/.config/opencode/opencode.json(c)` |
| **Copilot** | `%APPDATA%\Code\User\mcp.json` / `~/.copilot/mcp-config.json` | `~/.vscode-server/data/User/mcp.json` / `~/.copilot/mcp-config.json` |

- **21 个带标准 `annotations` 的工具**：
  - **工时（Tempo）**：`get_week_worklogs`、`get_issue_worklogs`、`log_work`、`update_worklog`、`delete_worklog`
  - **任务与创建（Jira）**：`list_my_issues`、`get_issue`、`get_create_meta`、`get_recommended_sprints`、`create_issue`
  - **字段与状态**：`get_issue_edit_fields`、`update_issue_fields`、`get_issue_transitions`、`transition_issue`
  - **评论（Markdown 自动转 ADF）**：`list_issue_comments`、`add_issue_comment`、`update_issue_comment`、`delete_issue_comment`
  - **通用附件（最高 50 MB，自动兼容 WSL2 路径）**：`list_issue_attachments`、`upload_issue_attachment`、`delete_issue_attachment`
- **权限说明**：读操作均标记 `readOnlyHint: true`，删除操作标记 `destructiveHint: true`。Workdeck 不会私自修改各客户端权限白名单；如需全工具免弹窗，可在对应 Agent 侧一次性添加：
  - **Antigravity**：`permissions.allow` 添加 `"mcp(workdeck/*)"`
  - **Codex**：`[mcp_servers.workdeck]` 下添加 `default_tools_approval_mode = "approve"`
  - **OpenCode**：`permission` 添加 `"workdeck_*": "allow"`
  - **VS Code Copilot**：首次弹窗选择信任该服务全部工具

## 从源码构建

需要 Go 1.26+ 与 Node.js 20+：

```bash
npm ci
npm run typecheck   # 前端 TypeScript 检查
npm test            # 前端 Vitest 单元测试
go test ./...       # Go 后端单元测试
npm run build:win   # 构建前端并交叉编译单文件 release/Workdeck.exe
```

## 自动发布 Release

仓库已配置 [release.yml](.github/workflows/release.yml)。推送 `v*` 标签后，GitHub Actions 会自动执行前后端检查、打包干净的 `Workdeck.exe` 并发布 GitHub Release：

```bash
git tag v1.0.1
git push origin v1.0.1
```
