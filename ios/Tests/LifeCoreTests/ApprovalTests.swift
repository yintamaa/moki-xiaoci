import Foundation
import XCTest
@testable import LifeCore

final class ApprovalTests: XCTestCase {
    private func reply(_ status: Int, _ text: String) -> Reply {
        Reply(status: status, data: Data(text.utf8), headers: [:])
    }

    func testReceiptMustMatchDecisionAndRequest() throws {
        let allowed = reply(200, #"{"id":"first","status":"allowed"}"#)
        let denied = reply(200, #"{"id":"first","status":"denied"}"#)
        XCTAssertEqual(try approvalReceipt(allowed, id: "first", allow: true), "已批准本次操作")
        XCTAssertEqual(try approvalReceipt(denied, id: "first", allow: false), "已拒绝本次操作")
        XCTAssertThrowsError(try approvalReceipt(denied, id: "first", allow: true))
        XCTAssertThrowsError(try approvalReceipt(allowed, id: "second", allow: true))
        XCTAssertThrowsError(try approvalReceipt(reply(204, ""), id: "first", allow: false))
    }

    func testConcurrentDecisionIsNeverReportedAsLocalSuccess() throws {
        for state in ["allowed", "denied", "expired"] {
            let conflict = reply(409, #"{"approval":{"id":"first","status":"\#(state)"}}"#)
            XCTAssertTrue(try approvalReceipt(conflict, id: "first", allow: true).contains("本次决定未写入"))
            XCTAssertThrowsError(try approvalReceipt(conflict, id: "second", allow: true))
        }
        let incomplete = reply(409, #"{"approval":{"id":"first","status":"pending"}}"#)
        XCTAssertThrowsError(try approvalReceipt(incomplete, id: "first", allow: false))
    }

    func testDeliveryFailureReportsOnlyTheVerifiedRecordAndNeverClaimsSuccess() {
        for state in ["allowed", "denied", "pending"] {
            let failure = reply(410, #"{"error":"private","approval":{"id":"first","status":"\#(state)"}}"#)
            // The workbench record can differ from this phone's decision.
            XCTAssertThrowsError(try approvalReceipt(failure, id: "first", allow: state == "denied")) { error in
                guard let issue = error as? ApprovalDeliveryIssue else { return XCTFail("Unexpected \(error)") }
                XCTAssertFalse(issue.message.contains("private"))
                if state == "pending" {
                    XCTAssertEqual(issue, .pending)
                    XCTAssertTrue(issue.message.contains("仍显示待审批") && issue.message.contains("未确认"))
                    XCTAssertTrue(issue.message.contains("执行电脑连接") && issue.message.contains("刷新"))
                } else {
                    XCTAssertEqual(issue, .recorded(allowed: state == "allowed"))
                    XCTAssertTrue(issue.message.contains(state == "allowed" ? "工作台已记录批准" : "工作台已记录拒绝"))
                    XCTAssertTrue(issue.message.contains("执行电脑尚未确认收到") && issue.message.contains("原会话"))
                }
            }
        }
    }

    func testLegacyIncompleteOrMismatchedDeliveryFailuresStayUnconfirmed() {
        for body in [
            #"{"error":"private","approval":{"id":"first","status":"expired"}}"#,
            #"{"error":"private","approval":{"id":"first ","status":"allowed"}}"#,
            #"{"error":"private","approval":{"id":"other","status":"pending"}}"#,
            #"{"error":"private","approval":{"status":"allowed"}}"#,
            #"{"error":"private","approval":{"id":"first"}}"#,
            #"{"error":"private","approval":{"id":"first","status":"allowed"}}extra"#,
            #"{"error":" ","approval":{"id":"first","status":"denied"}}"#,
            #"{"error":1,"approval":{"id":"first","status":"allowed"}}"#,
            #"{"approval":{"id":"first","status":"allowed"}}"#
        ] {
            XCTAssertThrowsError(try approvalReceipt(reply(410, body), id: "first", allow: true)) {
                XCTAssertEqual($0 as? PhoneError, .malformed, body)
            }
        }
    }

    func testMissingAndTruncatedInputCannotBeApproved() {
        func item(_ tool: String, _ input: String) -> PendingApproval {
            PendingApproval(id: "request", task_id: "task", task_title: nil, tool: tool, input: input,
                            reason: "", status: "pending", expires_at: "2030-01-01T00:00:00.123Z",
                            node: nil, workspace: nil, display_name: nil, workspace_host: nil)
        }
        XCTAssertFalse(item("Bash", "git").reviewable)
        XCTAssertFalse(item("Bash", "git diff …").reviewable)
        XCTAssertFalse(item("Grep", #"{"pattern":"value","path":" "}"#).reviewable)
        XCTAssertFalse(item("WebSearch", #"{"query":" "}"#).reviewable)
        XCTAssertTrue(item("Bash", "git diff").reviewable)
        XCTAssertTrue(item("Grep", #"{"pattern":"value"}"#).reviewable)
        XCTAssertNotNil(item("Grep", "").expires)
    }

    func testSameProjectOnDifferentComputersAndLegacyApproval() throws {
        func read(_ fields: [String: Any]) throws -> PendingApproval {
            let request: [String: Any] = ["id": "approval", "task_id": "task", "tool": "Bash",
                "input": "git diff", "reason": "", "status": "pending", "expires_at": "2030-01-01T00:00:00Z"]
            let data = try JSONSerialization.data(withJSONObject: request.merging(fields) { _, value in value })
            return try JSONDecoder().decode(PendingApproval.self, from: data)
        }
        let home = try read(["node": "studio", "display_name": "书房", "workspace": "sample",
                            "this_computer": true, "workspace_host": true])
        let other = try read(["node": "laptop", "display_name": "书房", "workspace": "sample",
                              "this_computer": true])
        XCTAssertEqual(home.execution, "执行电脑 · 书房（主电脑） · studio\n工作区 · sample")
        XCTAssertEqual(other.execution, "执行电脑 · 书房 · laptop\n工作区 · sample")
        let legacy = try read([:])
        XCTAssertEqual(legacy.execution, "")
        XCTAssertTrue(legacy.reviewable)
        let project = String(repeating: "a", count: 80)
        let invalid = try read(["node": "studio", "display_name": "工作区\n错误", "workspace": project])
        XCTAssertEqual(invalid.execution, "执行电脑 · studio\n工作区 · " + project)
        let hidden = try read(["node": "laptop", "display_name": "书房\u{202e}", "workspace": "same\u{2028}name"])
        XCTAssertEqual(hidden.execution, "执行电脑 · laptop")
        let local = try read(["node": "local", "workspace_host": true])
        XCTAssertEqual(local.execution, "执行电脑 · 主电脑")
    }
}
