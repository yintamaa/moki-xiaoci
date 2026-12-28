import type { ReactNode } from "react";

// Keep the status node in the accessibility tree before a message arrives.
// Android WebView can omit a whole dynamically inserted live region,
// including its buttons. Only the text is a status, actions are siblings.
export function DeliveryNotice({ message, children }: { message?: ReactNode; children: ReactNode }) {
  return <div className={message ? "delivery-wait" : "delivery-idle"}>
    <span className="pending-text" role="status" aria-atomic="true">{message}</span>
    {message && children}
  </div>;
}
