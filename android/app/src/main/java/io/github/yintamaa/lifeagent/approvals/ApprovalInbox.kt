package io.github.yintamaa.lifeagent.approvals

import org.json.JSONArray
import org.json.JSONObject
import org.json.JSONTokener
import java.net.URLEncoder
import java.time.Instant
import java.time.OffsetDateTime
import java.time.format.DateTimeFormatter
import java.util.concurrent.Executor

/** One hub snapshot. The host supplies transport and executors. Call public methods on the UI thread. */
class ApprovalInbox(
    private val client: Client,
    private val worker: Executor,
    private val ui: Executor,
    private val now: () -> Instant = Instant::now
) {
    interface Client {
        fun isCurrent(): Boolean
        fun get(path: String): Reply
        fun post(path: String, body: String): Reply
    }

    data class Reply(val code: Int, val body: String)
    data class Item(
        val id: String, val taskId: String, val taskTitle: String, val tool: String,
        val input: String, val reason: String, val created: Instant, val expires: Instant,
        val execution: String = ""
    ) {
        val source get() = if (taskTitle.isBlank()) "任务 $taskId" else "$taskTitle · 任务 $taskId"

        fun contextText(time: DateTimeFormatter) = buildString {
            if (reason.isNotBlank()) appendLine("申请原因  $reason")
            appendLine("发起  ${time.format(created)}")
            appendLine("到期  ${time.format(expires)}")
            append("审批 ID  $id")
        }

        // interactive.go can substitute ItemID for Command or GrantRoot. agentInput
        // sends paths for file writes, and a possibly clipped JSON object for other tools.
        // Neither a reason nor the spelling of an ID proves what would run.
        private val detail = classify()
        val canApprove get() = detail == Detail.COMMAND || detail == Detail.ARGUMENTS
        val caution get() = detail.warning

        private fun classify(): Detail {
            val value = input.trim()
            if (value.isEmpty()) return Detail.MISSING
            // node.agentInput clips serialized input with U+2026. ASCII dots are
            // ordinary shell data, notably the Go package wildcard ./...
            if (value.endsWith("…")) return Detail.SUMMARY
            if (value == id || value == taskId) return Detail.REFERENCE
            return when (tool) {
                "Edit", "Write", "MultiEdit" -> Detail.SCOPE
                "Bash" -> if (recognizableCommand(value)) Detail.COMMAND else Detail.REFERENCE
                else -> classifyArguments(value)
            }
        }

        private fun classifyArguments(value: String): Detail {
            val args = try { parse(value) as? JSONObject } catch (_: Exception) { null }
                ?: return Detail.MISSING
            // The hook passes arbitrary tool input. Do not coerce numbers, nulls or
            // nested objects to strings, or infer an operation from the object size.
            fun hasText(key: String) = !(args.opt(key) as? String).isNullOrBlank()
            val complete = when (tool) {
                "NotebookEdit" -> {
                    // Policy.Decide knows the target only. No verified cell/change
                    // schema is supplied by the approval contract.
                    return if (hasText("file_path") || hasText("notebook_path")) {
                        Detail.NOTEBOOK
                    } else Detail.MISSING
                }
                // Tool argument names from pkg/agent/claude.go and the Persona input mapper.
                "WebSearch" -> hasText("query")
                "Grep", "Glob" -> hasText("pattern") && (!args.has("path") || hasText("path"))
                else -> return Detail.UNKNOWN
            }
            return if (complete) Detail.ARGUMENTS else Detail.MISSING
        }

        // Positive evidence for offering manual review, never an execution policy.
        // Like work.shellActivity, look for a known command head. Arbitrary paths
        // and item IDs can contain spaces; an unfamiliar head stays deny-only.
        private fun recognizableCommand(value: String): Boolean {
            val head = value.takeWhile { it != ' ' && it != '\t' && it != '\n' }
            if (head.length == value.length) return false
            if (head == "[") return shellTest.containsMatchIn(value)
            return head in commandHeads
        }

        private companion object {
            val commandHeads = setOf(
                "git", "go", "cargo", "make", "gradle", "./gradlew", "npm", "pnpm", "yarn",
                "npx", "tsc", "pytest", "jest", "vitest", "python", "python3", "node",
                "sh", "bash", "/bin/bash", "zsh", "cd", "ls", "cat", "head", "tail", "wc",
                "rg", "grep", "find", "sed", "echo", "printf", "touch", "mkdir", "cp", "mv", "rm"
            )
            // A bracketed shell predicate has an operator and operand, unlike a JSON array.
            val shellTest = Regex("""^\[\s+-[a-zA-Z]\s+\S.*?\s+\](?:$|\s*(?:&&|\|\||;)\s*\S)""")
        }

        private enum class Detail(val warning: String) {
            MISSING("缺少可核对的操作参数，无法批准。请回到任务核对。"),
            REFERENCE("无法核实完整操作，输入可能只是路径或调用标识。请回到任务核对，当前仅可拒绝。"),
            NOTEBOOK("已提供笔记本路径，但无法核实目标单元格和具体改动。请回到任务核对，当前仅可拒绝。"),
            UNKNOWN("无法核实此工具所需的操作参数。请回到任务核对，当前仅可拒绝。"),
            SCOPE("可能只有文件路径、授权范围或调用标识，缺少具体改动。请回到任务核对，当前仅可拒绝。"),
            SUMMARY("输入可能已截断，无法批准。请回到任务核对完整操作。"),
            COMMAND("工作台未区分命令和调用标识。请确认所示内容是完整命令后再批准。"),
            ARGUMENTS("")
        }
    }

    class Decision internal constructor(val item: Item, val allow: Boolean) {
        val verb get() = if (allow) "批准" else "拒绝"

        // The dialog must ask a human to check ambiguous Bash provenance. The
        // presence of arguments alone cannot establish that the text is a command.
        fun canConfirm(commandChecked: Boolean) =
            !allow || (item.canApprove && (item.tool != "Bash" || commandChecked))

        fun message(time: DateTimeFormatter): String {
            val effect = if (allow) "允许 Agent 执行本次操作，可能立即生效。" else "仅拒绝本次操作，Agent 可能继续尝试其他操作。"
            return listOf(effect, item.source, item.execution, "工具  ${item.tool}", item.input, item.caution, item.contextText(time))
                .filter { it.isNotBlank() }.joinToString("\n\n")
        }
    }

    // Capture only a validated destination and its display labels, never
    // a command, a title, a URL or any fields from the decision response.
    data class ReviewTarget(val taskId: String, val execution: String)

    data class Screen(
        val items: List<Item> = emptyList(),
        val notice: String = "",
        val progress: String = "",
        val error: String = "",
        // Safe to save across process recreation. Never persist an action or its payload.
        val verifyDelivery: Boolean = false,
        val review: ReviewTarget? = null
    ) {
        val busy get() = progress.isNotEmpty()
    }

    var screen = Screen()
        private set(value) {
            field = value
            onChange?.invoke(value)
        }
    var onChange: ((Screen) -> Unit)? = null
    private var pending: Decision? = null
    // A cached list must not reopen an already settled request in this inbox.
    private val closed = mutableSetOf<String>()
    // null represents a warning restored without a saved decision or task.
    private val unverified = mutableSetOf<String?>()

    fun isCurrent() = client.isCurrent()

    fun restoreUncertainDelivery() {
        if (screen == Screen() && pending == null) {
            unverified.add(null)
            screen = unknownReceipt.feedback
        }
    }

    fun refresh(resuming: Boolean = false) {
        if (screen.busy || pending != null) return
        // A late receipt or uncertain outcome must remain visible when returning to the page.
        if (resuming && screen.error.isNotEmpty()) return
        val notice = when {
            screen.verifyDelivery -> screen.notice.ifEmpty { "此前决定的送达结果不明，请核对任务。不会自动重发。" }
            resuming || screen.error.isNotEmpty() -> screen.notice
            else -> ""
        }
        load(notice, screen.verifyDelivery, screen.review)
    }

    private fun load(notice: String, verify: Boolean, review: ReviewTarget?) {
        screen = Screen(notice = notice, progress = "正在加载待审批操作…", verifyDelivery = verify)
        worker.execute {
            val result = try {
                check(isCurrent())
                val reply = client.get("/api/approvals?pending=1")
                when {
                    reply.code in 200..299 -> Screen(parseList(reply.body), notice)
                    else -> Screen(notice = notice, error = "加载失败（HTTP ${reply.code}），请检查工作台连接和访问权限。")
                }
            } catch (_: java.io.IOException) {
                Screen(notice = notice, error = "连不上工作台，请检查网络后重试。")
            } catch (_: Exception) {
                Screen(notice = notice, error = "无法读取审批列表，请检查工作台连接后重试。")
            }
            ui.execute {
                screen = if (isCurrent()) {
                    withoutExpired(result.copy(items = result.items.filterNot { it.id in closed },
                        verifyDelivery = verify, review = review))
                } else changedHub()
            }
        }
    }

    /** Also called at the nearest deadline. Never infer approval or denial from disappearance. */
    fun expire() {
        screen = withoutExpired(screen)
    }

    private fun withoutExpired(state: Screen): Screen {
        val time = now()
        val live = state.items.filter { it.expires > time }
        if (live.size == state.items.size) return state
        if (pending?.item?.expires?.let { it <= time } == true) pending = null
        return state.copy(items = live, notice = state.notice.ifEmpty { "按本机时间已到期，已隐藏。核对时间后可刷新。" })
    }

    fun review(item: Item, allow: Boolean): Decision? {
        if (screen.busy || pending != null || screen.items.none { it === item }) return null
        if (!isCurrent()) {
            screen = changedHub()
            return null
        }
        if (item.expires <= now()) {
            expire()
            return null
        }
        if (allow && !item.canApprove) return null
        return Decision(item, allow).also { pending = it }
    }

    fun cancel(decision: Decision) {
        if (pending === decision) pending = null
    }

    /** Only the exact, still-open prompt can consume its decision, once. */
    fun confirm(decision: Decision, commandChecked: Boolean = false) {
        if (pending !== decision || !decision.canConfirm(commandChecked)) return
        pending = null
        val item = decision.item
        if (!isCurrent()) {
            screen = changedHub()
            return
        }
        if (item.expires <= now()) {
            expire()
            return
        }
        screen = Screen(progress = "正在提交${decision.verb}决定…", verifyDelivery = true)
        worker.execute {
            val result = try {
                when {
                    !isCurrent() -> ApprovalReceipt("工作台连接已改变，请重新加载", verifyDelivery = true)
                    item.expires <= now() -> ApprovalReceipt("按本机时间已到期，未提交。请核对时间后刷新")
                    else -> {
                        val id = URLEncoder.encode(item.id, "UTF-8").replace("+", "%20")
                        val body = JSONObject().put("allow", decision.allow).toString()
                        val reply = client.post("/api/approvals/$id", body)
                        approvalReceipt(reply.code, reply.body, item.id, decision.allow)
                    }
                }
            } catch (_: Exception) {
                unknownReceipt
            }
            ui.execute showResult@{
                if (!isCurrent()) {
                    screen = changedHub()
                    return@showResult
                }
                val target = if (result.verifyDelivery && approvalTaskRoute(item.taskId) != null)
                    ReviewTarget(item.taskId, item.execution) else null
                if (result.verifyDelivery) unverified.add(item.id)
                else if (result.terminal) unverified.remove(item.id)
                val feedback = result.feedback
                if (feedback.error.isNotEmpty()) {
                    screen = feedback.copy(review = target)
                } else {
                    if (result.terminal) closed += item.id
                    val notice = if (unverified.any { it != item.id })
                        feedback.notice + "\n此前决定的送达结果不明，请核对原任务。" else feedback.notice
                    load(notice, unverified.isNotEmpty(), target)
                }
            }
        }
    }

    private fun changedHub() = Screen(error = "工作台连接已改变，请重新加载。此前的决定请在原工作台核对。")

    private fun parseList(body: String): List<Item> {
        val array = parse(body) as JSONArray
        val ids = mutableSetOf<String>()
        return buildList {
            for (i in 0 until array.length()) {
                val row = array.getJSONObject(i)
                when (row.opt("status")) {
                    "allowed", "denied", "expired" -> continue // May change during the server's list query.
                    "pending" -> Unit
                    else -> error("Unknown approval status")
                }
                val id = row.get("id") as String
                val taskId = row.get("task_id") as String
                val tool = row.get("tool") as String
                require(id.isNotBlank() && id != "." && id != ".." && ids.add(id))
                require(taskId.isNotBlank() && tool.isNotBlank())
                add(Item(id, taskId, row.opt("task_title") as? String ?: "", tool,
                    row.get("input") as String, row.get("reason") as String,
                    OffsetDateTime.parse(row.get("created_at") as String).toInstant(),
                    OffsetDateTime.parse(row.get("expires_at") as String).toInstant(), executionLabel(row)))
            }
        }
    }
}

