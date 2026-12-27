import { pairedPhone, resetPhoneMenuOnLoad } from "./packages/phone";
import { desk, readDesktop } from "./lib/desktop";
import { drafts } from "./lib/useSessionDraft";
import { DesktopAccess, DesktopRecovery } from "./packages/workspaces/DesktopAccess";
import { checkDefaultWorkspace } from "./packages/workspaces/desktop";
import { isAndroidApp, isIOSApp } from "./lib/push";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import "./styles.css";
import "./workbench.css";
import "./components/SessionList.css";
import "./workspace.css";
import "./packages/composer/composer.css";
import "./pairing.css";

import { english } from "./i18n/en";
import { initLanguage } from "@life-agent/language";
import { initAppearance } from "./packages/appearance";

initLanguage(english);
initAppearance();
resetPhoneMenuOnLoad();

// Service worker = Web Push only (approvals / task results on any device).
if ("serviceWorker" in navigator && !pairedPhone() && !desk.scope && !desk.invalid) {
  navigator.serviceWorker.register("./sw.js", { scope: "./" }).catch((e) => console.warn("[life-agent] SW", e));
}

const desktop = window.top === window && !pairedPhone() && !isAndroidApp() && !isIOSApp()
  && ["127.0.0.1", "[::1]", "localhost"].includes(location.hostname);
const start = checkDefaultWorkspace(location.pathname, location.search) ? (url: string) => location.replace(url) : undefined;
const mount = () => createRoot(document.getElementById("root")!).render(
  <StrictMode>
    {desk.invalid || (desk.scope && !desktop) ? <DesktopRecovery/>
      : desktop ? <DesktopAccess read={readDesktop} scope={desk.scope} start={start}>
        {status => <App desktop={status}/>}
      </DesktopAccess> : <App/>}
  </StrictMode>,
);
// A paired phone can recreate its WebView just after a send. Restore its
// draft and receipt together before any composer can accept new input.
if (drafts.loaded) void drafts.loaded.then(mount);
else mount();
