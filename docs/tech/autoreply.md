# 小刺怎么学你的语气，什么时候该等你自己回

同事说「就按这个办」。假如小刺替我回一句「收到」，对方会理解成我看见了，还是我同意了？

小刺会把这条草稿留给我确认。我觉得飞书消息托管做得最好的一点，是把**写得像我**和**能替我发**分开了。写得越像我，对方越容易把它当成我的决定。

语气学得怎么样？我用小刺 `4de8ac67` 的代码和合成对话试了试。它能学会我不爱用句号，也会把我不想答应的事，误记成我喜欢说短句。

## 「不客气呀～」里的语气从哪来

在[一次隔离实验][experiment]里，我们用 Codex CLI 0.180.0 处理同一条来信「谢谢你呀，辛苦了」。

| 小刺拿到的语气参考 | 实际草稿 |
| --- | --- |
| 这个聊天里的「好哒～」「多谢呀」「收到啦😊」 | 不客气呀～ |
| 手写要求用正式短句，不附额外例句 | 不客气。 |

「不客气呀～」在三条例句里一次也没出现，句尾的「呀」和波浪号倒是都能找到。换掉参考材料，措辞跟着变了。这一次对照不足以判断它在真实聊天里有多像我。

小刺没有为每个人训练一套模型。每次起草时，它[从当前聊天取两组材料][inputs]。一组交代在聊什么，取来信前 24 小时内最多 6 条消息。另一组示范我怎么说话，从近 30 天的本人发言里选最多 8 条，过滤带 AI 代答标记的回复、命令、链接等。

我喜欢这个限制，因为私聊里叫朋友的外号不会被拿去给项目群当例句。代价是换到新群，哪怕成员都很熟，小刺也得重新积累样本。

如果我填了「这个聊天的语气」，[手写要求优先][style]，这次起草会省去额外例句和自动归纳的偏好，仍保留近期对话。模型可能在远端运行，敏感聊天应保持关闭。

## 删掉承诺，为什么会学成「尽量简短」

小刺有两种机会看到我会怎么改。开「观察学习」时，它只拟稿，等我自己回，再把两句放在一起比较。如果我编辑草稿并确认发送，小刺会等到成功回执才拿最终正文来比较。[历史试拟和自动代发都不计分][learning]，免得小刺把自己的口头禅越学越重。

[计分程序][habits]只看五项变化，包括长短、敬语、句末标点、表情和语气词。比如我把「谢谢。」改成「谢谢呀」，再把「好的。」改成「好呀」，句末标点从 0 降到 −2，语气词从 0 升到 2。达到两分，这两项才会出现在「学到的语气」里。下一次我把「收到啦」改成「收到。」，两个分数都退回一格，两项提示随之消失。

如果我连续两次把「没问题」改成「妥妥的」，五项得分全都不变。「妥妥的」以后可能被选作例句，偏好摘要里却不会记下我爱用这个词。

更麻烦的是两种用意完全不同的修改，可能得到同一个结论。我在本地用两组手写的草稿和本人回复测试观察模式，每组都从零分开始。

| 修改用意 | 第一次 | 第二次 | 小刺归纳的偏好 |
| --- | --- | --- | --- |
| 删去客套话 | 「收到，谢谢你的提醒」改成「收到」 | 「好的，非常感谢」改成「好的」 | 尽量简短 |
| 不愿承诺交付时间 | 「收到，今晚我来改完」改成「收到」 | 「好的，我会在周五前发版」改成「好的」 | 尽量简短 |

两组的五项分数完全相同。假如下次草稿写成「今晚改好」，它确实更短了，我最想删掉的承诺却还在。

## 一条草稿发出去之前

语气学得再像也不会增加发送权限。每个聊天的托管默认关闭，观察学习只出草稿，逐条确认时由本人决定。要让小刺自动回，还得单独[授权当前账号和聊天][settings]。在群里，只有[明确提到我的新消息][arrival]才可能触发托管。

[起草模型][compose]先判断要不要回。它可以跳过这条消息，也可以写一条草稿留给本人。只有问候、回谢和不表示同意的收悉才有机会自动发。[本地规则][guard]要求来信和草稿都能用允许的短语组成。通过后，小刺再单独调用一次模型，结合上下文检查这句回复有没有泄露信息，或让人误以为我答应了什么。复核时不附语气要求和额外例句。

为了看清程序自己能拦下什么，我把两次模型判断都换成了始终放行的模拟回答，只运行起草和复核逻辑，没有接发送渠道。