// The inbox and the notification must interpret the same receipt. A final record
// closes the row even if the execution computer has not acknowledged delivery.
internal data class ApprovalReceipt(
    val title: String, val detail: String = "", val terminal: Boolean = false, val verifyDelivery: Boolean = false
) {
    val feedback: ApprovalInbox.Screen
        get() {
            val text = "$title。$detail"
            return if (verifyDelivery && !terminal) ApprovalInbox.Screen(error = text, verifyDelivery = true)
            else ApprovalInbox.Screen(notice = text, verifyDelivery = verifyDelivery)
        }
}

private val unknownReceipt = ApprovalReceipt("送达结果不明",
    "无法确认执行电脑是否收到决定。请在原会话核对任务后重新加载，不会自动重发。", verifyDelivery = true)

private val approvalTaskId = Regex("[A-Za-z0-9_-]{1,128}")
internal fun approvalTaskRoute(task: String?): String? =
    if (task != null && approvalTaskId.matches(task)) "#/todo?t=$task" else null

/** Keep only an original task link. A decision response never supplies a destination. */
internal fun approvalNoticeRoute(task: String?, url: String): String? =
    approvalTaskRoute(task)?.takeIf { url == it || url == "#/session?id=$task" }

internal fun approvalReceipt(code: Int, body: String, id: String, allow: Boolean): ApprovalReceipt {
    val json = try { parse(body) as? JSONObject } catch (_: Exception) { null } ?: return unknownReceipt
    if (code == 404 && json.opt("error") == "not found") return ApprovalReceipt("找不到这条审批，请核对任务")
    val record = if (code == 409 || code == 410) {
        json.optJSONObject("approval") ?: return unknownReceipt
    } else json
    if (id.isBlank() || record.opt("id") != id) return unknownReceipt
    val status = record.opt("status") as? String
    if (code == 410) {
        // Older workbenches could synthesize "expired" after recording a decision.
        if ((json.opt("error") as? String).isNullOrBlank()) return unknownReceipt
        val label = when (status) {
            "allowed" -> "批准"
            "denied" -> "拒绝"
            "pending" -> return ApprovalReceipt("工作台仍显示待审批",
                "本次决定未确认。等执行电脑连接后，请刷新再决定。", verifyDelivery = true)
            else -> return unknownReceipt
        }
        return ApprovalReceipt("工作台已记录$label", "执行电脑尚未确认收到。请在原会话核对，不要重复提交。",
            terminal = true, verifyDelivery = true)
    }
    if (code == 409) {
        val recorded = when (status) {
            "allowed" -> "已批准"
            "denied" -> "已拒绝"
            "expired" -> "已过期"
            else -> return unknownReceipt
        }
        return ApprovalReceipt("工作台记录为$recorded", "本次决定未写入，节点执行结果未知，请核对任务。",
            terminal = true, verifyDelivery = true)
    }
    val expected = if (allow) "allowed" else "denied"
    if (code !in 200..299 || status != expected) return unknownReceipt
    return ApprovalReceipt(if (allow) "已批准本次操作" else "已拒绝本次操作", terminal = true)
}

