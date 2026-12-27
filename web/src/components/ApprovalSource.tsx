import { tr } from "@life-agent/language/locale";
import { useComputerName } from "../packages/workspace-picker/computer";
import type { Approval, Task } from "../types";

// Older services return only an approval ID and a task ID. A matching title
// or the current workspace is not proof of where the command will run.
export function ApprovalSource({ approval, task }: {
  approval?: Approval; task?: Pick<Task, "id" | "node" | "workspace"> | null;
}) {
  const computerName = useComputerName();
  if (!approval) return null;
  const match = task && task.id === approval.task_id && (!approval.node || approval.node === task.node) ? task : undefined;
  const node = approval.node || match?.node;
  const workspace = approval.workspace || match?.workspace;
  if (!node && !workspace) return null;
  return <div className="approval-source">
    {node && <span>{tr("执行电脑 · {0}", computerName(node, approval, true))}</span>}
    {workspace && <span>{tr("工作区 · {0}", workspace)}</span>}
  </div>;
}
