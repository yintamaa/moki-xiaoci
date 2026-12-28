import XCTest

final class PairingTests: XCTestCase {
    private func checkUpdateEntry(_ app: XCUIApplication) {
        let update = app.buttons["检查更新"]
        XCTAssertTrue(update.waitForExistence(timeout: 10), app.debugDescription)
        if !update.isHittable { app.swipeUp() }
        XCTAssertTrue(update.isHittable, app.debugDescription)
        update.tap()
        XCTAssertTrue(app.navigationBars["检查更新"].waitForExistence(timeout: 15), app.debugDescription)
        let instructions = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Xcode")).firstMatch
        XCTAssertTrue(instructions.waitForExistence(timeout: 10), app.debugDescription)
        app.buttons["关闭"].firstMatch.tap()
        XCTAssertTrue(app.navigationBars["检查更新"].waitForNonExistence(timeout: 10), app.debugDescription)
    }

    func testFirstLaunchAndInvalidInvite() {
        let app = XCUIApplication()
        #if MOBILE_INTEGRATION
        app.launchEnvironment["LIFEAGENT_SIMULATOR_TEST"] = "1"
        #endif
        continueAfterFailure = false
        app.launch()
        let ready = app.staticTexts["你好，我是小刺"].waitForExistence(timeout: 30)
        XCTAssertTrue(ready, app.alerts.firstMatch.exists ? app.alerts.firstMatch.label : "未进入配对页")
        XCTAssertTrue(app.buttons["扫码连接"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["扫码连接"].isHittable)
        XCTAssertTrue(app.staticTexts["连接保存会话的工作台。进入「新建会话」后可以选执行电脑。"].exists)
        let refresh = app.buttons["刷新附近的工作台"]
        XCTAssertTrue(refresh.waitForExistence(timeout: 5))
        // Switching to the empty state must not move the next tap target.
        let before = refresh.frame.midY
        let discovering = app.staticTexts["正在查找附近的工作台…"]
        XCTAssertTrue(discovering.waitForNonExistence(timeout: 20), app.debugDescription)
        if app.staticTexts["暂未发现附近的工作台"].exists {
            XCTAssertEqual(refresh.frame.midY, before, accuracy: 1, app.debugDescription)
        }
        checkUpdateEntry(app)
        app.buttons["输入配对码或粘贴邀请"].tap()
        let field = app.textFields["12 位配对码或 9 位匹配码"]
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        field.tap()
        XCTAssertTrue(app.buttons["粘贴邀请"].exists)
        field.typeText("123456789")
        if app.switches["使用自建中继"].exists { app.switches["使用自建中继"].tap() }
        XCTAssertTrue(app.textFields["中继 HTTPS 地址"].waitForExistence(timeout: 5))
        field.tap()
        field.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: 9))
        field.typeText("ZZZZZZZZZZZZ")
        app.buttons["请求配对"].tap()
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", "请核对 12 位配对码")).firstMatch.waitForExistence(timeout: 5))
        XCTAssertEqual(field.value as? String, "ZZZZZZZZZZZZ")
        app.buttons["返回"].tap()
        XCTAssertTrue(app.buttons["扫码连接"].waitForExistence(timeout: 5))
        #if MOBILE_INTEGRATION
        trySimulatorHub(app)
        #endif
    }

    #if MOBILE_INTEGRATION
    private func trySimulatorHub(_ app: XCUIApplication) {
        app.buttons["输入配对码或粘贴邀请"].tap()
        let field = app.textFields["12 位配对码或 9 位匹配码"]
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        field.tap()
        if field.value as? String == "ZZZZZZZZZZZZ" {
            field.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: 12))
        }
        field.typeText("ZZZZZ0000000")
        app.buttons["请求配对"].tap()
        let web = app.webViews.firstMatch
        XCTAssertTrue(web.waitForExistence(timeout: 40), app.debugDescription)
        let notice = app.staticTexts["模拟器收到了新消息"]
        XCTAssertTrue(notice.waitForExistence(timeout: 20), app.debugDescription)
        let closeNotice = app.buttons["workbench-notice-close"]
        XCTAssertTrue(closeNotice.waitForExistence(timeout: 5), app.debugDescription)
        let openNotice = app.buttons["workbench-notice-open"]
        let overview = web.descendants(matching: .any).matching(NSPredicate(format: "label == %@", "运行概览")).firstMatch
        // If the document stalls, include the native connection controls
        // and any error above the WebView in the failure report.
        XCTAssertTrue(overview.waitForExistence(timeout: 20), app.debugDescription)
        XCTAssertTrue(openNotice.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertTrue(openNotice.wait(for: \.isEnabled, toEqual: true, timeout: 10), app.debugDescription)
        openNotice.tap()
        XCTAssertTrue(notice.waitForNonExistence(timeout: 10), app.debugDescription)
        func control(_ name: String) -> XCUIElement {
            web.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", name)).firstMatch
        }
        func checkUnconfirmedTurn() {
            XCTAssertTrue(control("已收到第二页进度").waitForExistence(timeout: 15), web.debugDescription)
            for label in ["结果待核对", "无法确认这轮任务是否完成", "请先核对结果，再决定是否重试。", "执行电脑的项目目录", "对应平台", "sample", "Codex"] {
                XCTAssertTrue(control(label).waitForExistence(timeout: 10), web.debugDescription)
            }
        }
        checkUnconfirmedTurn()
        web.buttons["返回"].firstMatch.tap()
        XCTAssertTrue(overview.waitForExistence(timeout: 10), app.debugDescription)
        overview.tap()
        let closeOverview = web.buttons["关闭概览"].firstMatch
        XCTAssertTrue(closeOverview.waitForExistence(timeout: 10), web.debugDescription)
        closeOverview.tap()
        let usage = control("用量统计")
        XCTAssertTrue(usage.waitForExistence(timeout: 20))
        let receipt = control("查看小刺答复")
        XCTAssertTrue(receipt.waitForExistence(timeout: 10), web.debugDescription)
        receipt.tap()
        XCTAssertTrue(control("纪要草稿已备好").waitForExistence(timeout: 10), web.debugDescription)
        control("继续对话").tap()
        XCTAssertTrue(control("历史对话").waitForExistence(timeout: 10), web.debugDescription)
        XCTAssertTrue(control("来自今日重点").waitForExistence(timeout: 10), web.debugDescription)
        XCTAssertTrue(control("纪要草稿已备好").waitForExistence(timeout: 10), web.debugDescription)
        XCTAssertTrue(control("先看逾期的那一件").waitForExistence(timeout: 10))
        let originalTodo = web.links.matching(NSPredicate(format: "label CONTAINS %@", "核对青枫计划")).firstMatch
        XCTAssertTrue(originalTodo.waitForExistence(timeout: 10))
        originalTodo.tap()
        XCTAssertTrue(control("核对青枫计划").waitForExistence(timeout: 10))
        XCTAssertTrue(web.buttons["编辑"].firstMatch.waitForExistence(timeout: 10))
        web.buttons["小刺"].firstMatch.tap()
        XCTAssertTrue(control("先看逾期的那一件").waitForExistence(timeout: 10))
        web.buttons["会话"].firstMatch.tap()
        // WebKit can expose aria-pressed buttons as switches.
        let activity = web.descendants(matching: .any).matching(NSPredicate(format: "label == %@", "会话动态")).firstMatch
        XCTAssertTrue(activity.waitForExistence(timeout: 10), web.debugDescription)
        XCTAssertTrue(control("结果待核对").waitForExistence(timeout: 10))
        XCTAssertTrue(control("图标对比 [图片] 小刺头像").waitForExistence(timeout: 10), web.debugDescription)
        func exact(_ label: String) -> XCUIElement {
            web.descendants(matching: .any).matching(NSPredicate(format: "label == %@", label)).firstMatch
        }
        let terminal = control("未配对终端样例")
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), web.debugDescription)
        terminal.tap()
        XCTAssertTrue(control("这个 agy 终端未配对").waitForExistence(timeout: 10))
        XCTAssertFalse(web.textViews["发给原会话"].exists)
        control("如何接入").tap()
        XCTAssertTrue(control("agy --conversation 11111111").waitForExistence(timeout: 10))
        web.buttons["返回"].firstMatch.tap()
        XCTAssertTrue(activity.waitForExistence(timeout: 10))
        let connected = control("直连窗口样例")
        XCTAssertTrue(connected.waitForExistence(timeout: 10))
        connected.tap()
        let disconnect = web.buttons["断开连接"].firstMatch
        XCTAssertTrue(disconnect.waitForExistence(timeout: 10))
        XCTAssertFalse(control("原会话已连接").exists)
        let original = web.textViews["发给原会话"].firstMatch
        original.tap()
        original.typeText("keep183")
        disconnect.tap()
        XCTAssertTrue(control("原会话未连接").waitForExistence(timeout: 10))
        web.buttons["重新连接"].firstMatch.tap()
        XCTAssertTrue(disconnect.waitForExistence(timeout: 10))
        XCTAssertEqual(original.value as? String, "keep183")
        web.buttons["返回"].firstMatch.tap()
        XCTAssertTrue(activity.waitForExistence(timeout: 10))
        let create = web.buttons["新建会话"].firstMatch
        let sampleWorkspace = control("执行电脑 / 工作区，simulator / sample")
        let notes = control("执行电脑 / 工作区，simulator / notes")
        let following = control("思考等级，工作台默认（高）")
        let model = control("模型，跟随默认")
        func chooseNotes(first: Bool = false) {
            XCTAssertTrue(create.waitForExistence(timeout: 20))
            create.tap()
            if first {
                XCTAssertTrue(sampleWorkspace.waitForExistence(timeout: 20))
                sampleWorkspace.tap()
                control("notes / simulator").tap()
            }
            XCTAssertTrue(notes.waitForExistence(timeout: 10))
            XCTAssertTrue(following.waitForExistence(timeout: 20))
        }
        func checkNewSessionRow(_ project: XCUIElement, _ modelPicker: XCUIElement, _ effort: XCUIElement) {
            let send = web.buttons["发送"].firstMatch
            XCTAssertTrue(send.waitForExistence(timeout: 10))
            var end: CGFloat = 0
            for picker in [project, control("运行工具，Codex"), modelPicker, effort] {
                XCTAssertTrue(picker.isHittable)
                XCTAssertGreaterThanOrEqual(picker.frame.minX, end - 1, picker.label)
                XCTAssertEqual(picker.frame.midY, send.frame.midY, accuracy: 1, picker.label)
                end = picker.frame.maxX
            }
            XCTAssertGreaterThanOrEqual(send.frame.minX, end - 1)
        }
        chooseNotes(first: true)
        checkNewSessionRow(notes, model, following)
        web.buttons["返回"].firstMatch.tap()
        XCTAssertTrue(activity.waitForExistence(timeout: 10))
        exact("筛选会话").tap()
        XCTAssertTrue(exact("已隐藏").waitForExistence(timeout: 10))
        exact("已隐藏").tap()
        XCTAssertTrue(exact("查看 0 条会话").waitForExistence(timeout: 10))
        exact("查看 0 条会话").tap()
        XCTAssertTrue(control("没有匹配的会话").waitForExistence(timeout: 10))
        control("清除筛选条件").tap()
        exact("搜索会话").tap()
        XCTAssertTrue(exact("搜正文").waitForExistence(timeout: 10))
        exact("收起搜索").tap()
        XCTAssertTrue(exact("搜索会话").waitForExistence(timeout: 10))
        let live = control("后台同步样例")
        XCTAssertTrue(live.waitForExistence(timeout: 10), web.debugDescription)
        live.tap()
        XCTAssertTrue(control("已打开运行任务").waitForExistence(timeout: 10), web.debugDescription)
        let retryImage = control("重试加载图片 · 配图")
        XCTAssertTrue(retryImage.waitForExistence(timeout: 10), web.debugDescription)
        retryImage.tap()
        let picture = control("查看大图 · 配图")
        XCTAssertTrue(picture.waitForExistence(timeout: 10), web.debugDescription)
        picture.tap()
        XCTAssertTrue(exact("放大").waitForExistence(timeout: 10), web.debugDescription)
        exact("放大").tap()
        exact("关闭大图").tap()
        XCTAssertTrue(control("已打开运行任务").waitForExistence(timeout: 10), web.debugDescription)
        web.buttons["返回"].firstMatch.tap()
        XCTAssertTrue(activity.waitForExistence(timeout: 10), web.debugDescription)
        XCTAssertTrue(usage.isHittable)
        usage.tap()
        XCTAssertTrue(web.buttons["会话"].firstMatch.isHittable)
        control("套餐额度").tap()
        XCTAssertTrue(control("工具响应超时").waitForExistence(timeout: 10))
        XCTAssertTrue(control("仍显示上次结果").exists)
        XCTAssertTrue(control("剩余 51%").exists)
        control("重试查询 Codex").tap()
        XCTAssertTrue(control("剩余 0%").waitForExistence(timeout: 10))
        XCTAssertTrue(control("剩余 73%").exists)
        web.buttons["关闭用量统计"].firstMatch.tap()
        web.buttons["会话"].firstMatch.tap()
        XCTAssertTrue(live.waitForExistence(timeout: 10), web.debugDescription)
        live.tap()
        XCTAssertTrue(control("切页期间的新进度").waitForExistence(timeout: 10), web.debugDescription)
        let liveDraft = web.textViews["继续会话"].firstMatch
        liveDraft.tap()
        liveDraft.typeText("steer186")
        let steer = web.buttons["插话"].firstMatch
        XCTAssertTrue(steer.waitForExistence(timeout: 10), web.debugDescription)
        steer.tap()
        let checkSteer = web.buttons["核对插话"].firstMatch
        XCTAssertTrue(checkSteer.waitForExistence(timeout: 10), web.debugDescription)
        XCTAssertEqual(liveDraft.value as? String, "steer186")
        checkSteer.tap()
        XCTAssertTrue(checkSteer.waitForNonExistence(timeout: 10), web.debugDescription)
        // The button also disappears during the request. Wait until the
        // original draft is cleared before entering the next one.
        let cleared = web.textViews.matching(NSPredicate(format: "label == %@ AND value != %@", "继续会话", "steer186")).firstMatch
        XCTAssertTrue(cleared.waitForExistence(timeout: 10), web.debugDescription)
        XCTAssertFalse(checkSteer.exists)
        liveDraft.tap()
        liveDraft.typeText("draft131")
        XCTAssertEqual(liveDraft.value as? String, "draft131")
        let stopTurn = web.buttons["停止本轮"].firstMatch
        XCTAssertTrue(stopTurn.waitForExistence(timeout: 10))
        stopTurn.tap()
        XCTAssertTrue(control("模拟停止失败，请重试").waitForExistence(timeout: 10))
        func delayedDetail(_ stage: String) {
            XCTAssertTrue(control(stage).waitForExistence(timeout: 40), web.debugDescription)
            XCTAssertFalse(control("已运行").exists)
            XCTAssertFalse(control("检查样例中的图片").exists)
            XCTAssertEqual(liveDraft.value as? String, "draft131")
        }
        let offlineProgress = "「simulator」未连接"
        let syncingProgress = "「simulator」已连接，正在核对进度"
        delayedDetail(offlineProgress)
        web.buttons["返回"].firstMatch.tap()
        XCTAssertTrue(activity.waitForExistence(timeout: 10))
        activity.tap()
        let refreshActivity = control("刷新会话动态")
        XCTAssertTrue(refreshActivity.waitForExistence(timeout: 10), web.debugDescription)
        for (label, line) in [("等待连接", offlineProgress), ("核对进度中", syncingProgress)] {
            XCTAssertTrue(control(label).waitForExistence(timeout: 40), web.debugDescription)
            XCTAssertTrue(control(line).waitForExistence(timeout: 10))
            XCTAssertTrue(control("simulator · Codex · sample").exists)
            XCTAssertFalse(control("检查样例中的图片").exists)
        }
        live.tap()
        delayedDetail(syncingProgress)
        XCTAssertTrue(control("运行中").waitForExistence(timeout: 40))
        XCTAssertTrue(control("检查样例中的图片").waitForExistence(timeout: 10))
        XCTAssertEqual(liveDraft.value as? String, "draft131")
        XCTAssertTrue(control("queued121").waitForExistence(timeout: 15))
        web.buttons["撤回编辑"].firstMatch.tap()
        let checkWithdrawal = web.buttons["核对撤回"].firstMatch
        XCTAssertTrue(checkWithdrawal.waitForExistence(timeout: 10))
        XCTAssertTrue(control("next121").waitForExistence(timeout: 10))
        XCTAssertEqual(liveDraft.value as? String, "draft131")
        app.terminate()
        app.launch()
        let reopenSessions = web.buttons["会话"].firstMatch
        XCTAssertTrue(reopenSessions.waitForExistence(timeout: 20))
        reopenSessions.tap()
        XCTAssertTrue(control("撤回待核对").waitForExistence(timeout: 10))
        live.tap()
        XCTAssertTrue(checkWithdrawal.waitForExistence(timeout: 10))
        XCTAssertEqual(liveDraft.value as? String, "draft131")
        XCTAssertTrue(control("next121").exists)
        checkWithdrawal.tap()
        let recovered = "draft131\nqueued121"
        XCTAssertTrue(web.textViews.matching(NSPredicate(format: "value == %@", recovered)).firstMatch.waitForExistence(timeout: 10))
        XCTAssertTrue(control("next121").exists)
        let stopFrame = stopTurn.frame
        stopTurn.tap()
        let sendTurn = web.buttons["发送"].firstMatch
        XCTAssertTrue(sendTurn.waitForExistence(timeout: 10))
        XCTAssertFalse(stopTurn.exists)
        XCTAssertEqual(sendTurn.frame.midX, stopFrame.midX, accuracy: 1)
        XCTAssertEqual(sendTurn.frame.midY, stopFrame.midY, accuracy: 1)
        XCTAssertEqual(liveDraft.value as? String, recovered)
        web.buttons["返回"].firstMatch.tap()
        XCTAssertTrue(activity.waitForExistence(timeout: 10), web.debugDescription)
        web.buttons["关闭搜索"].firstMatch.tap()
        // WebKit exposes this aria-haspopup="dialog" trigger as Other on some iOS versions.
        let more = web.descendants(matching: .any).matching(NSPredicate(format: "label == %@", "更多页面")).firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 20), web.debugDescription)
        more.tap()
        XCTAssertTrue(control("切换工作台，当前为测试工作台").waitForExistence(timeout: 10), web.debugDescription)
        web.buttons["Agent"].firstMatch.tap()
        let runHistory = control("运行记录")
        XCTAssertTrue(runHistory.waitForExistence(timeout: 10))
        runHistory.tap()
        XCTAssertTrue(control("原会话暂不可用").waitForExistence(timeout: 10))
        let replyDraft = web.textViews.firstMatch
        replyDraft.tap()
        replyDraft.typeText("stillHere")
        web.buttons["重新检查会话"].firstMatch.tap()
        XCTAssertTrue(control("设计讨论").waitForExistence(timeout: 10))
        XCTAssertTrue(control("只读").exists)
        XCTAssertTrue((replyDraft.value as? String)?.contains("stillHere") == true)
        XCTAssertFalse(web.buttons["确认发送"].exists)
        more.tap()
        let memory = web.buttons["记忆"].firstMatch
        XCTAssertTrue(memory.waitForExistence(timeout: 10))
        memory.tap()
        // The page shell can still be showing the initial query spinner. Wait
        // for a real result before evaluating the contents of the memory.
        let undo = web.buttons["撤销记忆"].firstMatch
        XCTAssertTrue(undo.waitForExistence(timeout: 45), web.debugDescription)
        XCTAssertTrue(control("以后周报写两段").waitForExistence(timeout: 10))
        XCTAssertTrue(control("项目 sample").exists)
        XCTAssertTrue(control("7 天内附带 1 次").waitForExistence(timeout: 10))
        let replyLink = web.links["查看当时的答复"].firstMatch
        XCTAssertTrue(replyLink.waitForExistence(timeout: 10))
        replyLink.tap()
        XCTAssertTrue(control("匹配消息").waitForExistence(timeout: 10), web.debugDescription)
        XCTAssertTrue(control("图标对比").waitForExistence(timeout: 10))
        web.buttons["返回"].firstMatch.tap()
        XCTAssertTrue(replyLink.waitForExistence(timeout: 10))
        web.links["我的偏好"].firstMatch.tap()
        XCTAssertTrue(control("小刺单独记住的习惯").waitForExistence(timeout: 10))
        XCTAssertTrue(control("手动整理").waitForExistence(timeout: 10))
        let topics = control("近 7 天常提")
        XCTAssertTrue(topics.waitForExistence(timeout: 10))
        topics.tap()
        let topicSource = web.links.matching(NSPredicate(format: "label CONTAINS %@", "查看原话")).firstMatch
        XCTAssertTrue(topicSource.waitForExistence(timeout: 10))
        topicSource.tap()
        XCTAssertTrue(control("匹配消息").waitForExistence(timeout: 10))
        XCTAssertTrue(control("能把头像旁的文案写得更自然吗").waitForExistence(timeout: 10))
        web.buttons["返回"].firstMatch.tap()
        XCTAssertTrue(topics.waitForExistence(timeout: 10))
        topics.tap()
        let hideTopic = web.buttons["隐藏这类"].firstMatch
        XCTAssertTrue(hideTopic.waitForExistence(timeout: 10))
        hideTopic.tap()
        XCTAssertTrue(control("记忆服务暂不可用").waitForExistence(timeout: 10))
        hideTopic.tap()
        let unhideTopic = web.buttons["恢复显示"].firstMatch
        XCTAssertTrue(unhideTopic.waitForExistence(timeout: 10))
        unhideTopic.tap()
        XCTAssertTrue(control("已恢复显示").waitForExistence(timeout: 10))
        topics.tap()
        web.buttons["添加偏好"].firstMatch.tap()
        let preference = web.textViews.firstMatch
        XCTAssertTrue(preference.waitForExistence(timeout: 10))
        preference.tap()
        preference.typeText("KeepItShort")
        web.buttons["确认保存"].firstMatch.tap()
        XCTAssertTrue(control("当前连接无权修改记忆").waitForExistence(timeout: 10))
        XCTAssertEqual(preference.value as? String, "KeepItShort")
        web.buttons["确认保存"].firstMatch.tap()
        XCTAssertTrue(control("记忆已生效").waitForExistence(timeout: 10))
        XCTAssertTrue(web.staticTexts["KeepItShort"].firstMatch.waitForExistence(timeout: 10))
        web.buttons["归档"].firstMatch.tap()
        XCTAssertTrue(control("已更新").waitForExistence(timeout: 10))
        web.links["查看全部记忆"].firstMatch.tap()
        XCTAssertTrue(undo.waitForExistence(timeout: 10))
        undo.tap()
        XCTAssertTrue(control("模拟记忆服务中断").waitForExistence(timeout: 10))
        XCTAssertTrue(undo.waitForExistence(timeout: 10))
        undo.tap()
        XCTAssertTrue(control("已撤销，可从归档恢复").waitForExistence(timeout: 10))
        web.buttons["已归档"].firstMatch.tap()
        let restore = web.buttons["恢复记忆"].firstMatch
        XCTAssertTrue(restore.waitForExistence(timeout: 10))
        restore.tap()
        XCTAssertTrue(control("当前连接无权修改记忆").waitForExistence(timeout: 10))
        XCTAssertTrue(restore.waitForExistence(timeout: 10))
        restore.tap()
        XCTAssertTrue(control("已恢复记忆").waitForExistence(timeout: 10))
        XCTAssertTrue(undo.waitForExistence(timeout: 10))
        XCTAssertTrue(control("以后周报写两段").exists)
        web.buttons["挂链接"].firstMatch.tap()
        XCTAssertTrue(control("当前文档").waitForExistence(timeout: 10))
        control("当前目录").tap()
        XCTAssertTrue(control("飞书 Wiki 节点或云盘文件夹").waitForExistence(timeout: 10))
        web.buttons["关闭"].firstMatch.tap()
        more.tap()
        let development = web.buttons["研发"].firstMatch
        XCTAssertTrue(development.waitForExistence(timeout: 10))
        development.tap()
        let delivery = web.buttons["飞书项目交付"].firstMatch
        XCTAssertTrue(delivery.waitForExistence(timeout: 10))
        delivery.tap()
        XCTAssertTrue(control("从飞书项目工作项开始").waitForExistence(timeout: 10))
        more.tap()
        XCTAssertTrue(web.links["待我审批"].waitForExistence(timeout: 10))
        web.links["手机设置"].tap()
        XCTAssertTrue(app.navigationBars["手机设置"].waitForExistence(timeout: 10))
        checkUpdateEntry(app)
        app.buttons["重新配对"].tap()
        let keep = app.buttons["保留当前连接"]
        XCTAssertTrue(keep.waitForExistence(timeout: 10))
        XCTAssertTrue(keep.isHittable)
        app.buttons["输入配对码或粘贴邀请"].tap()
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        field.tap()
        field.typeText("01234567")
        app.buttons["请求配对"].tap()
        let hint = app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", "8 位确认数字要在电脑上输入")).firstMatch
        XCTAssertTrue(hint.waitForExistence(timeout: 5))
        XCTAssertEqual(field.value as? String, "01234567")
        app.buttons["返回"].tap()
        keep.tap()
        XCTAssertTrue(web.links["手机设置"].waitForExistence(timeout: 10))
        web.links["手机设置"].tap()
        XCTAssertTrue(app.navigationBars["手机设置"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["普通设备权限"].exists)
        app.buttons["完成"].firstMatch.tap()
        web.buttons["关闭"].firstMatch.tap()
        web.buttons["会话"].firstMatch.tap()
        chooseNotes()
        following.tap()
        let defaults = control("设置默认思考等级")
        XCTAssertTrue(defaults.waitForExistence(timeout: 10))
        defaults.tap()
        XCTAssertTrue(control("允许管理").waitForExistence(timeout: 15))
        web.buttons["返回新会话"].firstMatch.tap()
        XCTAssertTrue(following.waitForExistence(timeout: 10))
        let firstMessage = web.textViews["第一条消息"].firstMatch
        XCTAssertTrue(firstMessage.waitForExistence(timeout: 10))
        firstMessage.tap()
        firstMessage.typeText("draft137")
        notes.tap()
        control("sample / simulator").tap()
        XCTAssertTrue(sampleWorkspace.waitForExistence(timeout: 10))
        XCTAssertEqual(firstMessage.value as? String, "draft137")
        XCTAssertTrue(following.waitForExistence(timeout: 10))
        checkNewSessionRow(sampleWorkspace, model, following)
        model.tap()
        let search = control("搜索模型名称或 ID")
        XCTAssertTrue(search.waitForExistence(timeout: 10))
        search.tap()
        search.typeText("fast")
        let fast = control("示例快速模型 / sample-fast")
        XCTAssertTrue(fast.waitForExistence(timeout: 10))
        fast.tap()
        XCTAssertTrue(control("当前模型不支持工作台默认").waitForExistence(timeout: 10))
        let changed = control("思考等级，默认（低）")
        XCTAssertTrue(changed.waitForExistence(timeout: 10))
        changed.tap()
        web.buttons["关闭思考等级"].tap()
        XCTAssertTrue(changed.waitForExistence(timeout: 10))
        web.buttons["返回"].firstMatch.tap()
        let resume = web.buttons["继续草稿"].firstMatch
        XCTAssertTrue(resume.waitForExistence(timeout: 10))
        resume.tap()
        XCTAssertTrue(changed.waitForExistence(timeout: 10))
        XCTAssertTrue(sampleWorkspace.exists)
        XCTAssertEqual(firstMessage.value as? String, "draft137")
        web.buttons["返回"].firstMatch.tap()
        XCTAssertTrue(activity.waitForExistence(timeout: 10))
        web.buttons["关闭搜索"].firstMatch.tap()
        // Read a real task through the paired HTTPS transport and bridge.
        let messages = web.buttons["消息"]
        XCTAssertTrue(messages.waitForExistence(timeout: 35), app.debugDescription)
        messages.tap()
        let row = web.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "模拟器会话")).firstMatch
        XCTAssertTrue(control("尚未连接消息渠道").waitForExistence(timeout: 15), web.debugDescription)
        XCTAssertFalse(row.exists)
        control("如何恢复").tap()
        XCTAssertTrue(control("LarkAgentX").waitForExistence(timeout: 10))
        web.buttons["渠道管理"].tap()
        XCTAssertTrue(control("此设备只能查看渠道").waitForExistence(timeout: 10))
        web.buttons["关闭"].firstMatch.tap()
        web.buttons["会话"].firstMatch.tap()
        XCTAssertTrue(activity.waitForExistence(timeout: 10))
        activity.tap()
        // Recent has a row with the same title in a different position.
        XCTAssertTrue(refreshActivity.waitForExistence(timeout: 10), web.debugDescription)
        XCTAssertTrue(control("结果待核对").waitForExistence(timeout: 10), web.debugDescription)
        XCTAssertTrue(control("请先核对结果，再决定是否重试。").waitForExistence(timeout: 10), web.debugDescription)
        XCTAssertTrue(row.waitForExistence(timeout: 20), web.debugDescription)
        XCTAssertFalse(notice.exists)
        row.tap()
        checkUnconfirmedTurn()
        let picker = web.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "思考等级，高")).firstMatch
        XCTAssertTrue(picker.waitForExistence(timeout: 20), web.debugDescription)
        XCTAssertTrue(web.textViews["继续会话"].waitForExistence(timeout: 8), web.debugDescription)
        picker.tap()
        let low = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "低 / low")).firstMatch
        XCTAssertTrue(low.waitForExistence(timeout: 10), app.debugDescription)
        low.tap()
        let selected = web.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "思考等级，低")).firstMatch
        XCTAssertTrue(selected.waitForExistence(timeout: 10), app.debugDescription)
        let followUp = web.textViews["继续会话"].firstMatch
        followUp.tap()
        followUp.typeText("reply137")
        followUp.typeKey(.upArrow, modifierFlags: [])
        XCTAssertEqual(followUp.value as? String, "界面可以再简洁一点吗？")
        followUp.typeKey(.downArrow, modifierFlags: [])
        XCTAssertEqual(followUp.value as? String, "reply137")
        followUp.typeKey(.upArrow, modifierFlags: [])
        web.buttons["关闭"].firstMatch.tap()
        XCTAssertTrue(activity.waitForExistence(timeout: 10))
        XCTAssertTrue(refreshActivity.waitForExistence(timeout: 10), web.debugDescription)
        XCTAssertTrue(row.waitForExistence(timeout: 10), web.debugDescription)
        row.tap()
        checkUnconfirmedTurn()
        XCTAssertTrue(selected.waitForExistence(timeout: 10))
        XCTAssertEqual(followUp.value as? String, "reply137")
        web.buttons["关闭"].firstMatch.tap()
        XCTAssertTrue(web.buttons["关闭搜索"].firstMatch.waitForExistence(timeout: 10))
        web.buttons["关闭搜索"].firstMatch.tap()
        XCTAssertTrue(control("尚未连接消息渠道").waitForExistence(timeout: 10))
        more.tap()
        web.links["手机设置"].tap()
        for name in ["局域网", "Tailscale", "公网中继"] {
            let path = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", name)).firstMatch
            XCTAssertTrue(path.waitForExistence(timeout: 5))
        }
        XCTAssertTrue(app.buttons["立即检测"].waitForExistence(timeout: 10))
        app.buttons["立即检测"].tap()
        app.terminate()
        app.launchEnvironment["LIFEAGENT_DOCUMENT_CASE"] = "slow"
        app.launch()
        let switchHub = app.buttons["切换工作台"]
        XCTAssertTrue(switchHub.waitForExistence(timeout: 15), app.debugDescription)
        XCTAssertTrue(app.buttons["手机设置"].isHittable, app.debugDescription)
        XCTAssertTrue(switchHub.isHittable, app.debugDescription)
        switchHub.tap()
        let keepHub = app.buttons["保留当前连接"]
        XCTAssertTrue(keepHub.waitForExistence(timeout: 10), app.debugDescription)
        if !keepHub.isHittable { app.swipeUp() }
        keepHub.tap()
        XCTAssertTrue(app.webViews.buttons["消息"].waitForExistence(timeout: 30), app.debugDescription)
        XCTAssertTrue(resume.waitForExistence(timeout: 15), web.debugDescription)
        resume.tap()
        XCTAssertTrue(changed.waitForExistence(timeout: 15))
        XCTAssertEqual(firstMessage.value as? String, "draft137")
        checkNewSessionRow(sampleWorkspace, control("模型，示例快速模型"), changed)
        web.buttons["清空草稿"].tap()
        web.buttons["取消"].firstMatch.tap()
        XCTAssertEqual(firstMessage.value as? String, "draft137")
        web.buttons["Switch to English"].firstMatch.tap()
        XCTAssertTrue(web.buttons["Clear draft"].waitForExistence(timeout: 10))
        let englishDraft = web.textViews["First message"].firstMatch
        XCTAssertEqual(englishDraft.value as? String, "draft137")
        app.terminate()
        app.launchEnvironment["LIFEAGENT_DOCUMENT_CASE"] = "failure"
        app.launch()
        let retry = app.buttons["重试"]
        XCTAssertTrue(retry.waitForExistence(timeout: 15), app.debugDescription)
        let switchFrame = switchHub.frame
        retry.tap()
        XCTAssertTrue(app.buttons["正在重试…"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(switchHub.frame, switchFrame)
        XCTAssertTrue(app.buttons["查看连接状态"].isHittable, app.debugDescription)
        XCTAssertTrue(switchHub.isHittable, app.debugDescription)
        switchHub.tap()
        XCTAssertTrue(keepHub.waitForExistence(timeout: 10), app.debugDescription)
        if !keepHub.isHittable { app.swipeUp() }
        keepHub.tap()
        XCTAssertTrue(app.webViews.buttons["Messages"].waitForExistence(timeout: 30))
        let englishResume = web.buttons["Resume draft"].firstMatch
        XCTAssertTrue(englishResume.waitForExistence(timeout: 15))
        englishResume.tap()
        XCTAssertTrue(englishDraft.waitForExistence(timeout: 15))
        XCTAssertEqual(englishDraft.value as? String, "draft137")
        web.buttons["切换到中文"].firstMatch.tap()
        XCTAssertTrue(firstMessage.waitForExistence(timeout: 10))
        XCTAssertEqual(firstMessage.value as? String, "draft137")
        more.tap()
        let chooseWorkspace = control("切换工作台，当前为测试工作台")
        XCTAssertTrue(chooseWorkspace.waitForExistence(timeout: 10))
        chooseWorkspace.tap()
        let nickname = app.buttons["本机备注"]
        XCTAssertTrue(nickname.waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["想换执行电脑？在「新建会话」中点工作区即可。"].exists)
        nickname.tap()
        let edit = app.alerts["本机备注"].textFields.firstMatch
        XCTAssertTrue(edit.waitForExistence(timeout: 5))
        edit.tap()
        edit.typeText("Desk185")
        app.alerts["本机备注"].buttons["保存"].tap()
        XCTAssertTrue(app.staticTexts["Desk185"].waitForExistence(timeout: 5))
        keepHub.tap()
        let renamed = control("切换工作台，当前为Desk185")
        XCTAssertTrue(renamed.waitForExistence(timeout: 10), app.debugDescription)
        web.links["手机设置"].tap()
        XCTAssertTrue(app.staticTexts["Desk185"].waitForExistence(timeout: 10))
        app.navigationBars["手机设置"].buttons["完成"].tap()
        XCTAssertTrue(renamed.waitForExistence(timeout: 10))
        renamed.tap()
        let add = app.buttons["添加工作台"]
        XCTAssertTrue(add.waitForExistence(timeout: 10))
        add.tap()
        let manual = app.buttons["输入配对码或粘贴邀请"]
        XCTAssertTrue(manual.waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["连接保存会话的工作台。进入「新建会话」后可以选执行电脑。"].exists)
        manual.tap()
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        field.tap()
        field.typeText("ZZZZZ1000000")
        app.buttons["请求配对"].tap()
        let studio = control("切换工作台，当前为书房电脑")
        XCTAssertTrue(studio.waitForExistence(timeout: 40), app.debugDescription)
        // The second, independently paired workbench uses the same task ID.
        // Closing only this banner must leave the phone on its current page.
        XCTAssertTrue(notice.waitForExistence(timeout: 20), app.debugDescription)
        XCTAssertTrue(closeNotice.waitForExistence(timeout: 5))
        closeNotice.tap()
        XCTAssertTrue(notice.waitForNonExistence(timeout: 10))
        XCTAssertTrue(studio.exists)
        XCTAssertFalse(resume.exists)
        web.buttons["小刺"].firstMatch.tap()
        XCTAssertTrue(control("近 7 天常提").waitForExistence(timeout: 10))
        XCTAssertTrue(control("交互和文案").waitForExistence(timeout: 10))
        XCTAssertTrue(control("3 个会话").waitForExistence(timeout: 10))
        let pastAnswer = web.links.matching(NSPredicate(format: "label CONTAINS %@", "小刺单独记住的习惯」对应的答复")).firstMatch
        XCTAssertTrue(pastAnswer.waitForExistence(timeout: 10), web.debugDescription)
        pastAnswer.tap()
        XCTAssertTrue(control("匹配消息").waitForExistence(timeout: 10))
        XCTAssertTrue(control("先看逾期的那一件").waitForExistence(timeout: 10))
        control("继续对话").tap()
        let savedPreferences = web.links.matching(NSPredicate(format: "label CONTAINS %@", "已保存的偏好")).firstMatch
        XCTAssertTrue(savedPreferences.waitForExistence(timeout: 10))
        savedPreferences.tap()
        XCTAssertTrue(control("手动整理").waitForExistence(timeout: 10))
        web.buttons["今天"].firstMatch.tap()
        XCTAssertTrue(create.waitForExistence(timeout: 10))
        create.tap()
        let primaryProject = control("执行电脑 / 工作区，书房电脑（主电脑） / sample")
        XCTAssertTrue(primaryProject.waitForExistence(timeout: 10))
        primaryProject.tap()
        let remote = control("执行电脑 · 笔记本")
        XCTAssertTrue(remote.waitForExistence(timeout: 10), app.debugDescription)
        remote.tap()
        XCTAssertTrue(exact("「笔记本」已连接，还没有可用项目").waitForExistence(timeout: 10))
        exact("添加工作区").tap()
        XCTAssertTrue(control("Shared").waitForExistence(timeout: 10))
        control("Shared").tap()
        XCTAssertTrue(control("existing").waitForExistence(timeout: 10))
        control("existing").tap()
        XCTAssertTrue(exact("读取子文件夹失败，请重试。").waitForExistence(timeout: 10))
        XCTAssertFalse(exact("使用「Shared」").exists)
        XCTAssertFalse(exact("使用「existing」").exists)
        XCTAssertTrue(exact("重试").exists)
        // Android uses Retry. Refresh must also reopen the requested child.
        exact("刷新目录").tap()
        let useExisting = exact("使用「existing」")
        XCTAssertTrue(useExisting.waitForExistence(timeout: 10))
        useExisting.tap()
        let bound = control("执行电脑 / 工作区，笔记本 / existing")
        XCTAssertTrue(bound.waitForExistence(timeout: 10))
        bound.tap()
        exact("添加工作区").tap()
        XCTAssertTrue(exact("新建项目").waitForExistence(timeout: 10))
        exact("新建项目").tap()
        let projectField = web.textFields["项目名称"].firstMatch
        XCTAssertTrue(projectField.waitForExistence(timeout: 10))
        projectField.tap()
        projectField.typeText("sample")
        exact("创建并选用").tap()
        XCTAssertTrue(control("执行电脑 / 工作区，笔记本 / sample").waitForExistence(timeout: 10))
        control("运行工具，选择工具").tap()
        control("T3 Code / 在此项目启用").tap()
        XCTAssertTrue(control("运行工具，T3 Code").waitForExistence(timeout: 10))
        firstMessage.tap()
        firstMessage.typeText("hello182")
        web.buttons["发送"].firstMatch.tap()
        XCTAssertTrue(exact("ok").waitForExistence(timeout: 20))
        XCTAssertTrue(exact("笔记本").waitForExistence(timeout: 10))
        XCTAssertTrue(exact("sample").waitForExistence(timeout: 10))
        XCTAssertTrue(control("思考等级由原工具管理").waitForExistence(timeout: 10))
        let remoteReply = web.textViews["继续会话"].firstMatch
        XCTAssertTrue(remoteReply.waitForExistence(timeout: 10))
        remoteReply.tap()
        remoteReply.typeText("again182")
        web.buttons["发送"].firstMatch.tap()
        XCTAssertTrue(control("未收到工作台回执").waitForExistence(timeout: 20))
        XCTAssertTrue(exact("continued").waitForExistence(timeout: 20))
        XCTAssertTrue(exact("desktop186").waitForExistence(timeout: 20))
        XCTAssertTrue(exact("desktop-replied").waitForExistence(timeout: 20))
        XCUIDevice.shared.press(.home)
        app.activate()
        XCTAssertTrue(control("未收到工作台回执").waitForExistence(timeout: 15))
        XCTAssertTrue(exact("desktop-replied").waitForExistence(timeout: 15))
        XCTAssertEqual(remoteReply.value as? String, "again182")
        app.terminate()
        app.launchEnvironment.removeValue(forKey: "LIFEAGENT_DOCUMENT_CASE")
        app.launch()
        XCTAssertTrue(retry.waitForExistence(timeout: 15), app.debugDescription)
        XCTAssertTrue(app.staticTexts["书房电脑"].exists)
        retry.tap()
        let sessions = web.buttons["会话"].firstMatch
        XCTAssertTrue(sessions.waitForExistence(timeout: 20))
        sessions.tap()
        XCTAssertTrue(control("hello182").waitForExistence(timeout: 10))
        control("hello182").tap()
        XCTAssertTrue(exact("笔记本").waitForExistence(timeout: 10))
        XCTAssertTrue(exact("sample").waitForExistence(timeout: 10))
        XCTAssertTrue(exact("desktop186").waitForExistence(timeout: 20))
        XCTAssertTrue(exact("desktop-replied").waitForExistence(timeout: 20))
        XCTAssertTrue(control("思考等级由原工具管理").waitForExistence(timeout: 10))
        XCTAssertTrue(control("上次发送未确认").waitForExistence(timeout: 10))
        remoteReply.tap()
        remoteReply.typeKey(.upArrow, modifierFlags: [])
        XCTAssertEqual(remoteReply.value as? String, "again182")
        web.buttons["发送"].firstMatch.tap()
        let pending = web.textViews.matching(NSPredicate(format: "value == %@", "again182")).firstMatch
        XCTAssertTrue(pending.waitForNonExistence(timeout: 10))
        remoteReply.tap()
        remoteReply.typeText("back186")
        for (key, expected): (XCUIKeyboardKey, String) in [(.upArrow, "desktop186"), (.upArrow, "again182"),
                                                           (.downArrow, "desktop186"), (.downArrow, "back186")] {
            remoteReply.typeKey(key, modifierFlags: [])
            XCTAssertEqual(remoteReply.value as? String, expected)
        }
        web.buttons["发送"].firstMatch.tap()
        XCTAssertTrue(exact("phone-replied").waitForExistence(timeout: 20))
        web.buttons["返回"].firstMatch.tap()
        more.tap()
        let approvals = web.links.matching(NSPredicate(format: "label BEGINSWITH %@", "待我审批")).firstMatch
        XCTAssertTrue(approvals.waitForExistence(timeout: 10))
        approvals.tap()
        let targets = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "执行电脑 · "))
        XCTAssertTrue(targets.firstMatch.waitForExistence(timeout: 10))
        let sources = targets.allElementsBoundByIndex.map(\.label)
        XCTAssertEqual(Set(sources), ["执行电脑 · 书房电脑（主电脑） · simulator\n工作区 · sample",
                                      "执行电脑 · 笔记本 · studio\n工作区 · sample"])
        for (i, action) in ["批准", "拒绝"].enumerated() {
            guard sources.indices.contains(i) else { return XCTFail("Missing approval source") }
            app.buttons.matching(identifier: action).element(boundBy: i).tap()
            XCTAssertTrue(app.navigationBars["确认本次操作"].waitForExistence(timeout: 10))
            XCTAssertTrue(app.staticTexts[sources[i]].waitForExistence(timeout: 10))
            if action == "批准" { XCTAssertFalse(app.buttons["确认批准"].isEnabled) }
            app.buttons["取消"].firstMatch.tap()
            XCTAssertTrue(app.navigationBars["待我审批"].waitForExistence(timeout: 10))
        }
        app.navigationBars["待我审批"].buttons["完成"].tap()
        XCTAssertTrue(studio.waitForExistence(timeout: 10))
        web.buttons["关闭"].firstMatch.tap()
        // Two recent project shortcuts can include a third project.
        // Select the same named project from the menu when it is not pinned.
        let allProjects = exact("全部项目")
        XCTAssertTrue(allProjects.waitForExistence(timeout: 10))
        for (computer, conversation) in [("书房电脑（主电脑）", "模拟器会话"), ("笔记本", "hello182")] {
            let shortcut = exact("sample · " + computer)
            if shortcut.exists {
                shortcut.tap()
            } else {
                exact("选择项目").tap()
                let item = control("sample / " + computer)
                XCTAssertTrue(item.waitForExistence(timeout: 10))
                item.tap()
            }
            XCTAssertTrue(shortcut.waitForExistence(timeout: 10))
            XCTAssertTrue(control(conversation).waitForExistence(timeout: 10))
        }
        allProjects.tap()
        exact("搜索会话").tap()
        exact("搜正文").tap()
        let dialogue = control("搜索对话正文")
        XCTAssertTrue(dialogue.waitForExistence(timeout: 10))
        dialogue.tap()
        dialogue.typeText("back186")
        XCTAssertTrue(control("sample · 笔记本").waitForExistence(timeout: 10))
        control("hello182").tap()
        XCTAssertTrue(control("正文搜索 · 只读片段").waitForExistence(timeout: 10))
        XCTAssertTrue(control("笔记本 · sample").waitForExistence(timeout: 10))
        XCTAssertTrue(control("打开完整会话").exists)
        web.buttons["返回"].firstMatch.tap()
        XCTAssertTrue(control("sample · 笔记本").waitForExistence(timeout: 10))
        web.buttons["会话列表"].firstMatch.tap()
        usage.tap()
        let byProject = web.buttons["项目"].firstMatch
        XCTAssertTrue(byProject.waitForExistence(timeout: 10))
        byProject.tap()
        for label in ["sample · 书房电脑（主电脑）", "sample · 笔记本"] {
            XCTAssertTrue(control(label).waitForExistence(timeout: 10))
        }
        web.buttons.matching(NSPredicate(format: "label CONTAINS %@", "今天")).firstMatch.tap()
        // Keep the primary online with a same-named project. The laptop
        // was explicitly chosen, but this new conversation has no text yet.
        app.terminate()
        app.launchEnvironment["LIFEAGENT_DOCUMENT_CASE"] = "laptop-offline"
        app.launch()
        XCTAssertTrue(create.waitForExistence(timeout: 10))
        // The first two previews above must not submit. Only this explicit
        // rejection test can write to the disposable workbench.
        more.tap()
        XCTAssertTrue(approvals.waitForExistence(timeout: 10))
        approvals.tap()
        let primaryTarget = "执行电脑 · 书房电脑（主电脑） · simulator\n工作区 · sample"
        let submittedSource = app.staticTexts["approval-receipt-source"]
        let originalTask = app.buttons["查看原会话"]
        for attempt in 1...2 {
            XCTAssertTrue(app.staticTexts[primaryTarget].waitForExistence(timeout: 10))
            let rows = targets.allElementsBoundByIndex.map(\.label)
            guard let index = rows.firstIndex(of: primaryTarget) else { return XCTFail("Primary not in approval list") }
            app.buttons.matching(identifier: "拒绝").element(boundBy: index).tap()
            XCTAssertTrue(app.navigationBars["确认本次操作"].waitForExistence(timeout: 10))
            XCTAssertTrue(app.staticTexts[primaryTarget].exists)
            app.buttons["确认拒绝"].tap()
            let message = attempt == 1 ? "工作台仍显示待审批" : "工作台已记录拒绝。执行电脑尚未确认收到"
            XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", message)).firstMatch.waitForExistence(timeout: 10))
            XCTAssertEqual(submittedSource.label, "原任务 · simulator\n" + primaryTarget)
            XCTAssertTrue(originalTask.wait(for: \.isEnabled, toEqual: true, timeout: 10))
            if attempt == 1 {
                XCTAssertFalse(app.buttons["拒绝"].firstMatch.isEnabled)
                app.buttons["刷新"].tap()
                XCTAssertTrue(app.buttons["拒绝"].firstMatch.wait(for: \.isEnabled, toEqual: true, timeout: 10))
                XCTAssertEqual(submittedSource.label, "原任务 · simulator\n" + primaryTarget)
            }
        }
        XCTAssertFalse(app.staticTexts[primaryTarget].exists)
        XCTAssertTrue(app.staticTexts["执行电脑 · 笔记本 · studio\n工作区 · sample"].exists)
        originalTask.tap()
        XCTAssertTrue(app.navigationBars["待我审批"].waitForNonExistence(timeout: 10), app.debugDescription)
        checkUnconfirmedTurn()
        web.buttons["返回"].firstMatch.tap()
        XCTAssertTrue(create.waitForExistence(timeout: 10), web.debugDescription)
        create.tap()
        XCTAssertTrue(control("「笔记本」未连接。要用「sample」").waitForExistence(timeout: 10))
        XCTAssertTrue(control("执行电脑 / 工作区，选择工作区").exists)
        firstMessage.tap()
        firstMessage.typeText("wait186")
        let waitingSend = web.buttons["发送"].firstMatch
        XCTAssertTrue(waitingSend.exists)
        XCTAssertFalse(waitingSend.isEnabled)
        app.terminate()
        app.launchEnvironment["LIFEAGENT_DOCUMENT_CASE"] = "list-recovery"
        app.launch()
        app.launchEnvironment.removeValue(forKey: "LIFEAGENT_DOCUMENT_CASE")
        XCTAssertTrue(resume.waitForExistence(timeout: 15))
        resume.tap()
        XCTAssertTrue(control("暂时无法读取电脑和工作区").waitForExistence(timeout: 10))
        XCTAssertEqual(firstMessage.value as? String, "wait186")
        XCTAssertFalse(waitingSend.isEnabled)
        // No manual retry and no selection of the primary's same-named project.
        XCTAssertTrue(control("执行电脑 / 工作区，笔记本 / sample").waitForExistence(timeout: 20))
        XCTAssertEqual(firstMessage.value as? String, "wait186")
        XCTAssertTrue(waitingSend.isEnabled)
        web.buttons["清空草稿"].firstMatch.tap()
        web.buttons["清空"].firstMatch.tap()
        web.buttons["返回"].firstMatch.tap()
        XCTAssertTrue(studio.waitForExistence(timeout: 10))
        studio.tap()
        let first = app.buttons["Desk185"]
        XCTAssertTrue(first.waitForExistence(timeout: 10))
        first.tap()
        XCTAssertTrue(renamed.waitForExistence(timeout: 40), app.debugDescription)
        renamed.tap()
        XCTAssertTrue(nickname.waitForExistence(timeout: 5))
        nickname.tap()
        XCTAssertTrue(edit.waitForExistence(timeout: 5))
        edit.tap()
        edit.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: "Desk185".count))
        app.alerts["本机备注"].buttons["保存"].tap()
        XCTAssertTrue(app.staticTexts["测试工作台"].waitForExistence(timeout: 5))
        keepHub.tap()
        XCTAssertTrue(chooseWorkspace.waitForExistence(timeout: 10))
        XCTAssertTrue(resume.waitForExistence(timeout: 40), app.debugDescription)
        resume.tap()
        XCTAssertTrue(firstMessage.waitForExistence(timeout: 10))
        XCTAssertEqual(firstMessage.value as? String, "draft137")
    }
    #endif
}
