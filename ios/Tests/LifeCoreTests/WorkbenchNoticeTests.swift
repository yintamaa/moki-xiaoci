import XCTest
@testable import LifeCore

final class WorkbenchNoticeTests: XCTestCase {
    private let hub = Hub(origin: URL(string: "https://10.0.0.1:32160")!, pin: String(repeating: "a", count: 64),
                          name: "Mac", token: String(repeating: "b", count: 64))

    private func notification(_ kind: String, _ url: String, task: String = "t261228-abc123") -> WorkbenchNotice {
        WorkbenchNotice(notification: ["kind": kind, "url": url, "title": "需要确认",
                                       "data": ["task_id": task, "approval_id": "review-2"]])
    }

    func testTaskAndApprovalOpenOnlyTheMatchingTask() throws {
        let book = try HubBook(data: JSONEncoder().encode(hub), legacyRevision: 2)
        for kind in ["task", "task_done", "task_failed", "team_plan", "approval"] {
            for url in ["#/todo?t=t261228-abc123", "#/session?id=t261228-abc123"] {
                let notice = notification(kind, url)
                XCTAssertEqual(notice.title, "需要确认")
                XCTAssertEqual(notice.route(in: book, for: hub, revision: 2), "#/todo?t=t261228-abc123")
            }
        }
        // A delayed close action must distinguish two successive notices with the same title.
        XCTAssertNotEqual(notification("task", "#/todo?t=t261228-abc123").id,
                          notification("task", "#/todo?t=t261228-abc123").id)
    }

    func testNonTaskAndUnrelatedDestinationsStayInformational() {
        for kind in ["test", "outside", "assistant", "assistant_done", "message", ""] {
            XCTAssertNil(notification(kind, "#/todo?t=t261228-abc123").taskID)
        }
        for url in ["", "#/today", "#/messages", "#/todo?t=other", "#/todo?t=t261228-abc123&agent=other",
                    "life-agent://phone/approvals", "https://example.com/#/todo?t=t261228-abc123", "#/session?id=review-2"] {
            XCTAssertNil(notification("approval", url).taskID)
        }
        for task in ["", "a/b", "../a", "a%2fb", "a&b", "a\n", String(repeating: "a", count: 129)] {
            XCTAssertNil(notification("task_done", "#/todo?t=" + task, task: task).taskID)
        }
        XCTAssertNil(WorkbenchNotice(notification: ["kind": "task", "url": "#/todo?t=task"]).taskID)
        XCTAssertNil(WorkbenchNotice("连接状态").taskID)
    }

    func testSwitchingForgettingAndReenrollmentDoNotRedirectOldNotice() throws {
        let notice = notification("approval", "#/todo?t=simulator", task: "simulator")
        var book = try HubBook(data: JSONEncoder().encode(hub), legacyRevision: 2)
        let other = Hub(origin: hub.origin, pin: String(repeating: "c", count: 64), name: hub.name, token: hub.token)
        try book.select(other, fromSaved: false)
        XCTAssertNil(notice.route(in: book, for: hub, revision: book.draftGeneration))
        try book.select(hub.withVerifiedName("书房电脑"), fromSaved: true)
        XCTAssertEqual(notice.route(in: book, for: hub, revision: 2), "#/todo?t=simulator")
        XCTAssertNil(notice.route(in: book, for: hub, revision: 1))
        let replacement = Hub(origin: hub.origin, pin: hub.pin, name: hub.name, token: String(repeating: "d", count: 64))
        try book.select(replacement, fromSaved: false)
        XCTAssertNil(notice.route(in: book, for: hub, revision: book.draftGeneration))
        book.forget(replacement)
        XCTAssertNil(notice.route(in: book, for: hub, revision: 2))
    }
}
