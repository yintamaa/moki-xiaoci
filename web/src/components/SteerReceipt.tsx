import { tr } from "@life-agent/language/locale";
import { useState } from "react";
import { checkSteerReceipt } from "../lib/useTaskDraft";
import { drafts } from "../lib/useSessionDraft";
import type { Draft } from "../packages/composer/drafts";
import type { createSubmissionGroup } from "../packages/composer/submission";
import { steeringUnconfirmed } from "../packages/composer/steer";
import { ActionDialog, useConfirmation } from "../packages/controls";

// The original editor owns this receipt, even when another topic has
// become active. No turn ticket, current text or model is sent on review.
export function SteerReceipt({ draftKey, value, entry, previous, onChecked }: {
  draftKey: string; value: Draft; entry: ReturnType<ReturnType<typeof createSubmissionGroup>>;
  previous?: boolean; onChecked?: () => void;
}) {
  const confirm = useConfirmation();
  const [review, setReview] = useState<Draft>();
  const active = steeringUnconfirmed(value) && !entry.pending();
  const check = () => {
    void entry.run(() => checkSteerReceipt(draftKey, value), () => {
      entry.dismiss();
      onChecked?.();
    });
  };
  const release = () => {
    if (entry.pending() || review !== value) return;
    if (drafts.replace(draftKey, value, { text: value.text, fields: value.fields })) entry.dismiss();
    confirm.close();
  };
  return <>
    <div className={active ? "steer-receipt" : "steer-idle"}>
      <span role="status" aria-atomic="true">{active && (previous
        ? tr("上个话题的插话回执待核对。") : tr("回执待核对，请勿重发。"))}</span>
      {active && <>
        {previous && <q>{value.text}</q>}
        <button type="button" onClick={check}>{tr("核对插话")}</button>
        <button type="button" onClick={() => { setReview(value); confirm.show(); }}>{tr("放弃核对")}</button>
      </>}
    </div>
    {confirm.open && active && review === value && <ActionDialog title={tr("放弃核对")} className="draft-confirm" busy={false} onDismiss={confirm.close}>
      <h3>{tr("已确认这条插话没有发出？")}</h3>
      <p>{tr("执行电脑可能已经收到，再次发送可能重复。放弃核对会保留草稿，不会自动发送。")}</p>
      <footer>
        <button type="button" data-initial-focus className="btn btn-quiet" onClick={confirm.close}>{tr("取消")}</button>
        <button type="button" className="btn btn-danger" onClick={release}>{tr("已确认，放弃核对")}</button>
      </footer>
    </ActionDialog>}
  </>;
}
