<div align="center">

<a href="https://yintamaa.github.io/moki-xiaoci/">
  <img src="site/xiaoci.svg" width="80" alt="小刺 Moki" />
</a>

# 小刺 · Moki

**电脑上的 Agent，手机上接着聊。**

轻量、自托管的个人 AI 协同工作台与 Agent 托管平台：把消息、项目与终端会话交给电脑上的 **Codex**、**Claude Code**、**Antigravity** 等工具，用手机随时看进度、审批命令、继续追问或验收托管交付。

<p>
  <a href="https://github.com/yintamaa/moki-xiaoci/stargazers"><img src="https://img.shields.io/github/stars/yintamaa/moki-xiaoci?style=flat-square&logo=github&color=14624f" alt="GitHub Stars" /></a>
  <a href="https://github.com/yintamaa/moki-xiaoci/releases/latest"><img src="https://img.shields.io/github/v/release/yintamaa/moki-xiaoci?style=flat-square&logo=android&logoColor=white&label=Android&color=28745f" alt="Latest Android Release" /></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.26%2B-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.26+" /></a>
  <a href="docs/knowledge/tech-stack.md"><img src="https://img.shields.io/badge/Self--Hosted-SQLite-7e4429?style=flat-square&logo=sqlite&logoColor=white" alt="Self-Hosted SQLite" /></a>
  <a href="#2-多平台客户端与配对"><img src="https://img.shields.io/badge/Platforms-macOS%20%7C%20Linux%20%7C%20Windows%20%7C%20Android%20%7C%20iOS-142f34?style=flat-square" alt="Supported Platforms" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Elastic--2.0-d98a2b?style=flat-square" alt="Elastic License 2.0" /></a>
</p>

<p>
  <strong>简体中文</strong> · <a href="README.en.md">English</a>
</p>

<p>
  <a href="https://yintamaa.github.io/moki-xiaoci/">项目主页</a> ·
  <a href="https://yintamaa.github.io/moki-xiaoci/#demo">交互演示</a> ·
  <a href="#核心能力">核心能力</a> ·
  <a href="#系统架构">系统架构</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="https://github.com/yintamaa/moki-xiaoci/releases/latest/download/life-agent.apk">Android 下载</a> ·
  <a href="docs/ios.md">iOS 源码</a>
</p>

<br>

<a href="https://yintamaa.github.io/moki-xiaoci/#demo">
  <picture>
    <source media="(prefers-reduced-motion: reduce)" srcset="site/preview.png">
    <img src="docs/assets/moki-tour.gif" width="100%" alt="小刺工作台演示：把群里反馈的相册下载问题交给 Codex，在手机上核对测试命令，查看结果，并追问同名文件如何处理。">
  </picture>
</a>

<sub>截图使用示例数据 · <a href="https://yintamaa.github.io/moki-xiaoci/moki-tour.mp4">观看 26 秒演示视频</a> · <a href="https://yintamaa.github.io/moki-xiaoci/#demo">分步交互演示</a></sub>

</div>

---

## 为什么是小刺？

你可能已经在电脑终端里用上了 **Codex**、**Claude Code** 或 **Antigravity**，但一离开工位，工作流就断了：看不见 Agent 卡在哪一步、没法批准一条测试命令、换一台电脑找不到上下文、群里抛来一个 bug 还得切回终端手动复制。

**小刺（Moki）** 是一个独立运行、开箱即用的个人 AI 协同工作台。它不替代你本机的编程 Agent，而是把它们统一接入同一个自托管 Hub，让你在桌面与手机之间无缝接力，甚至把整批需求交给 Agent 团队自动推进到可验收。

## 核心能力

