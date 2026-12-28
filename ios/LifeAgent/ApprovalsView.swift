import LifeCore
import SwiftUI

struct ApprovalsView: View {
    @ObservedObject var session: WorkbenchSession
    @State private var items: [PendingApproval] = []
    @State private var settled: Set<String> = []
    @State private var busy = false
    @State private var receipt: WorkbenchNotice?
    @State private var notice = ""
    @State private var hint = ""
    @State private var decision: PendingApproval?
    @State private var allow = false
    @State private var checked = false
    @State private var uncertain = false
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase

    var body: some View {
        NavigationStack {
            List {
                if let receipt {
                    Section("上次提交") {
                        VStack(alignment: .leading, spacing: 6) {
                            Text(receipt.title).font(.subheadline).accessibilityIdentifier("approval-receipt-source")
                            Text(notice).foregroundStyle(.secondary)
                            if receipt.taskID != nil {
                                Button("查看原会话") { open(receipt) }
                                    .buttonStyle(.bordered)
                                    .disabled(busy || phase != .active || !session.canOpen(receipt, fromApproval: true))
                                if !session.menuReady && !session.loading {
                                    Text("请在原工作台按任务编号核对。").font(.footnote)
                                }
                            }
                        }
                    }
                }
                if !hint.isEmpty { Text(hint).foregroundStyle(.secondary) }
                if busy { ProgressView("正在核对工作台…") }
                if !busy && items.isEmpty && !uncertain { Text("暂无待审批操作") }
                ForEach(items) { item in
                    Section(item.task) {
                        Text(item.tool).font(.headline)
                        if !item.execution.isEmpty { Text(item.execution).font(.subheadline) }
                        if !item.reason.isEmpty { Text(item.reason) }
                        Text(item.input).textSelection(.enabled).font(.system(.body, design: .monospaced))
                        if let expires = item.expires { Text("到期时间 \(expires.formatted())").font(.caption) }
                        if !item.reviewable { Text("无法核对完整操作，请在电脑上确认。当前仅可拒绝。").font(.footnote) }
                        HStack {
                            Button("拒绝", role: .destructive) { review(item, false) }
                            Spacer()
                            Button("批准") { review(item, true) }.disabled(!item.reviewable)
                        }.buttonStyle(.bordered).disabled(busy || uncertain)
                    }
                }
            }
            .navigationTitle("待我审批").navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("完成") { dismiss() }.disabled(busy) }
                ToolbarItem(placement: .confirmationAction) { Button("刷新") { Task { await load() } }.disabled(busy) }
            }
            .task { await load() }
            .refreshable { await load() }
            .interactiveDismissDisabled(busy)
            .sheet(item: $decision) { item in
                NavigationStack {
                    Form {
                        Text(item.task).bold()
                        if !item.execution.isEmpty { Text(item.execution).font(.subheadline) }
                        Text(item.tool + " · " + item.reason)
                        Text(item.input).font(.system(.body, design: .monospaced)).textSelection(.enabled)
                        Text(allow ? "允许 Agent 执行本次操作，可能立即生效。" : "仅拒绝本次操作，Agent 可能继续尝试其他操作。")
                        if allow && item.tool == "Bash" { Toggle("我已核对完整命令", isOn: $checked) }
                        Button(allow ? "确认批准" : "确认拒绝") {
                            decision = nil
                            Task { await send(item) }
                        }.disabled(busy || (allow && item.tool == "Bash" && !checked))
                    }
                    .navigationTitle("确认本次操作").navigationBarTitleDisplayMode(.inline)
                    .toolbar { ToolbarItem(placement: .cancellationAction) { Button("取消") { decision = nil } } }
                }
            }
        }
    }

    private func review(_ item: PendingApproval, _ yes: Bool) {
        guard !busy, !uncertain else { return }
        allow = yes
        checked = false
        decision = item
    }

    private func open(_ target: WorkbenchNotice) {
        guard !busy, phase == .active, receipt?.id == target.id else { return }
        busy = true
        session.open(target) { failure in
            busy = false
            if let failure { hint = failure } else { dismiss() }
        }
    }

    private func load() async {
        guard !busy, decision == nil else { return }
        busy = true
        defer { busy = false }
        do {
            items = try await session.client.pendingApprovals().filter { !settled.contains($0.id) }
            hint = ""
            uncertain = false
        } catch {
            hint = "读取失败，请检查连接后刷新。"
            uncertain = true
            session.stopIfInvalid(error)
        }
    }

    private func send(_ item: PendingApproval) async {
        guard !busy, !uncertain, !settled.contains(item.id) else { return }
        busy = true
        let source = WorkbenchNotice(approval: item)
        defer {
            receipt = source
            hint = ""
            busy = false
        }
        do {
            notice = try await session.client.decide(item, allow: allow, commandChecked: checked)
        } catch let issue as ApprovalDeliveryIssue {
            notice = issue.message
            if issue == .pending {
                uncertain = true
                return
            }
        } catch {
            notice = "未确认送达，请先在工作台核对任务后刷新。不会自动重发。"
            uncertain = true
            session.stopIfInvalid(error)
            return
        }
        // A stale refresh must never offer the same decision again.
        settled.insert(item.id)
        items.removeAll { $0.id == item.id }
    }
}
