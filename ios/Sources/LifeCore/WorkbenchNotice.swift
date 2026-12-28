import Foundation

/// A foreground banner from one authenticated workbench. Keep the message
/// separate from any action. Neither a title nor a URL alone is a target.
public struct WorkbenchNotice: Identifiable, Sendable {
    public let id = UUID()
    public let title: String
    public let taskID: String?

    public init(_ title: String) {
        self.title = title
        taskID = nil
    }

    // Capture only the source of the reviewed item. Its title, command,
    // and any destination in a later response must stay out of the receipt.
    public init(approval: PendingApproval) {
        taskID = Self.taskID(approval.task_id)
        let source = approval.execution
        title = ["原任务 · " + (taskID ?? "编号不可用"),
                 source.hasPrefix("执行电脑 · ") ? "" : "执行电脑 · 未提供",
                 source].filter { !$0.isEmpty }.joined(separator: "\n")
    }

    private static func taskID(_ task: String) -> String? {
        guard (1...128).contains(task.utf8.count),
              task.utf8.allSatisfy({ (48...57).contains($0) || (65...90).contains($0) ||
                  (97...122).contains($0) || $0 == 45 || $0 == 95 }) else { return nil }
        return task
    }

    public init(notification body: [String: Any]) {
        title = body["title"] as? String ?? "工作台有新消息"
        guard let kind = body["kind"] as? String,
              ["task_done", "task_failed", "task", "team_plan", "approval"].contains(kind),
              let data = body["data"] as? [String: Any], let task = data["task_id"] as? String,
              Self.taskID(task) != nil,
              let url = body["url"] as? String,
              url == "#/todo?t=\(task)" || url == "#/session?id=\(task)" else {
            taskID = nil
            return
        }
        taskID = task
    }

    /// A workspace can be replaced while the banner is visible. Recheck
    /// the active authorization at the tap, including a fresh enrollment.
    public func route(in book: HubBook, for hub: Hub, revision: Int) -> String? {
        guard book.current?.sameAuthorization(as: hub) == true, book.draftGeneration == revision,
              let taskID else { return nil }
        return "#/todo?t=\(taskID)"
    }
}