<table>
  <tr>
    <td width="50%" valign="top">
      <h3>📱 离开电脑也能继续协作</h3>
      任务跑在你自己的电脑上，手机随时看实时工具步骤、逐条审批 Shell 与文件操作、随时插话或排队追问。支持<strong>局域网、Tailscale 与自建公网中继</strong>三路自动探测与换网。
    </td>
    <td width="50%" valign="top">
      <h3>🤖 Agent 团队托管与成果看板</h3>
      基于项目记忆批量挂需求，Agent 团队在<strong>隔离 Git Worktree</strong> 中自主规划、编码、运行定制测试，并由独立只读 Agent 复核与自动返工；你只需回到看板核对差异与证据并验收。
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>🔌 多工具统一调度与用量总览</h3>
      一套工作台接入 <strong>Codex、Claude Code、Antigravity (agy)、T3 Code、TRAE CLI</strong>，集中切换模型与思考等级，统一追踪跨机 Token 消耗与套餐余量。
    </td>
    <td width="50%" valign="top">
      <h3>🖥️ 终端原会话发现与直连</h3>
      电脑按 <code>⌘K</code> / <code>Ctrl+K</code>、手机点「会话」，直接找回本机各目录已打开的终端会话；支持控制通道的在线窗口可原地续聊，历史记录跨项目全文检索。
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>💬 从消息派活与每日聚焦</h3>
      按需接入飞书（LarkAgentX 插件）、Discord、邮件等渠道，把群消息带上最近上下文一键交给指定项目和工具；「今天」首页收拢待审批、今日重点与个人待办。
    </td>
    <td width="50%" valign="top">
      <h3>🏠 轻量自托管，零重型依赖</h3>
      Go 单二进制内嵌 Web 工作台 + SQLite 本地存储，无需安装另一套协同平台。支持节点配置热加载与运行中平滑更新，数据和凭据始终留在你自己的设备上。
    </td>
  </tr>
</table>

---

## 场景一览

### 1. 从一条群消息到手机审批与追问

> 群里有人反馈“下载的照片都叫 `photo.jpg`”。带上最近 4 条消息交给电脑上的 Codex，出门后在手机上核对测试命令并继续追问同名处理——全过程沿用同一条会话。

<table>
  <tr>
    <td align="center" width="25%" valign="top">
      <a href="site/tour/dispatch.webp"><img src="site/tour/dispatch.webp" width="100%" alt="派发任务：带上最近消息交给 Codex" /></a>
      <br><sub><b>1. 从消息派活</b><br>选项目、工具与上下文条数</sub>
    </td>
    <td align="center" width="25%" valign="top">
      <a href="site/tour/approve.webp"><img src="site/tour/approve.webp" width="100%" alt="手机审批：核对测试命令后允许或拒绝" /></a>
      <br><sub><b>2. 手机核对审批</b><br>查看完整命令，允许或拒绝</sub>
    </td>
    <td align="center" width="25%" valign="top">
      <a href="site/tour/result.webp"><img src="site/tour/result.webp" width="100%" alt="查看结果：测试通过且尚未提交" /></a>
      <br><sub><b>3. 确认执行结果</b><br>核对改动摘要与测试输出</sub>
    </td>
    <td align="center" width="25%" valign="top">
      <a href="site/tour/follow.webp"><img src="site/tour/follow.webp" width="100%" alt="接着追问：沿用原线程继续对话" /></a>
      <br><sub><b>4. 原线程继续追问</b><br>无缝衔接上下文，不丢草稿</sub>
    </td>
  </tr>
</table>

### 2. 把需求托管给 Agent 团队，回来直接验收

在「记忆 → 项目」录入项目约定与测试流程，批量挂上 1–8 条需求后即可关闭页面。团队按 **只读规划 → 隔离开发 / 只读报告 → 定制测试回执 → 独立只读复核（不通过自动返工）→ 待验收** 自动推进，最终在「Agent → 托管」核对代码差异、测试记录与近 7/30 天成果指标。详见 [托管作业指南](docs/knowledge/managed-workflows.md) 与 [定制测试节点](docs/managed-tests.md)。

