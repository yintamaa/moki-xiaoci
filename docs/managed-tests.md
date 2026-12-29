# 让托管作业按项目的办法测试

入口在「记忆 → 项目 → 编辑约定」。还没有项目时点「添加项目」。最简单的接法是填「测试流程」。如果能从独立平台读取结果，再加一个只读校验插件。两种方式都保留独立复核和本人验收。[托管作业指南](knowledge/managed-workflows.md)介绍如何挂需求。

## 只填流程就能用

把测试环境、具体操作、通过标准和遇到意外时的处理写在一起。下面是一个可改写的例子。

> 在当前候选目录运行 `python3 -B check.py`。覆盖零、负数和大整数。记录实际命令、退出码、失败输入和报告位置。产品错误可复现时返回反例。依赖缺失、账号未登录、结果不确定时停下并说明，不能用跳过代替通过。

项目还可以展开「定制拆分、执行和复核」。例如要求拆分者先划定兼容范围，执行者先写回归测试，复核者以旧版数据重放。留空的节点沿用默认行为。配置写自然语言即可，无需自己拼模型的 JSON 回复。用户约定不能更改验收状态机、目标目录、审批策略或插件授权。

内部平台已有获准使用的 CLI 或技能时，可以在测试流程里写明名称、环境、项目、如何先查询现有测试、如何防重以及从哪里读报告。不要在项目记忆、测试单号或结果里写密钥、登录链接或原始敏感日志。Git 副本没有推送远端。只能测试远端分支的平台需要先建立能按候选版本取到同一份代码的获准通道。没有这个条件就报告受阻，不能改测主线。

**仅用 Agent 测试记录时，测试依据来自工具会话。** 工作台要求测试和新的只读复核都返回同一版的明确结论。它无法仅凭文字证明内部平台确实通过。如需这一层保证，使用下方独立校验。

## 接入内部测试系统

适用场景是测试系统已经能为本次操作保存结果。用户在「隔离开发」项目里选择平台，挂需求时可填测试单号。「只读报告」核查资料来源，不接代码测试插件。

1. 运维方在 Hub 所在电脑部署一个可直接运行的只读适配器。程序负责用现有登录方式查询系统、校验项目和版本、脱敏。放在工作区和候选目录之外，只允许可信维护者替换。不要配置执行模型输出的脚本。
2. 在项目编辑器展开「怎样接入内部测试平台」，复制该目录对应的绑定名。插件与测试系统共用的项目键、连接名、提供者版本及可执行文件摘要由 Hub 配置控制。示例使用 [verify.py](../integrations/managed-tests/verify.py)，只读本地导出文件，默认不联网。自行修改内容后重新审核并计算 SHA256。
3. 将授权项追加到 Hub 配置的 `workflow_grants`。保留已有配置，按部署方式加载新配置。执行电脑可以与 Hub 分开，插件始终由 Hub 运行。示例内名称、绝对路径和摘要须替换。间隔和斜杠以页面给出的绑定名为准。

```yaml
workflow_grants:
  - binding: managed/workbench/photos
    action: test.verify@1
    provider: local-results@1
    connection: acceptance
    project: photos
    actor: codex
    executable: /opt/moki-checks/verify.py
    sha256: "<64 位小写十六进制摘要>"
```

4. 在「额外核对平台回执」选择对应连接和项目，点「检查配置」。它只检查目录、工具授权和适配器文件，不会执行测试、修改配置、代登录或证明账号可用。保存项目，先用一个隔离样例检查接入。首轮保持「只执行一次」。
5. 已获准的提测工具或导出器应保存作业编号 `run_id`、测试操作编号 `operation`、完整候选提交 `version` 以及测试单号 `reference`。测试 Agent 在开始前就收到这些值。查询原测试优先，系统无法核对是否已受理时不可猜测、重复提交。测试系统不能回传关联字段时，应由可信的适配层保存映射。