| 来信 | 草稿 | 实际结果 |
| --- | --- | --- |
| 谢谢你呀，辛苦了 | 不客气呀～ | 通过本地检查和模拟复核 |
| 就按这个办 | 收到 | 本地拦下，留给本人 |
| 文件已发 | 收到 | 本地拦下，留给本人 |

最后一行是保守做法的代价。「文件已发」和「就按这个办」都不在允许的短语里。为了少替我表态，小刺也会多留一些我原本只想回个「收到」的消息。

## 本人接手的时机

一次[抢答测试][race]把时机卡在自动回复即将提交的时候。本人先在小刺普通输入框发了「我来跟进」。即使飞书还没把这条回复同步回来，小刺也已经撤下旧稿。模拟连接器只收到一次本人发送，自动代发为零。

这里起作用的是[发送前的版本检查][claim]。本人提交回复后，旧稿的版本号已经过期。小刺[把回复交给插件前][dispatch]会重新核对授权、聊天和最新消息，先把「发送中」写进数据库，再让插件投递带 AI 代答标识的正文。

已经交给插件的消息无法撤回。要是[没有拿到明确回执][receipt]，小刺会暂停这个聊天的托管，等本人去飞书核对，避免重发一遍。

## 我最想改进的地方

我会先保留现在的自动回复范围，把精力放在辨认改稿的原因上。假如一句话里的交付日期、承诺或赞成意见被删了，先跳过这次语气计分。多次遇到类似改动，再请本人确认是否要记住「交付日期由我自己定」。这是改进建议，当前版本还做不到。

想自己试一次，可以在已接入的飞书聊天里打开[托管回复 → 观察学习 → 试拟最近一次回复][guide]。小刺会[先藏起你当时的答案][rehearse]，写完再展示「小刺草稿」和「你的回复」。对比时，除了看那个「呀」用得像不像，也看看它有没有多答应一件事。

[返回技术文档](README.md) · [本地实验与验证范围](../../tasks/context/TASK-204.md#小刺复验)

[experiment]: ../../tasks/context/TASK-202.md#复现与记录
[inputs]: https://github.com/yintamaa/moki-xiaoci/blob/4de8ac675b2b006e710a63c58eeb07788c9c3648/internal/store/autoreply.go#L202-L237
[style]: https://github.com/yintamaa/moki-xiaoci/blob/4de8ac675b2b006e710a63c58eeb07788c9c3648/pkg/autoreply/style.go#L69-L93
[learning]: https://github.com/yintamaa/moki-xiaoci/blob/4de8ac675b2b006e710a63c58eeb07788c9c3648/pkg/autoreply/state.go#L83-L194
[habits]: https://github.com/yintamaa/moki-xiaoci/blob/4de8ac675b2b006e710a63c58eeb07788c9c3648/pkg/autoreply/style.go#L8-L67
[settings]: https://github.com/yintamaa/moki-xiaoci/blob/4de8ac675b2b006e710a63c58eeb07788c9c3648/web/src/packages/autoreply/index.tsx#L213-L245
[arrival]: https://github.com/yintamaa/moki-xiaoci/blob/4de8ac675b2b006e710a63c58eeb07788c9c3648/internal/store/store.go#L415-L427
[compose]: https://github.com/yintamaa/moki-xiaoci/blob/4de8ac675b2b006e710a63c58eeb07788c9c3648/pkg/autoreply/reply.go#L50-L103
[guard]: https://github.com/yintamaa/moki-xiaoci/blob/4de8ac675b2b006e710a63c58eeb07788c9c3648/pkg/autoreply/reply.go#L115-L126
[race]: https://github.com/yintamaa/moki-xiaoci/blob/4de8ac675b2b006e710a63c58eeb07788c9c3648/internal/api/autoreply_test.go#L239-L254
[claim]: https://github.com/yintamaa/moki-xiaoci/blob/4de8ac675b2b006e710a63c58eeb07788c9c3648/internal/store/autoreply.go#L99-L149
[dispatch]: https://github.com/yintamaa/moki-xiaoci/blob/4de8ac675b2b006e710a63c58eeb07788c9c3648/internal/api/autoreply_worker.go#L139-L183
[receipt]: https://github.com/yintamaa/moki-xiaoci/blob/4de8ac675b2b006e710a63c58eeb07788c9c3648/internal/api/autoreply_test.go#L204-L237
[guide]: ../knowledge/feishu-replies.md
[rehearse]: https://github.com/yintamaa/moki-xiaoci/blob/4de8ac675b2b006e710a63c58eeb07788c9c3648/internal/api/autoreply_test.go#L162-L184
