# Persona 的消息托管与语气模仿

同事说「谢谢你呀，辛苦了」，你平时会回「不客气呀～」还是「不客气。」？这两句意思相同，换个语气就行。假如他接着说「就按这个办」，这时即使只回两个字「收到」，也可能让人以为你同意了。

我觉得 Persona 最值得借鉴的设计，是把**谁来回答、用什么口吻、谁有权发出**分开处理。聊天记录能提供措辞的依据，发送权限要另外检查。

本文沿用小刺调研飞书托管时的 [Persona 源码快照][snapshot]（`d977ed8e5c`）。访客等待和「本人视角」取自稍后的 `69126c0289`。文中的模型输出来自小刺的合成对话实验。

## 收件箱分身和访客代答

| 场景 | [收件箱里的 AI 分身][inbox] | [LarkAgentX 的访客代答][guest] |
| --- | --- | --- |
| 谁在用 | 本人打开分身，处理收件箱里需要关注的事项 | 本人开启访客功能，指定哪些人可以向助手提问 |
| 触发方式 | 按事项开处理会话，后续消息和本人的补充回到同一件事里 | 获准访客在私聊里用命令前缀或真正的 @ 提及唤起。接收普通私信或群聊提问需要另行设置 |
| 输出 | 以本人第一人称拟稿，默认等本人确认，也可以把判断交还本人 | 以 AI 身份回答，带代答标识，回复落在原请求或原话题 |

分身可以用「我」写草稿，程序另行决定能否自动发送。它先[保存建议][persist]，再[核对版本和内容][auto]。涉及本人决策、附带文档修改，或没通过语气、隐私检查的建议都留给本人。要自动发送一条纯文字回复，还得匹配[长期授权][grant]中的渠道（`larkcli`）、身份（`bot`）、场景（`inbox_reply`）和聊天范围。

在[撤销授权的测试][revoke]里，第一份草稿发给了模拟连接器，撤销后生成的第二份仍保留在收件箱，等本人决定。同一发件人对同一条来信[只有一次自动发送机会][once]，改写草稿不会重置次数。

访客代答默认关闭。开启后，[观察模式][review]（`shadow`）只记草稿，逐条确认（`all_confirm`）每次等本人批准，自动模式（`auto`）检查问题和答案，按设置再让模型复核。**逐条确认时，访客可能先收到一条[请稍等的提示][hold]。** 想安静地看效果，应该选观察模式。

## 本人接手的时机

假如你正在开会，希望空下来时能自己回消息，可以把[首次代答等待][pace]从默认的 0 秒调到 15 分钟。期间访客补充的几条消息会合成一次请求。如果你先回了，助手会取消这一轮自动代答，进入一段静默期。

如果等到 15 分钟还没动静，助手开始处理。只有 AI 真正发出答复，后续追问才可以跳过首次等待，草稿和「请稍等」都不算。这个分界也决定了怎样理解「已读」。还在等你时，[检测到本人已读][pace-read]可以取消代答。进入连续代答后，你可能只是在旁边看，[已读不会打断它][pace-tests]，亲自发言仍会让助手停下来。

那你已经批准的草稿呢？我用模拟连接器试了两遍。访客在私聊里引用一条旧消息提问，助手先回「请稍等」。如果我在同一个聊天里回了另一件事，批准的草稿仍能发出。如果我直接回了访客引用的那一串消息，助手就不再补一句。原来[发送前先检查同一条引用链上有没有本人答复][quote-check]，再看草稿能否跳过静默期。

## 拟稿时的语气选择

回到收件箱分身。Persona 在拟稿前挑选例句和措辞规则，跟当前任务一起交给模型，无需微调模型。语气卡是一组可编辑的表达习惯和示例。[隔离的访客会话拿不到这些卡][surfaces]。收件箱通过可见性检查后，程序按[以下顺序][chain]选择参考材料。

1. **指定会话或联系人有专属语气卡**，直接用卡，会话优先。这时连历史例句都不用取。
2. **没有专属卡，且有至少 3 条合格的本人发言**，用这些例句。[取样范围][limits]最多回看 30 天，目标取 8 条。归档里显示「我」还不够，程序还会对照[发送记录][ledger]排除代写内容。读取记录失败时放弃本次个性化，避免模型反复模仿自己的回复。
3. **不足 3 条**，保留可用例句，再找这个聊天或联系人的沟通偏好。仍缺资料时才按场合、渠道、使用入口和受众匹配通用卡。英文技术沟通还有后备模板。[各分支的对照测试][chain-tests]也覆盖了明确禁用卡片和隐私拒绝。

这里的「3 条」和判断熟人的「3 天」很容易混淆。假设你今天第一次和一名同事私聊，亲手写了 3 句不同的话。它们可以供下一条草稿参考，但这只算 1 个活跃日。

