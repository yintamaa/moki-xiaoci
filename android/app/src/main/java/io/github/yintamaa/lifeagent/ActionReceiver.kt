package io.github.yintamaa.lifeagent

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.core.content.IntentCompat
import io.github.yintamaa.lifeagent.approvals.ApprovalReceipt
import io.github.yintamaa.lifeagent.approvals.approvalReceipt
import org.json.JSONObject

/** Allow / deny buttons on an approval notification. */
class ActionReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent) {
        val approvalId = intent.getStringExtra(EXTRA_APPROVAL) ?: return
        val allow = intent.getBooleanExtra(EXTRA_ALLOW, false)
        val notifId = intent.getIntExtra(EXTRA_NOTIF, 0)
        val gen = intent.getIntExtra(EXTRA_GEN, -1)
        val pending = goAsync()
        Thread {
            try {
                val app = context.applicationContext
                val hub = Prefs(app).hub
                if (hub.gen != gen) {
                    // Posted by a hub that has since been replaced: never send its
                    // approval id to the current one.
                    Notifier.replace(app, notifId, ApprovalReceipt("已切换工作台", "请回到原工作台处理这条审批"))
                    return@Thread
                }
                val r = try {
                    HubClient.from(hub).postJson("/api/approvals/${Uri.encode(approvalId)}",
                        JSONObject().put("allow", allow).toString())
                } catch (e: Exception) {
                    null
                }
                if (Prefs(app).hub.gen != gen) return@Thread
                val receipt = approvalReceipt(r?.code ?: 0, r?.body.orEmpty(), approvalId, allow)
                val open = IntentCompat.getParcelableExtra(intent, EXTRA_OPEN, PendingIntent::class.java)
                Notifier.replace(app, notifId, receipt, open)
            } finally {
                pending.finish()
            }
        }.start()
    }

    companion object {
        private const val EXTRA_APPROVAL = "approval_id"
        private const val EXTRA_ALLOW = "allow"
        private const val EXTRA_NOTIF = "notif_id"
        private const val EXTRA_GEN = "hub_gen"
        private const val EXTRA_OPEN = "open_task"

        fun intent(context: Context, approvalId: String, allow: Boolean, notifId: Int, gen: Int,
                   open: PendingIntent?): PendingIntent {
            val i = Intent(context, ActionReceiver::class.java)
                .setData(Uri.Builder().scheme("lifeagent").authority("approval").appendPath(gen.toString())
                    .appendPath(approvalId).appendPath(allow.toString()).build())
                .putExtra(EXTRA_OPEN, open)
                .putExtra(EXTRA_APPROVAL, approvalId)
                .putExtra(EXTRA_ALLOW, allow)
                .putExtra(EXTRA_NOTIF, notifId)
                .putExtra(EXTRA_GEN, gen)
            return PendingIntent.getBroadcast(context, 0, i, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
        }
    }
}
