import { createContext, useContext } from "react";
import { tr } from "@life-agent/language/locale";
import { computerNames } from "./computer";
import type { Computer } from "./choices";

// Connection is a property of the original executor, not a task outcome.
// Keep the last reported task state (including approvals) for all actions.
export type ProgressDelay = { label: string; line: string; hint: string };
export type ProgressLookup = (executor?: string) => ProgressDelay | undefined;

export function computerProgress(nodes: readonly Computer[] | null | undefined,
  name = computerNames(nodes ?? [])): ProgressLookup {
  const byID = new Map(nodes?.map(node => [node.name, node]));
  return executor => {
    if (!executor) return;
    const node = byID.get(executor);
    if (!node) return {
      label: tr("进度待更新"),
      line: nodes === undefined ? tr("正在检查执行电脑") : tr("暂时无法确认执行电脑的连接"),
      hint: nodes ? tr("请核对原电脑是否仍连接到这个工作台。") : tr("稍后会自动刷新。"),
    };
    if (!node.online) return {
      label: tr("等待连接"),
      line: tr("「{0}」未连接", name(executor)),
      hint: node.this_computer
        ? tr("本机恢复连接后会核对进度。")
        : tr("请让这台电脑联网并打开小刺。重连后会核对进度。"),
    };
    if (node.syncing_tasks) return {
      label: tr("核对进度中"),
      line: tr("「{0}」已连接，正在核对进度", name(executor)),
      hint: tr("请先等本轮结果，避免重复提交。"),
    };
  };
}

export const ComputerProgress = createContext<ProgressLookup>(() => undefined);
export const useComputerProgress = () => useContext(ComputerProgress);
