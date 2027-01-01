package io.github.yintamaa.lifeagent

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.graphics.Typeface
import android.text.Layout
import android.view.ContextThemeWrapper
import android.view.Gravity
import android.view.View
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import com.google.zxing.integration.android.IntentIntegrator

internal fun View.phoneActionSurface() {
    setBackgroundResource(R.drawable.phone_section)
    foreground = context.obtainStyledAttributes(intArrayOf(android.R.attr.selectableItemBackground)).let {
        try { it.getDrawable(0) } finally { it.recycle() }
    }
}

/** One target, even if the version needs a second line. Measure the available
 * row, not the display: the same entry appears in three different containers. */
private class UpdateEntry(context: Context) : LinearLayout(context) {
    private val title = TextView(context).apply {
        text = "检查更新"
        textSize = 16f
        setTypeface(typeface, Typeface.BOLD)
        setTextColor(context.getColorStateList(R.color.phone_action_text))
    }
    private val value = TextView(context).apply {
        text = "当前版本 " + BuildConfig.VERSION_NAME
        setTextAppearance(android.R.style.TextAppearance_Material_Body1)
        textSize = 14f
    }
    private fun dp(n: Int) = (n * resources.displayMetrics.density + 0.5f).toInt()

    init {
        gravity = Gravity.CENTER_VERTICAL
        isBaselineAligned = false
        minimumHeight = dp(54)
        phoneActionSurface()
        setPadding(dp(16), dp(10), dp(16), dp(10))
        addView(title, LayoutParams(WRAP_CONTENT, WRAP_CONTENT, 1f))
        addView(value, WRAP_CONTENT, WRAP_CONTENT)
        title.importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO
        value.importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO
        contentDescription = "${title.text}，${value.text}"
        isFocusable = true
    }

    override fun getAccessibilityClassName(): CharSequence = Button::class.java.name

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val required = Layout.getDesiredWidth(title.text, title.paint) +
            Layout.getDesiredWidth(value.text, value.paint) + dp(12) + paddingLeft + paddingRight
        orientation = if (MeasureSpec.getMode(widthMeasureSpec) != MeasureSpec.UNSPECIFIED &&
            required > MeasureSpec.getSize(widthMeasureSpec)) VERTICAL else HORIZONTAL
        super.onMeasure(widthMeasureSpec, heightMeasureSpec)
    }
}

internal fun Activity.updateEntry(dark: Boolean): LinearLayout = UpdateEntry(
    ContextThemeWrapper(this, if (dark) R.style.PhoneNight else R.style.AppTheme)
).apply { setOnClickListener { checkUpdates(dark) } }

internal fun Activity.checkUpdates(dark: Boolean) {
    startActivity(Intent(this, UpdateActivity::class.java).putExtra(EXTRA_DARK, dark))
}

internal fun Activity.scanHub() {
    IntentIntegrator(this).setDesiredBarcodeFormats(IntentIntegrator.QR_CODE)
        .setPrompt("扫描电脑「设备配对」里的二维码").setBeepEnabled(false).setOrientationLocked(false)
        .setCaptureActivity(PhoneScanner::class.java).initiateScan()
}