// Show the exact computer from this approval, even if several projects
// share a name. These optional labels never enter the decision request.
private val invalidLabel = Regex("[\\p{C}\\p{Zl}\\p{Zp}\\uFFFD]")
private fun executionLabel(row: JSONObject): String {
    fun field(name: String) = (row.opt(name) as? String)?.trim()
        ?.takeUnless { invalidLabel.containsMatchIn(it) }.orEmpty()
    val node = field("node")
    val display = field("display_name").ifEmpty { node }
    val workspace = field("workspace")
    return buildList {
        if (node.isNotEmpty()) {
            // A phone is never the execution computer. Only a desktop
            // viewer can interpret this_computer relative to itself.
            val role = if (row.opt("workspace_host") == true) "主电脑" else ""
            val title = if (display == "local" && role.isNotEmpty()) role else display
            val qualifier = if (role.isNotEmpty() && display != "local") "（$role）" else ""
            val identifier = if (display == node) "" else " · $node"
            add("执行电脑 · $title$qualifier$identifier")
        }
        if (workspace.isNotEmpty()) add("工作区 · $workspace")
    }.joinToString("\n")
}

private fun parse(body: String): Any {
    val tokens = JSONTokener(body)
    val value = tokens.nextValue()
    require(tokens.nextClean().code == 0)
    return value
}
