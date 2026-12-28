import { createPortal } from "react-dom";
import { api } from "../api";
import { RUNTIME_LABEL } from "../lib/task";
import { UsageButton } from "../packages/usage";
import { useComputerName } from "../packages/workspace-picker/computer";

export function UsageShortcut() {
  const computerName = useComputerName();
  return <UsageButton load={api.usage} quota={api.quota} names={RUNTIME_LABEL} computerName={computerName} className="icon-btn"
    renderDialog={panel => createPortal(panel, document.body)}/>;
}