<div align="center">
<table>
  <tr>
    <td align="center" width="50%" valign="top">
      <a href="docs/assets/managed-board-android.png"><img src="docs/assets/managed-board-android.png" width="250" alt="手机端托管看板与成果统计" /></a>
      <br><sub><b>托管看板与成果统计</b> · 追踪复核通过率、自动返工与零介入验收</sub>
    </td>
    <td align="center" width="50%" valign="top">
      <a href="docs/assets/managed-review-android.png"><img src="docs/assets/managed-review-android.png" width="250" alt="手机端作业详情与验收证据" /></a>
      <br><sub><b>交付证据与本人验收</b> · 逐条核对验收标准、摘要与测试回执</sub>
    </td>
  </tr>
</table>
</div>

---

## 系统架构

```mermaid
flowchart LR
  subgraph Clients["多端工作台"]
    direction TB
    Web["Web 工作台（桌面 / PWA）"]
    Android["Android App（原生通知与配对）"]
    iOS["iOS App（原生配对与共享页）"]
  end

  Net(["局域网直连 · Tailscale<br/>自建 HTTPS 中继"])

  subgraph Hub["Moki Hub · Go 单二进制 + SQLite"]
    direction TB
    Core["今天 · 小刺主会话 · 长期记忆"]
    Managed["托管作业引擎 · 成果看板"]
    Chat["渠道连接器（飞书 · Discord · 邮件）"]
  end

  subgraph Nodes["执行节点 · 本机 / 多台电脑"]
    direction TB
    Work["隔离 Git Worktree · 原生审批<br/>终端原会话发现与直连"]
    Agents["Codex · Claude Code · Antigravity<br/>T3 Code · TRAE CLI"]
  end

  Clients <--> Net
  Net <--> Hub
  Hub <--> Work
  Work <--> Agents
```

---

## 支持的 Agent 运行时

所有运行时均按统一能力声明接入，不静默降级权限或伪造只读角色。完整实测证据与已知限制见 [Agent 接入与验收表](docs/knowledge/agent-coverage.md)。

| 运行时 | 普通会话与续聊 | 模型与思考等级 | 工作台逐步审批 | 终端原会话 | 只读复核与托管规划 | 用量 / 套餐额度 |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: |
| **Codex** (`codex`) | ✅ | ✅ | ✅ | ✅ 发现 · 直连 · 分支 | ✅ | ✅ Token + 额度 |
| **Claude Code** (`claude-code`) | ✅ | ✅ | ✅ | ✅ 发现 · 直连 | ✅ | ✅ Token + 费用 |
| **Antigravity** (`agy`) | ✅ | ✅ | ⚪ 原生终端 | ✅ 发现 · ACP 直连 | ⚪ 仅执行 | ✅ 额度 + 用量 |
| **T3 Code** (`t3`) | ✅ | ⚪ 沿用原工具 | ⚪ 原生 | ⚪ 独立历史命令 | ⚪ 仅执行 | ⚪ 暂不支持 |
| **TRAE CLI** (`traecli`) | 🧪 待登录复验 | ⚪ 沿用原工具 | ⚪ 原生 | ⚪ 独立历史命令 | ⚪ 仅执行 | 🧪 视输出字段 |

> <sub>图例：✅ 已支持（各入口验收进度见接入表） · ⚪ 沿用原工具或按能力边界不开放 · 🧪 需本机登录后复验</sub>

---

## 快速开始

### 1. 在电脑上启动（macOS / Linux）

