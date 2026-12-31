# TASK-197 确立根目录 Elastic License 2.0 许可并同步双语 README 与知识库

2026-12-31。用户确认项目未来要做付费商业化、不允许他人拿去做商业托管服务，并委托 Agent 在商业友好的源码可用协议中择优落盘根目录 `LICENSE`，同步更新双语 README 与知识库。不发送 IM 或邮件。

## 用户路径

- 访客识别仓库许可 | 从 GitHub 仓库首页右侧栏或 README 首屏徽章查看协议 | 明确看到 Elastic License 2.0 标识并可点击直达根目录 `LICENSE` 全文
- 评估自用与商用边界 | 开发者或企业用户打开 README 许可章节 | 一眼分清个人/团队免费自托管、禁止对外托管 SaaS 与绕过授权校验、商业授权联系途径，以及 6 个 Persona 改编子目录保留 MIT 声明的边界
- 维护者核对知识库与合规 | 查阅 [orca.md](../../docs/knowledge/orca.md) 与仓内子目录许可 | 知识库不再保留“尚未确定根许可”的过期描述，6 个 MIT 子目录原声明保持完整未改动

## 选型与取舍

- 选用 **Elastic License 2.0 (ELv2)**（Source-Available）：相比 PolyForm Noncommercial，ELv2 不阻拦开发者在日常工作电脑上免费自托管试用（利于积累种子用户并向未来的云中继/企业版转化），同时在法律上明确禁止他人将本项目作为托管/SaaS 服务对外提供、禁止绕过未来的授权密钥校验、禁止删除版权与许可声明。
- `LICENSE` 全文采用 Elastic 官方原文以确保 GitHub Licensee 自动识别 `Elastic-2.0`。
- 改编自 `nwverse/persona`（MIT）的 6 个子目录（`internal/extension`、`internal/connector/feishu/persona`、`internal/node/persona`、`internal/node/agyterminal`、`internal/node/agyacp`、`integrations/claude-code`）全部保留原 `LICENSE` 文件，MIT 与根仓库 ELv2 兼容。
- **三端影响判断**：本次仅新增根目录 `LICENSE` 及更新文档，未改动 Web/Hub/Android/iOS 代码，无需重启 Hub 或重发 Android APK。

## 主动复验

- 访客识别仓库许可 | 比对 SPDX 与 Elastic 官方 `ELASTIC-LICENSE-2.0.txt` 原文，发现 SPDX 文本遗留单处 `## No Other Rights` 格式不一致 | 改为严格采用 Elastic 官方原文写入根目录 `LICENSE`，并实测新徽章 URL 返回 HTTP 200 | 在 GitHub GFM API 渲染结果中点击徽章与页脚均指向 `LICENSE` | 通过
- 评估自用与商用边界 | 在中英文 README 分别用 GitHub GFM API 渲染并检查 `**` 残留、双 `<br>` 与相对路径锚点 | 全部本地路径、跨文档锚点与 11 项站点单测通过，GFM 渲染零异常 | 访客可清晰看到自托管允许项、托管 SaaS 与绕过授权禁止项及商业联系入口 | 通过
- 维护者核对知识库与合规 | 逐个读取 6 个 Persona 改编子目录的 `LICENSE` 与源码头，并核对 [orca.md](../../docs/knowledge/orca.md) 中两处旧表述 | 6 个子目录 MIT 声明完整保留未改动，`orca.md` 已同步指向根目录 `LICENSE` 与本任务 | `check-task-history.py` 全量校验 0 问题，不与任何子目录许可冲突 | 通过

## 正式验收

- 访客识别仓库许可 | 根目录 `LICENSE`（Elastic 官方原文）及双语 README 徽章 | `LICENSE`、`README.md`、`README.en.md` | 写入标准 Elastic License 2.0 文本，徽章 HTTP 200 且链接有效 | 避免改动许可正文以保证 GitHub 自动识别，推送后回读远端元数据 | 通过
- 评估自用与商用边界 | GitHub GFM API 渲染与 `unittest discover -s site` 11 项通过 | 双语 README「许可协议 / License」章节 | 明确区分免费自托管、禁止对外托管服务与绕过授权校验、商业授权联系途径与第三方 MIT 声明 | 相对链接、锚点与 GFM 渲染全量校验零告警，三端无代码变更无需重发包 | 通过
- 维护者核对知识库与合规 | 6 处子目录 MIT 文件实读与 `check-task-history.py` 全量通过 | `docs/knowledge/orca.md` 与 6 个子目录 `LICENSE` | 同步清理知识库中“尚未确定根许可”的旧记录，确认 6 处 MIT 声明保留完整 | 保留 MIT 与根 ELv2 兼容边界，不含敏感信息或私人路径 | 通过
