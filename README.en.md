<div align="center">

<a href="https://yintamaa.github.io/moki-xiaoci/">
  <img src="site/xiaoci.svg" width="80" alt="Moki" />
</a>

# Moki · 小刺

**Your coding agents on desktop, continued seamlessly on mobile.**

A lightweight, self-hosted personal AI workspace and managed agent workbench: dispatch messages, projects, and live terminal sessions to **Codex**, **Claude Code**, **Antigravity**, and more on your computer, then track progress, approve commands, follow up, and review managed deliveries from your phone.

<p>
  <a href="https://github.com/yintamaa/moki-xiaoci/stargazers"><img src="https://img.shields.io/github/stars/yintamaa/moki-xiaoci?style=flat-square&logo=github&color=14624f" alt="GitHub Stars" /></a>
  <a href="https://github.com/yintamaa/moki-xiaoci/releases/latest"><img src="https://img.shields.io/github/v/release/yintamaa/moki-xiaoci?style=flat-square&logo=android&logoColor=white&label=Android&color=28745f" alt="Latest Android Release" /></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.26%2B-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.26+" /></a>
  <a href="docs/knowledge/tech-stack.md"><img src="https://img.shields.io/badge/Self--Hosted-SQLite-7e4429?style=flat-square&logo=sqlite&logoColor=white" alt="Self-Hosted SQLite" /></a>
  <a href="#2-connect-mobile--other-computers"><img src="https://img.shields.io/badge/Platforms-macOS%20%7C%20Linux%20%7C%20Windows%20%7C%20Android%20%7C%20iOS-142f34?style=flat-square" alt="Supported Platforms" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Elastic--2.0-d98a2b?style=flat-square" alt="Elastic License 2.0" /></a>
</p>

<p>
  <a href="README.md">简体中文</a> · <strong>English</strong>
</p>

<p>
  <a href="https://yintamaa.github.io/moki-xiaoci/">Homepage</a> ·
  <a href="https://yintamaa.github.io/moki-xiaoci/#demo">Interactive Demo</a> ·
  <a href="#key-capabilities">Capabilities</a> ·
  <a href="#architecture">Architecture</a> ·
  <a href="#quick-start">Quick Start</a> ·
  <a href="https://github.com/yintamaa/moki-xiaoci/releases/latest/download/life-agent.apk">Android APK</a> ·
  <a href="docs/ios.md">iOS Source</a>
</p>

<br>

<a href="https://yintamaa.github.io/moki-xiaoci/#demo">
  <picture>
    <source media="(prefers-reduced-motion: reduce)" srcset="site/preview.png">
    <img src="docs/assets/moki-tour.gif" width="100%" alt="Moki on desktop and phone: a chat about lost photo filenames becomes a Codex task; a reviewer checks the test command, reads the result, and asks about duplicate names.">
  </picture>
</a>

<sub>Real interface with fictional messages and project data · <a href="https://yintamaa.github.io/moki-xiaoci/moki-tour.mp4">Watch the 26-second tour</a> · <a href="https://yintamaa.github.io/moki-xiaoci/#demo">Step through the screenshots</a> (Chinese)</sub>

</div>

---

## Why Moki?

You already run **Codex**, **Claude Code**, or **Antigravity** in your terminal — until you step away from your desk. Suddenly you cannot see where an agent is stuck, approve a test command, resume a session from another machine, or turn a chat bug report into a task without copy-pasting.

**Moki** is a standalone, self-hosted personal AI workbench. Instead of replacing the coding agents on your machine, it connects them through a lightweight Hub so you can stay in flow across desktop and mobile — or hand entire batches of tasks to an autonomous agent team and review verified deliverables when you return.

## Key Capabilities