执行与测试仍受所选工具的实际权限限制。适配器只负责**读结果**，工作台没有开放网页任意命令、回调网址或默认提测、上传代码、推送分支的权限。接入系统所需的凭据应由现有系统自行保管。只读是执行契约，部署方须给适配器只读账号并限制文件访问。固定摘要不会把任意程序变成沙箱。

## `test.verify@1` 接口

适配器不接收命令行参数。工作目录是适配器所在目录。Hub 仅传递 `PATH` 和 `HOME` 环境变量，通过标准输入给出一个 JSON 对象。字段都是字符串。标准输出必须是一个完整 JSON 对象。一次调用最长 45 秒，输出上限 64 KiB，正常退出码为 0。不要向标准输出写调试日志。

```json
{
  "operation": "managed-example01",
  "action": "test.verify@1",
  "provider": "local-results@1",
  "connection": "acceptance",
  "project": "photos",
  "actor": "codex",
  "args": {
    "run_id": "mj-sample",
    "base": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
    "version": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
    "reference": "CASE-42"
  }
}
```

```json
{
  "status": "pass",
  "operation": "managed-example01",
  "version": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
  "evidence": "CASE-42 · 测试集 17 共 3 项，3 项通过，0 项跳过。报告 R-72。"
}
```

| status | 应何时返回 | 工作台行为 |
| --- | --- | --- |
| `pending` | 权威结果尚未产生 | 保留同一操作编号，约 30 秒后再查询，受本轮时限约束 |
| `pass` | 已核实本轮同一提交的全部必要测试通过 | 转入独立只读复核，仍需本人验收 |
| `rework` | 存在可通过改动修复的明确反例 | 带反例返工，重新固定版本和生成测试操作编号，再次测试。每条作业最多自动返工 2 次 |
| `blocked` | 身份、权限、输入或环境存在问题，结果无法确认 | 停下等待用户处理，保留现有证据 |

`evidence` 为 1 至 5000 字。缺少版本或操作编号、字段重复、跨项目、非零退出、摘要变化及超时均不能通过。修正配置后重查原操作，禁止把重查实现成重新提测。旧授权被替换时，恢复原绑定或按最新项目另挂需求。即使返工没有改变提交，同一份旧回执也不能冒充本次结果。

## 本地导出示例

```sh
python3 -B -m unittest discover -s integrations/managed-tests
shasum -a 256 integrations/managed-tests/verify.py
```

样例适配器读取同目录下的 `results/<version>.<operation>.json`。可信测试系统写入临时文件，再原子改名。文件名只用经校验的提交和操作编号。目录缺失时受阻，文件尚未生成时等待。以下展示文件结构，真实结果必须从测试系统取得。

```json
{
  "run_id": "mj-sample",
  "operation": "managed-example01",
  "connection": "acceptance",
  "project": "photos",
  "version": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
  "reference": "CASE-42",
  "status": "pass",
  "evidence": "CASE-42 · 测试集 17 共 3 项，3 项通过，0 项跳过。报告 R-72。"
}
```

文件与授权链独立于开发 Agent。不要给开发 Agent 写结果目录的权限，也不要从当前候选目录读取校验程序。Windows 上直接配置可执行的适配器，Python 示例的 shebang 仅适用于支持它的系统。Hub 不引入 Python 运行依赖。

## 为什么这样拆分

- [GitHub Actions 元数据](https://docs.github.com/en/actions/reference/workflows-and-actions/metadata-syntax)把动作输入、输出和运行方式分别声明。这里把易变的项目做法交给节点说明，把可执行文件和结果契约交给部署者。
- [Temporal Activities](https://docs.temporal.io/activities)强调活动重试时的幂等性。这里对受理状态不明的测试保留操作编号，自动查询限制为只读。每个真实系统仍要自行保证提测防重。
- 与[工作流插件](workflow-plugins.md)共用授权、摘要核验和本地调用通道。引入其他供应商时，平台协议、系统侧的身份与结果核实留给插件，工作台只处理用户授权、步骤调度和展示。