准备 [Git、Make、Go 1.26+（默认构建 Go 1.27.2）、Node.js 22、pnpm 9](docs/knowledge/public-dependencies.md#从空环境构建)，并确认至少一个 [AI 工具](docs/knowledge/public-dependencies.md#按功能选装) 已在终端登录可用。试用无需先接入消息渠道或手机。

```sh
git clone https://github.com/yintamaa/moki-xiaoci.git
cd moki-xiaoci
make start
```

看到 `listening` 后，在浏览器打开 **[http://127.0.0.1:7788/#/new](http://127.0.0.1:7788/#/new)**。首次默认选中当前仓库并在独立 Git 工作树中运行，选好工具发一句：

> `概括这个项目的启动步骤，不要改文件`

### 2. 多平台客户端与配对

| 平台 | 获取方式 | 连接与说明 |
| :--- | :--- | :--- |
| **Android 8.0+** | [下载最新正式版 APK](https://github.com/yintamaa/moki-xiaoci/releases/latest/download/life-agent.apk) · [校验与历史版](https://yintamaa.github.io/moki-xiaoci/#download) | 同 Tailscale 账号可直接选电脑「确认连接」；局域网在电脑点「设备配对 → 生成配对码」扫码并核对 8 位确认码 |
| **iOS 16+** | [Xcode 源码安装指南](docs/ios.md) · [iPhone 网页推送](docs/guide.md#网页推送) | 原生配对、跨网选路与共享工作台；也可直接通过 Safari 添加到主屏幕使用 |
| **Windows x64** | [本机构建原生解压包](docs/windows.md#从源码构建) | 仓库根目录运行 `python scripts/windows/bundle.py`，解压至专用 NTFS 目录后双击 `Start.cmd` |
| **多台电脑联机** | [把两台电脑和手机连到一起](docs/pairing.md#把两台电脑和手机连到一起) | 在另一台电脑点左上角名称 →「加入工作台」；新建会话时按需选择执行电脑和目录，已授权设备免逐次审批 |

<details>
<summary><b>扫码下载 Android 正式版与旧版（Life Agent）升级</b></summary>

<br>

<a href="https://yintamaa.github.io/moki-xiaoci/">
  <img src="docs/assets/android-download-qr.png" width="168" alt="用手机系统相机扫码打开小刺官网" />
</a>

用手机系统相机扫码打开官网下载安装；安装完成后，在 App 内扫描电脑生成的配对码即可连接。

- 仓库已从 `life-agent` 更名为 `moki-xiaoci`，命令行仍为 `lifeagent`，已有设备无需重新配对。
- Android **0.6.3 及更早版本**若查不到更新，请[下载新版 APK](https://yintamaa.github.io/moki-xiaoci/#download)，打开后选择「**更新**」以保留配对，不要先卸载。
- iOS 请沿用原签名团队与应用标识覆盖安装。

相关入口：[电脑更新与回退](docs/guide.md#更新工作台) · [Android 检查更新](docs/android.md#检查更新) · [iOS 检查更新](docs/ios.md#检查更新) · [签名证书与历史版本](https://yintamaa.github.io/moki-xiaoci/#verify)

</details>

<details>
<summary><b>常见问题：看不到 AI 工具 / 端口占用 / 添加自己的项目</b></summary>

<br>

- **没看到已安装的 AI 工具**：点「管理工具」或打开 [设置 → AI 工具与项目](http://127.0.0.1:7788/#/settings?setup=agent)，核对安装与登录状态后点「重新检查」；显示「可启用」时确认目录并点「在此项目启用」。详见 [发现和启用运行工具](docs/guide.md#发现和启用运行工具)。
- **给任意目录或另一台电脑派活**：点「新建会话 → 选择工作区」切换执行电脑，点「添加工作区 → 从磁盘打开」选用这台电脑上的已有目录，也可以新建项目。详见 [新建会话选择工作区](docs/guide.md#新建会话选择工作区)。
- **端口占用、首次配置或本机测试包**：见 [源码首次启动](docs/guide.md#源码首次启动) 与 [本机测试包](docs/guide.md#本机测试包)。
- **Windows 未签名测试包说明**：首次启动后在「设置 → AI 工具与项目」添加文件夹，完整步骤与回退见 [Windows 指南](docs/windows.md)。

</details>

---

## 隐私与权限边界

> [!IMPORTANT]
> **数据保存在你的自托管工作台上，工具权限沿用本机实际配置。**

- **消息与上下文**：聊天记录本地存储在 SQLite 中；当你手动把消息交给 Agent 时，所选上下文会发送给对应的模型服务商。
- **本机权限与审批**：Agent 沿用执行电脑上的工具权限设置，可能访问项目外文件；哪些操作触发审批取决于底层工具与工作台配置。
- **外部会话可见范围**：新工作台默认向已授权客户端展示本机其他目录的会话与历史，支持控制通道的在线窗口可直接续聊。配对其他设备前，请先核对 [发现与控制范围](docs/guide.md#外部会话) 与 [审批与沙箱](docs/guide.md#审批与沙箱)。

---

## 文档导航

| 主题 | 文档入口 |
| :--- | :--- |
| **上手与多端连接** | [完整使用指南](docs/guide.md) · [设备配对与换网](docs/pairing.md) · [自建 HTTPS 中继](deploy/relay/README.md) · [Android](docs/android.md) · [iOS](docs/ios.md) · [Windows](docs/windows.md) |
| **Agent 团队与托管** | [项目记忆与托管作业](docs/knowledge/managed-workflows.md) · [定制测试节点](docs/managed-tests.md) · [小刺主会话](docs/design-agents.md#36-小刺常驻主会话) · [团队与工作流](docs/design-agents.md#39-常驻-agent团队与工作流) · [记忆与知识库](docs/knowledge/memory-dev.md) |
| **运行时与工具能力** | [各工具接入与验收表](docs/knowledge/agent-coverage.md) · [Agent 协同与节点预设](docs/guide.md#agent-协同) · [T3 与 TRAE 边界](docs/guide.md#t3-code-和-trae-cli) · [独立历史读取](docs/pd/history.md) |
| **消息渠道与扩展** | [接入渠道与验证范围](docs/guide.md#渠道) · [找回飞书（LarkAgentX）](docs/extensions.md#找回飞书) · [消息规则与确认回复](docs/design-agents.md#310-消息规则与确认回复) · [工作流插件](docs/workflow-plugins.md) |
| **技术文档** | [技术文章目录](docs/tech/README.md) · [Persona 的消息托管与语气模仿](docs/tech/persona-replies.md) |
| **设计、对比与开发** | [产品规划](docs/product-life.md) · [技术栈与能力包](docs/knowledge/tech-stack.md) · [同类项目对比](docs/competitive-analysis.md) · [飞书项目与 GitHub 交付](docs/knowledge/meego-delivery.md) · [参与开发](docs/guide.md#开发) |

---

## 许可协议

本项目采用 **[Elastic License 2.0 (ELv2)](LICENSE)**（Source-Available 源码可用协议）：

- **允许**：个人与团队免费自托管、查看源码、在自有设备上使用与定制。
- **禁止**：将本项目作为托管服务 / SaaS 对外提供给第三方、绕过授权校验机制，或移除版权与许可声明。
- **商业授权**：如需对外商业托管、定制分发或企业级授权与支持，请通过 [GitHub Issues](https://github.com/yintamaa/moki-xiaoci/issues) 联系维护者。
- **第三方声明**：仓内适配自 [nwverse/persona](https://github.com/nwverse/persona) 的协议与插件子目录（`internal/extension`、`internal/connector/feishu/persona`、`internal/node/persona`、`internal/node/agyterminal`、`internal/node/agyacp`、`integrations/claude-code`）继续保留各目录原有的 MIT 许可声明。

---

<div align="center">

<sub>
  <a href="https://yintamaa.github.io/moki-xiaoci/">官网</a> ·
  <a href="https://yintamaa.github.io/moki-xiaoci/#demo">交互演示</a> ·
  <a href="https://github.com/yintamaa/moki-xiaoci/releases">版本发布</a> ·
  <a href="LICENSE">许可协议</a> ·
  <a href="https://github.com/yintamaa/moki-xiaoci/issues">问题反馈</a>
</sub>

</div>