<table>
  <tr>
    <td width="50%" valign="top">
      <h3>📱 Seamless Desktop-to-Mobile Continuity</h3>
      Run agents locally while following live tool steps, approving shell/file actions, interrupting, or queuing follow-ups from your phone. Automatically probes and switches across <strong>LAN, Tailscale, and self-hosted HTTPS Relay</strong>.
    </td>
    <td width="50%" valign="top">
      <h3>🤖 Managed Agent Teams &amp; Delivery Board</h3>
      Queue tasks backed by project memory. Agents plan, code inside <strong>isolated Git worktrees</strong>, run custom test adapters, and pass independent read-only review with automatic rework — waiting for your final sign-off on the board.
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>🔌 Multi-Agent Hub &amp; Usage Tracking</h3>
      Unify <strong>Codex, Claude Code, Antigravity (agy), T3 Code, and TRAE CLI</strong> under one workspace with shared model/reasoning-effort pickers, cross-machine token usage, and plan quota snapshots.
    </td>
    <td width="50%" valign="top">
      <h3>🖥️ Live Terminal Session Discovery</h3>
      Press <code>⌘K</code> / <code>Ctrl+K</code> on desktop or open <strong>Sessions</strong> on mobile to find existing CLI sessions across directories. Type directly into supported live sessions and search history across projects.
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>💬 Message-to-Agent Handoff &amp; Daily Focus</h3>
      Optionally connect Feishu/Lark (via LarkAgentX plugin), Discord, or IMAP email to hand chat context straight to an agent. The <strong>Today</strong> home view surfaces pending approvals, priorities, and personal todos.
    </td>
    <td width="50%" valign="top">
      <h3>🏠 Single-Binary Self-Hosting</h3>
      Ships as a single Go binary with an embedded Web UI and SQLite storage — zero heavy services required. Supports hot-reloading node configs and zero-downtime upgrades while keeping your data on your own machines.
    </td>
  </tr>
</table>

---

## Visual Walkthrough

### 1. From a Chat Message to Mobile Approval & Follow-up

> Someone reports that every downloaded photo is saved as `photo.jpg`. Hand off the last 4 messages to Codex on your computer, review the test command from your phone, and ask a follow-up in the exact same thread.

<table>
  <tr>
    <td align="center" width="25%" valign="top">
      <a href="site/tour/dispatch.webp"><img src="site/tour/dispatch.webp" width="100%" alt="Dispatch a chat message to Codex" /></a>
      <br><sub><b>1. Hand off a message</b><br>Pick project, agent &amp; context</sub>
    </td>
    <td align="center" width="25%" valign="top">
      <a href="site/tour/approve.webp"><img src="site/tour/approve.webp" width="100%" alt="Approve or deny a shell command on mobile" /></a>
      <br><sub><b>2. Approve on mobile</b><br>Inspect commands before running</sub>
    </td>
    <td align="center" width="25%" valign="top">
      <a href="site/tour/result.webp"><img src="site/tour/result.webp" width="100%" alt="Inspect test output and summary" /></a>
      <br><sub><b>3. Review results</b><br>Verify test output before committing</sub>
    </td>
    <td align="center" width="25%" valign="top">
      <a href="site/tour/follow.webp"><img src="site/tour/follow.webp" width="100%" alt="Continue the same thread on mobile" /></a>
      <br><sub><b>4. Follow up in place</b><br>Keep context &amp; drafts intact</sub>
    </td>
  </tr>
</table>

### 2. Managed Agent Workflows & Acceptance Board

Configure project conventions and test criteria under **Memory → Projects**, submit 1–8 tasks, and close the tab. Moki drives **Read-Only Planning → Isolated Git Worktree / Report → Custom Test Receipt → Independent Read-Only Review (with auto-rework) → Human Sign-Off**. See the [Managed Workflows Guide](docs/knowledge/managed-workflows.md) and [Custom Test Adapters](docs/managed-tests.md) (Chinese).

<div align="center">
<table>
  <tr>
    <td align="center" width="50%" valign="top">
      <a href="docs/assets/managed-board-android.png"><img src="docs/assets/managed-board-android.png" width="250" alt="Managed workflow board and delivery metrics on Android" /></a>
      <br><sub><b>Delivery Board &amp; Metrics</b> · Track review pass rate, auto-rework, and zero-touch sign-off</sub>
    </td>
    <td align="center" width="50%" valign="top">
      <a href="docs/assets/managed-review-android.png"><img src="docs/assets/managed-review-android.png" width="250" alt="Managed job acceptance details on Android" /></a>
      <br><sub><b>Verification &amp; Sign-Off</b> · Audit acceptance criteria, digests, and test receipts</sub>
    </td>
  </tr>
</table>
</div>

---

## Architecture

```mermaid
flowchart LR
  subgraph Clients["Clients"]
    direction TB
    Web["Web Workbench (Desktop / PWA)"]
    Android["Android App (Native Notifications & Pairing)"]
    iOS["iOS App (Native Pairing & Shared UI)"]
  end

  Net(["LAN Direct · Tailscale<br/>Self-Hosted HTTPS Relay"])

  subgraph Hub["Moki Hub · Go Single Binary + SQLite"]
    direction TB
    Core["Today · Moki Assistant · Memory"]
    Managed["Managed Workflows · Delivery Board"]
    Chat["Chat Connectors (Feishu · Discord · Email)"]
  end

  subgraph Nodes["Execution Nodes · Local & Remote Computers"]
    direction TB
    Work["Isolated Git Worktrees · Native Approvals<br/>Live Terminal Session Discovery"]
    Agents["Codex · Claude Code · Antigravity<br/>T3 Code · TRAE CLI"]
  end

  Clients <--> Net
  Net <--> Hub
  Hub <--> Work
  Work <--> Agents
```

