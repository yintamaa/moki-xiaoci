import XCTest
@testable import LifeCore

final class HubBookTests: XCTestCase {
    private func hub(_ key: String, token: String) -> Hub {
        Hub(origin: URL(string: "https://10.0.0.1:32160")!, pin: String(repeating: key, count: 64),
            name: "Mac", token: String(repeating: token, count: 64))
    }

    func testWorkspaceTitleKeepsAValidLocalNoteOnTheSameDevice() {
        let computer = hub("a", token: "c")
        XCTAssertEqual(computer.workspaceTitle(note: "  书房  "), "书房")
        XCTAssertEqual(computer.workspaceTitle(note: "无效\n名字"), "Mac")
        XCTAssertEqual(computer.workspaceTitle(note: nil), "Mac")
        XCTAssertEqual(computer.name, "Mac")
    }

    func testVerifiedRenamePreservesPairingAndLocalNote() throws {
        let saved = hub("a", token: "c")
        let renamed = saved.withVerifiedName("  主工作台  ")
        XCTAssertEqual(renamed.workspaceTitle(note: nil), "主工作台")
        XCTAssertEqual(renamed.workspaceTitle(note: "书房"), "书房")
        XCTAssertTrue(renamed.sameAuthorization(as: saved))
        let old = try JSONDecoder().decode(DeviceInfo.self, from: Data(#"{"user":"android"}"#.utf8))
        for invalid in [old.workspace, "", "无效\n名称", String(repeating: "A", count: 49)] {
            XCTAssertEqual(saved.withVerifiedName(invalid), saved)
        }
    }

    func testLegacyPairSwitchAndReturn() throws {
        let a = hub("a", token: "c"), b = hub("b", token: "d")
        var book = try HubBook(data: JSONEncoder().encode(a), legacyRevision: 7)
        XCTAssertEqual(book.current, a)
        XCTAssertThrowsError(try book.select(b, fromSaved: true))
        try book.select(b, fromSaved: false)
        XCTAssertEqual(book.others, [a])
        XCTAssertEqual(book.draftGeneration, 8)
        book = try HubBook(data: JSONEncoder().encode(book), legacyRevision: 0)
        try book.select(a, fromSaved: true)
        XCTAssertEqual(book.current, a)
        XCTAssertEqual(book.draftGeneration, 7)
        XCTAssertEqual(book.others, [b])
        let replacement = hub("b", token: "e")
        XCTAssertThrowsError(try book.select(replacement, fromSaved: true))
        try book.select(replacement, fromSaved: false)
        XCTAssertEqual(book.draftGeneration, 9)
        book.forget(b)
        XCTAssertEqual(book.current, replacement)
        book.forget(replacement)
        XCTAssertNil(book.current)
        XCTAssertEqual(book.others, [a])
        try book.select(a, fromSaved: true)
        XCTAssertEqual(book.draftGeneration, 7)
        XCTAssertThrowsError(try book.select(b, fromSaved: true))
        XCTAssertThrowsError(try HubBook(data: Data("{}".utf8), legacyRevision: 0))
    }

    private func checkComputerChanges(on hub: Hub, marker: URL?, all: Bool = false) async throws {
        struct Change: Decodable { let source: String }
        struct Computer: Decodable {
            struct Project: Decodable { let name: String; let path: String }
            struct Info: Decodable { let workspaces: [Project]? }
            let info: Info?
            var sample: String? { info?.workspaces?.first { $0.name == "sample" }?.path }
            let name: String
            let online: Bool
            let project_access: String?
            let display_name: String?
            let workspace_host: Bool?
            let this_computer: Bool?
        }
        let client = try HubClient(hub)
        let subscribed = expectation(description: "node change stream connected")
        let left = expectation(description: "selected computer offline")
        let returned = expectation(description: "original computer ready again")
        let stream = Task {
            var offline = false
            // An out-of-date cursor gives a first event after the subscription is live.
            try await client.events("/api/events", since: "-1") { event in
                guard event.name == "changed",
                      let change = try? JSONDecoder().decode(Change.self, from: Data(event.data.utf8)) else { return }
                if change.source.isEmpty { subscribed.fulfill(); return }
                guard change.source == "nodes", let reply = try? await client.send("/api/nodes"),
                      let list = try? JSONDecoder().decode([Computer].self, from: reply.data),
                      let node = list.first(where: { $0.name == "studio" }),
                      let home = list.first(where: { $0.name == "simulator" }) else { return }
                if !node.online && home.online == !all && !offline {
                    XCTAssertEqual(node.display_name, "笔记本")
                    XCTAssertNil(node.this_computer)
                    XCTAssertEqual(home.display_name, "书房电脑")
                    XCTAssertEqual(home.workspace_host, true)
                    XCTAssertNil(home.this_computer)
                    if marker == nil { XCTAssertNotNil(home.sample) }
                    offline = true
                    left.fulfill()
                }
                if offline && home.online && node.online && node.project_access == "ready" {
                    if marker == nil {
                        XCTAssertNotNil(node.sample)
                        XCTAssertNotEqual(node.sample, home.sample)
                    }
                    returned.fulfill()
                }
            }
        }
        defer { stream.cancel(); client.close() }
        await fulfillment(of: [subscribed], timeout: 8)
        if let marker {
            try Data().write(to: marker, options: .withoutOverwriting)
        } else {
            let page = try await client.send("/?simulator_case=laptop-offline")
            XCTAssertEqual(page.status, 200)
        }
        await fulfillment(of: [left], timeout: 8)
        if let marker {
            try FileManager.default.removeItem(at: marker)
        } else {
            let page = try await client.send("/")
            XCTAssertEqual(page.status, 200)
        }
        await fulfillment(of: [returned], timeout: 8)
        if marker == nil {
            let interruptedPage = try await client.send("/?simulator_case=list-recovery")
            XCTAssertEqual(interruptedPage.status, 200)
            let unavailable = try await client.send("/api/nodes")
            XCTAssertEqual(unavailable.status, 503)
            let healthy = try await client.send("/api/tasks?limit=1")
            XCTAssertEqual(healthy.status, 200)
            let restoredPage = try await client.send("/")
            XCTAssertEqual(restoredPage.status, 200)
            let list = try await client.send("/api/nodes").decode([Computer].self)
            let studio = try XCTUnwrap(list.first { $0.name == "studio" && $0.online })
            let home = try XCTUnwrap(list.first { $0.name == "simulator" && $0.online })
            XCTAssertNotNil(studio.sample)
            XCTAssertNotEqual(studio.sample, home.sample)
        }
    }

    private func checkSecondaryPhone(on hub: Hub, archive: Bool = false) async throws {
        struct Hint: Decodable {
            let workspace: String
            let receivesElsewhere: Bool
            let sharedWorkspaceName: String
            let workspaceScope: String?
            let manage: Bool
        }
        struct TaskRow: Decodable { let id: String }
        struct Computer: Decodable {
            struct Info: Decodable {
                struct Item: Decodable { let name: String }
                let workspaces: [Item]
                let runtimes: [Item]
            }
            let name: String
            let online: Bool
            let info: Info?
        }
        let client = try HubClient(hub)
        defer { client.close() }
        let info = try await client.send("/api/device/info").decode(Hint.self)
        XCTAssertEqual(info.workspace, "笔记本")
        XCTAssertTrue(info.receivesElsewhere)
        XCTAssertEqual(info.sharedWorkspaceName, archive ? "书房工作台" : "书房电脑")
        XCTAssertNil(info.workspaceScope)
        XCTAssertFalse(info.manage)
        let nodes = try await client.send("/api/nodes").decode([Computer].self)
        if archive {
            XCTAssertEqual(nodes.map(\.name), ["资料机"])
            let machine = try XCTUnwrap(nodes.first)
            XCTAssertTrue(machine.online)
            XCTAssertEqual(machine.info?.workspaces.map(\.name), ["sample"])
            XCTAssertEqual(machine.info?.runtimes.map(\.name), ["t3"])
        } else {
            XCTAssertTrue(nodes.isEmpty)
        }
        let tasks = try await client.send("/api/tasks").decode([TaskRow].self)
        XCTAssertEqual(tasks.map(\.id), ["studio-private"])
    }

    private func checkNoticeRecovery(on hub: Hub, book: HubBook) async throws {
        let client = try HubClient(hub)
        let received = expectation(description: "Replayed task notification after dropping the device stream")
        let stream = Task {
            var cursor = ""
            for _ in 0..<2 {
                try await client.events("/api/device/stream", since: cursor) { event in
                    if !event.id.isEmpty { cursor = event.id }
                    guard event.name == "notify",
                          let body = try? JSONSerialization.jsonObject(with: Data(event.data.utf8)) as? [String: Any] else { return }
                    let notice = WorkbenchNotice(notification: body)
                    XCTAssertEqual(notice.title, "模拟器收到了新消息")
                    XCTAssertEqual(notice.route(in: book, for: hub, revision: book.draftGeneration), "#/todo?t=simulator")
                    received.fulfill()
                }
            }
        }
        defer { stream.cancel(); client.close() }
        await fulfillment(of: [received], timeout: 8)
        struct Target: Decodable { let id, title, node, workspace: String }
        let target = try await client.send("/api/tasks/simulator").decode(Target.self)
        XCTAssertEqual([target.id, target.title, target.node, target.workspace], ["simulator", "模拟器会话", "simulator", "sample"])
    }

    private func checkApprovalSources(_ client: HubClient, task: String) async throws {
        for _ in 0..<50 {
            let rows = try await client.pendingApprovals()
            if rows.count == 2 {
                let main = try XCTUnwrap(rows.first { $0.task_id == "simulator" })
                let other = try XCTUnwrap(rows.first { $0.task_id == task })
                XCTAssertEqual(main.execution, "执行电脑 · 书房电脑（主电脑） · simulator\n工作区 · sample")
                XCTAssertEqual(other.execution, "执行电脑 · 笔记本 · studio\n工作区 · sample")
                XCTAssertTrue(main.reviewable && other.reviewable)
                XCTAssertNotEqual(main.id, other.id)
                return
            }
            try await Task.sleep(for: .milliseconds(100))
        }
        XCTFail("Missing two approval requests from different computers")
    }

    private func checkProjectSelection(on hub: Hub) async throws {
        typealias Object = [String: Any]
        var client = try HubClient(hub)
        defer { client.close() }
        func post(_ path: String, _ payload: Object, status: Int = 200, requestID: String = UUID().uuidString) async throws -> Object {
            let body = try JSONSerialization.data(withJSONObject: payload)
            var headers = ["x-lifeagent-admin": "1", "content-type": "application/json"]
            if path == "tasks" || path.hasSuffix("/input") || path.hasSuffix("/action") { headers["idempotency-key"] = requestID }
            let envelope: Object = ["id": 1, "path": "/api/" + path, "method": "POST",
                "headers": headers,
                "body": String(decoding: body, as: UTF8.self)]
            let message = try JSONSerialization.data(withJSONObject: envelope)
            let request = try BridgeRequest.parse(String(decoding: message, as: UTF8.self))
            let result = try await request.send(using: client)
            let reply = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(result.utf8)) as? Object)
            XCTAssertEqual(reply["status"] as? Int, status)
            guard status != 204 else { return [:] }
            let text = try XCTUnwrap(reply["body"] as? String)
            return try XCTUnwrap(JSONSerialization.jsonObject(with: Data(text.utf8)) as? Object)
        }
        // Use the paired transport and the native web bridge on the same
        // fixture seen by the phone UI tests. Never run a real model here.
        let replyPath = "conversations/extension%3Alarkx%3Alarkx%3Ac2FtcGxl/auto-reply"
        let admin = ["x-lifeagent-admin": "1"]
        let replies = try await client.send("/api/auto-replies", headers: admin)
        let managedReplies = try XCTUnwrap(JSONSerialization.jsonObject(with: replies.data) as? [Object])
        XCTAssertEqual(managedReplies.first?["mode"] as? String, "shadow")
        let replyDetail = try await client.send("/api/" + replyPath, headers: admin)
        let view = try XCTUnwrap(JSONSerialization.jsonObject(with: replyDetail.data) as? Object)
        let state = try XCTUnwrap(view["state"] as? Object)
        let turn = try XCTUnwrap(state["current"] as? Object)
        XCTAssertEqual(turn["status"] as? String, "observed")
        XCTAssertEqual(turn["actual"] as? String, "早呀")
        XCTAssertEqual(view["writable"] as? Bool, false)
        _ = try await post(replyPath, ["action": "stop", "revision": 1], status: 204)
        let cleared = try await client.send("/api/auto-replies", headers: admin)
        let after = try XCTUnwrap(JSONSerialization.jsonObject(with: cleared.data) as? [Object])
        XCTAssertTrue(after.isEmpty)
        let commandPath = "conversations/extension%3Alarkx%3Alarkx%3AY29tbWFuZHM/commands"
        let shortcuts = try await client.send("/api/command-chats", headers: admin)
        let rooms = try XCTUnwrap(JSONSerialization.jsonObject(with: shortcuts.data) as? [Object])
        XCTAssertEqual(rooms.first?["prefix"] as? String, "/问")
        let settings = try await client.send("/api/" + commandPath, headers: admin)
        let shortcut = try XCTUnwrap(JSONSerialization.jsonObject(with: settings.data) as? Object)
        XCTAssertEqual(shortcut["mention"] as? Bool, true)
        XCTAssertEqual(shortcut["placement"] as? String, "quoted")
        XCTAssertEqual(shortcut["live"] as? Bool, false)
        _ = try await post(commandPath, ["agent": "", "revision": 1], status: 200)
        let revoked = try await client.send("/api/command-chats", headers: admin)
        let remaining = try XCTUnwrap(JSONSerialization.jsonObject(with: revoked.data) as? [Object])
        XCTAssertTrue(remaining.isEmpty)
        let board = try await client.send("/api/managed")
        let dashboard = try XCTUnwrap(JSONSerialization.jsonObject(with: board.data) as? Object)
        XCTAssertEqual(dashboard["can_manage"] as? Bool, true)
        XCTAssertEqual(dashboard["knowledge_preview"] as? Bool, true)
        let cards = try XCTUnwrap(dashboard["runs"] as? [Object])
        let card = try XCTUnwrap(cards.first { $0["id"] as? String == "fixture-job" })
        XCTAssertEqual(card["state"] as? String, "ready")
        XCTAssertEqual(card["reviewed"] as? Bool, true)
        let detail = try await client.send("/api/managed/runs/fixture-job")
        let job = try XCTUnwrap(JSONSerialization.jsonObject(with: detail.data) as? Object)
        let notes = try XCTUnwrap(job["knowledge"] as? [Object])
        XCTAssertEqual(notes.first?["text"] as? String, "图片格式以文件头为准")
        XCTAssertEqual(notes.first?["source"] as? String, "相册规范")
        XCTAssertNil(card["knowledge"])
        let pinned = try XCTUnwrap(job["head"] as? String)
        let revision = try XCTUnwrap(job["revision"] as? Int)
        let evidence = try XCTUnwrap(job["steps"] as? [Object])
        XCTAssertTrue(evidence.contains { $0["kind"] as? String == "review" && $0["version"] as? String == pinned })
        let decision: Object = ["action":"accept", "revision":revision, "version":pinned]
        _ = try await post("managed/runs/fixture-job", ["action":"accept", "revision":revision, "version":"stale"], status:409)
        let accepted = try await post("managed/runs/fixture-job", decision)
        XCTAssertEqual(accepted["state"] as? String, "accepted")
        _ = try await post("managed/runs/fixture-job", decision, status:409)
        let nodes = try await client.send("/api/nodes")
        let list = try XCTUnwrap(JSONSerialization.jsonObject(with: nodes.data) as? [Object])
        let computer = try XCTUnwrap(list.first { $0["name"] as? String == "studio" })
        XCTAssertEqual(computer["project_access"] as? String, "ready")
        XCTAssertEqual(computer["display_name"] as? String, "笔记本")
        XCTAssertNil(computer["this_computer"])
        let main = try XCTUnwrap(list.first { $0["name"] as? String == "simulator" })
        XCTAssertEqual(main["workspace_host"] as? Bool, true)
        XCTAssertEqual(main["display_name"] as? String, "书房电脑")
        XCTAssertNil(main["this_computer"])
        let roots = try await post("nodes/projects", ["node":"studio", "action":"browse"])
        let folders = try XCTUnwrap(roots["folders"] as? [Object])
        let root = try XCTUnwrap(folders.first { $0["name"] as? String == "Shared" }?["path"] as? String)
        let page = try await post("nodes/projects", ["node":"studio", "action":"browse", "path":root])
        let existing = try XCTUnwrap((page["folders"] as? [Object])?.first?["path"] as? String)
        _ = try await post("nodes/projects", ["node":"studio", "action":"create", "path":root, "name":"existing"], status:409)
        let child: Object = ["node":"studio", "action":"browse", "path":existing]
        _ = try await post("nodes/projects", child, status:503)
        let opened = try await post("nodes/projects", child)
        XCTAssertEqual(opened["path"] as? String, existing)
        _ = try await post("nodes/projects", ["node":"studio", "action":"bind", "path":existing, "name":"existing"])
        let result = try await post("nodes/projects", ["node":"studio", "action":"create", "path":root, "name":"sample"])
        let info = try XCTUnwrap(result["info"] as? Object)
        let tools = try XCTUnwrap(info["tools"] as? [Object])
        let keys = try XCTUnwrap(tools.first { $0["name"] as? String == "t3" }?["keys"] as? [String:String])
        let key = try XCTUnwrap(keys["sample"])
        _ = try await post("nodes/tools", ["node":"studio", "action":"enable", "workspace":"sample", "runtime":"t3", "key":key])
        let catalog = try await client.send("/api/session/models?node=studio&workspace=sample&runtime=t3")
        XCTAssertEqual(catalog.status, 200)
        let model = try XCTUnwrap(JSONSerialization.jsonObject(with: catalog.data) as? Object)
        XCTAssertEqual(model["runtime"] as? String, "t3")
        XCTAssertEqual(model["can_effort"] as? Bool, false)
        let task = try await post("tasks", ["node":"studio", "workspace":"sample", "runtime":"t3", "instruction":"hello182",
            "workspace_target":["path":root + "/sample", "worktree":false] as Object], status:201)
        let id = try XCTUnwrap(task["id"] as? String)
        func waitForReply(_ expected: String) async throws {
            for _ in 0..<60 {
                let reply = try await client.send("/api/tasks/" + id)
                let row = try XCTUnwrap(JSONSerialization.jsonObject(with: reply.data) as? Object)
                if row["status"] as? String == "idle", row["result"] as? String == expected {
                    XCTAssertEqual(row["workspace"] as? String, "sample")
                    XCTAssertEqual(row["node"] as? String, "studio")
                    XCTAssertEqual(row["workdir"] as? String, root + "/sample")
                    XCTAssertEqual(row["session_id"] as? String, "original")
                    return
                }
                try await Task.sleep(for: .milliseconds(100))
            }
            XCTFail("Did not receive \(expected) on the original task")
        }
        try await waitForReply("ok")
        // The native bridge exposes status and body, without ETag headers.
        func feed(_ cursor: String = "", status: Int = 200) async throws -> Object {
            let path = "/api/task-feed?sync=1" + (cursor.isEmpty ? "" : "&cursor=" + cursor)
            let envelope: Object = ["id": 2, "path": path, "method": "GET", "headers": [String:String]()]
            let message = try JSONSerialization.data(withJSONObject: envelope)
            let request = try BridgeRequest.parse(String(decoding: message, as: UTF8.self))
            let result = try await request.send(using: client)
            let reply = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(result.utf8)) as? Object)
            XCTAssertEqual(reply["status"] as? Int, status)
            let text = try XCTUnwrap(reply["body"] as? String)
            if status == 204 { XCTAssertTrue(text.isEmpty); return [:] }
            return try XCTUnwrap(JSONSerialization.jsonObject(with: Data(text.utf8)) as? Object)
        }
        let first = try await feed()
        let rows = try XCTUnwrap(first["items"] as? [Object])
        let summary = try XCTUnwrap(rows.first { $0["id"] as? String == id })
        XCTAssertEqual(summary["result_preview"] as? String, "ok")
        XCTAssertNil(summary["result"])
        XCTAssertNil(summary["instruction"])
        let cursor = try XCTUnwrap(first["cursor"] as? String)
        _ = try await feed(cursor, status: 204)
        let requestID = UUID().uuidString
        let uncertain = try await post("tasks/" + id + "/input", ["text":"again182"], status:502, requestID:requestID)
        XCTAssertEqual(uncertain["unconfirmed"] as? Bool, true)
        try await waitForReply("desktop-replied")
        let changes = try await feed(cursor)
        XCTAssertEqual(changes["base"] as? String, cursor)
        let changed = try XCTUnwrap(changes["items"] as? [Any]).compactMap { $0 as? Object }
        XCTAssertEqual(changed.first { $0["id"] as? String == id }?["result_preview"] as? String, "desktop-replied")
        func liveControls() async throws -> Object {
            let detail = try await client.send("/api/tasks/live")
            XCTAssertEqual(detail.status, 200)
            let row = try XCTUnwrap(JSONSerialization.jsonObject(with: detail.data) as? Object)
            return try XCTUnwrap(row["controls"] as? Object)
        }
        func queued(_ expected: String) async throws -> String {
            let controls = try await liveControls()
            XCTAssertEqual(controls["withdraw_receipt"] as? Bool, true)
            let item = try XCTUnwrap(controls["pending"] as? Object)
            XCTAssertEqual(item["text"] as? String, expected)
            return try XCTUnwrap(item["id"] as? String)
        }
        let original = try await queued("queued121")
        let controls = try await liveControls()
        let ticket = try XCTUnwrap(controls["ticket"] as? String)
        XCTAssertFalse(ticket.isEmpty)
        let steerID = UUID().uuidString
        let lostSteer = try await post("tasks/live/action", ["mode":"steer", "text":"steer186", "ticket":ticket],
                                       status:502, requestID:steerID)
        XCTAssertEqual(lostSteer["unconfirmed"] as? Bool, true)
        _ = try await post("tasks/live/action", ["mode":"steer-receipt"], status:204, requestID:steerID)
        let stillQueued = try await queued("queued121")
        XCTAssertEqual(stillQueued, original)
        let withdrawID = UUID().uuidString
        let lost = try await post("tasks/live/action", ["mode":"withdraw", "ticket":original, "recover":true],
                                  status:502, requestID:withdrawID)
        XCTAssertEqual(lost["unconfirmed"] as? Bool, true)
        // Cold launch using the legacy single-pair record. A failed document
        // request must not invalidate its draft or replay the previous input.
        client.close()
        let legacy = try HubBook(data: JSONEncoder().encode(hub), legacyRevision: 5)
        XCTAssertEqual(legacy.draftGeneration, 5)
        client = try HubClient(XCTUnwrap(legacy.current))
        let interrupted = try await client.send("/")
        XCTAssertEqual(interrupted.status, 503)
        let retry = try await client.send("/")
        XCTAssertEqual(retry.status, 200)
        let replacement = try await queued("next121")
        XCTAssertNotEqual(original, replacement)
        let restored = try await post("tasks/live/action", ["mode":"withdraw-receipt"], requestID:withdrawID)
        XCTAssertEqual(restored["text"] as? String, "queued121")
        XCTAssertNil(restored["id"])
        _ = try await post("tasks/live/action", ["mode":"withdraw-saved"], status:204, requestID:withdrawID)
        let unchanged = try await queued("next121")
        XCTAssertEqual(unchanged, replacement)
        try await waitForReply("desktop-replied")
        _ = try await post("tasks/" + id + "/input", ["text":"again182"], status:204, requestID:requestID)
        _ = try await post("tasks/" + id + "/input", ["text":"back186"], status:204)
        try await waitForReply("phone-replied")
        let response = try await client.send("/api/tasks/" + id + "/events")
        let events = try XCTUnwrap(JSONSerialization.jsonObject(with: response.data) as? [Object])
        let prompts = events.compactMap { event -> String? in
            guard event["type"] as? String == "user" else { return nil }
            return (event["payload"] as? Object)?["text"] as? String
        }
        XCTAssertEqual(prompts, ["hello182", "again182", "desktop186", "back186"])
        // A saved conversation and its usage still belong to the selected
        // laptop after a handoff, even though both projects are named sample.
        let matches = try await post("tasks/search", ["query":"back186"])
        let hits = try XCTUnwrap(matches["hits"] as? [Object])
        XCTAssertFalse(hits.isEmpty)
        for hit in hits {
            XCTAssertEqual(hit["id"] as? String, id)
            XCTAssertEqual(hit["node"] as? String, "studio")
            XCTAssertEqual(hit["workspace"] as? String, "sample")
        }
        let usage = try await client.send("/api/usage")
        let report = try XCTUnwrap(JSONSerialization.jsonObject(with: usage.data) as? Object)
        let buckets = try XCTUnwrap(report["rows"] as? [Object])
        let hosts = buckets.filter { $0["workspace"] as? String == "sample" }.compactMap { $0["node"] as? String }
        XCTAssertEqual(Set(hosts), ["simulator", "studio"])
        try await checkApprovalSources(client, task: id)
    }

    func testPairedSwitchAndRecovery() async throws {
        let environment = ProcessInfo.processInfo.environment
        guard environment["MOBILE_TEST_PLATFORM"] == "ios", let directory = environment["MOKI_TEST_SWITCH_DIR"] else {
            throw XCTSkip("Requires two isolated Hubs from scripts/mobile-test.sh ios --swift-only")
        }
        func pair(_ code: String) async throws -> Hub {
            let enrollment = try Enrollment(invite: Invite(code), deviceName: "Swift test")
            _ = try await enrollment.begin()
            for _ in 0..<20 {
                try await Task.sleep(for: .milliseconds(150))
                if let hub = try await enrollment.poll() { return hub }
            }
            throw PhoneError.expired
        }
        let a = try await pair("ZZZZZ0000000")
        try await checkSecondaryPhone(on: a)
        let b = try await pair("ZZZZZ1000000")
        XCTAssertNotEqual(a.pin, b.pin)
        XCTAssertEqual(b.name, "书房电脑")
        let stale = Hub(origin: a.origin, pin: a.pin, name: "配对时的旧名称", token: a.token, routes: a.routes)
        var book = try HubBook(data: JSONEncoder().encode(stale), legacyRevision: 4)
        try book.select(b, fromSaved: false)
        try await checkNoticeRecovery(on: b, book: book)
        let marker = URL(fileURLWithPath: directory).appendingPathComponent("offline.node")
        try await checkComputerChanges(on: XCTUnwrap(book.current), marker: marker)
        try await checkProjectSelection(on: XCTUnwrap(book.current))
        // Exercise the simulator launch path after both computers have
        // a project called sample, including the saved registration on return.
        try await checkComputerChanges(on: XCTUnwrap(book.current), marker: nil)
        let all = URL(fileURLWithPath: directory).appendingPathComponent("offline.all")
        try await checkComputerChanges(on: XCTUnwrap(book.current), marker: all, all: true)
        let back = try await book.verifiedTarget(a)
        XCTAssertEqual(back.name, "笔记本")
        XCTAssertTrue(back.sameAuthorization(as: a))
        try book.select(back, fromSaved: true)
        XCTAssertEqual(book.draftGeneration, 4)
        try await checkSecondaryPhone(on: back, archive: true)

        let offline = URL(fileURLWithPath: directory).appendingPathComponent("offline")
        try Data().write(to: offline, options: .withoutOverwriting)
        do {
            _ = try await book.verifiedTarget(b)
            XCTFail("Cannot switch while target reports unavailable")
        } catch PhoneError.network {}
        XCTAssertEqual(book.current?.pin, a.pin)
        try FileManager.default.removeItem(at: offline)
        let retry = try await book.verifiedTarget(b)
        XCTAssertEqual(retry.name, "书房工作台")
        XCTAssertTrue(retry.sameAuthorization(as: b))
        try book.select(retry, fromSaved: true)
        XCTAssertEqual(book.current?.pin, b.pin)
        XCTAssertEqual(book.draftGeneration, 5)
    }
}
