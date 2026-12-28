#if os(macOS)
import WebKit
import XCTest
@testable import LifeCore

final class WorkbenchNavigationTests: XCTestCase {
    @MainActor
    private final class Page: NSObject, WKURLSchemeHandler {
        var loads = 0
        func webView(_ view: WKWebView, start task: WKURLSchemeTask) {
            guard let url = task.request.url, url.absoluteString == "lifehub://hub-test/" else {
                task.didFailWithError(URLError(.unsupportedURL))
                return
            }
            loads += 1
            let page = Data("<!doctype html><main id='root'><div></div></main><dialog class='more-pages'></dialog>".utf8)
            task.didReceive(URLResponse(url: url, mimeType: "text/html", expectedContentLength: page.count, textEncodingName: "utf-8"))
            task.didReceive(page)
            task.didFinish()
        }
        func webView(_ view: WKWebView, stop task: WKURLSchemeTask) {}
    }

    @MainActor
    func testCoveredReceiptReturnsToOriginalTaskWithoutDismissingAnotherDialog() async throws {
        // An offscreen view reproduces the visibility state under a native
        // sheet without depending on a particular iPhone presentation style.
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        let page = Page()
        config.setURLSchemeHandler(page, forURLScheme: "lifehub")
        let web = WKWebView(frame: .zero, configuration: config)
        defer { web.stopLoading() }
        let url = try XCTUnwrap(URL(string: "lifehub://hub-test/"))
        web.load(URLRequest(url: url))
        for _ in 0..<100 {
            if page.loads > 0 && !web.isLoading { break }
            try await Task.sleep(for: .milliseconds(50))
        }
        XCTAssertEqual(page.loads, 1)
        XCTAssertFalse(web.isLoading)
        _ = try await web.evaluateJavaScript("""
            window.LifeAgentPair = {};
            history.replaceState(null, '', '#/today');
            history.pushState({morePages:true}, '');
            document.querySelector('dialog').showModal();
            window.addEventListener('popstate', () => {
              if (!history.state?.morePages) document.querySelector('.more-pages').close();
            });
            """)

        func inspect(_ expression: String) async throws -> String {
            let result = try await web.evaluateJavaScript(expression)
            return try XCTUnwrap(result as? String)
        }
        func check(_ expected: String, receipt: Bool = true, host: String = "hub-test",
                   line: UInt = #line) async throws {
            let result = try await web.callAsyncJavaScript(WorkbenchNotice.navigationScript,
                arguments: ["scheme": "lifehub:", "host": host, "route": "#/todo?t=original",
                            "fromApproval": receipt], in: nil, contentWorld: .page)
            XCTAssertEqual(result as? String, expected, line: line)
        }

        let visibility = try await inspect("document.visibilityState")
        XCTAssertEqual(visibility, "hidden")
        try await check("loading", receipt: false)
        try await check("loading", host: "other")
        _ = try await web.evaluateJavaScript("document.body.appendChild(document.createElement('dialog')).showModal()")
        try await check("dialog")
        _ = try await web.evaluateJavaScript("""
            document.querySelector('dialog:not(.more-pages)').remove();
            document.body.insertAdjacentHTML('beforeend', '<div class="new-session" aria-busy="true"></div>');
            """)
        try await check("busy")
        _ = try await web.evaluateJavaScript("document.querySelector('.new-session').remove()")
        let before = try await inspect("location.hash + ':' + history.length")
        XCTAssertEqual(before, "#/today:2")
        try await check("opened")
        let after = try await inspect("location.hash + ':' + history.length + ':' + !!document.querySelector('dialog[open]')")
        XCTAssertEqual(after, "#/todo?t=original:2:false")
        guard after == "#/todo?t=original:2:false" else { return }
        _ = try await web.evaluateJavaScript("history.back()")
        for _ in 0..<100 {
            if web.url?.fragment == "/today" { break }
            try await Task.sleep(for: .milliseconds(50))
        }
        XCTAssertEqual(web.url?.fragment, "/today")
        XCTAssertEqual(page.loads, 1)
    }
}
#endif