---

## Supported Agent Runtimes

Every runtime declares its capabilities explicitly — Moki never silently downgrades permissions or fakes read-only review roles. See the full [Agent Coverage Matrix](docs/knowledge/agent-coverage.md) for verified evidence and known boundaries.

| Runtime | Chat &amp; Resume | Model &amp; Effort | Step Approvals | Terminal Sessions | Read-Only Review &amp; Planning | Usage / Plan Quota |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: |
| **Codex** (`codex`) | ✅ | ✅ | ✅ | ✅ Discover · Control · Fork | ✅ | ✅ Tokens + Quota |
| **Claude Code** (`claude-code`) | ✅ | ✅ | ✅ | ✅ Discover · Control | ✅ | ✅ Tokens + Cost |
| **Antigravity** (`agy`) | ✅ | ✅ | ⚪ Native CLI | ✅ Discover · ACP Control | ⚪ Execute only | ✅ Quota + Usage |
| **T3 Code** (`t3`) | ✅ | ⚪ Tool default | ⚪ Native | ⚪ Standalone history CLI | ⚪ Execute only | ⚪ Not reported |
| **TRAE CLI** (`traecli`) | 🧪 Pending login verification | ⚪ Tool default | ⚪ Native | ⚪ Standalone history CLI | ⚪ Execute only | 🧪 Output-dependent |

> <sub>Legend: ✅ Supported (per-entry verification tracked in matrix) · ⚪ Deferred to native tool or restricted by capability boundary · 🧪 Requires local sign-in verification</sub>

---

## Quick Start

### 1. Start the Workbench (macOS / Linux)