[场合判断][signals]要确认是内部私聊或不超过 10 人的内部小群，且近 30 天里本人至少有 3 天发言，才归为熟人。内外部范围不明时按公开、正式场合处理。收件箱里的群消息通常缺少人数，不能仅凭聊得多就判作熟人小群。

例句有时会写着「周五我来发版」。[拟稿提示][prompt]允许模型模仿句长、称呼、标点和正式程度，禁止沿用里面的日期、人物和承诺。这条指令有助于减少误用，发送前仍要检查本轮消息和授权。

## 语气卡的证据

你可能希望助理给你汇报时先说结论，自己给熟人回消息却常用「好哒」。把这两种偏好放在一起，助理可能会用你的口头禅给你写日报。[可选的「人设」扩展][cards]把「对我」「我的语气·熟人」「我的语气·正式」分成三张卡，安装后还要由本人启动。

「对我」从你给助理的指示、纠正和肯定里找规律。同一天对同一件事连说几次，[只计算当天最强的一条证据][weight]。明确说「以后都这样」比一次表扬更有分量，旧证据的权重每 90 天减半。

两张对外的卡从本人写给别人的话里取样。扩展[过滤有代写标记的回复、转发和疑似粘贴的长文][clean]，替换已知姓名、日期等信息，把熟人场合和正式场合分开。程序统计句长、标点、语气词和表情，模型再归纳习惯。

比如模型说「回熟人时爱用波浪号」，程序会在**同一场合**的样本里[核对它引用的原话][quotes]。找不到引文，建议就留在观察列表。找到引文也只说明出现过，还得由本人判断这是不是习惯。写进卡里的新例句还有一道[防照抄检查][copies]。文本规范化后，整句与样本相同，或有连续 10 个字符相同，都会被筛掉。

扩展还[预留约一成样本][sample]做盲测。本人可以并排看两张卡对同一问题的回答，也可以在留出的原话和新生成的句子中辨认自己写的那句。保存要经本人确认。这样即使模型挑中了一句很像你的玩笑，你仍有机会把它从日常规则里删掉。

## 从改稿中分辨语气和承诺

假设草稿写着「收到，我今天帮你改完」，你删到只剩「收到」。如果系统把这次修改理解成偏爱短句，下次它仍可能回复「今晚改好」。字数更少，擅自许下的承诺还在。

Persona 开启记忆整理后，用[四类规则][edits]分析符合条件的本人改稿。下表是示意，实际用例见[分类与撤销测试][edits-test]。

| 本人的修改 | 去向 |
| --- | --- |
| 把「已经完成」改成「还没完成」 | 纠正事实或颠倒的原意，留作脱敏回归样例 |
| 删去主动揽下的工作 | 形成关于行动边界的候选规则，供本人确认 |
| 补上刚拿到的文档链接 | 视为新增信息，跳过语气学习 |
| 多次把正式长句改成口语短句 | 同一聊天或联系人、同一语言至少积累两次合格修改，才可能提出沟通偏好，等本人确认 |

经本人批准的沟通偏好，会在例句不足时供拟稿参考。它和本人指定的专属语气卡有不同的优先级。

较新版 LarkAgentX 还把这个思路用在起草之前。可选的[「本人视角」][perspective]先要求模型判断该直接答、追问、拒绝、保持沉默，还是交给本人，再考虑双方关系和措辞。它默认关闭，只用于 `/agent` 和受信任发送人的请求，[隔离的访客对话不带这段提示][perspective-test]，也不会由此获得发送授权。

## 小刺的单会话方案

小刺按聊天分别保存偏好和托管授权，避免把私聊里的称呼带到项目群。代价是换到一个新群时，别处积累的习惯帮不上忙。[起草时][inputs]从来信之前的 30 天里最多取 8 条本人例句，另取 24 小时内最多 6 条消息交代上下文。如果手写了语气要求，起草时优先使用它，省去额外例句，仍保留近期上下文。

[小刺的一次隔离实验][experiment]用 Codex CLI 0.180.0 处理同一条合成来信「谢谢你呀，辛苦了」。提供「好哒～」「多谢呀」「收到啦😊」三条例句时，草稿是「不客气呀～」。改为手写正式短句后，草稿变成「不客气。」。这能说明输入会影响措辞，不能据此估算对真实用户的模仿准确率。

小刺用[五项计分][habits]记录长短、敬语、句末标点、表情和语气词的变化。观察模式拿草稿和本人实际回复比较，确认模式用收到成功回执的本人改稿。历史试拟和自动代发都不更新分数。用三次修改实际调用 `Habits.Learn`，句末标点这一项的结果如下。

| 修改 | 累计分数 | 下一轮的偏好摘要 |
| --- | ---: | --- |
| 「收到。」改成「收到」 | −1 | 暂无 |
| 「好的。」改成「好的」 | −2 | 句末少用标点 |
| 「谢谢」改成「谢谢。」 | −1 | 暂无 |

