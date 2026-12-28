import { tr } from "@life-agent/language/locale";
import { useState, useSyncExternalStore } from "react";
import { api, ApiError, missingReceipt, newOpKey } from "../api";
import { createWithdrawals } from "../packages/composer/withdrawal";
import { drafts, withdrawalCommit } from "./useSessionDraft";

const withdrawals = createWithdrawals(drafts, {
  newKey: newOpKey,
  commit: withdrawalCommit,
  withdraw: (task, ticket, key, recover) =>
    api.taskAction(task, { mode: "withdraw", ticket, ...(recover && { recover: true }) }, key),
  receipt: api.withdrawalReceipt,
  saved: api.withdrawalSaved,
  uncertain: e => missingReceipt(e) || (e instanceof ApiError && (!e.status || e.status >= 500)),
});

type Queued = Parameters<typeof withdrawals.start>[1];

// The caller uses the same submission lock as queue, steer and send. Mounting
// this hook or opening the conversation never initiates a network action.
export function useWithdrawal(task: string) {
  const key = useSyncExternalStore(drafts.subscribe, () => withdrawals.current(task), () => undefined);
  const legacy = withdrawals.legacy(task);
  const [missing, setMissing] = useState<string>();
  async function run(item?: Queued, recover = false) {
    setMissing(undefined);
    let result;
    try {
      if (item) result = await withdrawals.start(task, item, recover);
      else if (key) result = await withdrawals.check(task, key);
    } catch (error) {
      if (error instanceof ApiError) {
        if (error.status === 401) throw Error(tr("连接已失效，请重新连接工作台。"));
        if (error.status === 403) throw Error(tr("当前连接无权取回待发消息，请检查设备授权。"));
        if (!item && key && !legacy) {
          if (error.status === 409 && error.unconfirmed) throw Error(tr("正在确认撤回结果，请稍后核对。"));
          if (!error.unconfirmed && [404, 409].includes(error.status)) {
            setMissing(key);
            throw Error(tr("没查到可取回的原文。请先核对会话和待发消息。"));
          }
        } else if (error.status === 409) throw Error(tr("待发消息已变化，请刷新核对。"));
      }
      throw Error(tr("暂时无法取回原文，请稍后重试。"));
    }
    switch (result) {
      case "restored": return true;
      case "unknown": return false;
      case "sending": throw Error(tr("请先核对上次发送，或编辑当前草稿后再取回。"));
      case "blocked": throw Error(tr("无法保存撤回记录，尚未撤回。请检查存储后重试。"));
      case "unsaved": throw Error(tr("原文已放回输入框，但保存失败。请先复制文字再离开。"));
      case "invalid": throw Error(tr("暂时无法取回原文，请稍后重试。"));
      default: throw Error(tr("草稿已变化，请核对后重试。"));
    }
  }
  return { key, legacy, run, canForget: !!key && missing === key, forget: () => key && withdrawals.forget(task, key) };
}