Install [Git, Make, Go 1.26+ (defaults to Go 1.27.2), Node.js 22, and pnpm 9](docs/knowledge/public-dependencies.md#从空环境构建), and make sure at least one [AI CLI tool](docs/knowledge/public-dependencies.md#按功能选装) works in your terminal. No chat connector or phone is needed to try Moki.

```sh
git clone https://github.com/yintamaa/moki-xiaoci.git
cd moki-xiaoci
make start
```

Once you see `listening`, open **[http://127.0.0.1:7788/#/new](http://127.0.0.1:7788/#/new)** and switch to **EN** in the top-right corner. The first workspace points to this repository inside an isolated Git worktree. Pick a tool and try:

> `How do I start this project? Leave the files unchanged.`

### 2. Connect Mobile & Other Computers

| Platform | How to Get It | Setup Notes |
| :--- | :--- | :--- |
| **Android 8.0+** | [Download Latest APK](https://github.com/yintamaa/moki-xiaoci/releases/latest/download/life-agent.apk) · [Checksums &amp; Archive](https://yintamaa.github.io/moki-xiaoci/#download) | Same Tailscale account pairs with one tap; on LAN, click **Pair device → Generate code**, scan the QR, and confirm the 8 digits |
| **iOS 16+** | [Build from Source (Xcode)](docs/ios.md) · [Web Push / PWA](docs/guide.md#网页推送) | Native pairing bridge &amp; shared workbench UI, or install the mobile web app |
| **Windows x64** | [Portable Local Build](docs/windows.md#从源码构建) | Run `python scripts/windows/bundle.py`, extract to a private NTFS folder, double-click `Start.cmd`, switch to **EN**, and add a project folder |
| **Multiple Computers** | [Multi-Device Setup](docs/pairing.md#把两台电脑和手机连到一起) | Join your primary Hub from another computer, then pick any connected machine and workspace when starting a session |

<details>
<summary><b>Scan to Download Android APK &amp; Upgrading from Life Agent</b></summary>

<br>

<a href="https://yintamaa.github.io/moki-xiaoci/">
  <img src="docs/assets/android-download-qr.png" width="168" alt="Scan with your phone camera to open the Moki download page" />
</a>

- The repository moved from `life-agent` to `moki-xiaoci`. The CLI binary remains `lifeagent` and existing pairings stay intact.
- If **Android 0.6.3 or earlier** cannot check for updates, download the [latest APK](https://yintamaa.github.io/moki-xiaoci/#download) and install it **over** the existing app (do not uninstall first).
- On **iOS**, rebuild with the same signing team and bundle ID.

Links: [Upgrade &amp; Rollback](docs/guide.md#更新工作台) · [APK Checksum &amp; Signing Certificate](https://yintamaa.github.io/moki-xiaoci/#verify) · [Older Releases](https://yintamaa.github.io/moki-xiaoci/#versions)

</details>

<details>
<summary><b>Troubleshooting: Missing AI Tools / Port in Use / Adding Projects</b></summary>

<br>

- **Tool not listed**: Open [Settings → AI tools and projects](http://127.0.0.1:7788/#/settings?setup=agent), verify installation/sign-in on that machine, click **Check again**, and review the directory before choosing **Enable for project**.
- **Open a folder on another computer**. In **New chat**, choose the computer, then **Add workspace → Open from disk**. Browse or paste a path on that computer. Files stay there.
- **Port `7788` already in use**: Check for an existing Moki instance before starting another one.
- **Windows unsigned build**: See the [Windows guide](docs/windows.md) for SHA-256 checks, usage, and rollback.

</details>

---

## Privacy & Permissions

> [!IMPORTANT]
> **Moki stores data on your own computer, and agents inherit their native host permissions.**

- **Local storage & model context**: Messages and workspace state live in a local SQLite database on your Hub. When you hand off a chat to an agent, the selected context is sent to your model provider.
- **Host permissions & approvals**: Agents run with their existing permissions on the execution machine and may access files outside the project directory; approval prompts depend on the tool and settings.
- **Cross-directory session discovery**: Authorized clients can view local session history across directories and interact with supported live sessions by default. Review [session discovery &amp; control](docs/guide.md#外部会话) and [approval settings](docs/guide.md#审批与沙箱) before pairing devices.

---

## Documentation

Most detailed docs are currently in Chinese:

| Area | Guides |
| :--- | :--- |
| **Getting Started &amp; Networking** | [Full Guide](docs/guide.md) · [Pairing &amp; Network Switching](docs/pairing.md) · [Self-Hosted HTTPS Relay](deploy/relay/README.md) · [Android](docs/android.md) · [iOS](docs/ios.md) · [Windows](docs/windows.md) |
| **Managed Teams &amp; Workflows** | [Managed Workflows &amp; Board](docs/knowledge/managed-workflows.md) · [Custom Test Adapters](docs/managed-tests.md) · [Agent Design](docs/design-agents.md) · [Memory &amp; Knowledge](docs/knowledge/memory-dev.md) |
| **Runtimes &amp; Integrations** | [Agent Coverage Matrix](docs/knowledge/agent-coverage.md) · [Chat Integrations](docs/guide.md#渠道) · [Persona Extensions (Feishu)](docs/extensions.md) · [Workflow Plugins](docs/workflow-plugins.md) |
| **Engineering Notes** | [Article Index](docs/tech/README.md) · [How Moki Learns Your Writing Style and When It Leaves the Reply to You](docs/tech/autoreply.md) |
| **Architecture &amp; Contributing** | [Product Roadmap](docs/product-life.md) · [Tech Stack &amp; Packages](docs/knowledge/tech-stack.md) · [Competitive Analysis](docs/competitive-analysis.md) · [Development](docs/guide.md#开发) |

---

## License

This project is licensed under the **[Elastic License 2.0 (ELv2)](LICENSE)** (Source-Available):

- **Allowed**: Free self-hosting, source inspection, and customization on your own machines.
- **Not allowed**: Providing Moki to third parties as a hosted or managed SaaS service, circumventing license-key checks, or removing copyright/license notices.
- **Commercial licensing**: For commercial hosting, OEM distribution, or enterprise licensing and support, please reach out via [GitHub Issues](https://github.com/yintamaa/moki-xiaoci/issues).
- **Third-party notices**: Subdirectories adapted from [nwverse/persona](https://github.com/nwverse/persona) (`internal/extension`, `internal/connector/feishu/persona`, `internal/node/persona`, `internal/node/agyterminal`, `internal/node/agyacp`, `integrations/claude-code`) retain their original MIT `LICENSE` files.

---

<div align="center">

<sub>
  <a href="https://yintamaa.github.io/moki-xiaoci/">Homepage</a> ·
  <a href="https://yintamaa.github.io/moki-xiaoci/#demo">Interactive Demo</a> ·
  <a href="https://github.com/yintamaa/moki-xiaoci/releases">Releases</a> ·
  <a href="LICENSE">License</a> ·
  <a href="https://github.com/yintamaa/moki-xiaoci/issues">Issues</a>
</sub>

</div>
