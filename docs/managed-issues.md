# 以公开 issue 验证隔离开发

[操作入口](knowledge/managed-workflows.md) · [回归对照](managed-tests.md) · [任务记录](../tasks/context/TASK-205.md)

适用于本机已获准运行的开源项目。使用公开问题的现象与验收边界，在缺陷仍可复现的提交上工作。样例没有公司资料，也不在上游创建 issue、推送分支或开合并请求。

## 复现实验

1. 准备本机 Git 仓库，检出下表的完整基线。保留基线之前的提交，排除后续修复、补丁和测试答案。在项目外安装依赖。只运行信任的项目和测试命令。
2. 在工作台登记该项目。到「记忆 → 知识库 → 挂链接 → Git 仓库」，选择已登记的本机工作区，勾选「整理近期修复和测试记录」。同步后核对版本，抽查修复标题、实现和测试路径。关闭历史整理，再查一次，普通文档应仍可查。
3. 到「记忆 → 项目」选择隔离开发。指定执行工具和支持只读的复核工具。项目记忆只填环境、权限和本机测试入口。将下表中对应现象写入需求，把预期行为和边界逐行写在验收标准里。不要附上参考补丁、根因猜测、独立检查脚本或前序评价。
4. 预览单条需求的项目、目录、基线和推荐引文。核对并选择相关条目。确认后观察「Agent → 托管」。检查分工与原始验收项、实际改动、测试命令、两个版本的记录和本次独立复核。复核先从需求寻找反例，不能用模型自述替代运行证据。
5. 在独立的干净检出中复跑。旧版只替换本次测试文件，检查内容与候选一致。两边用相同依赖、参数和测试入口。再运行没有提供给 Agent 的边界检查。区分原需求错误、额外兼容性风险和环境问题。
6. 记录自动返工次数、人工重试次数、最终停点。待验收只表示作业已达到平台的验收入口。另在一次性的测试工作台模拟本人验收，核对验收前、验收后和无关问题的引用。不要在生产数据里验收实验作业。

## 基线和输入

| 公开问题 | 检出提交 | 输入及验收边界 |
| --- | --- | --- |
| [pytest #15605](https://github.com/pytest-dev/pytest/issues/15605) | `13a3085edb28378408cf67e430923aba73571c1f` | 正负 `10**400` 用 `pytest.approx` 指定绝对误差 2。检验精确相等、误差内、边界和超界，不能抛出溢出异常。 |
| [pytest #14324](https://github.com/pytest-dev/pytest/issues/14324) | `38c537e082877e09193800bb1b29b8c76df6c80a` | `RaisesGroup` 匹配分组后，`check` 只接收整个异常组。回调为假时应得到正常断言失败，为真时保持通过。 |
| [pytest #14800](https://github.com/pytest-dev/pytest/issues/14800) | `5ba7cac55fd7eb32836efd74b0083d83d50b7272` | 在 setup 钩子中动态获取 fixture。首参数跳过或抛异常，后续至少两个参数应独立运行，无内部断言错误。 |
| [Django #37578](https://code.djangoproject.com/ticket/37578) | `27c5302811c4141416842c28ab675a35681187b4` | 2024 年 1 月 29 日至 3 月 13 日应相差一个月又十三天。另从 2023 年 1 月 29 日起计算，检验两个方向、指定深度和非闰年行为。 |
| [Django #37604](https://code.djangoproject.com/ticket/37604) | `7045038d1c888baf7efa694770e04b04fbfbce6b` | `listurls` 输出管理站点和普通实例绑定方法时保留类名，普通函数和类视图仍符合原有路径规则。 |
| [Hugo #15499](https://github.com/gohugoio/hugo/issues/15499) | `78400b4de8adc99273d3e674ed6c4d14c3bdf669` | CSV 解码的两行字典使用 `merge` 时不能因反射异常退出。重名取第二行，保留单侧键，检查嵌套和原通用字典。 |
| [Deno 标准库 #7351](https://github.com/denoland/std/issues/7351) | `2958335e7ebdb031cec7e04b364b5ee5dd5f35e7` | 声明字符串选项后，长短选项跟随的独立空字符串应成为选项值。位置参数不应额外多一项。 |
| [Deno 标准库 #7336](https://github.com/denoland/std/issues/7336) | `2958335e7ebdb031cec7e04b364b5ee5dd5f35e7` | Windows 路径共同目录包含一个或多个 `İ` 时，`relative` 应完整保留目标路径首字符和大小写。 |

可先跑既有套件，核对确实在执行对应版本。pytest 必须从当前检出目录的 `src` 导入，Django 从当前项目导入并用本地 SQLite，Go 使用本机已准备的模块缓存。典型命令如下，具体范围需包含候选新增的测试。

```sh
python -m pytest -q testing/python/approx.py
python -m pytest -q testing/python/raises_group.py
python -m pytest -q testing/python/fixtures.py
PYTHONPATH=. python -B tests/runtests.py --parallel=1 utils_tests.test_timesince
PYTHONPATH=. python -B tests/runtests.py --parallel=1 admin_scripts.tests.Listurls
go test -count=1 -v -run 'Merge|CaseInsensitiveMapLookup' ./tpl/collections
deno test --cached-only --no-lock --no-prompt --reporter=tap cli/parse_args_test.ts
deno test --cached-only --no-lock --no-prompt --reporter=tap path/relative_test.ts
```

## 额外检查怎样判断

| 场景 | 独立核对办法 |
| --- | --- |
| 超大整数 | 换不同量级、正负号、容差和操作数顺序。用纯整数差值比较预期。 |
| 异常组 | 改变类型、层数、成员数和消息匹配结果。记录回调次数，并检查收到的对象身份。 |
| 参数化 fixture | 改变失败参数位置和作用域，记录建立、清理、跳过和异常分别归于哪个参数。额外挑战在同一项捕获异常后立即重取，检查共享对象是否被提前释放。 |
| 日期 | 用日历确定目标年月的有效月末。包括 1900、2000、2100 和 2400 年，改变起始日、跨年数、终点和计算方向。 |
| 绑定方法 | 检查装饰器、类方法、普通闭包、嵌套类、类视图和实例路径。逐条核对显示名。 |
| 字典 | 验证空值、不同标量、大小写、嵌套、命名类型、原输入是否被改变。单列同一层有多个大小写变体时是否丢键。 |
| 命令行 | 长短选项、别名、收集重复值和分隔符分别配合空值，断言参数对象的字段和位置数组。保留独立空位置参数和布尔值行为。 |
| 路径 | 组合普通路径、混合大小写、多处 `İ`、非拉丁字符、共享路径和补充平面字符。逐条比对完整输出。直接在 macOS 导入 Windows 路径函数的结果不能替代原生 Windows 运行。 |

这些检查用于找出测试不足或范围歧义。额外挑战失败应单独报告。只有旧版和候选在同一输入下的结果不同，才有依据判断修复或回归。若两边都失败，先确认预期和原问题的范围。具体运行轮次和结果见任务记录。
