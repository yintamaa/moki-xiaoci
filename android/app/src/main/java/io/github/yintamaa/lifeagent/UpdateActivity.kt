package io.github.yintamaa.lifeagent

import android.app.Activity
import android.content.Intent
import android.content.pm.PackageInstaller
import android.graphics.Typeface
import android.net.Uri
import android.os.Bundle
import android.provider.Settings
import android.text.format.Formatter
import android.view.Gravity
import android.view.View
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.Button
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ProgressBar
import android.widget.ScrollView
import android.widget.TextView
import io.github.yintamaa.lifeagent.mobile.AppUpdates
import io.github.yintamaa.lifeagent.mobile.ReleaseDownloads
import java.io.File
import java.io.IOException
import java.util.UUID
import java.util.concurrent.Executors

/** A local screen shared by first run, connection recovery and phone settings. Never needs a Hub. */
class UpdateActivity : Activity() {
    private val releases = AppUpdates(
        "yintamaa/moki-xiaoci", BuildConfig.RELEASE_CERT_SHA256,
        repositoryId = 1462523931L, previousName = "life-agent"
    )
    private val source = ReleaseDownloads(releases)
    private val worker = Executors.newSingleThreadExecutor()
    private lateinit var installer: UpdateInstaller
    private lateinit var status: TextView
    private lateinit var progress: ProgressBar
    private lateinit var primary: Button
    private lateinit var close: Button
    private lateinit var update: AppUpdates.Update
    private lateinit var apk: File
    private var active = false
    private var returningFromSettings = false
    private var confirmation: Intent? = null
    private var prepared: Int? = null