这套计分能解释一个句号为什么消失，判断不了删掉一句话是否为了拒绝承诺。小刺把[自动回复][compose]限制在少量社交用语。来信和草稿都要符合本地规则，再单独调用一次模型复核，这次不附语气卡和额外例句。对「就按这个办」回「收到」，即使起草模型判为礼貌回应，也会在[本地检查][guard-test]中被拦下，留给本人决定。

最后一步由 [Hub][dispatch] 重新核对授权、会话和消息版本。只有成功记录「发送中」，插件才能投递带 AI 代答标识的正文。回执不明时暂停，等本人核对。

想看看它学得像不像，在已接入的飞书聊天里打开[托管回复 → 观察学习 → 试拟最近一次回复](../knowledge/feishu-replies.md)。试拟先藏起当时的本人回复，生成后再对照，避免把答案当成例句。我会先看它有没有替我答应一件事，再看句末那个「呀」用得对不对。

[返回技术文档目录](README.md) · [本地复验记录](../../tasks/context/TASK-204.md)

[snapshot]: https://github.com/nwverse/persona/tree/d977ed8e5c6af89e41565f011374894412ecbc9b
[inbox]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/docs/assistant/inbox.md?plain=1#L968-L977
[persist]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/server/internal/assistant/inbox_suggest.go#L839-L858
[auto]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/server/internal/assistant/outbound_messages.go#L407-L449
[once]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/docs/assistant/inbox.md?plain=1#L8-L22
[grant]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/server/internal/assistant/outbound_messages.go#L272-L294
[revoke]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/server/internal/assistant/outbound_messages_test.go#L127-L198
[guest]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/extensions/larkx/README.md?plain=1#L199-L220
[review]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/server/internal/assistant/larkxdm/reply.go#L112-L153
[hold]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/server/internal/assistant/larkxdm/reply_test.go#L330-L351
[pace]: https://github.com/nwverse/persona/blob/69126c0289704ca0d28d07ef225fc086caa83c84/extensions/larkx/README.md?plain=1#L470-L494
[pace-read]: https://github.com/nwverse/persona/blob/69126c0289704ca0d28d07ef225fc086caa83c84/extensions/larkx/tests/test_guest_pace.py#L370-L390
[pace-tests]: https://github.com/nwverse/persona/blob/69126c0289704ca0d28d07ef225fc086caa83c84/extensions/larkx/tests/test_guest_pace.py#L858-L876
[quote-check]: https://github.com/nwverse/persona/blob/69126c0289704ca0d28d07ef225fc086caa83c84/extensions/larkx/src/larkx_persona/connector.py#L3988-L4018
[surfaces]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/docs/assistant/tone-cards.md?plain=1#L38-L60
[chain]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/server/internal/assistant/ownerstyle/owner_style_samples.go#L289-L320
[limits]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/server/internal/assistant/ownerstyle/owner_style_samples.go#L27-L43
[ledger]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/server/internal/assistant/ownerstyle/owner_style_samples.go#L726-L779
[chain-tests]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/server/internal/assistant/ownerstyle/tone_test.go#L63-L100
[signals]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/server/internal/assistant/tonecard/signals.go#L8-L66
[prompt]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/server/internal/prompts/inbox/agent.md?plain=1#L173-L191
[cards]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/extensions/persona-cards/README.md?plain=1#L1-L50
[weight]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/extensions/persona-cards/internal/weigh/weigh.go#L148-L219
[clean]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/extensions/persona-cards/README.md?plain=1#L58-L94
[quotes]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/extensions/persona-cards/internal/app/scan.go#L724-L775
[copies]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/extensions/persona-cards/internal/app/scan.go#L787-L817
[sample]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/extensions/persona-cards/internal/app/scan.go#L593-L617
[edits]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/server/internal/assistant/memorydream/memory_dream_style.go#L268-L350
[edits-test]: https://github.com/nwverse/persona/blob/d977ed8e5c6af89e41565f011374894412ecbc9b/server/internal/assistant/memory_dream_style_test.go#L266-L343
[perspective]: https://github.com/nwverse/persona/blob/69126c0289704ca0d28d07ef225fc086caa83c84/extensions/larkx/src/larkx_persona/perspective.py#L278-L324
[perspective-test]: https://github.com/nwverse/persona/blob/69126c0289704ca0d28d07ef225fc086caa83c84/extensions/larkx/tests/test_perspective.py#L514-L586
[experiment]: ../../tasks/context/TASK-202.md#复现与记录
[inputs]: ../../internal/store/autoreply.go
[habits]: ../../pkg/autoreply/style.go
[compose]: ../../pkg/autoreply/reply.go
[guard-test]: ../../pkg/autoreply/reply_test.go
[dispatch]: ../../internal/api/autoreply_worker.go