    override fun onCreate(state: Bundle?) {
        usePhoneTheme()
        super.onCreate(state)
        actionBar?.setDisplayHomeAsUpEnabled(true)
        actionBar?.elevation = 0f
        installer = UpdateInstaller(this, ::installResult)
        // A late cancellation must not delete the next attempt's download.
        apk = File(File(cacheDir, UPDATE_FOLDER), UUID.randomUUID().toString() + ".apk")
        val pad = (24 * resources.displayMetrics.density).toInt()
        val column = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER_HORIZONTAL
            setPadding(pad, pad, pad, pad)
        }
        column.addView(ImageView(this).apply {
            setImageResource(R.drawable.ic_launcher)
            importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
        }, pad * 3, pad * 3)
        fun line(size: Float, gap: Int) = TextView(this).apply {
            gravity = Gravity.CENTER
            setTextAppearance(android.R.style.TextAppearance_Material_Body1)
            textSize = size
            setLineSpacing(0f, 1.25f)
            setPadding(0, gap, 0, 0)
            column.addView(this, MATCH_PARENT, WRAP_CONTENT)
        }
        line(21f, pad / 2).apply {
            text = "小刺 Moki"
            setTypeface(typeface, Typeface.BOLD)
        }
        line(15f, pad / 6).text = "当前版本 " + BuildConfig.VERSION_NAME
        status = line(16f, pad).apply {
            accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        }
        progress = ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal).apply {
            max = 100
            column.addView(this, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { topMargin = pad / 2 })
        }
        primary = Button(this, null, 0, R.style.PhoneAction).apply {
            textSize = 16f
            setTypeface(typeface, Typeface.BOLD)
            column.addView(this, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { topMargin = pad / 2 })
        }
        close = Button(this, null, android.R.attr.borderlessButtonStyle).apply {
            phoneActionSurface()
            minHeight = pad * 2
            textSize = 16f
            setOnClickListener { finish() }
        }
        // Never replace a pending Close tap with Download when the check finishes.
        setContentView(LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            addView(ScrollView(context).apply { addView(column) }, LinearLayout.LayoutParams(MATCH_PARENT, 0, 1f))
            addView(close, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply {
                setMargins(pad, pad / 2, pad, pad / 2)
            })
        })
        checkRelease()
    }

    override fun onNavigateUp(): Boolean { finish(); return true }

    private fun show(message: String, action: String? = null, busy: Boolean = false, run: () -> Unit = {}) {
        status.text = message
        progress.visibility = if (busy) View.VISIBLE else View.GONE
        progress.isIndeterminate = busy
        primary.visibility = if (action == null) View.GONE else View.VISIBLE
        primary.text = action
        primary.setOnClickListener { run() }
        close.text = "关闭"
    }

    private fun checkRelease() {
        show("正在检查 Android 更新…", busy = true)
        worker.execute {
            val outcome = runCatching {
                val release = source.latest()
                val current = installer.installed()
                when (releases.status(release, current)) {
                    AppUpdates.Status.CURRENT -> "已是最新版本。"
                    AppUpdates.Status.AHEAD -> "当前版本高于正式版 ${release.version}，无需更新。"
                    AppUpdates.Status.SIGNATURE_MISMATCH ->
                        "已发布 ${release.version}。签名与当前应用不同，无法覆盖安装。请保留原应用，使用原签名构建新版。"
                    AppUpdates.Status.AVAILABLE -> {
                        update = source.update(release, current)
                        null
                    }
                }
            }
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                outcome.fold({ message ->
                    if (message != null) show(message, "再次检查", run = ::checkRelease)
                    else {
                        val size = Formatter.formatShortFileSize(this, update.release.size)
                        show("新版本 ${update.release.version} · $size\n下载并校验后，由你确认安装。",
                            "下载并安装", run = ::download)
                    }
                }, { error ->
                    val message = if (error is IOException) "无法获取正式版本。请检查网络后重试。"
                        else "无法核实正式版信息，已停止更新。请稍后重试。"
                    show(message, "重试", run = ::checkRelease)
                })
            }
        }
    }

    private fun download() {
        show("正在下载 ${update.release.version}…", busy = true)
        close.text = "取消下载"
        progress.isIndeterminate = false
        progress.progress = 0
        worker.execute {
            val outcome = runCatching {
                apk.parentFile?.mkdirs()
                apk.outputStream().use { file ->
                    source.download(update, file) { percent ->
                        runOnUiThread {
                            if (!isFinishing && !isDestroyed) {
                                progress.progress = percent
                                if (percent == 100) status.text = "正在校验安装包…"
                            }
                        }
                    }
                }
                installer.verify(update, apk)
            }
            if (outcome.isFailure || worker.isShutdown) apk.delete()
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                outcome.fold({ install() }, { error ->
                    if (error is IllegalArgumentException) {
                        show("安装包校验失败，已停止安装。请重新检查更新。", "重新检查", run = ::checkRelease)
                    } else {
                        show("下载失败。请检查网络和手机可用空间。", "重新下载", run = ::download)
                    }
                })
            }
        }
    }

    private fun install() {
        if (!apk.isFile) {
            show("安装包已清理，请重新下载。", "重新下载", run = ::download)
            return
        }
        if (!packageManager.canRequestPackageInstalls()) {
            show("安装包已校验。请允许小刺安装应用，返回后继续。更新后可关闭此权限。", "去设置") {
                try {
                    returningFromSettings = true
                    startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:$packageName")))
                } catch (_: Exception) {
                    returningFromSettings = false
                    show("请在系统设置中找到「安装未知应用」，允许小刺后再继续。", "继续安装", run = ::install)
                }
            }
            return
        }
        show("正在准备安装…", busy = true)
        worker.execute {
            val outcome = runCatching { installer.prepare(update, apk) }
            runOnUiThread {
                if (isFinishing || isDestroyed) {
                    outcome.getOrNull()?.let(installer::abandon)
                    return@runOnUiThread
                }
                outcome.fold({ prepared = it; continueInstall() }, {
                    apk.delete()
                    show("无法准备安装包。请检查手机可用空间后重新下载。", "重新下载", run = ::download)
                })
            }
        }
    }

    private fun continueInstall() {
        if (!active || isFinishing || isDestroyed) return
        try {
            prepared?.let { id ->
                prepared = null
                show("请在系统中确认更新，完成后重新打开小刺。")
                installer.commit(id)
            }
            confirmation?.let { request ->
                confirmation = null
                startActivity(request)
            }
        } catch (_: Exception) {
            installer.cancel()
            show("无法打开系统安装程序，请检查安装权限。", "重试安装", run = ::install)
        }
    }

    private fun installResult(result: Int, request: Intent?) {
        if (isFinishing || isDestroyed) return
        confirmation = null
        when {
            result == PackageInstaller.STATUS_PENDING_USER_ACTION && request != null -> {
                confirmation = request
                continueInstall()
            }
            result == PackageInstaller.STATUS_SUCCESS -> {
                apk.delete()
                show("更新已安装，请重新打开小刺。")
            }
            else -> {
                installer.cancel()
                val message = when (result) {
                    PackageInstaller.STATUS_FAILURE_ABORTED -> "已取消安装，原版本仍可使用。"
                    PackageInstaller.STATUS_FAILURE_BLOCKED -> "系统已阻止安装，请检查安装权限或设备限制。"
                    PackageInstaller.STATUS_FAILURE_STORAGE -> "存储空间不足，清理后可重试。"
                    else -> "Android 未能安装更新，原版本仍可使用。"
                }
                show(message, "重试安装", run = ::install)
            }
        }
    }

    override fun onResume() {
        super.onResume()
        active = true
        if (returningFromSettings) {
            returningFromSettings = false
            install()
        } else continueInstall()
    }

    override fun onPause() {
        active = false
        super.onPause()
    }

    override fun onDestroy() {
        worker.shutdownNow()
        source.cancel()
        prepared?.let(installer::abandon)
        installer.close()
        apk.delete()
        super.onDestroy()
    }
}
